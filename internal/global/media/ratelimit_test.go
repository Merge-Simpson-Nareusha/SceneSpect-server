package media

import (
	"io"
	"runtime"
	"sync"
	"testing"
	"time"
)

func TestByteRateLimiterCapsCombinedThroughput(t *testing.T) {
	limiter := newByteRateLimiter(32 << 20)
	chunk := make([]byte, 256<<10)
	start := time.Now()
	var wg sync.WaitGroup
	// 업로드 4개가 합쳐서 8MiB를 씁니다. 32MiB/s면 약 250ms(처음 버스트 50ms 제외 200ms)입니다.
	for range 4 {
		wg.Go(func() {
			writer := rateLimitedWriter{writer: io.Discard, limiter: limiter}
			for range 8 {
				_, _ = writer.Write(chunk)
			}
		})
	}
	wg.Wait()
	if elapsed := time.Since(start); elapsed < 180*time.Millisecond || elapsed > 600*time.Millisecond {
		t.Fatalf("8MiB at 32MiB/s took %v", elapsed)
	}
}

func TestSetVideoUploadRateZeroDisablesLimit(t *testing.T) {
	store, err := NewStore(t.TempDir(), 1<<20, 1<<20, []byte("test-signing-secret-at-least-32-bytes"), nil)
	if err != nil {
		t.Fatal(err)
	}
	store.SetVideoUploadRate(1 << 20)
	if store.videoRate == nil {
		t.Fatal("limit not set")
	}
	store.SetVideoUploadRate(0)
	if store.videoRate != nil {
		t.Fatal("zero must disable the limit")
	}
}

func TestAutoVideoUploadRateScalesWithCPUs(t *testing.T) {
	previous := runtime.GOMAXPROCS(3)
	defer runtime.GOMAXPROCS(previous)
	if got := AutoVideoUploadMiBPerSecond(); got != 3*videoUploadMiBPerCore {
		t.Fatalf("3 CPUs: %d MiB/s", got)
	}
}
