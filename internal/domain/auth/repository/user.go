package repository

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

// # 로그인 정보로 사용자 조회 기능
func (r *PostgresAuthRepository) UserByLogin(ctx context.Context, login string) (model.User, error) {
	var current model.User
	err := r.Pool.QueryRow(ctx, `SELECT id,email,username,nickname,COALESCE(avatar_url,''),display_theme,COALESCE(password_hash,''),password_version,email_verified,role,status,created_at FROM users WHERE email=$1 OR username=$1`, login).
		Scan(&current.ID, &current.Email, &current.Username, &current.Nickname, &current.AvatarURL, &current.DisplayTheme, &current.PasswordHash, &current.PasswordVersion, &current.EmailVerified, &current.Role, &current.Status, &current.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return current, model.ErrUnauthorized
	}
	return current, err
}

// # 이메일로 사용자 조회 기능
func (r *PostgresAuthRepository) UserByEmail(ctx context.Context, email string) (model.User, error) {
	var current model.User
	err := r.Pool.QueryRow(ctx, `SELECT id,email,username,nickname,COALESCE(avatar_url,''),display_theme,COALESCE(password_hash,''),password_version,email_verified,role,status,created_at FROM users WHERE email=$1`, email).
		Scan(&current.ID, &current.Email, &current.Username, &current.Nickname, &current.AvatarURL, &current.DisplayTheme, &current.PasswordHash, &current.PasswordVersion, &current.EmailVerified, &current.Role, &current.Status, &current.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return current, model.ErrUnauthorized
	}
	return current, err
}

// # ID로 사용자 조회 기능
func (r *PostgresAuthRepository) UserByID(ctx context.Context, id string) (model.User, error) {
	var current model.User
	err := r.Pool.QueryRow(ctx, `SELECT id,email,username,nickname,COALESCE(avatar_url,''),display_theme,COALESCE(password_hash,''),password_version,email_verified,role,status,created_at FROM users WHERE id=$1`, id).
		Scan(&current.ID, &current.Email, &current.Username, &current.Nickname, &current.AvatarURL, &current.DisplayTheme, &current.PasswordHash, &current.PasswordVersion, &current.EmailVerified, &current.Role, &current.Status, &current.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return current, model.ErrUnauthorized
	}
	return current, err
}

// # 사용자 닉네임 저장 기능
func (r *PostgresAuthRepository) UpdateNickname(ctx context.Context, userID, nickname string) (model.User, error) {
	var current model.User
	err := r.Pool.QueryRow(ctx, `UPDATE users SET nickname=$1,updated_at=now() WHERE id=$2 AND status='ACTIVE' RETURNING id,email,username,nickname,COALESCE(avatar_url,''),display_theme,COALESCE(password_hash,''),password_version,email_verified,role,status,created_at`, nickname, userID).
		Scan(&current.ID, &current.Email, &current.Username, &current.Nickname, &current.AvatarURL, &current.DisplayTheme, &current.PasswordHash, &current.PasswordVersion, &current.EmailVerified, &current.Role, &current.Status, &current.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.User{}, model.ErrUnauthorized
	}
	if isUniqueViolation(err) {
		return model.User{}, model.ErrConflict
	}
	return current, err
}

// # 프로필과 화면 설정 저장 기능
func (r *PostgresAuthRepository) UpdateProfile(ctx context.Context, userID, nickname, avatarURL string) (model.User, error) {
	var current model.User
	err := r.Pool.QueryRow(ctx, `UPDATE users SET nickname=$1,avatar_url=NULLIF($2,''),updated_at=now() WHERE id=$3 AND status='ACTIVE'
		RETURNING id,email,username,nickname,COALESCE(avatar_url,''),display_theme,COALESCE(password_hash,''),password_version,email_verified,role,status,created_at`, nickname, avatarURL, userID).
		Scan(&current.ID, &current.Email, &current.Username, &current.Nickname, &current.AvatarURL, &current.DisplayTheme, &current.PasswordHash, &current.PasswordVersion, &current.EmailVerified, &current.Role, &current.Status, &current.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.User{}, model.ErrUnauthorized
	}
	if isUniqueViolation(err) {
		return model.User{}, model.ErrConflict
	}
	return current, err
}

