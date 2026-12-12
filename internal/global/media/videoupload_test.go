package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const testChunkSize = 64 << 10

func newTestVideoUploads(t *testing.T) (*VideoUploads, *Store) {
	t.Helper()
	store, err := NewStore(t.TempDir(), 1<<20, 4<<20, []byte("test-signing-secret-at-least-32-bytes"), nil)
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
	status, err := uploads.Start(context.Background(), "user", "../clip.mp4", int64(len(video)))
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
	saved, err := uploads.Complete(context.Background(), "user", status.ID)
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
	status, _ := uploads.Start(context.Background(), "user", "a.mp4", int64(len(video)))
	for _, index := range []int{0, 2} {
		if err := uploads.WriteChunk("user", status.ID, index, bytes.NewReader(chunkOf(video, index)), testChunkSize); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := uploads.Complete(context.Background(), "user", status.ID); !errors.Is(err, ErrVideoUploadIncomplete) {
		t.Fatalf("complete err = %v", err)
	}
	current, err := uploads.Status("user", status.ID)
	if err != nil || len(current.MissingChunks) != 1 || current.MissingChunks[0] != 1 {
		t.Fatalf("status = %+v err = %v", current, err)
	}
	if err := uploads.WriteChunk("user", status.ID, 1, bytes.NewReader(chunkOf(video, 1)), testChunkSize); err != nil {
		t.Fatal(err)
	}
	saved, err := uploads.Complete(context.Background(), "user", status.ID)
	if err != nil || !bytes.Equal(readSaved(t, store, saved.URL), video) {
		t.Fatalf("complete err = %v", err)
	}
}

func TestVideoUploadRejectsInvalidChunksAndOtherOwners(t *testing.T) {
	uploads, _ := newTestVideoUploads(t)
	video := testVideo(testChunkSize + 100)
	status, _ := uploads.Start(context.Background(), "user", "a.mp4", int64(len(video)))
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
	if _, err := uploads.Complete(context.Background(), "other", status.ID); !errors.Is(err, ErrVideoUploadNotFound) {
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
	status, _ := uploads.Start(context.Background(), "user", "a.mp4", int64(len(video)))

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
	saved, err := uploads.Complete(context.Background(), "user", status.ID)
	if err != nil || !bytes.Equal(readSaved(t, store, saved.URL), video) {
		t.Fatalf("complete err = %v", err)
	}
}

func TestVideoUploadRejectsNonMP4AndRemovesFile(t *testing.T) {
	uploads, store := newTestVideoUploads(t)
	status, _ := uploads.Start(context.Background(), "user", "a.mp4", 100)
	if err := uploads.WriteChunk("user", status.ID, 0, bytes.NewReader(make([]byte, 100)), 100); err != nil {
		t.Fatal(err)
	}
	if _, err := uploads.Complete(context.Background(), "user", status.ID); !errors.Is(err, ErrInvalidVideo) {
		t.Fatalf("complete err = %v", err)
	}
	if files := temporaryUploadFiles(t, store); len(files) != 0 {
		t.Fatalf("temporary files left: %v", files)
	}
}

func TestVideoUploadStartValidatesSizeAndLimits(t *testing.T) {
	uploads, _ := newTestVideoUploads(t)
	if _, err := uploads.Start(context.Background(), "user", "a.mp4", 4<<20+1); !errors.Is(err, ErrVideoTooLarge) {
		t.Fatalf("too large err = %v", err)
	}
	if _, err := uploads.Start(context.Background(), "user", "a.mp4", 11); !errors.Is(err, ErrInvalidVideo) {
		t.Fatalf("too small err = %v", err)
	}
	for range maxVideoUploadsPerOwner {
		if _, err := uploads.Start(context.Background(), "busy", "a.mp4", 100); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := uploads.Start(context.Background(), "busy", "a.mp4", 100); !errors.Is(err, ErrTooManyVideoUploads) {
		t.Fatalf("over limit err = %v", err)
	}
	if _, err := uploads.Start(context.Background(), "user", "a.mp4", 100); err != nil {
		t.Fatalf("other owner err = %v", err)
	}
}

func TestVideoUploadAbortAndIdleExpiryRemoveFiles(t *testing.T) {
	uploads, store := newTestVideoUploads(t)
	aborted, _ := uploads.Start(context.Background(), "user", "a.mp4", 100)
	idle, _ := uploads.Start(context.Background(), "user", "b.mp4", 100)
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
	store, err := NewStore(t.TempDir(), 1<<20, 4<<20, []byte("test-signing-secret-at-least-32-bytes"), nil)
	if err != nil {
		t.Fatal(err)
	}
	recent := filepath.Join(store.directory, videoUploadFilePrefix+"recent.tmp")
	if err := os.WriteFile(recent, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * videoUploadIdleTTL)
	// 한 배치에서 읽는 수보다 많은 파일을 만들어 다음 배치도 검사합니다.
	for i := range 300 {
		stale := filepath.Join(store.directory, fmt.Sprintf("%sstale-%d.tmp", videoUploadFilePrefix, i))
		if err := os.WriteFile(stale, []byte("x"), 0o640); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(stale, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := NewVideoUploads(store, testChunkSize); err != nil {
		t.Fatal(err)
	}
	if files := temporaryUploadFiles(t, store); len(files) != 1 || files[0] != recent {
		t.Fatalf("remaining temporary uploads = %v, want [%s]", files, recent)
	}
	if _, err := NewVideoUploads(store, testChunkSize+1); err == nil {
		t.Fatal("unaligned chunk size accepted")
	}
}

func TestVideoUploadSweepRetriesFailedRemoval(t *testing.T) {
	uploads, store := newTestVideoUploads(t)
	path := filepath.Join(store.directory, videoUploadFilePrefix+"stale.tmp")
	if err := os.Mkdir(path, 0o750); err != nil {
		t.Fatal(err)
	}
	child := filepath.Join(path, "occupied")
	if err := os.WriteFile(child, nil, 0o640); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	old := now.Add(-2 * videoUploadIdleTTL)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if leftovers := uploads.removeStaleFiles(now); leftovers != 1 {
		t.Fatalf("leftovers after removal failure = %d, want 1", leftovers)
	}

	if err := os.Remove(child); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if leftovers := uploads.removeStaleFiles(now); leftovers != 0 {
		t.Fatalf("leftovers after retry = %d, want 0", leftovers)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale path after retry: %v, want ErrNotExist", err)
	}
}

// fakeDiskSpace는 테스트 동안 디스크 여유를 available바이트(전체 total바이트)로 보이게 합니다.
func fakeDiskSpace(t *testing.T, available, total uint64) {
	t.Helper()
	original := readDiskCapacity
	readDiskCapacity = func(string) (diskCapacity, error) {
		return diskCapacity{availableBytes: available, totalBytes: total}, nil
	}
	t.Cleanup(func() { readDiskCapacity = original })
}

func TestVideoUploadStartRejectsWhenDiskWouldDropBelowFloor(t *testing.T) {
	uploads, store := newTestVideoUploads(t)
	const total = 100 << 20 // 하한은 전체의 1/20인 5 MiB입니다.
	const size = 1 << 20
	fakeDiskSpace(t, size+total/minFreeVideoDiskDivisor-1, total)
	if _, err := uploads.Start(context.Background(), "user", "a.mp4", size); !errors.Is(err, ErrVideoStorageFull) {
		t.Fatalf("low disk err = %v", err)
	}
	if files := temporaryUploadFiles(t, store); len(files) != 0 {
		t.Fatalf("temporary files left: %v", files)
	}
	if count := uploads.owners["user"]; count != 0 {
		t.Fatalf("owner count = %d", count)
	}
	fakeDiskSpace(t, size+total/minFreeVideoDiskDivisor, total)
	if _, err := uploads.Start(context.Background(), "user", "a.mp4", size); err != nil {
		t.Fatalf("enough disk err = %v", err)
	}
	// 큰 디스크에서도 하한은 10GiB를 넘지 않습니다.
	fakeDiskSpace(t, size+maxMinFreeVideoDiskBytes, 1<<40)
	if _, err := uploads.Start(context.Background(), "user", "b.mp4", size); err != nil {
		t.Fatalf("large disk err = %v", err)
	}
}

func TestVideoUploadReservesFileSizeOnLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("디스크 자리 미리 잡기는 Linux에서만 합니다")
	}
	uploads, store := newTestVideoUploads(t)
	video := testVideo(3*testChunkSize + 1000)
	status, err := uploads.Start(context.Background(), "user", "a.mp4", int64(len(video)))
	if err != nil {
		t.Fatal(err)
	}
	files := temporaryUploadFiles(t, store)
	if len(files) != 1 {
		t.Fatalf("temporary files = %v", files)
	}
	var stat syscall.Stat_t
	if err := syscall.Stat(files[0], &stat); err != nil {
		t.Fatal(err)
	}
	// 크기와 할당 블록이 처음부터 영상 크기만큼입니다.
	if stat.Size != int64(len(video)) || stat.Blocks*512 < int64(len(video)) {
		t.Fatalf("reserved size = %d, allocated = %d, want %d", stat.Size, stat.Blocks*512, len(video))
	}
	// 조각을 거꾸로 보내도 파일 끝을 늘리지 않고 제자리에 쓰며, 완료하면 내용과 길이가 정확합니다.
	for index := status.ChunkCount - 1; index >= 0; index-- {
		chunk := chunkOf(video, index)
		if err := uploads.WriteChunk("user", status.ID, index, bytes.NewReader(chunk), int64(len(chunk))); err != nil {
			t.Fatal(err)
		}
	}
	saved, err := uploads.Complete(context.Background(), "user", status.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := readSaved(t, store, saved.URL); !bytes.Equal(got, video) {
		t.Fatalf("saved %d bytes, want %d matching bytes", len(got), len(video))
	}
}

func TestVideoUploadSweepRemovesLeftoverFilesButKeepsActiveUploads(t *testing.T) {
	store, err := NewStore(t.TempDir(), 1<<20, 4<<20, []byte("test-signing-secret-at-least-32-bytes"), nil)
	if err != nil {
		t.Fatal(err)
	}
	// 재시작 직전까지 쓰던 임시 파일은 시작할 때는 최근 파일이라 남습니다.
	leftover := filepath.Join(store.directory, videoUploadFilePrefix+"leftover.tmp")
	if err := os.WriteFile(leftover, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	uploads, err := NewVideoUploads(store, testChunkSize)
	if err != nil {
		t.Fatal(err)
	}
	if uploads.sweeper == nil {
		t.Fatal("sweeper not scheduled for leftover temporary file")
	}
	t.Cleanup(func() { uploads.sweeper.Stop() })
	if _, err := os.Stat(leftover); err != nil {
		t.Fatalf("recent leftover err = %v", err)
	}
	status, err := uploads.Start(context.Background(), "user", "a.mp4", 100)
	if err != nil {
		t.Fatal(err)
	}
	// TTL이 지난 뒤의 정리: 남은 파일은 지우고, 이 서버가 아직 붙잡고 있는 업로드 파일은 남깁니다.
	old := time.Now().Add(-2 * videoUploadIdleTTL)
	for _, path := range temporaryUploadFiles(t, store) {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if left := uploads.removeStaleFiles(time.Now()); left != 0 {
		t.Fatalf("leftovers = %d", left)
	}
	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Fatalf("stale leftover err = %v", err)
	}
	if files := temporaryUploadFiles(t, store); len(files) != 1 {
		t.Fatalf("active upload file missing: %v", files)
	}
	if _, err := uploads.Status("user", status.ID); err != nil {
		t.Fatalf("active upload err = %v", err)
	}
}

// holdAllVideoWriteSlots는 영상 쓰기 슬롯을 모두 잡아 두고, 돌려줄 함수를 반환합니다.
func holdAllVideoWriteSlots(t *testing.T) (release func()) {
	t.Helper()
	for range maxConcurrentVideoWrites {
		acquireVideoWrite()
	}
	released := false
	release = func() {
		if !released {
			released = true
			for range maxConcurrentVideoWrites {
				releaseVideoWrite()
			}
		}
	}
	t.Cleanup(release)
	return release
}

// expectBlockedUntilRelease는 write가 슬롯이 빌 때까지 끝나지 않고, 슬롯을 돌려주면 끝나는지 확인합니다.
func expectBlockedUntilRelease(t *testing.T, write func() error) {
	t.Helper()
	release := holdAllVideoWriteSlots(t)
	done := make(chan error, 1)
	go func() { done <- write() }()
	select {
	case err := <-done:
		t.Fatalf("write finished while all write slots were taken (err = %v)", err)
	case <-time.After(100 * time.Millisecond):
	}
	release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("write did not finish after write slots were released")
	}
	if held := len(videoWriteSlots); held != 0 {
		t.Fatalf("write slots still held: %d", held)
	}
}

func TestVideoChunkWriteWaitsForWriteSlot(t *testing.T) {
	uploads, _ := newTestVideoUploads(t)
	video := testVideo(testChunkSize)
	status, err := uploads.Start(context.Background(), "user", "a.mp4", int64(len(video)))
	if err != nil {
		t.Fatal(err)
	}
	expectBlockedUntilRelease(t, func() error {
		return uploads.WriteChunk("user", status.ID, 0, bytes.NewReader(video), int64(len(video)))
	})
}

func TestSaveVideoWaitsForWriteSlot(t *testing.T) {
	store, err := NewStore(t.TempDir(), 1<<20, 4<<20, []byte("test-signing-secret-at-least-32-bytes"), nil)
	if err != nil {
		t.Fatal(err)
	}
	video := testVideo(3*directBlockSize + 100)
	expectBlockedUntilRelease(t, func() error {
		_, _, err := store.SaveVideo(context.Background(), "user", int64(len(video)), bytes.NewReader(video))
		return err
	})
}

func BenchmarkVideoUploadStatus(b *testing.B) {
	u := &VideoUploads{idleTTL: time.Hour}
	upload := &videoUpload{chunks: make([]videoChunk, 128)}
	for _, received := range []int{0, 127, 128} {
		for i := range upload.chunks {
			upload.chunks[i].received = i < received
		}
		b.Run(fmt.Sprintf("received-%d", received), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				status := u.status(upload)
				if status.MissingChunks == nil || len(status.MissingChunks) != 128-received {
					b.Fatal("unexpected missing chunks")
				}
			}
		})
	}
}

func TestVideoUploadIdleExpiryBeforeSweep(t *testing.T) {
	uploads, store := newTestVideoUploads(t)
	status, err := uploads.Start(t.Context(), "user", "idle.mp4", 100)
	if err != nil {
		t.Fatal(err)
	}
	uploads.uploads[status.ID].lastActive.Store(time.Now().Add(-uploads.idleTTL - time.Second).UnixNano())
	if _, err := uploads.Status("user", status.ID); !errors.Is(err, ErrVideoUploadNotFound) {
		t.Errorf("expired status: %v", err)
	}
	body := bytes.NewReader(testVideo(100))
	if err := uploads.WriteChunk("user", status.ID, 0, body, 100); !errors.Is(err, ErrVideoUploadNotFound) || body.Len() != 100 {
		t.Errorf("expired write: %v, unread %d", err, body.Len())
	}
	uploads.removeIdle(time.Now())
	if len(temporaryUploadFiles(t, store)) != 0 || uploads.active != 0 || len(uploads.owners) != 0 {
		t.Fatal("expired upload was not released")
	}
}

func TestVideoUploadTruncatedChunkCanBeRetried(t *testing.T) {
	uploads, store := newTestVideoUploads(t)
	data := testVideo(testChunkSize + 271)
	status, err := uploads.Start(t.Context(), "user", "retry.mp4", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	put := func(i int, body []byte) error {
		return uploads.WriteChunk("user", status.ID, i, bytes.NewReader(body), int64(len(chunkOf(data, i))))
	}
	if err := put(1, chunkOf(data, 1)); err != nil {
		t.Fatal(err)
	}
	if err := put(0, data[:100]); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("truncated chunk: %v", err)
	}
	if _, err := uploads.Complete(t.Context(), "user", status.ID); !errors.Is(err, ErrVideoUploadIncomplete) {
		t.Fatalf("premature completion: %v", err)
	}
	progress, err := uploads.Status("user", status.ID)
	if err != nil || len(progress.MissingChunks) != 1 || progress.MissingChunks[0] != 0 {
		t.Fatalf("expected missing chunk 0, got %+v, %v", progress, err)
	}
	if err := put(0, chunkOf(data, 0)); err != nil {
		t.Fatal(err)
	}
	saved, err := uploads.Complete(t.Context(), "user", status.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(readSaved(t, store, saved.URL), data) || len(temporaryUploadFiles(t, store)) != 0 {
		t.Fatal("retry did not produce a single intact file")
	}
}
