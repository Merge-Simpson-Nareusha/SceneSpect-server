package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	teammodel "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/model"
	teamrepo "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/repository"
)

func TestProjectCreationSeparatesRoleAndExplicitGrant(t *testing.T) {
	pool := analysisTestPool(t)
	fixture := newAnalysisFixture(t, pool)
	ctx := context.Background()
	var team string
	if err := pool.QueryRow(ctx, "SELECT team_id FROM projects WHERE id=$1", fixture.project).Scan(&team); err != nil {
		t.Fatal(err)
	}
	// 이전 스키마가 구분하지 못한 true 값은 새 명시 권한으로 승계하지 않습니다.
	if _, err := pool.Exec(ctx, "UPDATE team_members SET can_create_projects=true WHERE team_id=$1 AND user_id=$2", team, fixture.member); err != nil {
		t.Fatal(err)
	}
	teams := teamrepo.NewPostgresRepository(pool)
	projects := NewPostgresRepository(pool)
	check := func(name string, allowed bool) {
		t.Helper()
		if ok, err := projects.CanUploadVideo(ctx, fixture.member, team, ""); err != nil || ok != allowed {
			t.Fatalf("%s upload permission: %t %v", name, ok, err)
		}
		_, err := projects.Create(ctx, fixture.member, team, model.CreateProject{Name: name, Visibility: model.TeamVisibility})
		if allowed && err != nil || !allowed && !errors.Is(err, model.ErrForbidden) {
			t.Fatalf("%s project creation: %v", name, err)
		}
	}
	setRole := func(role teammodel.Role) {
		t.Helper()
		if err := teams.SetRole(ctx, fixture.leader, team, fixture.member, role); err != nil {
			t.Fatal(err)
		}
	}
	check("Legacy permission", false)
	setRole(teammodel.DeputyRole)
	check("Deputy role", true)
	setRole(teammodel.MemberRole)
	check("After role revoked", false)
	if err := teams.SetProjectCreation(ctx, fixture.leader, team, fixture.member, true); err != nil {
		t.Fatal(err)
	}
	setRole(teammodel.DeputyRole)
	setRole(teammodel.MemberRole)
	check("Explicit permission after role revoked", true)
	if err := teams.SetProjectCreation(ctx, fixture.leader, team, fixture.member, false); err != nil {
		t.Fatal(err)
	}
	check("After explicit permission revoked", false)
}

func TestProjectUploadRequiresEditorOrManager(t *testing.T) {
	pool := analysisTestPool(t)
	f := newAnalysisFixture(t, pool)
	other := newAnalysisFixture(t, pool)
	repo := NewPostgresRepository(pool)
	ctx := context.Background()
	check := func(user string, expected bool) {
		t.Helper()
		ok, err := repo.CanUploadVideo(ctx, user, "", f.project)
		if err != nil || ok != expected {
			t.Fatalf("upload permission: %t %v", ok, err)
		}
	}
	check(f.leader, true)
	check(other.leader, false)
	check(f.member, false)
	for _, level := range []string{"EDITOR", "VIEWER"} {
		_, err := pool.Exec(ctx, `INSERT INTO project_permissions(project_id,user_id,access_level,granted_by)
			VALUES($1,$2,$3,$4) ON CONFLICT(project_id,user_id) DO UPDATE SET access_level=EXCLUDED.access_level`,
			f.project, f.member, level, f.leader)
		if err != nil {
			t.Fatal(err)
		}
		check(f.member, level == "EDITOR")
	}
}
