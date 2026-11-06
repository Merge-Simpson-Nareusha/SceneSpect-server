package service

import (
	"context"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
	redisdb "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/database/redis"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

type signupRepositoryStub struct {
	AuthRepository
	exists bool
	email  string
}

func (r *signupRepositoryStub) EmailExists(_ context.Context, email string) (bool, error) {
	r.email = email
	return r.exists, nil
}

type signupLimitCall struct {
	bucket, identity string
	limit            int
	window           time.Duration
}

type signupCacheStub struct {
	SignupCache

	data           redisdb.SignupData
	stage          string
	limitCalls     []signupLimitCall
	createdEmail   string
	createdName    string
	savedCodeEmail string
	savedCodeHash  string
}

func (c *signupCacheStub) Limit(_ context.Context, bucket, identity string, limit int, window time.Duration) error {
	c.limitCalls = append(c.limitCalls, signupLimitCall{bucket: bucket, identity: identity, limit: limit, window: window})
	return nil
}

func (c *signupCacheStub) CreateSignup(_ context.Context, _, email, nickname string) error {
	c.createdEmail = email
	c.createdName = nickname
	return nil
}

func (c *signupCacheStub) Signup(_ context.Context, _, stage string) (redisdb.SignupData, error) {
	if stage != c.stage {
		return redisdb.SignupData{}, model.ErrState
	}
	return c.data, nil
}

func (c *signupCacheStub) SaveCode(_ context.Context, _, email, hash string) error {
	c.savedCodeEmail = email
	c.savedCodeHash = hash
	return nil
}

type verificationSenderStub struct {
	verificationCalls int
	email, code       string
}

func (s *verificationSenderStub) Verification(email, code string) error {
	s.verificationCalls++
	s.email = email
	s.code = code
	return nil
}

func (s *verificationSenderStub) PasswordReset(string, string) error { return nil }

func TestStartSignupDoesNotCountAlreadyRegisteredEmail(t *testing.T) {
	repository := &signupRepositoryStub{exists: true}
	cache := &signupCacheStub{}
	authService := NewAuthService(repository, cache, nil, security.TokenManager{}, nil, 0, 0)

	_, err := authService.StartSignup(context.Background(), "Person@Example.dev", "192.0.2.10")
	if !errors.Is(err, model.ErrConflict) {
		t.Fatalf("StartSignup error = %v, want %v", err, model.ErrConflict)
	}
	if repository.email != "person@example.dev" {
		t.Fatalf("email checked = %q, want normalized email", repository.email)
	}
	if len(cache.limitCalls) != 0 {
		t.Fatalf("rate limit calls = %d, want 0 for registered email", len(cache.limitCalls))
	}
}

func TestStartSignupLimitsAndCreatesValidNewEmail(t *testing.T) {
	repository := &signupRepositoryStub{}
	cache := &signupCacheStub{}
	authService := NewAuthService(repository, cache, nil, security.TokenManager{}, nil, 0, 0)

	result, err := authService.StartSignup(context.Background(), "New-Person@Example.dev", "192.0.2.10")
	if err != nil {
		t.Fatalf("StartSignup returned error: %v", err)
	}
	if result.Email != "new-person@example.dev" || cache.createdEmail != result.Email {
		t.Fatalf("normalized email = %q, created email = %q", result.Email, cache.createdEmail)
	}
	if len(cache.limitCalls) != 1 {
		t.Fatalf("rate limit calls = %d, want 1", len(cache.limitCalls))
	}
	call := cache.limitCalls[0]
	if call.bucket != "signup-start" || call.identity != "192.0.2.10" || call.limit != 10 || call.window != time.Hour {
		t.Fatalf("unexpected rate limit call: %+v", call)
	}
	if cache.createdName != "new-person" || result.Nickname != cache.createdName || result.SignupSessionID == "" {
		t.Fatalf("unexpected signup session: result=%+v created nickname=%q", result, cache.createdName)
	}
}

func TestSendSignupCodeUsesInjectedSenderWithoutDiscordNetworkCall(t *testing.T) {
	cache := &signupCacheStub{
		data:  redisdb.SignupData{Email: "person@example.dev"},
		stage: "password",
	}
	sender := &verificationSenderStub{}
	authService := NewAuthService(nil, cache, sender, security.TokenManager{}, []byte("test-code-key"), 0, 0)

	result, err := authService.SendSignupCode(context.Background(), "signup-session", "192.0.2.10")
	if err != nil {
		t.Fatalf("SendSignupCode returned error: %v", err)
	}
	if result.ExpiresIn != int64(redisdb.CodeTTL.Seconds()) || result.ResendAfter != 60 {
		t.Fatalf("verification result = %+v", result)
	}
	if sender.verificationCalls != 1 || sender.email != cache.data.Email || !regexp.MustCompile(`^[0-9]{6}$`).MatchString(sender.code) {
		t.Fatalf("verification sender received unexpected request: calls=%d email=%q code=%q", sender.verificationCalls, sender.email, sender.code)
	}
	if cache.savedCodeEmail != sender.email || cache.savedCodeHash == "" || cache.savedCodeHash == sender.code {
		t.Fatalf("verification code was not stored as a hash: email=%q hash=%q", cache.savedCodeEmail, cache.savedCodeHash)
	}
	if len(cache.limitCalls) != 2 || cache.limitCalls[0].bucket != "email-send" || cache.limitCalls[1].bucket != "email-send-ip" {
		t.Fatalf("unexpected send rate limit calls: %+v", cache.limitCalls)
	}
}
