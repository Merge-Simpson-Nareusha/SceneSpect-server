package media

import "os"

// 영상 한 개가 동시에 붙잡을 수 있는 dirty 페이지 캐시는 대략 이 크기의 두 배입니다.
// O_DIRECT를 쓸 수 없는 환경에서만 사용합니다(directfile.go).
const writeBehindChunk = 512 << 10

// # 영상 쓰기 페이지 캐시 상한 기능
//
// 업로드한 영상을 그냥 쓰면 디스크보다 네트워크가 빠를 때 dirty 페이지 캐시가 계속 쌓입니다.
// cgroup은 이 페이지 캐시도 컨테이너 메모리로 계산하므로, 512MB 컨테이너에서 Go 힙이 20MB인데도
// 동시 업로드 수십 개면 수백 MB가 차서 OOM으로 종료될 수 있습니다.
// writeBehindFile은 512KB를 쓸 때마다 그 구간의 디스크 기록을 미리 시작하고, 직전 구간은 기록이
// 끝나기를 기다린 뒤 캐시에서 내립니다. 그래서 파일마다 캐시에 남는 양이 일정하게 유지되고,
// 쓰는 쪽도 디스크 속도에 맞춰 자연스럽게 조절됩니다. Linux가 아니면 일반 쓰기와 같습니다.
type writeBehindFile struct {
	file    *os.File
	written int64 // 파일에 쓴 바이트 수
	started int64 // 디스크 기록을 시작한 끝 위치
	dropped int64 // 캐시에서 내린 끝 위치
}

func (w *writeBehindFile) Write(p []byte) (int, error) {
	acquireVideoWrite()
	n, err := w.file.Write(p)
	releaseVideoWrite()
	w.written += int64(n)
	if err == nil && w.written-w.started >= writeBehindChunk {
		w.advance()
	}
	return n, err
}

func (w *writeBehindFile) advance() {
	if w.started > w.dropped {
		acquireVideoWrite()
		waitAndDropPageCache(w.file, w.dropped, w.started-w.dropped)
		releaseVideoWrite()
		w.dropped = w.started
	}
	startWriteback(w.file, w.started, w.written-w.started)
	w.started = w.written
}

// finish는 남은 구간의 기록을 마치고 캐시에서 내려, 업로드가 끝난 뒤 메모리가 남지 않게 합니다.
func (w *writeBehindFile) finish() error {
	if w.written > w.dropped {
		acquireVideoWrite()
		waitAndDropPageCache(w.file, w.dropped, w.written-w.dropped)
		releaseVideoWrite()
		w.started, w.dropped = w.written, w.written
	}
	return nil
}
