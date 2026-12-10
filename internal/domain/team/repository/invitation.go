package repository

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

func (r *PostgresRepository) CreateInvitation(ctx context.Context, actorID, teamID, email, tokenHash string, expiresAt time.Time) (string, error) {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if err := requireManagerTx(ctx, tx, actorID, teamID); err != nil {
		return "", err
	}

	var name string
	var alreadyMember bool
	err = tx.QueryRow(ctx, `SELECT t.name, EXISTS(
		SELECT 1 FROM team_members tm JOIN users u ON u.id=tm.user_id WHERE tm.team_id=t.id AND u.email=$2
	) FROM teams t WHERE t.id=$1`, teamID, email).Scan(&name, &alreadyMember)
	if err != nil {
		return "", normalizeError(err)
	}
	if alreadyMember {
		return "", model.ErrConflict
	}

	tag, err := tx.Exec(ctx, `INSERT INTO team_invitations(team_id,email,token_hash,invited_by,expires_at)
		VALUES($1,$2,$3,$4,$5)
		ON CONFLICT (team_id,email) DO UPDATE SET token_hash=EXCLUDED.token_hash,
			invited_by=EXCLUDED.invited_by, created_at=now(), expires_at=EXCLUDED.expires_at, accepted_at=NULL
		WHERE team_invitations.created_at <= now() - interval '1 minute'`, teamID, email, tokenHash, actorID, expiresAt)
	if err != nil {
		return "", normalizeError(err)
	}
	if tag.RowsAffected() == 0 {
		return "", response.ErrRateLimit
	}
	return name, tx.Commit(ctx)
}

func (r *PostgresRepository) AcceptInvitation(ctx context.Context, userID, tokenHash string) (string, error) {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)

	// 가입 요청과 같은 계정 잠금을 사용해, 즉시 가입과 승인 요청 생성을 직렬화합니다.
	var email, nickname string
	var verified bool
	err = tx.QueryRow(ctx, `SELECT email,nickname,email_verified FROM users WHERE id=$1 AND status='ACTIVE' FOR NO KEY UPDATE`, userID).
		Scan(&email, &nickname, &verified)
	if err != nil {
		return "", normalizeError(err)
	}
	if !verified {
		return "", model.ErrInvitationAccount
	}
	var teamID, invitedEmail string
	var inviterID *string
	var available bool
	err = tx.QueryRow(ctx, `SELECT team_id,email,invited_by,accepted_at IS NULL AND expires_at > clock_timestamp()
		FROM team_invitations WHERE token_hash=$1 FOR UPDATE`, tokenHash).Scan(&teamID, &invitedEmail, &inviterID, &available)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", model.ErrInvitationExpired
	}
	if err != nil {
		return "", err
	}
	if email != invitedEmail {
		return "", model.ErrInvitationAccount
	}
	if !available {
		return "", model.ErrInvitationExpired
	}

	if _, err = tx.Exec(ctx, `UPDATE team_join_requests SET status='ACCEPTED', reviewed_by=$3, reviewed_at=now()
		WHERE team_id=$1 AND user_id=$2 AND status='PENDING'`, teamID, userID, inviterID); err != nil {
		return "", err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO team_members(team_id,user_id,nickname) VALUES($1,$2,$3)
		ON CONFLICT (team_id,user_id) DO NOTHING`, teamID, userID, nickname); err != nil {
		return "", normalizeError(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE team_invitations SET accepted_at=now() WHERE token_hash=$1`, tokenHash); err != nil {
		return "", err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", err
	}
	return teamID, nil
}
