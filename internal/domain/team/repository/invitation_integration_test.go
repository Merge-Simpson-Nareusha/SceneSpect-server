package repository

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/migrations"
)

func TestTeamInvitationAddsOnlyVerifiedRecipientOnce(t *testing.T) {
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

	testSuffix := uuid.NewString()[:8]
	createUser := func(name string, verified bool) (string, string) {
		t.Helper()
		id := uuid.NewString()
		name += "-" + testSuffix
		email := name + "@example.test"
		if _, err := pool.Exec(ctx, `INSERT INTO users(id,email,username,nickname,email_verified) VALUES($1,$2,$3,$3,$4)`, id, email, name, verified); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := pool.Exec(ctx, "DELETE FROM users WHERE id=$1", id); err != nil {
				t.Error(err)
			}
		})
		return id, email
	}
	leader, _ := createUser("leader", true)
	wrongUser, _ := createUser("other", true)
	recipient, email := createUser("invitee", false)
	expiredUser, expiredEmail := createUser("expired", true)

	repo := NewPostgresRepository(pool)
	team, err := repo.Create(ctx, leader, "leader", testSuffix, model.CreateTeam{Name: "Invitation " + testSuffix})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := repo.Delete(ctx, leader, team.ID); err != nil {
			t.Error(err)
		}
	})

	pending, err := repo.RequestJoin(ctx, recipient, testSuffix, "pending request")
	if err != nil || pending.Status != model.PendingStatus {
		t.Fatalf("팀 코드 승인 요청: %+v %v", pending, err)
	}
	hash := security.TokenHash("invite fixture")
	if _, err := repo.CreateInvitation(ctx, wrongUser, team.ID, email, hash, time.Now().Add(time.Hour)); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("외부 사용자의 초대 발급: %v", err)
	}
	if _, err := repo.CreateInvitation(ctx, leader, team.ID, email, hash, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateInvitation(ctx, leader, team.ID, email, security.TokenHash("second"), time.Now().Add(time.Hour)); !errors.Is(err, response.ErrRateLimit) {
		t.Fatalf("중복 발송 제한: %v", err)
	}
	if _, err := repo.AcceptInvitation(ctx, wrongUser, hash); !errors.Is(err, model.ErrInvitationAccount) {
		t.Fatalf("다른 이메일의 초대 수락: %v", err)
	}
	if _, err := repo.AcceptInvitation(ctx, recipient, hash); !errors.Is(err, model.ErrInvitationAccount) {
		t.Fatalf("미인증 이메일의 초대 수락: %v", err)
	}
	if _, err := pool.Exec(ctx, "UPDATE users SET email_verified=true WHERE id=$1", recipient); err != nil {
		t.Fatal(err)
	}

	results := make(chan error, 2)
	for range 2 {
		go func() {
			teamID, err := repo.AcceptInvitation(ctx, recipient, hash)
			if err == nil && teamID != team.ID {
				err = errors.New("수락 응답의 팀 ID가 일치하지 않습니다")
			}
			results <- err
		}()
	}
	var accepted, alreadyUsed int
	for range 2 {
		switch err := <-results; {
		case err == nil:
			accepted++
		case errors.Is(err, model.ErrInvitationExpired):
			alreadyUsed++
		default:
			t.Fatal(err)
		}
	}
	if accepted != 1 || alreadyUsed != 1 {
		t.Fatalf("동시 수락 결과: 성공 %d, 재사용 차단 %d", accepted, alreadyUsed)
	}
	var role model.Role
	var granted bool
	if err := pool.QueryRow(ctx, `SELECT role,project_creation_granted FROM team_members WHERE team_id=$1 AND user_id=$2`, team.ID, recipient).
		Scan(&role, &granted); err != nil || role != model.MemberRole || granted {
		t.Fatalf("일반 팀원 권한: %q %t %v", role, granted, err)
	}
	var status model.RequestStatus
	if err := pool.QueryRow(ctx, "SELECT status FROM team_join_requests WHERE id=$1", pending.ID).
		Scan(&status); err != nil || status != model.AcceptedStatus {
		t.Fatalf("기존 승인 대기 요청 종료: %q %v", status, err)
	}
	if _, err := repo.CreateInvitation(ctx, leader, team.ID, email, hash, time.Now().Add(time.Hour)); !errors.Is(err, model.ErrConflict) {
		t.Fatalf("기존 팀원 이메일 초대: %v", err)
	}

	expiredHash := security.TokenHash("expired")
	if _, err := repo.CreateInvitation(ctx, leader, team.ID, expiredEmail, expiredHash, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.AcceptInvitation(ctx, expiredUser, expiredHash); !errors.Is(err, model.ErrInvitationExpired) {
		t.Fatalf("만료된 초대 수락: %v", err)
	}
}
