package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
	redisdb "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/database/redis"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

type signupOAuthCache struct {
	OAuthCache
	pending redisdb.OAuthSignup
}

func (c signupOAuthCache) OAuthSignup(context.Context, string) (redisdb.OAuthSignup, error) {
	return c.pending, nil
}

func (signupOAuthCache) DeleteOAuthSignup(context.Context, string) error { return nil }

type signupOAuthRepo struct {
	OAuthRepository
	created bool
}

func (r *signupOAuthRepo) CreateOAuthUserWithTerms(context.Context, string, string, string, string, string, []model.Consent) (model.User, error) {
	r.created = true
	return model.User{ID: uuid.NewString(), PasswordVersion: 1, Role: "USER"}, nil
}

func (*signupOAuthRepo) InsertRefresh(context.Context, string, string, string, time.Time, int64) error {
	return nil
}

func TestOAuthSignupRequiresIssuingBrowserForEveryStep(t *testing.T) {
	ctx := t.Context()
	id := uuid.NewString()
	const browser = "browser-cookie-fixture"
	cache := signupOAuthCache{pending: redisdb.OAuthSignup{
		Provider: "APPLE", Email: "example@example.test", EmailVerified: true,
		BrowserBindingHash: security.TokenHash(browser),
	}}
	repo := &signupOAuthRepo{}
	svc := &OAuthService{cache: cache, repository: repo, refreshTTL: time.Hour,
		tokens: security.TokenManager{Key: []byte("test-token-signing-key"), Issuer: "test", Audience: "test", TTL: time.Minute}}

	for _, cookies := range []model.OAuthBrowserBindings{
		{},
		{Default: browser},
		{Apple: "another-browser"},
	} {
		if _, err := svc.StartEmailVerification(ctx, id, "example@example.test", "test", cookies); !errors.Is(err, model.ErrUnauthorized) {
			t.Fatalf("email send accepted unrelated browser: %v", err)
		}
		if err := svc.VerifyEmail(ctx, id, "000000", cookies); !errors.Is(err, model.ErrUnauthorized) {
			t.Fatalf("email verify accepted unrelated browser: %v", err)
		}
		if _, err := svc.CompleteSignup(ctx, id, "test-name", nil, cookies); !errors.Is(err, model.ErrUnauthorized) || repo.created {
			t.Fatalf("signup accepted unrelated browser: %v", err)
		}
	}
	if tokens, err := svc.CompleteSignup(ctx, id, "test-name", nil, model.OAuthBrowserBindings{Apple: browser}); err != nil || !repo.created || tokens.AccessToken == "" {
		t.Fatalf("signup with original browser failed: %v", err)
	}
}
