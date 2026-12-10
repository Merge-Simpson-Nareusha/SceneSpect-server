package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/config"
)

type browserOAuthStub struct {
	OAuthUseCase
	startBinding    string
	startHost       string
	callbackBinding string
	callbackCalls   int
}

func (s *browserOAuthStub) Begin(_ context.Context, _ string, _ model.OAuthLinkAuthorization, binding, _, host string) (string, error) {
	s.startBinding = binding
	s.startHost = host
	return "https://provider.example.test/authorize", nil
}

func (s *browserOAuthStub) Callback(_ context.Context, _, _, _, binding string) (model.OAuthCallbackResult, error) {
	s.callbackBinding = binding
	s.callbackCalls++
	return model.OAuthCallbackResult{Tokens: &model.Tokens{RefreshToken: "example-refresh-token"}}, nil
}

func TestOAuthBrowserCookieOnProviderCallbacks(t *testing.T) {
	for _, tt := range []struct {
		provider, method, origin string
		sameSite                 http.SameSite
	}{
		{"google", http.MethodGet, "https://web.example.test", http.SameSiteLaxMode},
		{"google", http.MethodGet, "https://home.tailnet.ts.net:8450", http.SameSiteLaxMode},
		{"apple", http.MethodPost, "https://web.example.test", http.SameSiteNoneMode},
	} {
		t.Run(tt.provider+" "+tt.origin, func(t *testing.T) {
			oauth := &browserOAuthStub{}
			h := NewHandlerWithOAuth(nil, oauth, config.Config{
				APIBaseURL:   "https://api.example.test",
				WebOrigin:    "https://web.example.test",
				CookieSecure: true,
				OAuth:        config.OAuthConfig{GoogleTailnetOrigin: "https://home.tailnet.ts.net:8450"},
			})
			router := gin.New()
			router.GET("/oauth/:provider/start", h.OAuthStart)
			router.GET("/oauth/:provider/callback", h.OAuthCallback)
			router.POST("/oauth/apple/callback", h.AppleOAuthCallback)
			start := httptest.NewRecorder()
			router.ServeHTTP(start, httptest.NewRequest(http.MethodGet, tt.origin+"/oauth/"+tt.provider+"/start", nil))
			cookies := start.Result().Cookies()
			if oauth.startHost != strings.TrimPrefix(tt.origin, "https://") {
				t.Fatalf("start host = %q", oauth.startHost)
			}
			if start.Code != http.StatusFound || len(cookies) != 1 {
				t.Fatalf("start response = %d, %d cookies", start.Code, len(cookies))
			}
			cookie := cookies[0]
			if !strings.HasPrefix(cookie.Name, "__Host-") || !cookie.HttpOnly || !cookie.Secure || cookie.Path != "/" || cookie.SameSite != tt.sameSite || cookie.Value != oauth.startBinding || cookie.Value == "" {
				t.Fatal("start did not set the expected browser cookie")
			}

			callback := func(withCookie bool) *httptest.ResponseRecorder {
				path := tt.origin + "/oauth/" + tt.provider + "/callback"
				req := httptest.NewRequest(tt.method, path+"?code=sample&state=sample", nil)
				if tt.method == http.MethodPost {
					req = httptest.NewRequest(tt.method, path, strings.NewReader("code=sample&state=sample"))
					req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				}
				if withCookie {
					req.AddCookie(cookie)
				}
				result := httptest.NewRecorder()
				router.ServeHTTP(result, req)
				return result
			}
			if result := callback(false); oauth.callbackCalls != 0 || len(result.Result().Cookies()) != 0 || !strings.HasPrefix(result.Header().Get("Location"), tt.origin+"/oauth/error") {
				t.Fatal("callback without browser cookie was accepted")
			}
			if result := callback(true); oauth.callbackCalls != 1 || oauth.callbackBinding != oauth.startBinding || !strings.HasPrefix(result.Header().Get("Location"), tt.origin+"/oauth/callback") {
				t.Fatal("matching browser callback did not complete")
			}
		})
	}
}
