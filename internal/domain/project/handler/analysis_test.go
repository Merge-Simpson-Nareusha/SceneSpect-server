package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

type analysisUseCaseStub struct {
	UseCase
	savedBytes  int
	reviewInput model.ReviewAnalysisEvent
	eventID     string
	query       [3]string
}

func (s *analysisUseCaseStub) SaveAnalysis(_ context.Context, _, _, _ string, raw json.RawMessage) (model.AnalysisResult, error) {
	s.savedBytes = len(raw)
	return model.AnalysisResult{ID: "result-id"}, nil
}

func (s *analysisUseCaseStub) ReviewAnalysisEvent(_ context.Context, _, _, _, eventID string, input model.ReviewAnalysisEvent) (model.AnalysisEvent, error) {
	s.eventID, s.reviewInput = eventID, input
	return model.AnalysisEvent{ID: eventID, ReviewStatus: input.ReviewStatus}, nil
}

func (s *analysisUseCaseStub) AnalysisReviews(_ context.Context, _, _, status, versionID, limit string) ([]model.AnalysisReview, error) {
	s.query = [3]string{status, versionID, limit}
	return []model.AnalysisReview{}, nil
}

type analysisTestVideoURLs struct{}

func (analysisTestVideoURLs) SignVideoURL(value string) (string, error) { return value, nil }
func (analysisTestVideoURLs) NormalizeVideoURL(value, _ string) (string, error) {
	return value, nil
}

func (analysisTestVideoURLs) OpenVideo(string) (*os.File, error) { return nil, os.ErrNotExist }

func newAnalysisTestRouter(useCase *analysisUseCaseStub) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	signedIn := func(c *gin.Context) { c.Set(middleware.UserKey, security.Principal{ID: "user"}) }
	NewProjectHandler(useCase, analysisTestVideoURLs{}).Register(router.Group("/api/v1"), signedIn)
	return router
}

// 전사문이 긴 영상의 payload는 일반 JSON 상한(1 MiB)을 넘을 수 있으므로 분석 저장만 상한을 늘립니다.
func TestSaveAnalysisAcceptsPayloadOverGeneralJSONLimit(t *testing.T) {
	useCase := &analysisUseCaseStub{}
	router := newAnalysisTestRouter(useCase)
	text := strings.Repeat("가", 1<<20)
	body := `{"analysis":{"schema_version":"1.0","note":"` + text + `"}}`

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPut, "/api/v1/projects/p/versions/v/analysis", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %.200s", recorder.Code, recorder.Body.String())
	}
	if useCase.savedBytes < 3<<20 {
		t.Fatalf("saved %d bytes, want the whole payload", useCase.savedBytes)
	}
	var response struct {
		Analysis model.AnalysisResult `json:"analysis"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil || response.Analysis.ID != "result-id" {
		t.Fatalf("response = %s, err = %v", recorder.Body.String(), err)
	}
}

func TestSaveAnalysisRejectsPayloadOverAnalysisLimit(t *testing.T) {
	useCase := &analysisUseCaseStub{}
	router := newAnalysisTestRouter(useCase)
	body := bytes.Repeat([]byte("a"), maxAnalysisRequestBytes+1)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPut, "/api/v1/projects/p/versions/v/analysis", bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", recorder.Code)
	}
	if useCase.savedBytes != 0 {
		t.Fatal("oversized payload reached the service")
	}
}

func TestReviewAnalysisEventReturnsEvent(t *testing.T) {
	useCase := &analysisUseCaseStub{}
	router := newAnalysisTestRouter(useCase)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPatch, "/api/v1/projects/p/versions/v/analysis/events/E0002",
		strings.NewReader(`{"reviewStatus":"confirmed","reviewNote":"확인"}`))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if useCase.eventID != "E0002" || useCase.reviewInput.ReviewNote == nil || *useCase.reviewInput.ReviewNote != "확인" {
		t.Fatalf("eventID = %q input = %+v", useCase.eventID, useCase.reviewInput)
	}
	if !strings.Contains(recorder.Body.String(), `"event":{"id":"E0002"`) {
		t.Fatalf("body = %s, want an event object", recorder.Body.String())
	}
}

func TestAnalysisReviewsPassesQuery(t *testing.T) {
	useCase := &analysisUseCaseStub{}
	router := newAnalysisTestRouter(useCase)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/projects/p/analysis-reviews?status=all&versionId=v&limit=20", nil)
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK || recorder.Body.String() != `{"reviews":[]}` {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if useCase.query != [3]string{"all", "v", "20"} {
		t.Fatalf("query = %v", useCase.query)
	}
}
