package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

type fusionTestRepository struct{}

func (fusionTestRepository) Get(_ context.Context, userID, _ string) (model.Project, error) {
	if userID == "viewer" {
		return model.Project{AccessLevel: model.ViewerAccess}, nil
	}
	return model.Project{AccessLevel: model.EditorAccess}, nil
}

func (fusionTestRepository) Version(_ context.Context, projectID, versionID string) (model.ProjectVersion, error) {
	return model.ProjectVersion{ProjectID: projectID, ID: versionID}, nil
}

func TestFusionAnalysisRoundTrip(t *testing.T) {
	const (
		projectID      = "a70177ef-ff9d-483d-b286-e65d245d6bb0"
		versionID      = "7b9134a0-eef9-4d75-be69-0efc5f1c25d4"
		otherVersionID = "feb79273-b9d6-44d5-b96d-6e533048675b"
		jobID          = "8a9bd5d4e92347e994d3c714e9e917d4"
		apiKey         = "fixture-fusion-key"
		externalID     = projectID + ":" + versionID
		videoFixture   = "stored mp4 bytes"
	)
	filename := filepath.Join(t.TempDir(), "fixture.mp4")
	if err := os.WriteFile(filename, []byte(videoFixture), 0600); err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/ready" {
			if r.Header.Get("Authorization") != "" {
				t.Error("readiness unexpectedly received authorization")
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+apiKey {
			t.Error("upstream did not receive the configured credentials")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /v1/capabilities":
			io.WriteString(w, `{"max_upload_bytes":1024}`)
		case "POST /v1/analyses":
			file, header, err := r.FormFile("video")
			if err != nil {
				t.Errorf("read multipart video: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			defer file.Close()
			data, err := io.ReadAll(file)
			if err != nil || string(data) != videoFixture || header.Filename != "video.mp4" {
				t.Errorf("unexpected multipart video: file %q, data %q, err %v", header.Filename, data, err)
			}
			if got := r.FormValue("external_id"); got != externalID {
				t.Errorf("external_id = %q, want %q", got, externalID)
			}
			if _, present := r.MultipartForm.Value["subtitle_proofread"]; present {
				t.Error("legacy request contains a subtitle flag")
			}
			w.WriteHeader(http.StatusAccepted)
			json.NewEncoder(w).Encode(fusionJobResponse{ID: jobID, Status: "queued", ExternalID: externalID})
		case "GET /v1/analyses/" + jobID:
			json.NewEncoder(w).Encode(fusionJobResponse{ID: jobID, Status: "succeeded", ExternalID: externalID})
		case "GET /v1/analyses/" + jobID + "/result":
			io.WriteString(w, `{
				"shots": [{"shot_id":"shot-1","start_ms":0,"end_ms":1200}],
				"events": [],
				"suppressed_events": [],
				"decode_failed_windows": [],
				"settings": {"analysis_unit":"shot","speech_unit":"shot","threshold":0.5,"yamnet":true}
			}`)
		default:
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer upstream.Close()

	service := NewFusionAnalysisService(fusionTestRepository{}, func(string) (*os.File, error) {
		return os.Open(filename)
	}, upstream.URL, apiKey, 2*time.Hour, FusionPreflight{Timeout: 15 * time.Second, Retries: 2})
	ctx := context.Background()
	if _, err := service.Start(ctx, "viewer", projectID, versionID, model.FusionOptions{SubtitleProofread: true}); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("viewer Start err = %v, want ErrForbidden", err)
	}
	job, err := service.Start(ctx, "editor", projectID, versionID, model.FusionOptions{})
	if err != nil || job.ID != jobID || job.Status != "queued" {
		t.Fatalf("Start = %+v, %v", job, err)
	}
	job, err = service.Status(ctx, "viewer", projectID, versionID, job.ID)
	if err != nil || job.Status != "succeeded" {
		t.Fatalf("Status = %+v, %v", job, err)
	}
	if _, err := service.Result(ctx, "viewer", projectID, otherVersionID, job.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("other version Result err = %v, want ErrNotFound", err)
	}
	result, err := service.Result(ctx, "viewer", projectID, versionID, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := parseFusionPayload(result.Analysis)
	if err != nil || len(analysis.Shots) != 1 || analysis.Shots[0].EndMS != 1200 {
		t.Fatalf("invalid converted analysis: %s, %v", result.Analysis, err)
	}
}

func TestFusionResponseLimits(t *testing.T) {
	const valid = `{"max_upload_bytes":42}`
	for _, tc := range []struct {
		name          string
		body          string
		stream, ready bool
		want          error
	}{
		{"boundary", valid + strings.Repeat(" ", fusionSmallResponse-len(valid)), true, false, nil},
		{"empty JSON", "", false, false, model.ErrFusionResponse},
		{"wrong type", `{"max_upload_bytes":"invalid"}`, false, false, model.ErrFusionResponse},
		{"malformed", `{"max_upload_bytes":`, true, false, model.ErrFusionResponse},
		{"oversized ready", strings.Repeat("x", fusionSmallResponse+1), true, true, model.ErrFusionResponse},
		{"oversized JSON", valid + strings.Repeat(" ", fusionSmallResponse), true, false, model.ErrFusionResponse},
		{"extra value", valid + "{}", false, false, model.ErrFusionResponse},
		{"duplicate key", `{"max_upload_bytes":1,"max_upload_bytes":2}`, false, false, model.ErrFusionResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				if tc.stream {
					w.(http.Flusher).Flush()
				}
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			client := fusionClient{baseURL: srv.URL, http: srv.Client(), preflight: FusionPreflight{Timeout: 15 * time.Second}}
			var err error
			if tc.ready {
				err = client.ready(t.Context(), "test-transfer")
			} else {
				_, err = client.maxUploadBytes(t.Context(), "test-transfer")
			}
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
}

func TestFusionReusesReadyConnection(t *testing.T) {
	peers := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peers <- r.RemoteAddr
		if r.URL.Path == "/ready" {
			io.WriteString(w, strings.Repeat(" ", 8192))
			return
		}
		io.WriteString(w, `{"max_upload_bytes":100}`)
	}))
	defer srv.Close()
	client := fusionClient{baseURL: srv.URL, http: srv.Client(), preflight: FusionPreflight{Timeout: 15 * time.Second}}
	if err := client.ready(t.Context(), "test-transfer"); err != nil {
		t.Fatal(err)
	}
	if _, err := client.maxUploadBytes(t.Context(), "test-transfer"); err != nil {
		t.Fatal(err)
	}
	if <-peers != <-peers {
		t.Fatal("readiness and capabilities used separate connections")
	}
}

func TestFusionSubmitDoesNotReplayVideo(t *testing.T) {
	video, err := os.CreateTemp(t.TempDir(), "video-*.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer video.Close()
	if _, err := video.WriteString("fixture"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		status int
		want   error
	}{
		{429, model.ErrFusionQueueFull},
		{503, model.ErrFusionUnavailable},
		{307, model.ErrFusionResponse},
	} {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			var requests atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				io.Copy(io.Discard, r.Body)
				w.Header().Set("Location", "/redirected")
				w.WriteHeader(tc.status)
			}))
			defer srv.Close()
			service := NewFusionAnalysisService(nil, nil, srv.URL, "fixture", 2*time.Hour, FusionPreflight{Timeout: 15 * time.Second, Retries: 2})
			_, err := service.client.submit(t.Context(), video, 7, "test", model.FusionOptions{}, "test-transfer")
			if !errors.Is(err, tc.want) || requests.Load() != 1 {
				t.Fatalf("requests=%d err=%v", requests.Load(), err)
			}
		})
	}
}

