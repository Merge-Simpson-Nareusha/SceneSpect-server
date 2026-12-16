package handler

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

type fusionStub struct {
	FusionAnalysisUseCase
	calls chan model.FusionOptions
}

func (fusionStub) UploadTimeout() time.Duration { return 2 * time.Hour }

func (s fusionStub) Start(_ context.Context, _, _, _ string, options model.FusionOptions) (model.FusionJob, error) {
	s.calls <- options
	return model.FusionJob{ID: "test", Status: "queued"}, nil
}

func TestFusionAnalysisOptions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	signedIn := func(c *gin.Context) { c.Set(middleware.UserKey, security.Principal{ID: "user"}) }
	stub := fusionStub{calls: make(chan model.FusionOptions, 1)}
	RegisterFusionAnalysis(router.Group("/api/v1"), signedIn, stub)
	// POST에서 연결의 쓰기 기한을 설정하므로 실제 HTTP 연결로 확인합니다.
	server := httptest.NewServer(router)
	defer server.Close()
	for _, tc := range []struct {
		name, body string
		status     int
		want       bool
	}{
		{"legacy", "", 202, false},
		{"default", "{}", 202, false},
		{"enabled", `{"subtitleProofread":true}`, 202, true},
		{"disabled", `{"subtitleProofread":false}`, 202, false},
		{"wrong field", `{"subtitle_proofread":true}`, 400, false},
		{"extra", `{"subtitleProofread":true,"other":false}`, 400, false},
		{"duplicate", `{"subtitleProofread":true,"subtitleProofread":false}`, 400, false},
		{"not boolean", `{"subtitleProofread":"true"}`, 400, false},
		{"null field", `{"subtitleProofread":null}`, 400, false},
		{"null", "null", 400, false},
		{"trailing", "{}{}", 400, false},
		{"oversize", "{}" + strings.Repeat(" ", 1023), 413, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := server.Client().Post(server.URL+"/api/v1/projects/p/versions/v/analysis-jobs", "application/json", strings.NewReader(tc.body))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil || res.StatusCode != tc.status {
				t.Errorf("status %d, response %q, err %v", res.StatusCode, body, err)
			}
			select {
			case opts := <-stub.calls:
				if tc.status != 202 || opts.SubtitleProofread != tc.want {
					t.Errorf("unexpected start: %+v", opts)
				}
			default:
				if tc.status == 202 {
					t.Error("analysis not started")
				}
			}
		})
	}
}
