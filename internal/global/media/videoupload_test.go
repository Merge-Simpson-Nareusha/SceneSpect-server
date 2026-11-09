package media

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

const testChunkSize = 64 << 10

func newTestVideoUploads(t *testing.T) (*VideoUploads, *Store) {
	t.Helper()
	store, err := NewStore(t.TempDir(), 1<<20, 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	uploads, err := NewVideoUploads(store, testChunkSize)
	if err != nil {
		t.Fatal(err)
	}
	return uploads, store
}

// testVideo는 마지막 조각이 4KB 배수가 아닌 크기의 MP4 모양 데이터입니다.
func testVideo(size int) []byte {
	video := make([]byte, size)
	for i := range video {
		video[i] = byte(i*31 + i/4096)
	}
	copy(video, []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'})
	return video
}

func chunkOf(video []byte, index int) []byte {
	start := index * testChunkSize
	return video[start:min(start+testChunkSize, len(video))]
}

func readSaved(t *testing.T, store *Store, url string) []byte {
	t.Helper()
	path, err := store.Path(strings.TrimPrefix(url, "/media/"))
	if err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return saved
}

func temporaryUploadFiles(t *testing.T, store *Store) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(store.directory, videoUploadFilePrefix+"*"))
	if err != nil {
		t.Fatal(err)
	}
	return matches
}

