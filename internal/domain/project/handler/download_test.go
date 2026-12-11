package handler

import (
	"context"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/service"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

const (
	downloadProjectID = "550e8400-e29b-41d4-a716-446655440001"
	downloadVersionID = "550e8400-e29b-41d4-a716-446655440002"
	missingVersionID  = "550e8400-e29b-41d4-a716-446655440003"
)

type downloadRepository struct{ service.Repository }

func (downloadRepository) Get(_ context.Context, userID, projectID string) (model.Project, error) {
	if userID == "viewer" && projectID == downloadProjectID {
		return model.Project{ID: projectID, AccessLevel: model.ViewerAccess}, nil
	}
	return model.Project{}, model.ErrNotFound
}

func (downloadRepository) Version(_ context.Context, projectID, versionID string) (model.ProjectVersion, error) {
	if projectID == downloadProjectID && (versionID == downloadVersionID || versionID == missingVersionID) {
		return model.ProjectVersion{ID: versionID, FileName: "편집본 1.mp4", VideoURL: "/media/" + versionID + ".mp4"}, nil
	}
	return model.ProjectVersion{}, model.ErrNotFound
}

func TestDownloadVersion(t *testing.T) {
	const video = "0123456789"
	const otherID = "550e8400-e29b-41d4-a716-446655440010"
	directory := t.TempDir()
	store, err := media.NewStore(directory, 1<<20, 1<<20, []byte("fixture-signing-key-at-least-32-bytes"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, downloadVersionID+".mp4"), []byte(video), 0600); err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	auth := func(c *gin.Context) {
		if user := c.GetHeader("X-Fixture-User"); user != "" {
			c.Set(middleware.UserKey, security.Principal{ID: user})
		}
	}
	NewProjectHandler(service.NewProjectService(downloadRepository{}), store).Register(router.Group("/api/v1"), auth)
	server := httptest.NewServer(router)
	defer server.Close()

	for _, test := range []struct {
		name, project, version, user, byteRange string
		status                                  int
		body, contentRange                      string
	}{
		{name: "full older version", project: downloadProjectID, version: downloadVersionID, user: "viewer", status: 200, body: video},
		{name: "resume", project: downloadProjectID, version: downloadVersionID, user: "viewer", byteRange: "bytes=4-", status: 206, body: "456789", contentRange: "bytes 4-9/10"},
		{name: "unsatisfiable range", project: downloadProjectID, version: downloadVersionID, user: "viewer", byteRange: "bytes=20-", status: 416, contentRange: "bytes */10"},
		{name: "signed out", project: downloadProjectID, version: downloadVersionID, status: 401},
		{name: "outside of project", project: downloadProjectID, version: downloadVersionID, user: "outsider", status: 404},
		{name: "version absent", project: downloadProjectID, version: otherID, user: "viewer", status: 404},
		{name: "file absent", project: downloadProjectID, version: missingVersionID, user: "viewer", status: 404},
		{name: "invalid id", project: downloadProjectID, version: "invalid", user: "viewer", status: 404},
	} {
		t.Run(test.name, func(t *testing.T) {
			url := server.URL + "/api/v1/projects/" + test.project + "/versions/" + test.version + "/download"
			request, err := http.NewRequest(http.MethodGet, url, nil)
			if err != nil {
				t.Fatal(err)
			}
			request.Header.Set("X-Fixture-User", test.user)
			request.Header.Set("Range", test.byteRange)
			result, err := server.Client().Do(request)
			if err != nil {
				t.Fatal(err)
			}
			defer result.Body.Close()
			body, err := io.ReadAll(result.Body)
			if err != nil || result.StatusCode != test.status {
				t.Fatalf("status %d, body %q, error %v", result.StatusCode, body, err)
			}
			if got := result.Header.Get("Content-Range"); got != test.contentRange {
				t.Fatalf("Content-Range = %q, want %q", got, test.contentRange)
			}
			if test.status != http.StatusOK && test.status != http.StatusPartialContent {
				return
			}
			if string(body) != test.body || result.Header.Get("Content-Type") != "video/mp4" {
				t.Fatalf("unexpected media response: %s, %q", result.Header, body)
			}
			kind, params, err := mime.ParseMediaType(result.Header.Get("Content-Disposition"))
			if err != nil || kind != "attachment" || params["filename"] != "편집본 1.mp4" {
				t.Fatalf("invalid attachment filename: %s", result.Header.Get("Content-Disposition"))
			}
			if result.Header.Get("Cache-Control") != "private, no-store" || result.Header.Get("Accept-Ranges") != "bytes" {
				t.Fatalf("unexpected download headers: %s", result.Header)
			}
		})
	}
}
