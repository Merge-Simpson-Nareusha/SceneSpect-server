package repository

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/service"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/media"
)

func TestVideoVersionsPreserveIssuesCommentsAndChecklists(t *testing.T) {
	pool := analysisTestPool(t)
	fixture := newAnalysisFixture(t, pool)
	ctx := context.Background()
	repository := NewPostgresRepository(pool)
	projects := service.NewProjectService(repository)
	store, err := media.NewStore(t.TempDir(), 1<<20, 1<<20,
		[]byte("version-retention-test-signing-secret"), media.NewVideoStorage(pool, 2<<20))
	if err != nil {
		t.Fatal(err)
	}
	// 완료된 본인 업로드를 사용해 실제 버전 등록의 소유권 검증까지 확인합니다.
	clip := []byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}
	firstURL, _, err := store.SaveVideo(ctx, fixture.leader, int64(len(clip)), bytes.NewReader(clip))
	if err != nil {
		t.Fatal(err)
	}
	secondURL, _, err := store.SaveVideo(ctx, fixture.leader, int64(len(clip)), bytes.NewReader(clip))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM media_video_uploads WHERE owner_id=$1`, fixture.leader)
	})
	var teamID string
	if err := pool.QueryRow(ctx, `SELECT team_id FROM projects WHERE id=$1`, fixture.project).Scan(&teamID); err != nil {
		t.Fatal(err)
	}
	project, err := projects.Create(ctx, fixture.leader, teamID, model.CreateProject{
		Name: "version retention", Visibility: model.TeamVisibility, VideoURL: &firstURL, VideoFileName: "first.mp4",
	})
	if err != nil {
		t.Fatal(err)
	}
	versions, err := projects.Versions(ctx, fixture.leader, project.ID)
	if err != nil || len(versions) != 1 || !versions[0].IsCurrent {
		t.Fatalf("initial versions = %+v, %v", versions, err)
	}
	first := versions[0]
	firstIssue, err := projects.CreateIssue(ctx, fixture.member, project.ID, first.ID,
		model.CreateIssue{Title: "first version issue", StartMS: int64Ptr(1000)})
	if err != nil {
		t.Fatal(err)
	}
	comment, err := projects.CreateIssueComment(ctx, fixture.member, project.ID, firstIssue.ID,
		model.CreateIssueComment{Body: "retain this comment"})
	if err != nil {
		t.Fatal(err)
	}
	checklist := []model.ChecklistItem{{ID: "first-review", Label: "review first version", Checked: true}}
	if err := projects.SaveChecklist(ctx, fixture.leader, project.ID, first.ID, checklist); err != nil {
		t.Fatal(err)
	}
	second, err := projects.CreateVersion(ctx, fixture.leader, project.ID,
		model.CreateVersion{VideoURL: secondURL, FileName: "second.mp4"})
	if err != nil || second.VersionNumber != 2 || !second.IsCurrent || second.ID == first.ID {
		t.Fatalf("new version = %+v, %v", second, err)
	}
	issues, err := projects.Issues(ctx, fixture.member, project.ID, model.IssueQuery{VersionID: second.ID})
	if err != nil || len(issues) != 0 {
		t.Fatalf("new version issues = %+v, %v", issues, err)
	}
	items, err := projects.Checklist(ctx, fixture.member, project.ID, second.ID)
	if err != nil || len(items) != 0 {
		t.Fatalf("new version checklist = %+v, %v", items, err)
	}
	secondIssue, err := projects.CreateIssue(ctx, fixture.leader, project.ID, second.ID,
		model.CreateIssue{Title: "second version issue"})
	if err != nil {
		t.Fatal(err)
	}
	// 이전 버전 조회는 프로젝트 대표 영상을 바꾸지 않아야 합니다.
	previous, err := projects.Version(ctx, fixture.member, project.ID, first.ID)
	if err != nil || previous.IsCurrent || previous.VideoURL != firstURL {
		t.Fatalf("previous version = %+v, %v", previous, err)
	}
	currentProject, err := projects.Get(ctx, fixture.member, project.ID)
	if err != nil || currentProject.VideoURL == nil || *currentProject.VideoURL != secondURL {
		t.Fatalf("project after viewing previous version = %+v, %v", currentProject, err)
	}
	if err := projects.SetCurrentVersion(ctx, fixture.member, project.ID, first.ID); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("viewer switch error = %v, want ErrForbidden", err)
	}
	if err := projects.SetCurrentVersion(ctx, fixture.leader, project.ID, fixture.version); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("other project's version error = %v, want ErrNotFound", err)
	}
	if err := projects.SetCurrentVersion(ctx, fixture.leader, project.ID, uuid.NewString()); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("unknown version error = %v, want ErrNotFound", err)
	}
	for _, version := range []model.ProjectVersion{first, second} {
		t.Run(version.FileName, func(t *testing.T) {
			if err := projects.SetCurrentVersion(ctx, fixture.leader, project.ID, version.ID); err != nil {
				t.Fatal(err)
			}
			versions, err := projects.Versions(ctx, fixture.member, project.ID)
			if err != nil || len(versions) != 2 || versions[0].ID != second.ID || versions[1].ID != first.ID {
				t.Fatalf("version history = %+v, %v", versions, err)
			}
			currentCount := 0
			for _, listed := range versions {
				if listed.IsCurrent {
					currentCount++
					if listed.ID != version.ID {
						t.Fatalf("current version = %s, want %s", listed.ID, version.ID)
					}
				}
			}
			if currentCount != 1 {
				t.Fatalf("current versions = %d, want 1", currentCount)
			}
			project, err := projects.Get(ctx, fixture.member, project.ID)
			if err != nil || project.VideoURL == nil || *project.VideoURL != version.VideoURL {
				t.Fatalf("current project video = %+v, %v", project, err)
			}
			for _, expected := range []model.Issue{firstIssue, secondIssue} {
				issues, err := projects.Issues(ctx, fixture.member, project.ID, model.IssueQuery{VersionID: expected.VersionID})
				if err != nil || len(issues) != 1 || issues[0].ID != expected.ID {
					t.Fatalf("issues for version %s = %+v, %v", expected.VersionID, issues, err)
				}
			}
			comments, err := projects.IssueComments(ctx, fixture.member, project.ID, firstIssue.ID)
			if err != nil || len(comments) != 1 || comments[0].ID != comment.ID || comments[0].Body != comment.Body {
				t.Fatalf("retained comments = %+v, %v", comments, err)
			}
			items, err := projects.Checklist(ctx, fixture.member, project.ID, first.ID)
			if err != nil || len(items) != 1 || items[0] != checklist[0] {
				t.Fatalf("retained checklist = %+v, %v", items, err)
			}
		})
	}
}
