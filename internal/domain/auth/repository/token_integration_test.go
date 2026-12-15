package repository

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/service"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/migrations"
)

func TestOAuthConflictsDoNotLinkAnAccount(t *testing.T) {
	ctx, repo, id := sessionRepositoryFixture(t)
	terms, err := repo.Terms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var consents []model.Consent
	for _, term := range terms {
		consents = append(consents, model.Consent{TermID: term.ID, Accepted: term.Required})
	}
	subject := uuid.NewString()
	signup := func() error {
		_, err := repo.CreateOAuthUserWithTerms(ctx, "GOOGLE", subject, id+"@example.test", "another-name", "", consents)
		return err
	}
	if err := signup(); !errors.Is(err, model.ErrOAuthEmailInUse) || !errors.Is(err, model.ErrConflict) {
		t.Fatalf("email conflict: %v", err)
	}
	if _, err := repo.UserByOAuth(ctx, "GOOGLE", subject); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatal("이메일 중복만으로 소셜 계정이 연결됨")
	}
	if _, err := repo.Pool.Exec(ctx, "INSERT INTO oauth_accounts(provider,provider_user_id,user_id) VALUES('GOOGLE',$1,$2)", subject, id); err != nil {
		t.Fatal(err)
	}
	if err := signup(); !errors.Is(err, model.ErrOAuthAlreadyLinked) {
		t.Fatalf("linked: %v", err)
	}
}

func sessionRepositoryFixture(t *testing.T) (context.Context, *PostgresAuthRepository, string) {
	t.Helper()
	databaseURL := os.Getenv("SCENESPECT_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SCENESPECT_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	if err := migrations.Up(ctx, databaseURL); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	id := uuid.NewString()
	if _, err := pool.Exec(ctx, "INSERT INTO users(id,email,username,nickname) VALUES($1,$2,$3,$3)", id, id+"@example.test", id); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM users WHERE id=$1", id) })
	return ctx, NewPostgresAuthRepository(pool), id
}

func TestPasswordResetInvalidatesAccessAndRejectsStaleSessionIssue(t *testing.T) {
	ctx, repo, id := sessionRepositoryFixture(t)
	manager := security.TokenManager{Key: []byte("test-key-for-session-version-check"), Issuer: "test", Audience: "test", TTL: time.Minute}
	auth := service.NewAuthService(repo, nil, nil, manager, nil, 0, time.Hour)
	oldUser, err := repo.UserByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	family := uuid.NewString()
	oldRefresh, err := security.RandomToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertRefresh(ctx, id, family, oldRefresh, time.Now().Add(time.Hour), oldUser.PasswordVersion); err != nil {
		t.Fatal(err)
	}
	oldAccess, err := manager.Issue(id, family, oldUser.Role, oldUser.PasswordVersion)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Authenticate(ctx, oldAccess); err != nil {
		t.Fatalf("existing version before reset: %v", err)
	}
	if err := repo.ResetPassword(ctx, id, "replacement-hash", oldUser.PasswordVersion); err != nil {
		t.Fatal(err)
	}
	if err := repo.InsertRefresh(ctx, id, uuid.NewString(), "test-stale-issue", time.Now().Add(time.Hour), oldUser.PasswordVersion); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("session issued for obsolete credential version: %v", err)
	}
	if _, err := auth.Authenticate(ctx, oldAccess); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("old access after reset: %v", err)
	}
	if _, err := auth.Refresh(ctx, oldRefresh); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("old refresh after reset: %v", err)
	}
	newVersion := oldUser.PasswordVersion + 1
	if err := repo.InsertRefresh(ctx, id, uuid.NewString(), "test-current-issue", time.Now().Add(time.Hour), newVersion); err != nil {
		t.Fatal(err)
	}
	fresh, err := auth.Refresh(ctx, "test-current-issue")
	if err != nil {
		t.Fatal(err)
	}
	if user, err := auth.Authenticate(ctx, fresh.AccessToken); err != nil || user.PasswordVersion != newVersion {
		t.Fatalf("access reissued for current version: %+v, %v", user, err)
	}
}

func TestLogoutRevokesRotatedSessionAndPreservesOtherSession(t *testing.T) {
	ctx, repo, id := sessionRepositoryFixture(t)
	manager := security.TokenManager{Key: []byte("test-key-for-session-logout"), Issuer: "test", Audience: "test", TTL: time.Minute}
	auth := service.NewAuthService(repo, nil, nil, manager, nil, 0, time.Hour)
	user, err := repo.UserByID(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	current, other := uuid.NewString(), uuid.NewString()
	for _, raw := range []string{current, other} {
		if err := repo.InsertRefresh(ctx, id, uuid.NewString(), raw, time.Now().Add(time.Hour), user.PasswordVersion); err != nil {
			t.Fatal(err)
		}
	}
	rotated, err := auth.Refresh(ctx, current)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.Logout(ctx, current); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Refresh(ctx, rotated.RefreshToken); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("rotated token after logout: %v", err)
	}
	if _, err := auth.Refresh(ctx, other); err != nil {
		t.Fatalf("unrelated session was affected: %v", err)
	}
}
