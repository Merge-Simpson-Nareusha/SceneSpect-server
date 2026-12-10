package repository

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/service"
	projectrepo "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/repository"
	teammodel "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/model"
	teamrepo "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/repository"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

func TestAccountWithdrawalPreservesTeamAssetsAndInvalidatesSessions(t *testing.T) {
	ctx, repo, userID := sessionRepositoryFixture(t)
	manager := security.TokenManager{Key: []byte("test-key-for-account-withdrawal"), Issuer: "test", Audience: "test", TTL: time.Minute}
	auth := service.NewAuthService(repo, nil, nil, manager, nil, 0, time.Hour)
	teams := teamrepo.NewPostgresRepository(repo.Pool)
	projects := projectrepo.NewPostgresRepository(repo.Pool)
	originalEmail := userID + "@example.test"
	otherID := uuid.NewString()
	if _, err := repo.Pool.Exec(ctx, `INSERT INTO users(id,email,username,nickname) VALUES($1,$2,$3,$3)`,
		otherID, otherID+"@example.test", otherID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = repo.Pool.Exec(ctx, "DELETE FROM users WHERE id=$1", otherID) })

	team, err := teams.Create(ctx, userID, "departing-member", uuid.NewString()[:8], teammodel.CreateTeam{Name: "withdrawal-" + userID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = repo.Pool.Exec(ctx, "DELETE FROM teams WHERE id=$1", team.ID) })
	projectID, versionID := uuid.NewString(), uuid.NewString()
	fixtures := []struct {
		query string
		args  []any
	}{
		{`UPDATE users SET password_hash='old-hash',avatar_url='/media/avatar.jpg',email_verified=true WHERE id=$1`, []any{userID}},
		{`INSERT INTO team_members(team_id,user_id,nickname,role) VALUES($1,$2,'remaining-member','MEMBER')`, []any{team.ID, otherID}},
		{`INSERT INTO projects(id,team_id,name,created_by) VALUES($1,$2,'Shared project',$3)`, []any{projectID, team.ID, userID}},
		{`INSERT INTO project_versions(id,project_id,version_number,file_name,video_url,is_current,created_by)
			VALUES($1,$2,1,'clip.mp4','/media/clip.mp4',true,$3)`, []any{versionID, projectID, userID}},
		{`INSERT INTO project_permissions(project_id,user_id,access_level,granted_by) VALUES($1,$2,'EDITOR',$2),($1,$3,'VIEWER',$2)`,
			[]any{projectID, userID, otherID}},
		{`INSERT INTO oauth_accounts(provider,provider_user_id,user_id) VALUES('GOOGLE',$2,$1)`, []any{userID, userID}},
		{`INSERT INTO team_join_requests(id,team_id,user_id,nickname) VALUES(gen_random_uuid(),$1,$2,'old-nickname')`, []any{team.ID, userID}},
		{`INSERT INTO team_invitations(team_id,email,token_hash,invited_by,expires_at) VALUES($1,$2,$3,$4,now()+interval '1 day')`,
			[]any{team.ID, originalEmail, security.TokenHash(uuid.NewString()), otherID}},
	}
	for _, fixture := range fixtures {
		if _, err := repo.Pool.Exec(ctx, fixture.query, fixture.args...); err != nil {
			t.Fatalf("setup %q: %v", fixture.query, err)
		}
	}
	if _, err := projects.RequestDeletion(ctx, userID, projectID, "withdrawal fixture"); err != nil {
		t.Fatal(err)
	}

	newSession := func() (access, refresh string) {
		t.Helper()
		raw, family := uuid.NewString(), uuid.NewString()
		if err := repo.InsertRefresh(ctx, userID, family, raw, time.Now().Add(time.Hour), 1); err != nil {
			t.Fatal(err)
		}
		token, err := manager.Issue(userID, family, "USER", 1)
		if err != nil {
			t.Fatal(err)
		}
		return token, raw
	}

	access, refresh := newSession()
	otherAccess, otherRefresh := newSession()
	loggedOutAccess, loggedOutRefresh := newSession()
	if err := auth.Logout(ctx, loggedOutRefresh); err != nil {
		t.Fatal(err)
	}
	loggedOutUser, err := auth.Authenticate(ctx, loggedOutAccess)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.WithdrawAccount(ctx, loggedOutUser); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("withdrawal from logged out session: %v", err)
	}
	user, err := auth.Authenticate(ctx, access)
	if err != nil {
		t.Fatal(err)
	}
	if err := auth.WithdrawAccount(ctx, user); !errors.Is(err, model.ErrTeamLeadership) {
		t.Fatalf("leader withdrawal: %v", err)
	}
	var stillLeader, joinRequestRetained bool
	if err := repo.Pool.QueryRow(ctx, `SELECT
		EXISTS(SELECT 1 FROM team_members WHERE team_id=$1 AND user_id=$2 AND role='LEADER'),
		EXISTS(SELECT 1 FROM team_join_requests WHERE team_id=$1 AND user_id=$2)`, team.ID, userID).
		Scan(&stillLeader, &joinRequestRetained); err != nil || !stillLeader || !joinRequestRetained {
		t.Fatalf("leader withdrawal rollback: leader=%v join request=%v error=%v", stillLeader, joinRequestRetained, err)
	}
	if err := teams.SetRole(ctx, userID, team.ID, otherID, teammodel.LeaderRole); err != nil {
		t.Fatal(err)
	}
	// 실제 팀 역할 변경 트랜잭션이 커밋되기 전에 탈퇴를 시작합니다.
	promotion, err := repo.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer promotion.Rollback(ctx)
	var promotionPID int
	if err := promotion.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&promotionPID); err != nil {
		t.Fatal(err)
	}
	if _, err := promotion.Exec(ctx, "UPDATE team_members SET role='MEMBER' WHERE team_id=$1 AND user_id=$2", team.ID, otherID); err != nil {
		t.Fatal(err)
	}
	if _, err := promotion.Exec(ctx, "UPDATE team_members SET role='LEADER' WHERE team_id=$1 AND user_id=$2", team.ID, userID); err != nil {
		t.Fatal(err)
	}
	raceCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	withdrawalResult := make(chan error, 1)
	go func() { withdrawalResult <- auth.WithdrawAccount(raceCtx, user) }()
	for {
		var waiting bool
		if err := repo.Pool.QueryRow(raceCtx, `SELECT EXISTS(
			SELECT 1 FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))
		)`, promotionPID).Scan(&waiting); err != nil {
			t.Fatalf("wait for concurrent withdrawal: %v", err)
		}
		if waiting {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := promotion.Commit(raceCtx); err != nil {
		t.Fatal(err)
	}
	if err := <-withdrawalResult; !errors.Is(err, model.ErrTeamLeadership) {
		t.Fatalf("withdrawal during promotion: %v", err)
	}
	if err := teams.SetRole(ctx, userID, team.ID, otherID, teammodel.LeaderRole); err != nil {
		t.Fatal(err)
	}
	if err := auth.WithdrawAccount(ctx, user); err != nil {
		t.Fatal(err)
	}

	withdrawn, err := repo.UserByID(ctx, userID)
	if err != nil || withdrawn.Status != "BLOCKED" || withdrawn.EmailVerified || withdrawn.AvatarURL != "" ||
		withdrawn.PasswordHash != "" || withdrawn.PasswordVersion != 2 || !strings.HasSuffix(withdrawn.Email, "@withdrawn.invalid") {
		t.Fatalf("withdrawn account: %+v, error=%v", withdrawn, err)
	}
	if exists, err := repo.EmailExists(ctx, originalEmail); err != nil || exists {
		t.Fatalf("original email retained: %v, error=%v", exists, err)
	}
	for _, token := range []string{access, otherAccess} {
		if _, err := auth.Authenticate(ctx, token); !errors.Is(err, model.ErrUnauthorized) {
			t.Fatalf("access token after withdrawal: %v", err)
		}
	}
	for _, token := range []string{refresh, otherRefresh} {
		if _, err := auth.Refresh(ctx, token); !errors.Is(err, model.ErrUnauthorized) {
			t.Fatalf("refresh token after withdrawal: %v", err)
		}
	}
	if _, err := repo.UserByOAuth(ctx, "GOOGLE", userID); !errors.Is(err, model.ErrUnauthorized) {
		t.Fatalf("provider connection retained: %v", err)
	}
	if _, err := teams.Create(ctx, userID, "departed", uuid.NewString()[:8], teammodel.CreateTeam{Name: "late-" + userID}); !errors.Is(err, teammodel.ErrNotFound) {
		t.Fatalf("team creation after withdrawal: %v", err)
	}

	var personalRows int
	if err := repo.Pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM team_members WHERE user_id=$1)
		+ (SELECT count(*) FROM team_join_requests WHERE user_id=$1)
		+ (SELECT count(*) FROM project_permissions WHERE user_id=$1)
		+ (SELECT count(*) FROM project_delete_requests WHERE requested_by=$1)
		+ (SELECT count(*) FROM team_invitations WHERE email=$2)`, userID, originalEmail).Scan(&personalRows); err != nil || personalRows != 0 {
		t.Fatalf("personal rows after withdrawal: %d, error=%v", personalRows, err)
	}
	var teamRetained, projectRetained, versionRetained, otherPermissionRetained bool
	if err := repo.Pool.QueryRow(ctx, `SELECT
		EXISTS(SELECT 1 FROM teams WHERE id=$1 AND created_by=$4),
		EXISTS(SELECT 1 FROM projects WHERE id=$2 AND created_by=$4),
		EXISTS(SELECT 1 FROM project_versions WHERE id=$3 AND created_by=$4),
		EXISTS(SELECT 1 FROM project_permissions WHERE project_id=$2 AND user_id=$5 AND granted_by=$4)`,
		team.ID, projectID, versionID, userID, otherID).Scan(&teamRetained, &projectRetained, &versionRetained, &otherPermissionRetained); err != nil ||
		!teamRetained || !projectRetained || !versionRetained || !otherPermissionRetained {
		t.Fatalf("shared assets retained: team=%v project=%v version=%v other grant=%v error=%v",
			teamRetained, projectRetained, versionRetained, otherPermissionRetained, err)
	}
}

func TestAccountWithdrawalAllowsSoleTeamLeader(t *testing.T) {
	ctx, repo, userID := sessionRepositoryFixture(t)
	teams := teamrepo.NewPostgresRepository(repo.Pool)
	team, err := teams.Create(ctx, userID, "sole-leader", uuid.NewString()[:8], teammodel.CreateTeam{Name: "solo-" + userID})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = repo.Pool.Exec(ctx, "DELETE FROM teams WHERE id=$1", team.ID) })

	inviteeID := uuid.NewString()
	inviteeEmail := inviteeID + "@example.test"
	if _, err := repo.Pool.Exec(ctx, `INSERT INTO users(id,email,username,nickname,email_verified)
		VALUES($1,$2,$3,$3,true)`, inviteeID, inviteeEmail, inviteeID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = repo.Pool.Exec(ctx, "DELETE FROM users WHERE id=$1", inviteeID) })
	tokenHash := security.TokenHash(uuid.NewString())
	if _, err := teams.CreateInvitation(ctx, userID, team.ID, inviteeEmail, tokenHash, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	projectID := uuid.NewString()
	if _, err := repo.Pool.Exec(ctx, `INSERT INTO projects(id,team_id,name,created_by)
		VALUES($1,$2,'Solo project',$3)`, projectID, team.ID, userID); err != nil {
		t.Fatal(err)
	}
	sessionID := uuid.NewString()
	if err := repo.InsertRefresh(ctx, userID, sessionID, uuid.NewString(), time.Now().Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}

	if err := repo.WithdrawAccount(ctx, userID, sessionID, 1); err != nil {
		t.Fatalf("sole leader withdrawal: %v", err)
	}
	var projectRetained, noMembers, accountBlocked bool
	if err := repo.Pool.QueryRow(ctx, `SELECT
		EXISTS(SELECT 1 FROM projects WHERE id=$1 AND team_id=$2 AND created_by=$3),
		NOT EXISTS(SELECT 1 FROM team_members WHERE team_id=$2),
		EXISTS(SELECT 1 FROM users WHERE id=$3 AND status='BLOCKED')`, projectID, team.ID, userID).
		Scan(&projectRetained, &noMembers, &accountBlocked); err != nil || !projectRetained || !noMembers || !accountBlocked {
		t.Fatalf("project retained=%v, team empty=%v, account blocked=%v: %v", projectRetained, noMembers, accountBlocked, err)
	}
	if _, err := teams.AcceptInvitation(ctx, inviteeID, tokenHash); !errors.Is(err, teammodel.ErrInvitationExpired) {
		t.Fatalf("invitation after sole leader withdrawal: %v", err)
	}
	if _, err := teams.RequestJoin(ctx, inviteeID, team.JoinCode, "invitee"); !errors.Is(err, teammodel.ErrNotFound) {
		t.Fatalf("join code after sole leader withdrawal: %v", err)
	}
}
