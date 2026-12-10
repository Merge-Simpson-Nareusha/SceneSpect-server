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
	"testing"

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
	}, upstream.URL, apiKey)
	ctx := context.Background()
	if _, err := service.Start(ctx, "viewer", projectID, versionID); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("viewer Start err = %v, want ErrForbidden", err)
	}
	job, err := service.Start(ctx, "editor", projectID, versionID)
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
