package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

func (r *PostgresAuthRepository) UserByOAuth(ctx context.Context, provider, providerUserID string) (model.User, error) {
	var current model.User
	err := r.Pool.QueryRow(ctx, `SELECT u.id,u.email,u.username,u.nickname,COALESCE(u.avatar_url,''),u.display_theme,
		COALESCE(u.password_hash,''),u.password_version,u.email_verified,u.role,u.status,u.created_at
		FROM oauth_accounts oa JOIN users u ON u.id=oa.user_id WHERE oa.provider=$1 AND oa.provider_user_id=$2`, provider, providerUserID).
		Scan(&current.ID, &current.Email, &current.Username, &current.Nickname, &current.AvatarURL, &current.DisplayTheme,
			&current.PasswordHash, &current.PasswordVersion, &current.EmailVerified, &current.Role, &current.Status, &current.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.User{}, model.ErrUnauthorized
	}
	return current, err
}

func (r *PostgresAuthRepository) LinkOAuthAccount(ctx context.Context, link model.OAuthLinkAuthorization, provider, providerUserID string) error {
	if link.UserID == "" || link.SessionID == "" || link.PasswordVersion < 1 {
		return model.ErrUnauthorized
	}
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// 연결과 비밀번호 재설정·로그아웃은 같은 사용자 행을 잠급니다.
	_, version, err := lockSessionUser(ctx, tx, link.UserID)
	if err != nil {
		return err
	}
	if version != link.PasswordVersion {
		return model.ErrUnauthorized
	}
	var active bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM refresh_tokens
		WHERE user_id=$1 AND family_id=$2 AND revoked_at IS NULL AND expires_at>clock_timestamp())`,
		link.UserID, link.SessionID).Scan(&active)
	if err != nil {
		return err
	}
	if !active {
		return model.ErrUnauthorized
	}
	tag, err := tx.Exec(ctx, `INSERT INTO oauth_accounts(provider,provider_user_id,user_id) VALUES($1,$2,$3)
		ON CONFLICT(provider,provider_user_id) DO UPDATE SET user_id=EXCLUDED.user_id
		WHERE oauth_accounts.user_id=EXCLUDED.user_id`, provider, providerUserID, link.UserID)
	if err != nil {
		if isUniqueViolation(err) {
			return model.ErrConflict
		}
		return err
	}
	if tag.RowsAffected() != 1 {
		return model.ErrConflict
	}
	return tx.Commit(ctx)
}

func (r *PostgresAuthRepository) CreateOAuthUserWithTerms(ctx context.Context, provider, providerUserID, email, nickname, avatarURL string, consents []model.Consent) (model.User, error) {
	terms, accepted, err := r.validateConsents(ctx, consents)
	if err != nil {
		return model.User{}, err
	}
	for attempt := 1; attempt <= 1000; attempt++ {
		tx, err := r.Pool.Begin(ctx)
		if err != nil {
			return model.User{}, err
		}

		var exists bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM oauth_accounts WHERE provider=$1 AND provider_user_id=$2)`, provider, providerUserID).Scan(&exists); err != nil {
			_ = tx.Rollback(ctx)
			return model.User{}, err
		}
		if exists {
			_ = tx.Rollback(ctx)
			return model.User{}, model.ErrOAuthAlreadyLinked
		}
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE email=$1)`, email).Scan(&exists); err != nil {
			_ = tx.Rollback(ctx)
			return model.User{}, err
		}
		if exists {
			_ = tx.Rollback(ctx)
			return model.User{}, model.ErrOAuthEmailInUse
		}

		id := uuid.NewString()
		candidate := security.NicknameCandidate(nickname, attempt)
		var current model.User
		err = tx.QueryRow(ctx, `INSERT INTO users(id,email,username,nickname,email_verified,avatar_url,role,status)
			VALUES($1,$2,$3,$3,true,NULLIF($4,''),'USER','ACTIVE') ON CONFLICT DO NOTHING
			RETURNING id,email,username,nickname,COALESCE(avatar_url,''),display_theme,COALESCE(password_hash,''),password_version,email_verified,role,status,created_at`,
			id, email, candidate, avatarURL).
			Scan(&current.ID, &current.Email, &current.Username, &current.Nickname, &current.AvatarURL, &current.DisplayTheme,
				&current.PasswordHash, &current.PasswordVersion, &current.EmailVerified, &current.Role, &current.Status, &current.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			_ = tx.Rollback(ctx)
			continue
		}
		if err != nil {
			_ = tx.Rollback(ctx)
			if isUniqueViolation(err) {
				continue
			}
			return model.User{}, err
		}

		if err = insertUserTerms(ctx, tx, current.ID, terms, accepted); err != nil {
			_ = tx.Rollback(ctx)
			return model.User{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO oauth_accounts(provider,provider_user_id,user_id) VALUES($1,$2,$3)`, provider, providerUserID, current.ID); err != nil {
			_ = tx.Rollback(ctx)
			if isUniqueViolation(err) {
				return model.User{}, model.ErrConflict
			}
			return model.User{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			if isUniqueViolation(err) {
				return model.User{}, model.ErrConflict
			}
			return model.User{}, err
		}
		return current, nil
	}
	return model.User{}, model.ErrConflict
}

func (r *PostgresAuthRepository) validateConsents(ctx context.Context, consents []model.Consent) ([]model.Term, map[string]bool, error) {
	terms, err := r.termRequirements(ctx)
	if err != nil {
		return nil, nil, err
	}
	accepted := make(map[string]bool, len(consents))
	for _, consent := range consents {
		if _, exists := accepted[consent.TermID]; exists {
			return nil, nil, model.ErrInvalid
		}
		accepted[consent.TermID] = consent.Accepted
	}
	validIDs := make(map[string]struct{}, len(terms))
	for _, term := range terms {
		validIDs[term.ID] = struct{}{}
		if term.Required && !accepted[term.ID] {
			return nil, nil, model.ErrTerms
		}
	}
	for _, consent := range consents {
		if _, exists := validIDs[consent.TermID]; !exists {
			return nil, nil, model.ErrInvalid
		}
	}
	return terms, accepted, nil
}
