package media

import (
	"bytes"
	"context"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/migrations"
)

func testManagedVideoStorage(t *testing.T, quota int64) (*Store, string) {
	t.Helper()
	databaseURL := os.Getenv("SCENESPECT_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SCENESPECT_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	if err := migrations.Up(ctx, databaseURL); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	owner := uuid.NewString()
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "DELETE FROM media_video_uploads WHERE owner_id=$1", owner)
		_, _ = pool.Exec(ctx, "DELETE FROM media_image_uploads WHERE owner_id=$1", owner)
		pool.Close()
	})
	store, err := NewStore(t.TempDir(), 1<<20, 4<<20, []byte("test-signing-secret-at-least-32-bytes"), NewVideoStorage(pool, quota))
	if err != nil {
		t.Fatal(err)
	}
	return store, owner
}

func TestManagedVideoQuotaSharesPendingAndCompletedBytes(t *testing.T) {
	ctx := context.Background()
	store, owner := testManagedVideoStorage(t, 80)
	uploads, err := NewVideoUploads(store, testChunkSize)
	if err != nil {
		t.Fatal(err)
	}
	clip := testVideo(48)
	upload, err := uploads.Start(ctx, owner, "clip.mp4", int64(len(clip)))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.SaveVideo(ctx, owner, int64(len(clip)), bytes.NewReader(clip)); !errors.Is(err, ErrVideoQuotaExceeded) {
		t.Fatalf("single upload with a chunk reservation = %v, want ErrVideoQuotaExceeded", err)
	}
	if err := uploads.Abort(owner, upload.ID); err != nil {
		t.Fatal(err)
	}
	path, _, err := store.SaveVideo(ctx, owner, int64(len(clip)), bytes.NewReader(clip))
	if err != nil {
		t.Fatal(err)
	}
	// Re-create the store as on restart. Completed bytes are still charged.
	reopened, err := NewStore(store.directory, 1<<20, 4<<20, []byte("test-signing-secret-at-least-32-bytes"), store.videoStorage)
	if err != nil {
		t.Fatal(err)
	}
	resumed, err := NewVideoUploads(reopened, testChunkSize)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := resumed.Start(ctx, owner, "another.mp4", int64(len(clip))); !errors.Is(err, ErrVideoQuotaExceeded) {
		t.Fatalf("chunk upload after restart = %v, want ErrVideoQuotaExceeded", err)
	}
	if !bytes.Equal(readSaved(t, reopened, path), clip) {
		t.Fatal("single upload content changed")
	}
}

func TestManagedVideoQuotaSerializesReservations(t *testing.T) {
	ctx := context.Background()
	store, owner := testManagedVideoStorage(t, 80)
	uploads, err := NewVideoUploads(store, testChunkSize)
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		id  string
		err error
	}
	results := make(chan result, 2)
	var group sync.WaitGroup
	for range 2 {
		group.Go(func() {
			upload, err := uploads.Start(ctx, owner, "video.mp4", 48)
			results <- result{upload.ID, err}
		})
	}
	group.Wait()
	close(results)
	accepted := 0
	for result := range results {
		switch {
		case result.err == nil:
			accepted++
			if err := uploads.Abort(owner, result.id); err != nil {
				t.Fatal(err)
			}
		case errors.Is(result.err, ErrVideoQuotaExceeded):
		default:
			t.Fatal(result.err)
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted %d reservations, want 1", accepted)
	}
}

func TestManagedVideoCleanupPreservesReferencedUploads(t *testing.T) {
	ctx := context.Background()
	store, owner := testManagedVideoStorage(t, 1<<20)
	db := store.videoStorage.pool
	uploads, err := NewVideoUploads(store, testChunkSize)
	if err != nil {
		t.Fatal(err)
	}
	clip := testVideo(48)
	upload, err := uploads.Start(ctx, owner, "linked.mp4", int64(len(clip)))
	if err != nil {
		t.Fatal(err)
	}
	if err := uploads.WriteChunk(owner, upload.ID, 0, bytes.NewReader(clip), int64(len(clip))); err != nil {
		t.Fatal(err)
	}
	linked, err := uploads.Complete(ctx, owner, upload.ID)
	if err != nil {
		t.Fatal(err)
	}
	orphan, _, err := store.SaveVideo(ctx, owner, int64(len(clip)), bytes.NewReader(clip))
	if err != nil {
		t.Fatal(err)
	}
	expired := uuid.NewString()
	if err := store.videoStorage.reserve(ctx, store.directory, expired, owner, int64(len(clip))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(managedVideoTemp(store.directory, expired), clip, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO users(id,email,username,nickname)
		VALUES($1,$2,$3,$3)`, owner, owner+"@example.test", owner[:8]); err != nil {
		t.Fatal(err)
	}
	team, project := uuid.NewString(), uuid.NewString()
	t.Cleanup(func() {
		_, _ = db.Exec(ctx, "DELETE FROM teams WHERE id=$1", team)
		_, _ = db.Exec(ctx, "DELETE FROM users WHERE id=$1", owner)
	})
	if _, err := db.Exec(ctx, "INSERT INTO teams(id,name,join_code,created_by) VALUES($1,$2,$3,$4)", team, team, team[:8], owner); err != nil {
		t.Fatal(err)
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if ok, err := LockVideoForAttachment(ctx, tx, uuid.NewString(), linked.URL); err != nil || ok {
		t.Fatalf("other owner attachment = %v, %v", ok, err)
	}
	if ok, err := LockVideoForAttachment(ctx, tx, owner, linked.URL); err != nil || !ok {
		t.Fatalf("owner attachment = %v, %v", ok, err)
	}
	if _, err := tx.Exec(ctx, "INSERT INTO projects(id,team_id,name,created_by) VALUES($1,$2,'media',$3)", project, team, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO project_versions(id,project_id,version_number,file_name,video_url,created_by)
		VALUES($1,$2,1,'linked.mp4',$3,$4)`, uuid.NewString(), project, linked.URL, owner); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if _, err := db.Exec(ctx, "UPDATE media_video_uploads SET expires_at=now()-interval '1 second' WHERE owner_id=$1", owner); err != nil {
		t.Fatal(err)
	}
	if err := store.videoStorage.cleanup(ctx, store.directory); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readSaved(t, store, linked.URL), clip) {
		t.Fatal("cleanup changed the referenced video")
	}
	orphanPath, err := store.Path(orphan[len("/media/"):])
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{orphanPath, managedVideoTemp(store.directory, expired)} {
		if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expired unreferenced file still exists: %v", err)
		}
	}
	var count int
	if err := db.QueryRow(ctx, "SELECT count(*) FROM media_video_uploads WHERE owner_id=$1", owner).Scan(&count); err != nil || count != 1 {
		t.Fatalf("remaining upload rows = %d, %v", count, err)
	}
	if _, err := db.Exec(ctx, "DELETE FROM projects WHERE id=$1", project); err != nil {
		t.Fatal(err)
	}
	if err := store.videoStorage.cleanup(ctx, store.directory); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(ctx, "SELECT id FROM media_video_uploads WHERE owner_id=$1", owner).Scan(new(string)); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("removed project still counts toward quota: %v", err)
	}
}
