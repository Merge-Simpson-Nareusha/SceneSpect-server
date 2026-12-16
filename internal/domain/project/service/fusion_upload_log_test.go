package service

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

func captureUploadLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var out bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(previous) })
	return &out
}

func TestFusionUploadProgress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		out := captureUploadLog(t)
		chunk := make([]byte, 1<<20)
		counter := newFusionUploadLog("test-transfer", 3<<20)
		counter.Write(chunk)
		time.Sleep(16 * time.Second)
		counter.Write(chunk)
		time.Sleep(4 * time.Second)
		counter.Write(chunk)
		time.Sleep(5 * time.Second)
		counter.finish(t.Context(), nil)
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		want := []string{
			"stage=start video_bytes=0 total_bytes=3145728 elapsed_ms=0 avg_mib_s=0.000",
			"stage=progress video_bytes=2097152 total_bytes=3145728 elapsed_ms=16000 avg_mib_s=0.125",
			"stage=body_read video_bytes=3145728 total_bytes=3145728 elapsed_ms=20000 avg_mib_s=0.150",
			"stage=response_202 video_bytes=3145728 total_bytes=3145728 elapsed_ms=25000 avg_mib_s=0.120",
		}
		if len(lines) != len(want) {
			t.Fatalf("logs: %s", out)
		}
		for i, part := range want {
			if !strings.Contains(lines[i], "transfer_id="+counter.id+" "+part) {
				t.Errorf("line %d: %s", i, lines[i])
			}
		}
	})
}

type fusionTransport func(*http.Request) (*http.Response, error)

func (f fusionTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	return f(r)
}

func TestFusionSubmitTimeoutAndPayloadBytes(t *testing.T) {
	video, err := os.CreateTemp(t.TempDir(), "private-video-*.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer video.Close()
	if err := video.Truncate(1024); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		out := captureUploadLog(t)
		s := NewFusionAnalysisService(nil, nil, "http://private-host", "private-key", 2*time.Hour, FusionPreflight{Timeout: 15 * time.Second, Retries: 2})
		s.client.http.Transport = fusionTransport(func(r *http.Request) (*http.Response, error) {
			if n, err := io.Copy(io.Discard, r.Body); err != nil || n <= 1024 {
				t.Fatalf("multipart: %d, %v", n, err)
			}
			<-r.Context().Done()
			return nil, r.Context().Err()
		})
		start := time.Now()
		_, err := s.client.submit(t.Context(), video, 1024, "private-reference", model.FusionOptions{SubtitleProofread: true}, "test-transfer")
		if !errors.Is(err, model.ErrFusionTimeout) || time.Since(start) != 2*time.Hour || s.client.uploadTimeout != 2*time.Hour {
			t.Fatalf("timeout after %v: %v", time.Since(start), err)
		}
		if !strings.Contains(out.String(), "stage=timeout video_bytes=1024 total_bytes=1024 elapsed_ms=7200000") || strings.Contains(out.String(), "private-") {
			t.Fatalf("unexpected transfer logs: %s", out)
		}
	})
}

func TestFusionUploadEarlyStop(t *testing.T) {
	for _, canceled := range []bool{true, false} {
		out := captureUploadLog(t)
		ctx, cancel := context.WithCancel(t.Context())
		stage := "failed"
		if canceled {
			cancel()
			stage = "canceled"
		}
		counter := newFusionUploadLog("test-transfer", 100)
		counter.finish(ctx, model.ErrFusionUnavailable)
		cancel()
		counter.Write(make([]byte, 100))
		if !strings.Contains(out.String(), "stage="+stage+" video_bytes=0 total_bytes=100") || strings.Contains(out.String(), "body_read") {
			t.Fatalf("unexpected logs: %s", out)
		}
	}
}
