package service

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

// HTTP 응답이 요청 본문 읽기보다 먼저 끝날 수 있어 종료 로그 이후의 집계는 막습니다.
type fusionUploadLog struct {
	mu       sync.Mutex
	id       string
	total    int64
	read     int64
	start    time.Time
	last     time.Time
	finished bool
}

func newFusionUploadLog(id string, total int64) *fusionUploadLog {
	now := time.Now()
	l := &fusionUploadLog{id: id, total: total, start: now, last: now}
	l.record("start", now)
	return l
}

// TeeReader로 영상 부분만 집계합니다. 본문을 보관하거나 다시 읽지 않습니다.
func (l *fusionUploadLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.finished && len(p) > 0 {
		l.read += int64(len(p))
		now := time.Now()
		if l.read == l.total {
			l.record("body_read", now)
		} else if now.Sub(l.last) >= 15*time.Second {
			l.record("progress", now)
		}
	}
	return len(p), nil
}

func (l *fusionUploadLog) finish(ctx context.Context, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.finished = true
	stage := "response_202"
	switch {
	case err == nil:
	case errors.Is(err, model.ErrFusionTimeout) || errors.Is(ctx.Err(), context.DeadlineExceeded):
		stage = "timeout"
	case errors.Is(ctx.Err(), context.Canceled):
		stage = "canceled"
	case errors.Is(err, model.ErrFusionAuth):
		stage = "auth_failed"
	default:
		stage = "failed"
	}
	l.record(stage, time.Now())
}

func (l *fusionUploadLog) record(stage string, now time.Time) {
	l.last = now
	elapsed := now.Sub(l.start)
	var rate float64
	if elapsed > 0 {
		rate = float64(l.read) / (1 << 20) / elapsed.Seconds()
	}
	log.Printf("fusion: upload transfer_id=%s stage=%s video_bytes=%d total_bytes=%d elapsed_ms=%d avg_mib_s=%.3f",
		l.id, stage, l.read, l.total, elapsed.Milliseconds(), rate)
}
