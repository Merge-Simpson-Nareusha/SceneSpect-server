package service

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptrace"
	"syscall"
	"time"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

type FusionPreflight struct {
	Timeout time.Duration
	Retries int
}

func (p FusionPreflight) budget() time.Duration {
	total := p.Timeout * time.Duration(p.Retries+1)
	for retry := 1; retry <= p.Retries; retry++ {
		total += fusionRetryDelay(retry)
	}
	return total
}

func fusionRetryDelay(retry int) time.Duration {
	return time.Duration(retry) * time.Second
}

func (c *fusionClient) ready(ctx context.Context, id string) error {
	_, err := c.check(ctx, id, "/ready")
	return err
}

func (c *fusionClient) maxUploadBytes(ctx context.Context, id string) (int64, error) {
	return c.check(ctx, id, "/v1/capabilities")
}

// 분석 접수는 중복 작업을 만들 수 있어 전송 전 두 GET만 재시도합니다.
func (c *fusionClient) check(ctx context.Context, id, path string) (int64, error) {
	for attempt := 1; ; attempt++ {
		if ctx.Err() != nil {
			return 0, fusionRequestError(ctx.Err())
		}
		start := time.Now()
		maxBytes, status, transient, err := c.checkOnce(ctx, id, path, attempt, start)
		retry := transient && attempt <= c.preflight.Retries && ctx.Err() == nil
		log.Printf("fusion: preflight transfer_id=%s path=%s attempt=%d status=%d elapsed_ms=%d retry=%t error=%v",
			id, path, attempt, status, time.Since(start).Milliseconds(), retry, err)
		if !retry {
			return maxBytes, err
		}
		select {
		case <-ctx.Done():
			return 0, fusionRequestError(ctx.Err())
		case <-time.After(fusionRetryDelay(attempt)):
		}
	}
}

func (c *fusionClient) checkOnce(ctx context.Context, id, path string, attempt int, start time.Time) (int64, int, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, c.preflight.Timeout)
	defer cancel()
	// 연결 시도 중 기한이 끝나도 마지막 단계가 남도록 시작 시점에 기록합니다.
	trace := func(phase string) {
		log.Printf("fusion: preflight transfer_id=%s path=%s attempt=%d phase=%s elapsed_ms=%d",
			id, path, attempt, phase, time.Since(start).Milliseconds())
	}
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		DNSStart:          func(httptrace.DNSStartInfo) { trace("dns") },
		ConnectStart:      func(string, string) { trace("tcp") },
		TLSHandshakeStart: func() { trace("tls") },
		GotConn:           func(httptrace.GotConnInfo) { trace("connected") },
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return 0, 0, false, model.ErrFusionResponse
	}
	res, err := c.request(req)
	if err != nil {
		var network net.Error
		if errors.As(err, &network) && network.Timeout() {
			return 0, 0, true, model.ErrFusionTimeout
		}
		return 0, 0, transientFusionError(err), fusionRequestError(err)
	}
	// 매 시도마다 새 값에 디코딩하여 중단된 응답의 용량을 재사용하지 않습니다.
	var capabilities struct {
		MaxUploadBytes int64 `json:"max_upload_bytes"`
	}
	var dest any
	if path == "/v1/capabilities" {
		dest = &capabilities
	}
	err = readFusionResponse(req, res, http.StatusOK, fusionSmallResponse, dest)
	status := res.StatusCode
	if err == nil && dest != nil && capabilities.MaxUploadBytes <= 0 {
		err = model.ErrFusionResponse
	}
	if status == http.StatusGatewayTimeout {
		err = model.ErrFusionTimeout
	}
	transient := status == http.StatusBadGateway || status == http.StatusServiceUnavailable || errors.Is(err, model.ErrFusionTimeout)
	if err != nil {
		return 0, status, transient && res.Header.Get("Retry-After") == "", err
	}
	return capabilities.MaxUploadBytes, status, false, nil
}

func transientFusionError(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.EHOSTUNREACH)
}
