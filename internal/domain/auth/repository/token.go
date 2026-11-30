package repository

import (
	"context"
	"crypto/subtle"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

// # Refresh Token 저장 기능
func (r *PostgresAuthRepository) InsertRefresh(ctx context.Context, userID, familyID, raw string, expires time.Time, expectedVersion int64) error {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, version, err := lockSessionUser(ctx, tx, userID)
	if err != nil {
		return err
	}
	if version != expectedVersion {
		return model.ErrUnauthorized
	}
	if _, err := tx.Exec(ctx, `INSERT INTO refresh_tokens(id,user_id,family_id,token_hash,expires_at) VALUES($1,$2,$3,$4,$5)`, uuid.NewString(), userID, familyID, security.TokenHash(raw), expires); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// 세션 발급과 갱신은 비밀번호 변경과 같은 순서로 사용자 행을 먼저 잠급니다.
func lockSessionUser(ctx context.Context, tx pgx.Tx, userID string) (role string, version int64, err error) {
	var status string
	err = tx.QueryRow(ctx, `SELECT role,status,password_version FROM users WHERE id=$1 FOR UPDATE`, userID).Scan(&role, &status, &version)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && status != "ACTIVE" {
		return "", 0, model.ErrUnauthorized
	}
	return role, version, err
}

// # 로그인 세션 폐기 기능
func (r *PostgresAuthRepository) RevokeSession(ctx context.Context, raw string) error {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var userID, familyID string
	err = tx.QueryRow(ctx, `SELECT user_id,family_id FROM refresh_tokens WHERE token_hash=$1`, security.TokenHash(raw)).Scan(&userID, &familyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// 새 토큰 발급·회전과 같은 사용자 행을 먼저 잠그므로 순서가 바뀌어도 한 세션이 통째로 끝납니다.
	if _, err := tx.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at=clock_timestamp()
		WHERE user_id=$1 AND family_id=$2 AND revoked_at IS NULL`, userID, familyID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// # 사용자의 전체 Refresh Token 폐기 기능
func (r *PostgresAuthRepository) RevokeAllTokens(ctx context.Context, userID string) error {
	_, err := r.Pool.Exec(ctx, `UPDATE refresh_tokens SET revoked_at=COALESCE(revoked_at,now()) WHERE user_id=$1 AND revoked_at IS NULL`, userID)
	return err
}

// # Refresh Token 회전 기능
func (r *PostgresAuthRepository) RotateRefresh(ctx context.Context, raw string, tokenManager security.TokenManager, refreshTTL time.Duration) (model.Tokens, error) {
	// FOR UPDATE가 같은 토큰을 동시에 재발급하는 요청을 직렬화합니다.
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return model.Tokens{}, err
	}
	defer tx.Rollback(ctx)

	tokenHash := security.TokenHash(raw)
	var userID string
	err = tx.QueryRow(ctx, `SELECT user_id FROM refresh_tokens WHERE token_hash=$1`, tokenHash).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Tokens{}, model.ErrUnauthorized
	}
	if err != nil {
		return model.Tokens{}, err
	}
	role, passwordVersion, err := lockSessionUser(ctx, tx, userID)
	if err != nil {
		return model.Tokens{}, err
	}
	var id, familyID, storedHash string
	var expires, revoked *time.Time
	err = tx.QueryRow(ctx, `SELECT id,family_id,token_hash,expires_at,revoked_at FROM refresh_tokens WHERE token_hash=$1 AND user_id=$2 FOR UPDATE`, tokenHash, userID).
		Scan(&id, &familyID, &storedHash, &expires, &revoked)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.Tokens{}, model.ErrUnauthorized
	}
	if err != nil {
		return model.Tokens{}, err
	}
	if subtle.ConstantTimeCompare([]byte(storedHash), []byte(tokenHash)) != 1 || expires.Before(time.Now()) || revoked != nil {
		// 만료되었거나 이미 폐기된 토큰이 제출되면 family 전체를 폐기해
		// 같은 세션의 다른 Refresh Token도 함께 무효화합니다. 이 거부 경로에서는 폐기 UPDATE를
		// 보존해야 하므로 일반적인 defer Rollback 전에 명시적으로 커밋합니다.
		_, _ = tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at=COALESCE(revoked_at,now()) WHERE family_id=$1`, familyID)
		_ = tx.Commit(ctx)
		return model.Tokens{}, model.ErrUnauthorized
	}
	if _, err = tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at=now() WHERE id=$1`, id); err != nil {
		return model.Tokens{}, err
	}

	newRaw, err := security.RandomToken()
	if err != nil {
		return model.Tokens{}, err
	}
	newExpires := time.Now().Add(refreshTTL)
	// DB에는 새 원문이 아니라 해시만 넣고, 원문은 commit 뒤 handler에 반환합니다.
	if _, err = tx.Exec(ctx, `INSERT INTO refresh_tokens(id,user_id,family_id,token_hash,expires_at) VALUES($1,$2,$3,$4,$5)`, uuid.NewString(), userID, familyID, security.TokenHash(newRaw), newExpires); err != nil {
		return model.Tokens{}, err
	}
	access, err := tokenManager.Issue(userID, familyID, role, passwordVersion)
	if err != nil {
		return model.Tokens{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return model.Tokens{}, err
	}
	return model.Tokens{AccessToken: access, TokenType: "Bearer", ExpiresIn: int64(tokenManager.TTL.Seconds()), RefreshToken: newRaw, RefreshExpiresAt: newExpires}, nil
}

// # 저장된 비밀번호 변경 기능
func (r *PostgresAuthRepository) ResetPassword(ctx context.Context, userID, passwordHash string, expectedVersion int64) error {
	// 비밀번호 변경과 기존 refresh token 폐기를 같은 트랜잭션으로 묶어,
	// 변경은 되었지만 이전 세션이 살아남는 중간 상태를 방지합니다.
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE users SET password_hash=$1,password_version=password_version+1,updated_at=now() WHERE id=$2 AND password_version=$3`, passwordHash, userID, expectedVersion)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return model.ErrUnauthorized
	}
	if _, err = tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at=COALESCE(revoked_at,now()) WHERE user_id=$1 AND revoked_at IS NULL`, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (r *PostgresAuthRepository) ChangePassword(ctx context.Context, userID, expectedHash string, expectedVersion int64, passwordHash string) error {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE users SET password_hash=$1,password_version=password_version+1,updated_at=now()
		WHERE id=$2 AND password_hash=$3 AND password_version=$4`, passwordHash, userID, expectedHash, expectedVersion)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return model.ErrUnauthorized
	}
	if _, err = tx.Exec(ctx, `UPDATE refresh_tokens SET revoked_at=COALESCE(revoked_at,now()) WHERE user_id=$1 AND revoked_at IS NULL`, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
