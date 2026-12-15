package handler

import (
	"context"
	"encoding/json"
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
	completeError   error
}

func (s *browserOAuthStub) CompleteSignup(context.Context, string, string, []model.Consent, model.OAuthBrowserBindings) (model.Tokens, error) {
	return model.Tokens{}, s.completeError
}

func TestOAuthSignupConflictResponses(t *testing.T) {
	for _, tt := range []struct {
		err    error
		status int
		code   string
	}{
		{model.ErrOAuthEmailInUse, 409, "OAUTH_EMAIL_IN_USE"},
		{model.ErrOAuthAlreadyLinked, 409, "OAUTH_ALREADY_LINKED"},
		{model.ErrConflict, 409, ""},
		{model.ErrUnauthorized, 401, ""},
	} {
		h := NewHandlerWithOAuth(nil, &browserOAuthStub{completeError: tt.err}, config.Config{})
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest("POST", "/complete", strings.NewReader(`{"oauthSessionId":"sample","nickname":"tester","consents":[]}`))
		h.OAuthComplete(c)
		var result map[string]string
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		if rec.Code != tt.status || result["code"] != tt.code || result["error"] == "" || len(rec.Result().Cookies()) > 0 {
			t.Fatalf("status=%d code=%q", rec.Code, result["code"])
		}
	}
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
		provider, method string
		sameSite         http.SameSite
	}{
		{"google", http.MethodGet, http.SameSiteLaxMode},
		{"apple", http.MethodPost, http.SameSiteNoneMode},
	} {
		t.Run(tt.provider, func(t *testing.T) {
			oauth := &browserOAuthStub{}
			h := NewHandlerWithOAuth(nil, oauth, config.Config{
				APIBaseURL:   "https://api.example.test",
				WebOrigin:    "https://web.example.test",
				CookieSecure: true,
			})
			router := gin.New()
			router.GET("/oauth/:provider/start", h.OAuthStart)
			router.GET("/oauth/:provider/callback", h.OAuthCallback)
			router.POST("/oauth/apple/callback", h.AppleOAuthCallback)
			start := httptest.NewRecorder()
			router.ServeHTTP(start, httptest.NewRequest(http.MethodGet, "https://web.example.test/oauth/"+tt.provider+"/start", nil))
			cookies := start.Result().Cookies()
			if oauth.startHost != "web.example.test" {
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
				path := "/oauth/" + tt.provider + "/callback"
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
			if result := callback(false); oauth.callbackCalls != 0 || len(result.Result().Cookies()) != 0 || !strings.Contains(result.Header().Get("Location"), "/oauth/error") {
				t.Fatal("callback without browser cookie was accepted")
			}
			if result := callback(true); oauth.callbackCalls != 1 || oauth.callbackBinding != oauth.startBinding || !strings.Contains(result.Header().Get("Location"), "/oauth/callback") {
				t.Fatal("matching browser callback did not complete")
			}
		})
	}
}
