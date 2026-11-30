package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func sampleStoragePNG(t *testing.T) []byte {
	t.Helper()
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return imageBytes.Bytes()
}

func TestManagedImageQuotaChargesCompletedFilesAndSerializesReservations(t *testing.T) {
	store, owner := testManagedVideoStorage(t, 4<<20)
	db := store.videoStorage.pool
	ctx := context.Background()
	sample := sampleStoragePNG(t)
	path, err := store.Save(ctx, owner, sample)
	if err != nil {
		t.Fatal(err)
	}
	filename := strings.TrimPrefix(path, "/media/")
	file, err := os.ReadFile(filepath.Join(store.directory, filename))
	if err != nil || len(file) == 0 {
		t.Fatalf("completed image was not published: %v", err)
	}
	var charged int64
	if err := db.QueryRow(ctx, "SELECT bytes FROM media_image_uploads WHERE filename=$1 AND reservation_expires_at IS NULL", filename).Scan(&charged); err != nil || charged != int64(len(file)) {
		t.Fatalf("completed image usage = %d, %v", charged, err)
	}
	seed := uuid.NewString() + ".jpg"
	if _, err := db.Exec(ctx, "INSERT INTO media_image_uploads(filename,owner_id,bytes) VALUES($1,$2,$3)", seed, owner, imageUserQuotaBytes-2*charged); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	var tasks sync.WaitGroup
	for range 2 {
		tasks.Go(func() {
			_, err := store.Save(ctx, owner, sample)
			results <- err
		})
	}
	tasks.Wait()
	close(results)
	accepted, limited := 0, 0
	for err := range results {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, ErrImageQuotaExceeded):
			limited++
		default:
			t.Fatal(err)
		}
	}
	if accepted != 1 || limited != 1 {
		t.Fatalf("accepted=%d limited=%d", accepted, limited)
	}
}

func TestManagedImageFileLimitAndSharedVolumeFloor(t *testing.T) {
	ctx := context.Background()
	store, owner := testManagedVideoStorage(t, 4<<20)
	sample := sampleStoragePNG(t)
	db := store.videoStorage.pool
	if _, err := db.Exec(ctx, `INSERT INTO media_image_uploads(filename,owner_id,bytes)
		SELECT gen_random_uuid()::text||'.png',$1,1 FROM generate_series(1,$2::int)`, owner, imageUserFileLimit); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Save(ctx, owner, sample); !errors.Is(err, ErrImageQuotaExceeded) {
		t.Fatalf("owner at file limit: %v", err)
	}
	if _, err := db.Exec(ctx, "DELETE FROM media_image_uploads WHERE owner_id=$1", owner); err != nil {
		t.Fatal(err)
	}

	original := readDiskCapacity
	t.Cleanup(func() { readDiskCapacity = original })
	readDiskCapacity = func(string) (diskCapacity, error) {
		return diskCapacity{availableBytes: 1 << 28, totalBytes: 1 << 30, availableFiles: 1, totalFiles: 100, blockSize: 4096}, nil
	}
	if _, err := store.Save(ctx, owner, sample); !errors.Is(err, ErrVideoStorageFull) {
		t.Fatalf("image admitted without enough file slots: %v", err)
	}
	if _, _, err := store.SaveVideo(ctx, owner, 48, bytes.NewReader(testVideo(48))); !errors.Is(err, ErrVideoStorageFull) {
		t.Fatalf("video admitted without enough file slots: %v", err)
	}
	readDiskCapacity = func(string) (diskCapacity, error) {
		return diskCapacity{availableBytes: 1 << 20, totalBytes: 1 << 30, blockSize: 4096}, nil
	}
	if _, err := store.Save(ctx, owner, sample); !errors.Is(err, ErrVideoStorageFull) {
		t.Fatalf("image admitted with low shared volume space: %v", err)
	}
}

func TestManagedImageCleanupOnlyRemovesExpiredReservations(t *testing.T) {
	ctx := context.Background()
	store, owner := testManagedVideoStorage(t, 4<<20)
	db := store.videoStorage.pool
	path, err := store.Save(ctx, owner, sampleStoragePNG(t))
	if err != nil {
		t.Fatal(err)
	}
	expired := uuid.NewString() + ".png"
	if _, err := db.Exec(ctx, `INSERT INTO media_image_uploads(filename,owner_id,bytes,reservation_expires_at)
		VALUES($1,$2,16,now()-interval '1 minute')`, expired, owner); err != nil {
		t.Fatal(err)
	}
	tempPath := store.imageReservationPath(expired)
	if err := os.WriteFile(tempPath, []byte("unfinished image"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.cleanupImageReservations(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tempPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired temporary file remains: %v", err)
	}
	if _, err := os.Stat(filepath.Join(store.directory, strings.TrimPrefix(path, "/media/"))); err != nil {
		t.Fatalf("committed image was removed: %v", err)
	}
}
