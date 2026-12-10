package main

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	authhandler "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/handler"
	mediahandler "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/media/handler"
	projecthandler "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/handler"
	teamhandler "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/handler"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/config"
)

func TestRouterRecoveryKeepsCredentialsOutOfLogs(t *testing.T) {
	var logs bytes.Buffer
	previousMode, previousErrorWriter, previousLogWriter := gin.Mode(), gin.DefaultErrorWriter, log.Writer()
	gin.SetMode(gin.DebugMode)
	gin.DefaultErrorWriter = &logs
	log.SetOutput(&logs)
	t.Cleanup(func() {
		gin.SetMode(previousMode)
		gin.DefaultErrorWriter = previousErrorWriter
		log.SetOutput(previousLogWriter)
	})

	router := newRouter(authhandler.NewHandler(nil, config.Config{}), &teamhandler.TeamHandler{}, &projecthandler.ProjectHandler{}, &mediahandler.Handler{}, nil)
	router.GET("/panic/:id", func(_ *gin.Context) { panic("private-panic-value") })

	request := httptest.NewRequest(http.MethodGet, "/panic/example?code=private-query-value", nil)
	request.AddCookie(&http.Cookie{Name: "refresh_token", Value: "private-cookie-value"})
	request.Header.Set("Authorization", "Bearer private-header-value")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusInternalServerError {
		t.Fatalf("panic response = %d, want 500", response.Code)
	}
	output := logs.String()
	if !strings.Contains(output, "/panic/:id") {
		t.Fatal("expected recovery log to include the route pattern")
	}
	for _, secret := range []string{"private-query-value", "private-cookie-value", "private-header-value", "private-panic-value"} {
		if strings.Contains(output, secret) {
			t.Errorf("recovery log contains the simulated secret %q", secret)
		}
	}

	health := httptest.NewRecorder()
	router.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if health.Code != http.StatusOK {
		t.Fatalf("health response after panic = %d, want 200", health.Code)
	}
	if health.Header().Get("Cache-Control") != "" {
		t.Error("API headers applied outside /api/v1/")
	}
	t.Run("API response protection", func(t *testing.T) {
		checkAPIResponseProtection(t, router)
	})
}

func checkAPIResponseProtection(t *testing.T, router *gin.Engine) {
	t.Helper()
	router.GET("/api/v1/example", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{}) })

	check := func(method, path, origin string, status int) {
		t.Helper()
		request := httptest.NewRequest(method, path, nil)
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		if recorder.Code != status {
			t.Errorf("%s %s returned %d, want %d", method, path, recorder.Code, status)
		}
		if recorder.Header().Get("Cache-Control") != "no-store" ||
			recorder.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s %s missing API response protection", method, path)
		}
	}
	check(http.MethodGet, "/api/v1/example", "", http.StatusOK)
	check(http.MethodGet, "/api/v1/example", "https://untrusted.example", http.StatusForbidden)

	// 실제로 등록된 팀·프로젝트·업로드·관리자 경로의 인증 누락을 함께 검사합니다.
	for _, route := range router.Routes() {
		for _, prefix := range []string{"teams", "projects", "media", "admin", "auth/me"} {
			base := "/api/v1/" + prefix
			if route.Path == base || strings.HasPrefix(route.Path, base+"/") {
				check(route.Method, route.Path, "", http.StatusUnauthorized)
			}
		}
	}
}
