package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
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
