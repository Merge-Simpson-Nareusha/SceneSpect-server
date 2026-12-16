package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

func TestFusionPreflightRecoverySendsVideoOnce(t *testing.T) {
	const project = "a70177ef-ff9d-483d-b286-e65d245d6bb0"
	const version = "7b9134a0-eef9-4d75-be69-0efc5f1c25d4"
	name := filepath.Join(t.TempDir(), "private-video.mp4")
	if err := os.WriteFile(name, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	out := captureUploadLog(t)
	var ready, capabilities, uploads atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /ready":
			if r.Header.Get("Authorization") != "" {
				t.Error("readiness received credentials")
			}
			if ready.Add(1) == 1 {
				w.WriteHeader(503)
				io.WriteString(w, "private-error")
			}
		case "GET /v1/capabilities":
			if r.Header.Get("Authorization") != "Bearer private-key" {
				t.Error("missing credentials")
			}
			if capabilities.Add(1) == 1 {
				w.WriteHeader(502)
				return
			}
			io.WriteString(w, `{"max_upload_bytes":1024}`)
		case "POST /v1/analyses":
			uploads.Add(1)
			io.Copy(io.Discard, r.Body)
			w.WriteHeader(202)
			io.WriteString(w, `{"analysis_id":"8a9bd5d4e92347e994d3c714e9e917d4","status":"queued","external_id":"`+project+":"+version+`"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	s := NewFusionAnalysisService(fusionTestRepository{}, func(string) (*os.File, error) {
		return os.Open(name)
	}, srv.URL, "private-key", 2*time.Hour, FusionPreflight{Timeout: 15 * time.Second, Retries: 2})
	job, err := s.Start(t.Context(), "editor", project, version, model.FusionOptions{})
	if err != nil || job.Status != "queued" || ready.Load() != 2 || capabilities.Load() != 2 || uploads.Load() != 1 {
		t.Fatalf("job=%+v err=%v ready=%d capabilities=%d uploads=%d", job, err, ready.Load(), capabilities.Load(), uploads.Load())
	}
	logs := out.String()
	if strings.Contains(logs, "private-") || strings.Contains(logs, project) || strings.Contains(logs, srv.URL) {
		t.Fatal("sensitive request data in logs")
	}
	for _, want := range []string{"phase=tcp", "phase=connected", "path=/ready attempt=1 status=503", "path=/v1/capabilities attempt=2 status=200", "stage=response_202"} {
		if !strings.Contains(logs, want) {
			t.Errorf("missing log %s", want)
		}
	}
	var id string
	for _, field := range strings.Fields(logs) {
		if strings.HasPrefix(field, "transfer_id=") {
			if id != "" && field != id {
				t.Fatal("transfer id changed during retry or upload")
			}
			id = field
		}
	}
	if len(id) <= len("transfer_id=") {
		t.Fatal("missing transfer id")
	}
}

func TestFusionStartStopsBeforeVideoOnFailedChecks(t *testing.T) {
	const project = "a70177ef-ff9d-483d-b286-e65d245d6bb0"
	const version = "7b9134a0-eef9-4d75-be69-0efc5f1c25d4"
	name := filepath.Join(t.TempDir(), "fixture.mp4")
	if err := os.WriteFile(name, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, stage := range []string{"ready", "capabilities"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := NewFusionAnalysisService(fusionTestRepository{}, func(string) (*os.File, error) {
					return os.Open(name)
				}, "http://fixture", "key", 2*time.Hour, FusionPreflight{Timeout: 7 * time.Second, Retries: 2})
				calls := 0
				s.client.http.Transport = fusionTransport(func(r *http.Request) (*http.Response, error) {
					if r.Method != http.MethodGet {
						t.Fatalf("unexpected upload after failure: %s", r.Method)
					}
					if stage == "capabilities" && r.URL.Path == "/ready" {
						return &http.Response{StatusCode: 200, Body: http.NoBody}, nil
					}
					calls++
					<-r.Context().Done()
					return nil, r.Context().Err()
				})
				start := time.Now()
				_, err := s.Start(t.Context(), "editor", project, version, model.FusionOptions{})
				var failure *model.FusionStartError
				if !errors.As(err, &failure) || failure.Stage != stage || !errors.Is(err, model.ErrFusionTimeout) ||
					calls != 3 || time.Since(start) != 24*time.Second {
					t.Fatalf("failure=%+v calls=%d duration=%s", failure, calls, time.Since(start))
				}
			})
		})
	}
}

func TestFusionPreflightAttempts(t *testing.T) {
	for _, tc := range []struct {
		name              string
		status            int
		body              string
		retries, attempts int
		elapsed           time.Duration
		want              error
	}{
		{"timeout", 0, "", 2, 3, 48 * time.Second, model.ErrFusionTimeout},
		{"no retry", 0, "", 0, 1, 15 * time.Second, model.ErrFusionTimeout},
		{"refused", -1, "", 2, 3, 3 * time.Second, model.ErrFusionUnavailable},
		{"unavailable", 503, "", 1, 2, time.Second, model.ErrFusionUnavailable},
		{"retry after", 503, "later", 2, 1, 0, model.ErrFusionUnavailable},
		{"gateway timeout", 504, "", 2, 3, 3 * time.Second, model.ErrFusionTimeout},
		{"unauthorized", 401, "", 2, 1, 0, model.ErrFusionAuth},
		{"forbidden", 403, "", 2, 1, 0, model.ErrFusionAuth},
		{"queue", 429, "", 2, 1, 0, model.ErrFusionQueueFull},
		{"malformed", 200, "{", 2, 1, 0, model.ErrFusionResponse},
		{"missing limit", 200, "{}", 2, 1, 0, model.ErrFusionResponse},
		{"invalid limit", 200, `{"max_upload_bytes":-1}`, 2, 1, 0, model.ErrFusionResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p := FusionPreflight{Timeout: 15 * time.Second, Retries: tc.retries}
				s := NewFusionAnalysisService(nil, nil, "http://fixture", "key", 2*time.Hour, p)
				calls := 0
				s.client.http.Transport = fusionTransport(func(r *http.Request) (*http.Response, error) {
					calls++
					if r.Method != "GET" || r.URL.Path != "/v1/capabilities" {
						t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
					}
					switch tc.status {
					case 0:
						<-r.Context().Done()
						return nil, r.Context().Err()
					case -1:
						return nil, syscall.ECONNREFUSED
					}
					h := http.Header{}
					if tc.body == "later" {
						h.Set("Retry-After", "60")
					}
					return &http.Response{StatusCode: tc.status, Header: h, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
				})
				start := time.Now()
				size, err := s.client.maxUploadBytes(t.Context(), "test")
				if size != 0 || !errors.Is(err, tc.want) || calls != tc.attempts || time.Since(start) != tc.elapsed {
					t.Fatalf("size=%d err=%v calls=%d elapsed=%s", size, err, calls, time.Since(start))
				}
				if tc.status == 0 && s.StartTimeout() != 2*time.Hour+2*tc.elapsed {
					t.Fatalf("deadline budget %s", s.StartTimeout())
				}
			})
		})
	}
}

func TestFusionPreflightCancellationAndStatus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewFusionAnalysisService(nil, nil, "http://fixture", "key", 2*time.Hour, FusionPreflight{Timeout: time.Second, Retries: 2})
		calls := 0
		s.client.http.Transport = fusionTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			return nil, syscall.ECONNRESET
		})
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		time.AfterFunc(200*time.Millisecond, cancel)
		start := time.Now()
		err := s.client.ready(ctx, "test")
		if !errors.Is(err, model.ErrFusionUnavailable) || calls != 1 || time.Since(start) != 200*time.Millisecond {
			t.Fatalf("cancel: %v calls=%d elapsed=%s", err, calls, time.Since(start))
		}
		_, err = s.client.job(t.Context(), "job")
		if !errors.Is(err, model.ErrFusionUnavailable) || calls != 2 {
			t.Fatalf("job lookup retried: %v calls=%d", err, calls)
		}
	})
}