func TestFusionValidatesSuppressedEvents(t *testing.T) {
	sample := fusionSample()
	sample["settings"].(map[string]any)["yamnet"] = true
	a, b := sampleEvent(sample, 0), sampleEvent(sample, 1)
	for _, event := range []map[string]any{a, b} {
		event["event_type"] = event["label"]
		event["transcript_span"] = event["transcript"]
	}
	delete(a, "visual_score")
	sample["events"], sample["suppressed_events"] = []any{a}, []any{b}
	var result fusionResultResponse
	if err := json.Unmarshal(encodeSample(t, sample), &result); err != nil {
		t.Fatal(err)
	}
	converted, err := result.toSceneSpect()
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := parseFusionPayload(converted.Analysis)
	if err != nil || len(analysis.Events) != 1 || analysis.Events[0].VisualScore != nil {
		t.Fatalf("unexpected analysis: %v", err)
	}
	var suppressed []fusionEvent
	if err := json.Unmarshal(converted.SuppressedEvents, &suppressed); err != nil || len(suppressed) != 1 {
		t.Fatalf("unexpected suppressed events: %v", err)
	}
	result.SuppressedEvents[0].ShotID = nil
	if _, err := result.toSceneSpect(); !errors.Is(err, model.ErrFusionResponse) {
		t.Fatalf("invalid suppressed event was accepted: %v", err)
	}
}

func TestFusionLargeUploadEarlyRejection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Expect") != "100-continue" {
			t.Error("expected header check before the video body")
		}
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	client := NewFusionAnalysisService(nil, nil, srv.URL, "fixture", 2*time.Hour, FusionPreflight{Timeout: 15 * time.Second, Retries: 2}).client
	// 파일을 읽으면 실패합니다. 헤더 단계에서 거절되면 큐 오류가 그대로 전달돼야 합니다.
	video, err := os.CreateTemp(t.TempDir(), "video-*.mp4")
	if err != nil {
		t.Fatal(err)
	}
	if err := video.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = client.submit(t.Context(), video, fusionExpectContinueBytes, "test", model.FusionOptions{SubtitleProofread: true}, "test-transfer")
	if !errors.Is(err, model.ErrFusionQueueFull) {
		t.Fatalf("early rejection: %v", err)
	}
}

