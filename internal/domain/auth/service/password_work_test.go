package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
	redisdb "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/database/redis"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

type passwordWorkCache struct {
	signupCacheStub
	reset    redisdb.ResetState
	hasReset bool
	setHash  string
	limitErr error
}

func (c *passwordWorkCache) Limit(ctx context.Context, bucket, identity string, limit int, window time.Duration) error {
	_ = c.signupCacheStub.Limit(ctx, bucket, identity, limit, window)
	return c.limitErr
}

func (c *passwordWorkCache) SetPassword(_ context.Context, _, hash string) error {
	c.setHash = hash
	return nil
}

func (c *passwordWorkCache) ConsumeReset(context.Context, string) (redisdb.ResetState, error) {
	if !c.hasReset {
		return redisdb.ResetState{}, model.ErrUnauthorized
	}
	c.hasReset = false
	return c.reset, nil
}

type passwordWorkRepository struct {
	AuthRepository
	user model.User
	hash string
}

func (r *passwordWorkRepository) UserByID(context.Context, string) (model.User, error) {
	return r.user, nil
}

func (r *passwordWorkRepository) ResetPassword(_ context.Context, _, hash string, _ int64) error {
	r.hash = hash
	return nil
}

func TestPublicPasswordWorkValidatesCredentialsBeforeHashing(t *testing.T) {
	const password = "sample-password-2026"
	ctx := context.Background()
	cache := &passwordWorkCache{}
	service := NewAuthService(nil, cache, nil, security.TokenManager{}, nil, bcrypt.MaxCost+1, 0)

	if err := service.SetSignupPassword(ctx, uuid.NewString(), password, password, "loopback"); !errors.Is(err, model.ErrState) {
		t.Fatalf("unavailable signup state = %v, want ErrState", err)
	}
	if err := service.ResetPassword(ctx, "expired-token", password, password, "loopback"); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("unavailable reset state = %v, want ErrUnauthorized", err)
	}
	if len(cache.limitCalls) != 2 || cache.limitCalls[0].bucket != "signup-password" || cache.limitCalls[1].bucket != "password-reset" {
		t.Fatalf("unexpected rate limits: %+v", cache.limitCalls)
	}
}

func TestPublicPasswordWorkPreservesValidSignupAndOneTimeReset(t *testing.T) {
	const password = "sample-password-2026"
	ctx := context.Background()
	cache := &passwordWorkCache{hasReset: true, reset: redisdb.ResetState{UserID: "sample-user", PasswordVersion: 2}}
	cache.stage = "email"
	repo := &passwordWorkRepository{user: model.User{ID: "sample-user", PasswordVersion: 2}}
	service := NewAuthService(repo, cache, nil, security.TokenManager{}, nil, bcrypt.MinCost, 0)

	if err := service.SetSignupPassword(ctx, uuid.NewString(), password, password, "loopback"); err != nil || !security.IsPasswordValid(password, cache.setHash) {
		t.Fatalf("valid signup password: %v", err)
	}
	cache.limitErr = model.ErrRateLimit
	if err := service.ResetPassword(ctx, "test-token", password, password, "loopback"); !errors.Is(err, model.ErrRateLimit) || !cache.hasReset {
		t.Fatalf("limited reset consumed the token or returned the wrong error: %v", err)
	}
	cache.limitErr = nil
	if err := service.ResetPassword(ctx, "test-token", password, password, "loopback"); err != nil || !security.IsPasswordValid(password, repo.hash) {
		t.Fatalf("valid password reset: %v", err)
	}
	if err := service.ResetPassword(ctx, "test-token", password, password, "loopback"); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("repeated password reset = %v, want ErrUnauthorized", err)
	}
}
