package repository

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
)

func TestProjectWritesRequireOwnedCompletedVideo(t *testing.T) {
	pool := analysisTestPool(t)
	fixture := newAnalysisFixture(t, pool)
	ctx := context.Background()

	var teamID string
	if err := pool.QueryRow(ctx, "SELECT team_id FROM projects WHERE id=$1", fixture.project).Scan(&teamID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, "DELETE FROM media_video_uploads WHERE owner_id=$1", fixture.leader)
	})
	storage, err := media.NewStore(t.TempDir(), 1<<20, 1<<20, []byte("test-signing-secret-at-least-32-bytes"), media.NewVideoStorage(pool, 2<<20))
	if err != nil {
		t.Fatal(err)
	}
	clip := []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}
	path, _, err := storage.SaveVideo(ctx, fixture.leader, int64(len(clip)), bytes.NewReader(clip))
	if err != nil {
		t.Fatal(err)
	}

	repo := NewPostgresRepository(pool)
	missing := "/media/" + uuid.NewString() + ".mp4"
	if _, err := repo.Create(ctx, fixture.leader, teamID, model.CreateProject{
		Name: "missing", VideoURL: &missing, VideoFileName: "missing.mp4", Visibility: model.TeamVisibility,
	}); !errors.Is(err, model.ErrInvalid) {
		t.Fatalf("create project with missing video = %v, want ErrInvalid", err)
	}
	project, err := repo.Create(ctx, fixture.leader, teamID, model.CreateProject{
		Name: "managed", VideoURL: &path, VideoFileName: "sample.mp4", Visibility: model.TeamVisibility,
	})
	if err != nil || project.VideoURL == nil || *project.VideoURL != path {
		t.Fatalf("create project with owned upload = %+v, %v", project, err)
	}
	if err := repo.Grant(ctx, fixture.leader, project.ID, fixture.member, model.EditorAccess); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateVersion(ctx, fixture.member, project.ID, model.CreateVersion{
		FileName: "sample.mp4", VideoURL: path,
	}); !errors.Is(err, model.ErrInvalid) {
		t.Fatalf("create version with another owner's upload = %v, want ErrInvalid", err)
	}
	version, err := repo.CreateVersion(ctx, fixture.leader, project.ID, model.CreateVersion{
		FileName: "sample.mp4", VideoURL: path,
	})
	if err != nil || version.VideoURL != path || !version.IsCurrent {
		t.Fatalf("create version with owned upload = %+v, %v", version, err)
	}
}
