package redis

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

func TestOAuthStateRequiresMatchingBrowserAndProvider(t *testing.T) {
	e := testEphemeral(t)
	ctx := context.Background()
	id := uuid.NewString()
	browser := security.TokenHash("browser-a")
	want := OAuthState{Provider: "APPLE", UserID: "account-a", CallbackURL: "https://api.example.test/callback", BrowserBindingHash: browser}
	if err := e.SaveOAuthState(ctx, id, id, want); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = e.Client.Del(ctx, oauthStateKey(id), "oauth:start-ip:"+security.TokenHash(id)).Err()
		_ = e.Client.ZRem(ctx, oauthStateIndex, oauthStateKey(id)).Err()
	})

	if _, err := e.ConsumeOAuthState(ctx, id, "APPLE", security.TokenHash("browser-b")); !errors.Is(err, response.ErrState) {
		t.Fatalf("mismatched browser: %v", err)
	}
	if _, err := e.ConsumeOAuthState(ctx, id, "GOOGLE", browser); !errors.Is(err, response.ErrState) {
		t.Fatalf("mismatched provider: %v", err)
	}
	if got, err := e.ConsumeOAuthState(ctx, id, "APPLE", browser); err != nil || got != want {
		t.Fatalf("matching state: got %+v, %v", got, err)
	}
	if e.Client.ZScore(ctx, oauthStateIndex, oauthStateKey(id)).Err() != goredis.Nil {
		t.Fatal("consumed OAuth state still counts toward the pending limit")
	}
	if _, err := e.ConsumeOAuthState(ctx, id, "APPLE", browser); !errors.Is(err, response.ErrState) {
		t.Fatalf("consumed state: %v", err)
	}
}

func TestOAuthStartLimitDoesNotAllocateState(t *testing.T) {
	e := testEphemeral(t)
	ctx := context.Background()
	requestIP := uuid.NewString()
	id := uuid.NewString()
	rateKey := "oauth:start-ip:" + security.TokenHash(requestIP)
	if err := e.Client.Set(ctx, rateKey, oauthStartsPerIP, oauthStartWindow).Err(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = e.Client.Del(ctx, rateKey, oauthStateKey(id)).Err()
		_ = e.Client.ZRem(ctx, oauthStateIndex, oauthStateKey(id)).Err()
	})
	err := e.SaveOAuthState(ctx, id, requestIP, OAuthState{Provider: "GOOGLE", BrowserBindingHash: "test-binding"})
	if !errors.Is(err, response.ErrRateLimit) {
		t.Fatalf("start after reaching the IP limit = %v", err)
	}
	if n := e.Client.Exists(ctx, oauthStateKey(id)).Val(); n != 0 {
		t.Fatal("a limited request allocated an OAuth state")
	}
}

func TestOAuthPendingLimitAllowsReplacementAfterConsumption(t *testing.T) {
	e := testEphemeral(t)
	ctx := context.Background()
	prefix := "test:oauth:" + uuid.NewString()
	index := prefix + ":index"
	rateKey := prefix + ":rate"
	first, second := prefix+":first", prefix+":second"
	t.Cleanup(func() { _ = e.Client.Del(ctx, index, rateKey, first, second).Err() })
	save := func(key string) int {
		t.Helper()
		state := `{"provider":"APPLE","browserBindingHash":"test"}`
		n, err := saveOAuthState.Run(ctx, e.Client, []string{key, index, rateKey}, state,
			OAuthStateTTL.Milliseconds(), oauthStartsPerIP, oauthStartWindow.Milliseconds(), 1).Int()
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if save(first) != 1 || save(second) != 0 {
		t.Fatal("pending limit did not reject the second state")
	}
	if _, err := consumeOAuthState.Run(ctx, e.Client, []string{first, index}, "APPLE", "test").Text(); err != nil {
		t.Fatal(err)
	}
	if save(second) != 1 {
		t.Fatal("consuming a valid state did not make room for another")
	}
}

func TestOAuthSignupUpdatePreservesOriginalExpiryAndCannotRecreateState(t *testing.T) {
	e := testEphemeral(t)
	ctx := t.Context()
	id := uuid.NewString()
	pending := OAuthSignup{Provider: "GOOGLE", BrowserBindingHash: "test-binding-hash"}
	if err := e.SaveOAuthSignup(ctx, id, pending); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.DeleteOAuthSignup(context.Background(), id) })
	if err := e.Client.PExpire(ctx, oauthSignupKey(id), time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	pending.Email = "test@example.test"
	if err := e.UpdateOAuthSignup(ctx, id, pending); err != nil {
		t.Fatal(err)
	}
	if ttl := e.Client.PTTL(ctx, oauthSignupKey(id)).Val(); ttl <= 0 || ttl > time.Minute {
		t.Fatalf("signup deadline changed: %v", ttl)
	}
	if err := e.DeleteOAuthSignup(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := e.UpdateOAuthSignup(ctx, id, pending); !errors.Is(err, response.ErrState) {
		t.Fatalf("missing signup state was not rejected: %v", err)
	}
}
