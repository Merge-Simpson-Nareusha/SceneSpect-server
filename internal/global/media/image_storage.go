package media

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	imageUserQuotaBytes = 512 << 20
	imageUserFileLimit  = 1024
	imageReservationTTL = 15 * time.Minute
	imageCleanupBatch   = 100
)

var ErrImageQuotaExceeded = errors.New("image storage quota exceeded")

func (s *Store) reserveImage(ctx context.Context, owner, filename string, size int64) error {
	tx, err := s.videoStorage.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, mediaReservationLock); err != nil {
		return err
	}
	var bytes, files int64
	err = tx.QueryRow(ctx, `SELECT COALESCE(sum(bytes), 0)::bigint,count(*) FROM media_image_uploads
		WHERE owner_id=$1`, owner).Scan(&bytes, &files)
	if err != nil {
		return err
	}
	if size > imageUserQuotaBytes-bytes || files >= imageUserFileLimit {
		return ErrImageQuotaExceeded
	}
	if err := requireMediaSpace(ctx, tx, s.directory, size); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO media_image_uploads(filename,owner_id,bytes,reservation_expires_at)
		VALUES($1,$2,$3,clock_timestamp()+make_interval(secs=>$4))`, filename, owner, size, imageReservationTTL.Seconds()); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) saveManagedImage(ctx context.Context, owner, filename string, segments [][]byte) error {
	var size int64
	for _, segment := range segments {
		size += int64(len(segment))
	}
	if err := s.reserveImage(ctx, owner, filename, size); err != nil {
		return err
	}
	temporary := s.imageReservationPath(filename)
	published := false
	defer func() {
		if !published {
			s.cancelImageReservation(filename, temporary)
		}
	}()

	tx, err := s.videoStorage.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// 파일을 쓰는 동안 행을 잠가 정리 작업에서 현재 예약을 건너뜁니다.
	tag, err := tx.Exec(ctx, `UPDATE media_image_uploads SET reservation_expires_at=NULL
		WHERE filename=$1 AND reservation_expires_at>clock_timestamp()`, filename)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrVideoStorageFull
	}
	if err := writeImageFile(temporary, segments); err != nil {
		return err
	}
	if err := os.Rename(temporary, filepath.Join(s.directory, filename)); err != nil {
		return err
	}
	// 커밋 결과를 확신할 수 없다면 예약을 남겨 정리 작업이 상태를 판별하게 합니다.
	published = true
	return tx.Commit(ctx)
}

func (s *Store) imageReservationPath(filename string) string {
	return filepath.Join(s.directory, ".managed-image-"+filename+".tmp")
}

func (s *Store) cancelImageReservation(filename, path string) {
	if err := removeIfPresent(path); err != nil {
		log.Printf("media: remove temporary image: %v", err)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := s.videoStorage.pool.Exec(ctx, `DELETE FROM media_image_uploads WHERE filename=$1 AND reservation_expires_at IS NOT NULL`, filename); err != nil {
		log.Printf("media: cancel image reservation: %v", err)
	}
}

func (s *Store) cleanupImageReservations(ctx context.Context) error {
	tx, err := s.videoStorage.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT filename FROM media_image_uploads
		WHERE reservation_expires_at<=now()
		ORDER BY reservation_expires_at LIMIT $1 FOR UPDATE SKIP LOCKED`, imageCleanupBatch)
	if err != nil {
		return err
	}
	filenames, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, filename := range filenames {
		if err := removeIfPresent(s.imageReservationPath(filename)); err != nil {
			return err
		}
		if err := removeIfPresent(filepath.Join(s.directory, filename)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM media_image_uploads WHERE filename=$1`, filename); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
