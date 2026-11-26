package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/service"
)

func TestProjectStatusUpdatesPreserveProjectSettings(t *testing.T) {
	pool := analysisTestPool(t)
	fixture := newAnalysisFixture(t, pool)
	projects := service.NewProjectService(NewPostgresRepository(pool))
	ctx := context.Background()

	existing, err := projects.Get(ctx, fixture.leader, fixture.project)
	if err != nil || existing.Status != model.InProgressStatus {
		t.Fatalf("existing project status = %q, err = %v", existing.Status, err)
	}

	thumbnail := "https://example.test/thumbnail.png"
	project, err := projects.Create(ctx, fixture.leader, existing.TeamID, model.CreateProject{
		Name: "Status test", Description: "Original description", ThumbnailURL: &thumbnail,
	})
	if err != nil || project.Status != model.InProgressStatus {
		t.Fatalf("new project status = %q, err = %v", project.Status, err)
	}

	paused := model.UpdateProject{Status: model.PausedStatus}
	if _, err = projects.Update(ctx, fixture.member, project.ID, paused); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("viewer status update error = %v, want ErrForbidden", err)
	}
	if err = projects.Grant(ctx, fixture.leader, project.ID, fixture.member, model.EditorAccess); err != nil {
		t.Fatal(err)
	}

	updated, err := projects.Update(ctx, fixture.member, project.ID, paused)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != model.PausedStatus || updated.Name != project.Name || updated.Description != project.Description ||
		updated.ThumbnailURL == nil || *updated.ThumbnailURL != thumbnail || updated.Visibility != project.Visibility {
		t.Fatalf("status-only update returned %+v", updated)
	}

	name := "Renamed"
	updated, err = projects.Update(ctx, fixture.leader, project.ID, model.UpdateProject{Name: &name})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != model.PausedStatus || updated.Name != name || updated.Description != "" || updated.ThumbnailURL != nil {
		t.Fatalf("legacy update returned %+v", updated)
	}

	if _, err = projects.Update(ctx, fixture.leader, project.ID, model.UpdateProject{Status: model.CompletedStatus}); err != nil {
		t.Fatal(err)
	}
	listed, err := projects.List(ctx, fixture.leader, existing.TeamID, "name", name)
	if err != nil || len(listed) != 1 || listed[0].ID != project.ID || listed[0].Status != model.CompletedStatus {
		t.Fatalf("filtered project list = %+v, err = %v", listed, err)
	}
}
