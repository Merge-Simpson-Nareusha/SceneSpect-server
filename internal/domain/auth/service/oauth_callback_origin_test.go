package service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/config"
	redisdb "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/database/redis"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

type callbackOriginCache struct {
	OAuthCache
	state redisdb.OAuthState
}

func (c *callbackOriginCache) SaveOAuthState(_ context.Context, _, _ string, state redisdb.OAuthState) error {
	c.state = state
	return nil
}

func (c *callbackOriginCache) ConsumeOAuthState(context.Context, string, string, string) (redisdb.OAuthState, error) {
	return c.state, nil
}

func (*callbackOriginCache) SaveOAuthSignup(context.Context, string, redisdb.OAuthSignup) error {
	return nil
}

type callbackOriginRepository struct {
	signupOAuthRepo
	registered bool
}

func (r *callbackOriginRepository) UserByOAuth(context.Context, string, string) (model.User, error) {
	if !r.registered {
		return model.User{}, model.ErrUnauthorized
	}
	return model.User{ID: uuid.NewString(), Role: "USER", Status: "ACTIVE", PasswordVersion: 1}, nil
}

func TestGoogleAccountChoiceOnlyOnExplicitLink(t *testing.T) {
	cache := &callbackOriginCache{}
	svc := NewOAuthService(nil, cache, nil, security.TokenManager{}, time.Hour, config.Config{
		WebOrigin: "https://web.example.test",
		OAuth:     config.OAuthConfig{Google: config.OAuthProviderConfig{ClientID: "test-client"}},
	})
	for _, user := range []string{"", "current-user"} {
		location, err := svc.Begin(t.Context(), "google", model.OAuthLinkAuthorization{UserID: user}, "browser", "test-ip", "web.example.test")
		if err != nil {
			t.Fatal(err)
		}
		target, err := url.Parse(location)
		if err != nil {
			t.Fatal(err)
		}
		if (target.Query().Get("prompt") == "select_account") != (user != "") || cache.state.UserID != user {
			t.Fatal("소셜 계정 선택 또는 로그인 세션 설정 오류")
		}
	}
}

func TestGoogleOAuthUsesStartingOriginForTokenExchange(t *testing.T) {
	const api = "https://api.example.test"
	const web = "https://web.example.test"
	const callbackPath = "/api/v1/auth/oauth/google/callback"

	for _, tt := range []struct {
		name, requestHost, callbackOrigin string
		registered, legacyState           bool
	}{
		{"web existing account", "web.example.test", web, true, false},
		{"web new account", "web.example.test", web, false, false},
		{"direct API", "api.example.test", api, true, false},
		{"unknown request host", "web.example.test.other", api, true, false},
		{"existing Redis state", "api.example.test", api, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
				if got := r.FormValue("redirect_uri"); got != tt.callbackOrigin+callbackPath {
					t.Errorf("token redirect_uri = %q", got)
					http.Error(w, "wrong redirect_uri", http.StatusBadRequest)
					return
				}
				fmt.Fprint(w, `{"access_token":"test-access"}`)
			})
			mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `{"sub":"test-user","email":"user@example.test","email_verified":true}`)
			})
			providerServer := httptest.NewServer(mux)
			t.Cleanup(providerServer.Close)

			cache := &callbackOriginCache{}
			repo := &callbackOriginRepository{registered: tt.registered}
			tokens := security.TokenManager{Key: []byte("test-key-for-oauth-callback-origin"), Issuer: "test", Audience: "test", TTL: time.Minute}
			svc := NewOAuthService(repo, cache, nil, tokens, time.Hour, config.Config{
				APIBaseURL: api, WebOrigin: web,
				OAuth: config.OAuthConfig{Google: config.OAuthProviderConfig{ClientID: "test-client"}},
			})
			provider := svc.providers["google"]
			provider.tokenURL = providerServer.URL + "/token"
			provider.userInfoURL = providerServer.URL + "/userinfo"
			svc.providers["google"] = provider

			const browser = "test-browser"
			location, err := svc.Begin(t.Context(), "google", model.OAuthLinkAuthorization{}, browser, "test-ip", tt.requestHost)
			if err != nil {
				t.Fatal(err)
			}
			target, err := url.Parse(location)
			if err != nil {
				t.Fatal(err)
			}
			if got := target.Query().Get("redirect_uri"); got != tt.callbackOrigin+callbackPath {
				t.Fatalf("authorization redirect_uri = %q", got)
			}
			if tt.legacyState {
				cache.state.CallbackURL = ""
			}
			result, err := svc.Callback(t.Context(), "google", "test-code", target.Query().Get("state"), browser)
			if err != nil {
				t.Fatal(err)
			}
			if tt.registered && (result.Tokens == nil || result.Tokens.AccessToken == "") ||
				!tt.registered && (result.SignupSessionID == "" || result.EmailRequired) {
				t.Fatalf("unexpected OAuth result: %+v", result)
			}
		})
	}
}
