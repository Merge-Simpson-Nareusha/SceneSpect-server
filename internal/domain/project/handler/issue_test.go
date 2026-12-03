package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

type issueUseCaseStub struct {
	UseCase
	query   model.IssueQuery
	created model.CreateIssue
	version string
	update  model.UpdateIssue
	comment model.CreateIssueComment
}

func (s *issueUseCaseStub) Issues(_ context.Context, _, _ string, query model.IssueQuery) ([]model.Issue, error) {
	s.query = query
	return []model.Issue{}, nil
}

func (s *issueUseCaseStub) CreateIssue(_ context.Context, _, _, versionID string, input model.CreateIssue) (model.Issue, error) {
	s.version, s.created = versionID, input
	return model.Issue{ID: "issue-id", Title: input.Title, Status: model.IssueOpen}, nil
}

func (s *issueUseCaseStub) UpdateIssue(_ context.Context, _, _, _ string, input model.UpdateIssue) (model.Issue, error) {
	s.update = input
	return model.Issue{ID: "issue-id"}, nil
}

func (s *issueUseCaseStub) DeleteIssue(context.Context, string, string, string) error { return nil }

func (s *issueUseCaseStub) CreateIssueComment(_ context.Context, _, _, _ string, input model.CreateIssueComment) (model.IssueComment, error) {
	s.comment = input
	return model.IssueComment{ID: "comment-id", Body: input.Body}, nil
}

func (s *issueUseCaseStub) DeleteIssueComment(context.Context, string, string, string, string) error {
	return model.ErrForbidden
}

func issueRequest(router http.Handler, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func newIssueTestRouter(useCase UseCase) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	signedIn := func(c *gin.Context) { c.Set(middleware.UserKey, security.Principal{ID: "user"}) }
	NewProjectHandler(useCase, analysisTestVideoURLs{}).Register(router.Group("/api/v1"), signedIn)
	return router
}

func TestIssueRoutesPassRequestsToService(t *testing.T) {
	stub := &issueUseCaseStub{}
	router := newIssueTestRouter(stub)

	if res := issueRequest(router, http.MethodGet, "/api/v1/projects/p/versions/v1/issues?status=OPEN", ""); res.Code != http.StatusOK ||
		stub.query.VersionID != "v1" || stub.query.Status != model.IssueOpen {
		t.Fatalf("version list = %d %+v", res.Code, stub.query)
	}
	if res := issueRequest(router, http.MethodGet, "/api/v1/projects/p/issues?versionId=v2", ""); res.Code != http.StatusOK || stub.query.VersionID != "v2" {
		t.Fatalf("project list = %d %+v", res.Code, stub.query)
	}
	if res := issueRequest(router, http.MethodPost, "/api/v1/projects/p/versions/v1/issues", `{"title":"제목","startMs":10}`); res.Code != http.StatusCreated ||
		stub.version != "v1" || stub.created.Title != "제목" || stub.created.StartMS == nil || *stub.created.StartMS != 10 {
		t.Fatalf("create = %d %s %+v", res.Code, res.Body.String(), stub.created)
	}
	if res := issueRequest(router, http.MethodPost, "/api/v1/projects/p/versions/v1/issues", `{}`); res.Code != http.StatusBadRequest {
		t.Fatalf("create without title = %d, want 400", res.Code)
	}
	// 생략과 null을 구분해 구간을 지울 수 있어야 합니다.
	if res := issueRequest(router, http.MethodPatch, "/api/v1/projects/p/issues/i", `{"status":"RESOLVED","startMs":null}`); res.Code != http.StatusOK ||
		stub.update.Status == nil || *stub.update.Status != model.IssueResolved || !stub.update.StartMS.Set || stub.update.StartMS.Value != nil || stub.update.EndMS.Set {
		t.Fatalf("patch = %d %s %+v", res.Code, res.Body.String(), stub.update)
	}
	if res := issueRequest(router, http.MethodDelete, "/api/v1/projects/p/issues/i", ""); res.Code != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", res.Code)
	}
	if res := issueRequest(router, http.MethodPost, "/api/v1/projects/p/issues/i/comments", `{"body":"댓글"}`); res.Code != http.StatusCreated || stub.comment.Body != "댓글" {
		t.Fatalf("comment create = %d %s", res.Code, res.Body.String())
	}
	if res := issueRequest(router, http.MethodDelete, "/api/v1/projects/p/issues/i/comments/c", ""); res.Code != http.StatusForbidden {
		t.Fatalf("comment delete = %d, want 403", res.Code)
	}
}
