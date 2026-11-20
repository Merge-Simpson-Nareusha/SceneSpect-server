package redis

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

func TestOAuthStateRequiresMatchingBrowserAndProvider(t *testing.T) {
	e := testEphemeral(t)
	ctx := context.Background()
	id := uuid.NewString()
	browser := security.TokenHash("browser-a")
	want := OAuthState{Provider: "APPLE", UserID: "account-a", BrowserBindingHash: browser}
	if err := e.SaveOAuthState(ctx, id, want); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = e.Client.Del(ctx, oauthStateKey(id)).Err() })

	if _, err := e.ConsumeOAuthState(ctx, id, "APPLE", security.TokenHash("browser-b")); !errors.Is(err, response.ErrState) {
		t.Fatalf("mismatched browser: %v", err)
	}
	if _, err := e.ConsumeOAuthState(ctx, id, "GOOGLE", browser); !errors.Is(err, response.ErrState) {
		t.Fatalf("mismatched provider: %v", err)
	}
	if got, err := e.ConsumeOAuthState(ctx, id, "APPLE", browser); err != nil || got != want {
		t.Fatalf("matching state: got %+v, %v", got, err)
	}
	if _, err := e.ConsumeOAuthState(ctx, id, "APPLE", browser); !errors.Is(err, response.ErrState) {
		t.Fatalf("consumed state: %v", err)
	}
}