func TestVideoUploadReassemblesChunksSentOutOfOrderAndConcurrently(t *testing.T) {
	uploads, store := newTestVideoUploads(t)
	video := testVideo(5*testChunkSize + 12345)
	status, err := uploads.Start("user", "../clip.mp4", int64(len(video)))
	if err != nil {
		t.Fatal(err)
	}
	if status.ChunkCount != 6 || len(status.MissingChunks) != 6 || status.FileName != "clip.mp4" {
		t.Fatalf("status = %+v", status)
	}
	t.Logf("O_DIRECT = %v", uploads.uploads[status.ID].direct)
	var wait sync.WaitGroup
	for index := status.ChunkCount - 1; index >= 0; index-- {
		wait.Add(1)
		go func() {
			defer wait.Done()
			chunk := chunkOf(video, index)
			if err := uploads.WriteChunk("user", status.ID, index, bytes.NewReader(chunk), int64(len(chunk))); err != nil {
				t.Error(index, err)
			}
		}()
	}
	wait.Wait()
	saved, err := uploads.Complete("user", status.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Size != int64(len(video)) || saved.FileName != "clip.mp4" {
		t.Fatalf("saved = %+v", saved)
	}
	if !bytes.Equal(readSaved(t, store, saved.URL), video) {
		t.Fatal("saved video differs from upload")
	}
	if files := temporaryUploadFiles(t, store); len(files) != 0 {
		t.Fatalf("temporary files left: %v", files)
	}
	if _, err := uploads.Status("user", status.ID); !errors.Is(err, ErrVideoUploadNotFound) {
		t.Fatalf("completed upload status err = %v", err)
	}
}

func TestVideoUploadCompleteWaitsForMissingChunks(t *testing.T) {
	uploads, store := newTestVideoUploads(t)
	video := testVideo(3 * testChunkSize)
	status, _ := uploads.Start("user", "a.mp4", int64(len(video)))
	for _, index := range []int{0, 2} {
		if err := uploads.WriteChunk("user", status.ID, index, bytes.NewReader(chunkOf(video, index)), testChunkSize); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := uploads.Complete("user", status.ID); !errors.Is(err, ErrVideoUploadIncomplete) {
		t.Fatalf("complete err = %v", err)
	}
	current, err := uploads.Status("user", status.ID)
	if err != nil || len(current.MissingChunks) != 1 || current.MissingChunks[0] != 1 {
		t.Fatalf("status = %+v err = %v", current, err)
	}
	if err := uploads.WriteChunk("user", status.ID, 1, bytes.NewReader(chunkOf(video, 1)), testChunkSize); err != nil {
		t.Fatal(err)
	}
	saved, err := uploads.Complete("user", status.ID)
	if err != nil || !bytes.Equal(readSaved(t, store, saved.URL), video) {
		t.Fatalf("complete err = %v", err)
	}
}

func TestVideoUploadRejectsInvalidChunksAndOtherOwners(t *testing.T) {
	uploads, _ := newTestVideoUploads(t)
	video := testVideo(testChunkSize + 100)
	status, _ := uploads.Start("user", "a.mp4", int64(len(video)))
	cases := []struct {
		owner  string
		index  int
		length int64
		want   error
	}{
		{"user", 2, 100, ErrInvalidVideoChunk},
		{"user", -1, 100, ErrInvalidVideoChunk},
		{"user", 1, 99, ErrInvalidVideoChunk},
		{"user", 0, 100, ErrInvalidVideoChunk},
		{"other", 1, 100, ErrVideoUploadNotFound},
	}
	for _, tc := range cases {
		err := uploads.WriteChunk(tc.owner, status.ID, tc.index, bytes.NewReader(make([]byte, tc.length)), tc.length)
		if !errors.Is(err, tc.want) {
			t.Errorf("%+v err = %v", tc, err)
		}
	}
	if _, err := uploads.Complete("other", status.ID); !errors.Is(err, ErrVideoUploadNotFound) {
		t.Fatalf("other owner complete err = %v", err)
	}
	// 본문이 중간에 끊기면 그 조각은 받지 않은 것으로 남습니다.
	err := uploads.WriteChunk("user", status.ID, 0, bytes.NewReader(video[:1000]), testChunkSize)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated chunk err = %v", err)
	}
	if current, _ := uploads.Status("user", status.ID); len(current.MissingChunks) != 2 {
		t.Fatalf("missing = %v", current.MissingChunks)
	}
}

func TestVideoUploadRetryOfStalledChunkSupersedesOldRequest(t *testing.T) {
	uploads, store := newTestVideoUploads(t)
	video := testVideo(testChunkSize)
	status, _ := uploads.Start("user", "a.mp4", int64(len(video)))

	// 첫 요청은 앞부분만 보내고 멈춥니다(네트워크 정체).
	stalled, resume := io.Pipe()
	firstDone := make(chan error, 1)
	go func() { firstDone <- uploads.WriteChunk("user", status.ID, 0, stalled, testChunkSize) }()
	if _, err := resume.Write(video[:testChunkSize/2]); err != nil {
		t.Fatal(err)
	}
	// 클라이언트가 같은 조각을 새 연결로 다시 보내 끝까지 받습니다.
	if err := uploads.WriteChunk("user", status.ID, 0, bytes.NewReader(video), testChunkSize); err != nil {
		t.Fatal(err)
	}
	// 멈췄던 요청이 뒤늦게 다른 데이터를 보내도 파일에 쓰지 못하고 중단됩니다.
	go func() { _, _ = resume.Write(make([]byte, testChunkSize/2)) }()
	select {
	case err := <-firstDone:
		if !errors.Is(err, ErrVideoChunkSuperseded) {
			t.Fatalf("stalled request err = %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("stalled request did not stop")
	}
	saved, err := uploads.Complete("user", status.ID)
	if err != nil || !bytes.Equal(readSaved(t, store, saved.URL), video) {
		t.Fatalf("complete err = %v", err)
	}
}

func TestVideoUploadRejectsNonMP4AndRemovesFile(t *testing.T) {
	uploads, store := newTestVideoUploads(t)
	status, _ := uploads.Start("user", "a.mp4", 100)
	if err := uploads.WriteChunk("user", status.ID, 0, bytes.NewReader(make([]byte, 100)), 100); err != nil {
		t.Fatal(err)
	}
	if _, err := uploads.Complete("user", status.ID); !errors.Is(err, ErrInvalidVideo) {
		t.Fatalf("complete err = %v", err)
	}
	if files := temporaryUploadFiles(t, store); len(files) != 0 {
		t.Fatalf("temporary files left: %v", files)
	}
}

func TestVideoUploadStartValidatesSizeAndLimits(t *testing.T) {
	uploads, _ := newTestVideoUploads(t)
	if _, err := uploads.Start("user", "a.mp4", 4<<20+1); !errors.Is(err, ErrVideoTooLarge) {
		t.Fatalf("too large err = %v", err)
	}
	if _, err := uploads.Start("user", "a.mp4", 11); !errors.Is(err, ErrInvalidVideo) {
		t.Fatalf("too small err = %v", err)
	}
	for range maxVideoUploadsPerOwner {
		if _, err := uploads.Start("busy", "a.mp4", 100); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := uploads.Start("busy", "a.mp4", 100); !errors.Is(err, ErrTooManyVideoUploads) {
		t.Fatalf("over limit err = %v", err)
	}
	if _, err := uploads.Start("user", "a.mp4", 100); err != nil {
		t.Fatalf("other owner err = %v", err)
	}
}

func TestVideoUploadAbortAndIdleExpiryRemoveFiles(t *testing.T) {
	uploads, store := newTestVideoUploads(t)
	aborted, _ := uploads.Start("user", "a.mp4", 100)
	idle, _ := uploads.Start("user", "b.mp4", 100)
	if err := uploads.Abort("user", aborted.ID); err != nil {
		t.Fatal(err)
	}
	if err := uploads.Abort("user", aborted.ID); !errors.Is(err, ErrVideoUploadNotFound) {
		t.Fatalf("second abort err = %v", err)
	}
	uploads.removeIdle(time.Now().Add(videoUploadIdleTTL + time.Second))
	if _, err := uploads.Status("user", idle.ID); !errors.Is(err, ErrVideoUploadNotFound) {
		t.Fatalf("idle upload err = %v", err)
	}
	if files := temporaryUploadFiles(t, store); len(files) != 0 {
		t.Fatalf("temporary files left: %v", files)
	}
	if count := uploads.owners["user"]; count != 0 {
		t.Fatalf("owner count = %d", count)
	}
}

func TestNewVideoUploadsRemovesOnlyStaleTemporaryFiles(t *testing.T) {
	store, err := NewStore(t.TempDir(), 1<<20, 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(store.directory, videoUploadFilePrefix+"stale.tmp")
	recent := filepath.Join(store.directory, videoUploadFilePrefix+"recent.tmp")
	for _, path := range []string{stale, recent} {
		if err := os.WriteFile(path, []byte("x"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * videoUploadIdleTTL)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := NewVideoUploads(store, testChunkSize); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Fatalf("stale file err = %v", err)
	}
	if _, err := os.Stat(recent); err != nil {
		t.Fatalf("recent file err = %v", err)
	}
	if _, err := NewVideoUploads(store, testChunkSize+1); err == nil {
		t.Fatal("unaligned chunk size accepted")
	}
}
