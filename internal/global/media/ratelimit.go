package media

import (
	"io"
	"runtime"
	"sync"
	"time"
)

// # 영상 업로드 서버 전체 속도 제한 기능
//
// 영상 업로드는 받은 바이트 수에 거의 비례해 CPU(대부분 커널의 TCP 수신·파일 쓰기)를 씁니다.
// 1GiB당 약 0.5~1 CPU초이므로, 서버 전체 쓰기 속도를 제한하면 업로드가 몰려도 CPU 사용률이
// 일정 수준을 넘지 않습니다. 읽기를 멈추면 소켓 수신 버퍼(연결당 512KB)가 찬 뒤 TCP 흐름 제어로
// 클라이언트가 기다리므로 서버 메모리는 늘지 않습니다.
// 모든 업로드가 한 버킷을 나눠 쓰고, 예약 순서대로 차례가 돌아가 업로드 간에 공평합니다.
// videoUploadMiBPerCore는 CPU 코어 하나당 허용하는 영상 업로드 속도입니다. 1GiB당 CPU는 약 0.5초
// (같은 서버·네트워크 카드 경로)에서 1초(작은 패킷이 오는 경로)이므로, 코어당 512MiB/s면 영상 업로드가
// 전체 CPU의 약 25~50%를 넘지 않아 나머지 API 요청 몫이 남습니다.
const videoUploadMiBPerCore = 512

// AutoVideoUploadMiBPerSecond는 사용 가능한 CPU 수에 맞춘 영상 업로드 속도 상한(MiB/s)입니다.
// runtime.GOMAXPROCS는 컨테이너 CPU 제한(docker의 cpus)이 있으면 그 값을, 없으면 전체 코어 수를 반영합니다.
func AutoVideoUploadMiBPerSecond() int64 {
	return int64(runtime.GOMAXPROCS(0)) * videoUploadMiBPerCore
}

type byteRateLimiter struct {
	mutex     sync.Mutex
	perSecond float64
	burst     time.Duration // 한동안 쉬었을 때 기다리지 않고 보낼 수 있는 양(시간 단위)
	ready     time.Time     // 지금까지 예약된 바이트를 모두 보낸 것으로 보는 시각
}

func newByteRateLimiter(bytesPerSecond int64) *byteRateLimiter {
	return &byteRateLimiter{perSecond: float64(bytesPerSecond), burst: 50 * time.Millisecond}
}

// wait은 n바이트를 보낼 차례가 될 때까지 기다립니다.
func (l *byteRateLimiter) wait(n int) {
	l.mutex.Lock()
	now := time.Now()
	l.ready = later(l.ready, now).Add(time.Duration(float64(n) / l.perSecond * float64(time.Second)))
	delay := l.ready.Sub(now) - l.burst
	l.mutex.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

type rateLimitedWriter struct {
	writer  io.Writer
	limiter *byteRateLimiter
}

func (w rateLimitedWriter) Write(p []byte) (int, error) {
	w.limiter.wait(len(p))
	return w.writer.Write(p)
}
