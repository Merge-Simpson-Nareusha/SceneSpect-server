package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/config"
)

type logoutStub struct {
	UseCase
	err error
}

func (s logoutStub) Logout(context.Context, string) error { return s.err }

func TestLogoutReportsServerFailureAndAllowsRetry(t *testing.T) {
	for _, tt := range []struct {
		name    string
		err     error
		status  int
		cleared bool
	}{
		{"committed", nil, http.StatusNoContent, true},
		{"storage unavailable", errors.New("storage unavailable"), http.StatusInternalServerError, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := gin.New()
			r.POST("/logout", (&AuthHandler{service: logoutStub{err: tt.err}}).Logout)
			req := httptest.NewRequest(http.MethodPost, "/logout", nil)
			req.AddCookie(&http.Cookie{Name: refreshCookie, Value: "test-session"})
			out := httptest.NewRecorder()
			r.ServeHTTP(out, req)
			if out.Code != tt.status || (out.Header().Get("Set-Cookie") != "") != tt.cleared {
				t.Fatalf("logout result: status=%d cleared=%v", out.Code, out.Header().Get("Set-Cookie") != "")
			}
		})
	}
}

func TestRefreshUsesTheCookieForTheRequestOrigin(t *testing.T) {
	const tailnetHTTP = "http://home.tailnet.ts.net:39081"
	h := NewHandler(&refreshCookieStub{}, config.Config{
		CookieSecure: true, TailnetHTTPOrigin: tailnetHTTP,
	})
	router := gin.New()
	router.Use(h.CORS())
	router.POST("/api/v1/auth/token/refresh", h.Refresh)
	for _, tt := range []struct {
		origin, name, value string
		secure              bool
	}{
		{tailnetHTTP, tailnetRefreshCookie, "tailnet-test-session", false},
		{"https://home.tailnet.ts.net:8450", refreshCookie, "public-test-session", true},
		{"https://web.example.test", refreshCookie, "public-test-session", true},
	} {
		t.Run(tt.origin, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tt.origin+"/api/v1/auth/token/refresh", nil)
			if tt.origin == tailnetHTTP {
				req.Header.Set("Origin", tt.origin)
			}
			req.AddCookie(&http.Cookie{Name: refreshCookie, Value: "public-test-session"})
			req.AddCookie(&http.Cookie{Name: tailnetRefreshCookie, Value: "tailnet-test-session"})
			out := httptest.NewRecorder()
			router.ServeHTTP(out, req)
			cookies := out.Result().Cookies()
			if out.Code != http.StatusOK || len(cookies) != 1 {
				t.Fatalf("status=%d cookies=%d", out.Code, len(cookies))
			}
			cookie := cookies[0]
			if cookie.Name != tt.name || cookie.Value != tt.value || cookie.Secure != tt.secure ||
				!cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Domain != "" {
				t.Fatal("request used the wrong refresh cookie")
			}
		})
	}
}

type refreshCookieStub struct{ UseCase }

func (*refreshCookieStub) Refresh(_ context.Context, value string) (model.Tokens, error) {
	return model.Tokens{RefreshToken: value, RefreshExpiresAt: time.Now().Add(time.Hour)}, nil
}