// # 화면 테마 저장 기능
func (r *PostgresAuthRepository) UpdateDisplayTheme(ctx context.Context, userID, displayTheme string) (model.User, error) {
	var current model.User
	err := r.Pool.QueryRow(ctx, `UPDATE users SET display_theme=$1,updated_at=now() WHERE id=$2 AND status='ACTIVE'
		RETURNING id,email,username,nickname,COALESCE(avatar_url,''),display_theme,COALESCE(password_hash,''),password_version,email_verified,role,status,created_at`, displayTheme, userID).
		Scan(&current.ID, &current.Email, &current.Username, &current.Nickname, &current.AvatarURL, &current.DisplayTheme, &current.PasswordHash, &current.PasswordVersion, &current.EmailVerified, &current.Role, &current.Status, &current.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return model.User{}, model.ErrUnauthorized
	}
	return current, err
}

func (r *PostgresAuthRepository) WithdrawAccount(ctx context.Context, userID, sessionID string, passwordVersion int64) error {
	if userID == "" || sessionID == "" || passwordVersion < 1 {
		return model.ErrUnauthorized
	}

	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	// 세션 갱신·로그아웃과 사용자 행을 기준으로 직렬화합니다. 팀 관련 FK 조회는 허용합니다.
	var email string
	var version int64
	err = tx.QueryRow(ctx, `SELECT email,password_version FROM users
		WHERE id=$1 AND status='ACTIVE' FOR NO KEY UPDATE`, userID).Scan(&email, &version)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.ErrUnauthorized
		}
		return err
	}
	if version != passwordVersion {
		return model.ErrUnauthorized
	}
	var activeSession bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM refresh_tokens
		WHERE user_id=$1 AND family_id=$2 AND revoked_at IS NULL AND expires_at>clock_timestamp())`,
		userID, sessionID).Scan(&activeSession); err != nil {
		return err
	}
	if !activeSession {
		return model.ErrUnauthorized
	}

	// 동시 가입 승인과 역할 변경이 끝난 뒤 현재 멤버십을 정리합니다.
	if _, err = tx.Exec(ctx, `DELETE FROM team_join_requests WHERE user_id=$1`, userID); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `WITH removed AS (
		DELETE FROM team_members WHERE user_id=$1 RETURNING team_id,role
	) SELECT team_id::text FROM removed WHERE role='LEADER'`, userID)
	if err != nil {
		return err
	}
	ledTeams, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	if len(ledTeams) > 0 {
		// 초대 수락과 잠금을 공유합니다. 먼저 수락된 초대의 멤버십은 다음 조회에서 확인합니다.
		if _, err = tx.Exec(ctx, `DELETE FROM team_invitations
			WHERE team_id=ANY($1::uuid[]) AND accepted_at IS NULL`, ledTeams); err != nil {
			return err
		}
		var membersRemain bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM team_members
			WHERE team_id=ANY($1::uuid[]))`, ledTeams).Scan(&membersRemain); err != nil {
			return err
		}
		if membersRemain {
			return model.ErrTeamLeadership
		}
	}

	for _, query := range []string{
		`DELETE FROM project_permissions WHERE user_id=$1`,
		`DELETE FROM project_access_requests WHERE user_id=$1`,
		`DELETE FROM project_delete_requests WHERE requested_by=$1`,
		`DELETE FROM oauth_accounts WHERE user_id=$1`,
		`DELETE FROM refresh_tokens WHERE user_id=$1`,
		`DELETE FROM user_terms WHERE user_id=$1`,
	} {
		if _, err = tx.Exec(ctx, query, userID); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `DELETE FROM team_invitations WHERE email=$1`, email); err != nil {
		return err
	}

	// 팀 자료의 작성자 ID를 보존합니다. 대체 이름에 쓰는 @는 일반 닉네임에서 금지됩니다.
	alias := "withdrawn@" + userID
	if _, err = tx.Exec(ctx, `UPDATE users SET email=$2,username=$3,nickname=$3,
		avatar_url=NULL,password_hash=NULL,password_version=password_version+1,email_verified=false,
		display_theme='SYSTEM',role='USER',status='BLOCKED',updated_at=now() WHERE id=$1`,
		userID, userID+"@withdrawn.invalid", alias); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// # 이메일 중복 확인 기능
