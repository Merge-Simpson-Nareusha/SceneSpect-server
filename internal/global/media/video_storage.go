package media

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	// Keep the completed file past the maximum preview URL lifetime.
	videoStorageTTL = 2 * time.Hour
	// Reservations share a volume. Serialize admission across server processes.
	videoReservationLock     int64 = 0x5353564944454F
	videoStorageCleanupLimit       = 100
)

var ErrVideoQuotaExceeded = errors.New("video storage quota exceeded")

type VideoStorage struct {
	pool      *pgxpool.Pool
	userQuota int64
}

func NewVideoStorage(pool *pgxpool.Pool, userQuota int64) *VideoStorage {
	return &VideoStorage{pool: pool, userQuota: userQuota}
}

func (v *VideoStorage) reserve(ctx context.Context, directory, id, owner string, size int64) error {
	tx, err := v.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, videoReservationLock); err != nil {
		return err
	}
	var used, pending int64
	err = tx.QueryRow(ctx, `SELECT
		COALESCE((SELECT sum(bytes) FROM media_video_uploads WHERE owner_id=$1), 0)::bigint,
		COALESCE((SELECT sum(bytes) FROM media_video_uploads WHERE NOT completed), 0)::bigint`, owner).Scan(&used, &pending)
	if err != nil {
		return err
	}
	if size > v.userQuota-used {
		return ErrVideoQuotaExceeded
	}
	available, total, err := videoDiskSpace(directory)
	if err != nil {
		return err
	}
	floor := min(total/minFreeVideoDiskDivisor, maxMinFreeVideoDiskBytes)
	// The filesystem may already account for some reservations. Subtract the
	// full pending budget so an accepted write can never escape the free-space check.
	if available < floor || available-floor < uint64(pending)+uint64(size) {
		return ErrVideoStorageFull
	}
	if _, err := tx.Exec(ctx, `INSERT INTO media_video_uploads(id,owner_id,bytes,expires_at)
		VALUES($1,$2,$3,clock_timestamp()+make_interval(secs=>$4))`, id, owner, size, videoStorageTTL.Seconds()); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (v *VideoStorage) finish(ctx context.Context, id string, size int64, publish func() error) error {
	tx, err := v.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE media_video_uploads SET completed=true,bytes=$2,
		expires_at=clock_timestamp()+make_interval(secs=>$3)
		WHERE id=$1 AND NOT completed AND expires_at>clock_timestamp() AND bytes>=$2`, id, size, videoStorageTTL.Seconds())
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrVideoUploadNotFound
	}
	if err := publish(); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// LockVideoForAttachment shares the upload row lock with cleanup until the
// project transaction publishes the reference.
func LockVideoForAttachment(ctx context.Context, tx pgx.Tx, owner, path string) (bool, error) {
	if len(path) != len("/media/")+36+len(".mp4") {
		return false, nil
	}
	id, err := uuid.Parse(path[len("/media/") : len(path)-len(".mp4")])
	if err != nil || path != videoURL(id.String()) {
		return false, nil
	}
	var ready bool
	err = tx.QueryRow(ctx, `SELECT true FROM media_video_uploads
		WHERE id=$1 AND owner_id=$2 AND completed AND expires_at>clock_timestamp() FOR UPDATE`, id, owner).Scan(&ready)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return ready, err
}

func videoURL(id string) string { return "/media/" + id + ".mp4" }

func managedVideoTemp(directory, id string) string {
	return filepath.Join(directory, ".managed-video-"+id+".tmp")
}

func videoFile(directory, id string) string { return filepath.Join(directory, id+".mp4") }

func removeIfPresent(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (v *VideoStorage) cleanup(ctx context.Context, directory string) error {
	tx, err := v.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text FROM media_video_uploads u
		WHERE u.expires_at<=clock_timestamp()
		AND NOT EXISTS (SELECT 1 FROM project_versions WHERE video_url='/media/'||u.id::text||'.mp4')
		AND NOT EXISTS (SELECT 1 FROM projects WHERE video_url='/media/'||u.id::text||'.mp4')
		ORDER BY u.expires_at LIMIT $1 FOR UPDATE OF u SKIP LOCKED`, videoStorageCleanupLimit)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		// Read again after taking the row lock to see a project committed while
		// the candidate query was running.
		var attached bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM project_versions WHERE video_url=$1)
			OR EXISTS(SELECT 1 FROM projects WHERE video_url=$1)`, videoURL(id)).Scan(&attached)
		if err != nil {
			return err
		}
		if attached {
			continue
		}
		if err := removeIfPresent(managedVideoTemp(directory, id)); err != nil {
			return err
		}
		if err := removeIfPresent(videoFile(directory, id)); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM media_video_uploads WHERE id=$1`, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) RunVideoCleanup(ctx context.Context) {
	if s.videoStorage == nil {
		return
	}
	ticker := time.NewTicker(videoUploadSweepPeriod)
	defer ticker.Stop()
	for {
		cleanupCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := s.videoStorage.cleanup(cleanupCtx, s.directory)
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Printf("media: video storage cleanup: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