func TestFusionCancellationStopsResponseRead(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	}))
	defer srv.Close()
	client := fusionClient{baseURL: srv.URL, http: srv.Client(), preflight: FusionPreflight{Timeout: 15 * time.Second}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := client.maxUploadBytes(ctx, "test-transfer")
		done <- err
	}()
	select {
	case <-started:
		cancel()
	case err := <-done:
		t.Fatalf("request failed before cancellation: %v", err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, model.ErrFusionUnavailable) {
			t.Fatalf("cancellation: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("request still running after cancellation")
	}
}

func TestFusionCombinedSizeIncludesSuppressedEvents(t *testing.T) {
	input := fusionSample()
	input["settings"].(map[string]any)["yamnet"] = true
	event := sampleEvent(input, 1)
	event["event_type"] = event["label"]
	event["transcript_span"] = []any{}
	input["events"], input["suppressed_events"] = []any{event}, []any{event}
	var result fusionResultResponse
	if err := json.Unmarshal(encodeSample(t, input), &result); err != nil {
		t.Fatal(err)
	}
	// 양쪽 모두 개별 상한 안에 있지만 합치면 8 MiB를 넘습니다.
	start, end := int64(1000), int64(1100)
	text := strings.Repeat("가", 2000)
	spans := make([]fusionTranscript, 750)
	for i := range spans {
		spans[i] = fusionTranscript{StartMS: &start, EndMS: &end, Text: &text}
	}
	result.Events[0].TranscriptSpan = spans
	if _, err := result.toSceneSpect(); err != nil {
		t.Fatalf("single large group: %v", err)
	}
	result.SuppressedEvents[0].TranscriptSpan = spans
	if _, err := result.toSceneSpect(); !errors.Is(err, model.ErrFusionResponse) {
		t.Fatalf("combined result exceeds limit: %v", err)
	}
}

func TestFusionSubtitleRequest(t *testing.T) {
	const projectID = "a70177ef-ff9d-483d-b286-e65d245d6bb0"
	const versionID = "7b9134a0-eef9-4d75-be69-0efc5f1c25d4"
	const jobID = "8a9bd5d4e92347e994d3c714e9e917d4"
	const externalID = projectID + ":" + versionID
	path := filepath.Join(t.TempDir(), "source.mp4")
	if err := os.WriteFile(path, []byte("video data"), 0600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /ready":
			w.WriteHeader(http.StatusOK)
		case "GET /v1/capabilities":
			io.WriteString(w, `{"max_upload_bytes":1024}`)
		case "POST /v1/analyses":
			file, header, err := r.FormFile("video")
			if err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			defer file.Close()
			data, err := io.ReadAll(file)
			if err != nil || string(data) != "video data" || header.Filename != "video.mp4" || r.ContentLength <= int64(len(data)) {
				t.Error("video multipart content or size changed")
			}
			if r.FormValue("external_id") != externalID || r.FormValue("subtitle_proofread") != "true" || len(r.MultipartForm.Value["subtitle_proofread"]) != 1 {
				t.Error("unexpected multipart fields")
			}
			w.WriteHeader(http.StatusAccepted)
			json.NewEncoder(w).Encode(fusionJobResponse{ID: jobID, ExternalID: externalID, Status: "queued", SubtitleStatus: "pending"})
		case "GET /v1/analyses/" + jobID:
			json.NewEncoder(w).Encode(fusionJobResponse{ID: jobID, ExternalID: externalID, Status: "succeeded", SubtitleStatus: "partial"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	s := NewFusionAnalysisService(fusionTestRepository{}, func(string) (*os.File, error) { return os.Open(path) }, server.URL, "fixture", 2*time.Hour, FusionPreflight{Timeout: 15 * time.Second, Retries: 2})
	job, err := s.Start(t.Context(), "editor", projectID, versionID, model.FusionOptions{SubtitleProofread: true})
	if err != nil || job.SubtitleStatus != "pending" {
		t.Fatalf("start: %+v %v", job, err)
	}
	job, err = s.Status(t.Context(), "viewer", projectID, versionID, job.ID)
	if err != nil || job.Status != "succeeded" || job.SubtitleStatus != "partial" {
		t.Fatalf("status: %+v %v", job, err)
	}
	if (fusionJobResponse{ID: jobID, Status: "queued", SubtitleStatus: "unknown"}).valid() {
		t.Error("unknown subtitle status accepted")
	}
}