func (r *PostgresAuthRepository) EmailExists(ctx context.Context, email string) (bool, error) {
	var exists bool
	err := r.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE email=$1)`, email).Scan(&exists)
	return exists, err
}

// # 약관 동의와 함께 사용자 생성 기능
func (r *PostgresAuthRepository) CreateUserWithTerms(ctx context.Context, signup model.Signup, consents []model.Consent) (model.User, error) {
	terms, accepted, err := r.validateConsents(ctx, consents)
	if err != nil {
		return model.User{}, err
	}

	// 닉네임과 로그인 아이디를 원자적으로 삽입해 동시 가입에서도 suffix 충돌을 방지합니다.
	// INSERT ... ON CONFLICT DO NOTHING 후 다음 suffix를 시도하므로 애플리케이션
	// 조회 후 삽입하는 경쟁 조건을 피할 수 있습니다.
	// 이메일은 앞선 중복 검사 뒤 다른 요청에서 선점될 수도 있으므로 DB 안에서도 확인합니다.
	// 닉네임 중복은 시도마다 suffix를 늘립니다. 유한 횟수로 제한해 이상한 DB 상태에서
	// 무한 반복하지 않고, 실제 충돌 해결은 UNIQUE 제약이 원자적으로 보장하게 합니다.
	for attempt := 1; attempt <= 1000; attempt++ {
		tx, err := r.Pool.Begin(ctx)
		if err != nil {
			return model.User{}, err
		}

		var emailExists bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE email=$1)`, signup.Email).Scan(&emailExists); err != nil {
			_ = tx.Rollback(ctx)
			return model.User{}, err
		}
		if emailExists {
			_ = tx.Rollback(ctx)
			return model.User{}, model.ErrConflict
		}

		id := uuid.NewString()
		candidate := security.NicknameCandidate(signup.Nickname, attempt)
		var current model.User
		// 고정 아이디와 닉네임은 동일한 candidate로 시작합니다. 어느 쪽이 이미 쓰였다면
		// INSERT가 행을 만들지 않으므로 다음 suffix를 시도합니다.
		err = tx.QueryRow(ctx, `INSERT INTO users(id,email,username,nickname,password_hash,email_verified,role,status) VALUES($1,$2,$3,$4,$5,true,'USER','ACTIVE') ON CONFLICT DO NOTHING RETURNING id,email,username,nickname,COALESCE(avatar_url,''),display_theme,password_hash,password_version,email_verified,role,status,created_at`, id, signup.Email, candidate, candidate, signup.PasswordHash).
			Scan(&current.ID, &current.Email, &current.Username, &current.Nickname, &current.AvatarURL, &current.DisplayTheme, &current.PasswordHash, &current.PasswordVersion, &current.EmailVerified, &current.Role, &current.Status, &current.CreatedAt)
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

		// 사용자와 모든 현재 약관의 선택 상태를 같은 트랜잭션에서 기록합니다.
		// 하나라도 저장에 실패하면 회원 행도 rollback되어 동의 없는 계정이 남지 않습니다.
		if err = insertUserTerms(ctx, tx, current.ID, terms, accepted); err != nil {
			_ = tx.Rollback(ctx)
			return model.User{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			if isUniqueViolation(err) {
				continue
			}
			return model.User{}, err
		}
		return current, nil
	}
	return model.User{}, model.ErrConflict
}
