package repository

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
)

func TestOAuthLinkRequiresOriginalActiveSession(t *testing.T) {
	for _, tt := range []struct {
		name       string
		endSession func(t *testing.T, repo *PostgresAuthRepository, info model.OAuthLinkAuthorization, raw string)
	}{
		{name: "active"},
		{name: "logged out", endSession: revokeLinkSession},
		{name: "password reset", endSession: resetLinkSessionPassword},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, repo, id := sessionRepositoryFixture(t)
			user, err := repo.UserByID(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			info := model.OAuthLinkAuthorization{UserID: id, SessionID: uuid.NewString(), PasswordVersion: user.PasswordVersion}
			raw := uuid.NewString()
			if err := repo.InsertRefresh(ctx, id, info.SessionID, raw, time.Now().Add(time.Hour), info.PasswordVersion); err != nil {
				t.Fatal(err)
			}
			identity := uuid.NewString()
			if tt.endSession != nil {
				tt.endSession(t, repo, info, raw)
			}
			err = repo.LinkOAuthAccount(ctx, info, "GOOGLE", identity)
			if tt.endSession != nil {
				if !errors.Is(err, model.ErrUnauthorized) {
					t.Fatalf("closed session accepted for linking: %v", err)
				}
				if _, err := repo.UserByOAuth(ctx, "GOOGLE", identity); !errors.Is(err, model.ErrUnauthorized) {
					t.Fatalf("closed session stored a provider link: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if linked, err := repo.UserByOAuth(ctx, "GOOGLE", identity); err != nil || linked.ID != id {
				t.Fatalf("active session did not link: %v", err)
			}
		})
	}
}

func revokeLinkSession(t *testing.T, repo *PostgresAuthRepository, _ model.OAuthLinkAuthorization, raw string) {
	t.Helper()
	if err := repo.RevokeSession(t.Context(), raw); err != nil {
		t.Fatal(err)
	}
}

func resetLinkSessionPassword(t *testing.T, repo *PostgresAuthRepository, info model.OAuthLinkAuthorization, _ string) {
	t.Helper()
	if err := repo.ResetPassword(t.Context(), info.UserID, "test-replacement", info.PasswordVersion); err != nil {
		t.Fatal(err)
	}
}
