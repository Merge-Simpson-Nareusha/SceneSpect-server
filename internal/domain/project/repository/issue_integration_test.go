package repository

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/service"
)

func int64Ptr(value int64) *int64 { return &value }

func TestProjectIssuesAndCommentsPersistWithProjectAccess(t *testing.T) {
	pool := analysisTestPool(t)
	f := newAnalysisFixture(t, pool)
	projects := service.NewProjectService(NewPostgresRepository(pool))
	ctx := context.Background()

	// 팀원(member)은 프로젝트 VIEWER로, 팀 밖 사용자는 접근할 수 없습니다.
	outsider := uuid.NewString()
	suffix := outsider[:8]
	if _, err := pool.Exec(ctx, `INSERT INTO users(id,email,username,nickname) VALUES($1,$2,$3,$3)`, outsider, "outsider-"+suffix+"@example.test", "outsider-"+suffix); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id=$1`, outsider) })

	if _, err := projects.CreateIssue(ctx, outsider, f.project, f.version, model.CreateIssue{Title: "x"}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("outsider CreateIssue error = %v, want ErrNotFound", err)
	}
	if _, err := projects.Issues(ctx, outsider, f.project, model.IssueQuery{}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("outsider Issues error = %v, want ErrNotFound", err)
	}
	if _, err := projects.CreateIssue(ctx, f.member, f.project, uuid.NewString(), model.CreateIssue{Title: "x"}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("unknown version error = %v, want ErrNotFound", err)
	}
	if _, err := projects.CreateIssue(ctx, f.member, f.project, f.version, model.CreateIssue{Title: "  "}); !errors.Is(err, model.ErrInvalid) {
		t.Fatalf("blank title error = %v, want ErrInvalid", err)
	}
	if _, err := projects.CreateIssue(ctx, f.member, f.project, f.version, model.CreateIssue{Title: "x", StartMS: int64Ptr(500), EndMS: int64Ptr(100)}); !errors.Is(err, model.ErrInvalid) {
		t.Fatalf("reversed range error = %v, want ErrInvalid", err)
	}

	position := model.IssuePosition{X: 0, Y: 1}
	issue, err := projects.CreateIssue(ctx, f.member, f.project, f.version, model.CreateIssue{
		Position: &position,
		Title:    " 장면 3 소리가 큼 ", Description: "첫째 줄\n둘째 줄", StartMS: int64Ptr(1000), EndMS: int64Ptr(2500),
	})
	if err != nil {
		t.Fatal(err)
	}
	if issue.Title != "장면 3 소리가 큼" || issue.Status != model.IssueOpen || issue.CreatedBy != f.member || issue.AuthorNickname != "member" ||
		issue.ProjectID != f.project || issue.VersionID != f.version || issue.StartMS == nil || *issue.StartMS != 1000 || issue.ResolvedAt != nil || issue.CommentCount != 0 {
		t.Fatalf("created issue = %+v", issue)
	}

	// 새로 불러와도 같은 이슈가 보입니다.
	if issue.Position == nil || *issue.Position != position {
		t.Fatalf("create issue position = %+v, want %+v", issue.Position, position)
	}
	listed, err := projects.Issues(ctx, f.leader, f.project, model.IssueQuery{VersionID: f.version, Status: model.IssueOpen})
	if err != nil || len(listed) != 1 || listed[0].ID != issue.ID || listed[0].Description != "첫째 줄\n둘째 줄" ||
		listed[0].Position == nil || *listed[0].Position != position {
		t.Fatalf("Issues() = %+v, %v", listed, err)
	}
	if resolved, err := projects.Issues(ctx, f.leader, f.project, model.IssueQuery{Status: model.IssueResolved}); err != nil || len(resolved) != 0 {
		t.Fatalf("resolved Issues() = %+v, %v", resolved, err)
	}
	if _, err = projects.Issues(ctx, f.leader, f.project, model.IssueQuery{Status: "DONE"}); !errors.Is(err, model.ErrInvalid) {
		t.Fatalf("bad status error = %v, want ErrInvalid", err)
	}

	// 작성자는 VIEWER여도 자기 이슈를 해결 처리할 수 있고, 해결 정보가 기록됩니다.
	resolvedStatus := model.IssueResolved
	updated, err := projects.UpdateIssue(ctx, f.member, f.project, issue.ID, model.UpdateIssue{Status: &resolvedStatus})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Status != model.IssueResolved || updated.ResolvedBy == nil || *updated.ResolvedBy != f.member || updated.ResolvedAt == nil ||
		updated.Title != issue.Title || updated.StartMS == nil || *updated.StartMS != 1000 {
		t.Fatalf("resolved issue = %+v", updated)
	}
	reopen := model.IssueOpen
	if updated, err = projects.UpdateIssue(ctx, f.leader, f.project, issue.ID, model.UpdateIssue{Status: &reopen}); err != nil || updated.ResolvedAt != nil || updated.ResolvedBy != nil {
		t.Fatalf("reopened issue = %+v, %v", updated, err)
	}
	// 구간을 null로 지우면 시작·종료가 함께 비워집니다.
	cleared, err := projects.UpdateIssue(ctx, f.leader, f.project, issue.ID, model.UpdateIssue{StartMS: model.OptionalInt{Set: true}})
	if err != nil || cleared.StartMS != nil || cleared.EndMS != nil {
		t.Fatalf("cleared range = %+v, %v", cleared, err)
	}

	// 다른 팀원의 이슈는 일반 VIEWER가 고칠 수 없습니다.
	leaderIssue, err := projects.CreateIssue(ctx, f.leader, f.project, f.version, model.CreateIssue{Title: "팀장 이슈"})
	if err != nil {
		t.Fatal(err)
	}
	if leaderIssue.Position != nil {
		t.Fatalf("ordinary issue position = %+v, want nil", leaderIssue.Position)
	}
	newTitle := "바꾼 제목"
	positionUpdated, err := projects.UpdateIssue(ctx, f.member, f.project, issue.ID, model.UpdateIssue{Title: &newTitle})
	if err != nil || positionUpdated.Position == nil || *positionUpdated.Position != position {
		t.Fatalf("title-only update = %+v, %v, want position %+v", positionUpdated, err, position)
	}
	if _, err = projects.UpdateIssue(ctx, f.member, f.project, leaderIssue.ID, model.UpdateIssue{Title: &newTitle}); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("viewer UpdateIssue error = %v, want ErrForbidden", err)
	}
	if err = projects.DeleteIssue(ctx, f.member, f.project, leaderIssue.ID); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("viewer DeleteIssue error = %v, want ErrForbidden", err)
	}

	// 댓글: 작성, 목록, 수정(작성자만), 삭제(작성자 또는 MANAGER).
	comment, err := projects.CreateIssueComment(ctx, f.member, f.project, issue.ID, model.CreateIssueComment{Body: " 확인했습니다 "})
	if err != nil || comment.Body != "확인했습니다" || comment.CreatedBy != f.member || comment.AuthorNickname != "member" || comment.IssueID != issue.ID {
		t.Fatalf("CreateIssueComment() = %+v, %v", comment, err)
	}
	if _, err = projects.CreateIssueComment(ctx, f.leader, f.project, issue.ID, model.CreateIssueComment{Body: "  "}); !errors.Is(err, model.ErrInvalid) {
		t.Fatalf("blank comment error = %v, want ErrInvalid", err)
	}
	if _, err = projects.CreateIssueComment(ctx, outsider, f.project, issue.ID, model.CreateIssueComment{Body: "hi"}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("outsider comment error = %v, want ErrNotFound", err)
	}
	if _, err = projects.CreateIssueComment(ctx, f.leader, f.project, uuid.NewString(), model.CreateIssueComment{Body: "hi"}); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("unknown issue comment error = %v, want ErrNotFound", err)
	}
	second, err := projects.CreateIssueComment(ctx, f.leader, f.project, issue.ID, model.CreateIssueComment{Body: "수정 부탁드립니다"})
	if err != nil {
		t.Fatal(err)
	}
	comments, err := projects.IssueComments(ctx, f.member, f.project, issue.ID)
	if err != nil || len(comments) != 2 || comments[0].ID != comment.ID || comments[1].ID != second.ID {
		t.Fatalf("IssueComments() = %+v, %v", comments, err)
	}
	if got, err := projects.Issue(ctx, f.member, f.project, issue.ID); err != nil || got.CommentCount != 2 {
		t.Fatalf("Issue() commentCount = %+v, %v", got, err)
	}
	if _, err = projects.UpdateIssueComment(ctx, f.leader, f.project, issue.ID, comment.ID, model.UpdateIssueComment{Body: "남의 댓글"}); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("non-author UpdateIssueComment error = %v, want ErrForbidden", err)
	}
	edited, err := projects.UpdateIssueComment(ctx, f.member, f.project, issue.ID, comment.ID, model.UpdateIssueComment{Body: "확인 후 수정했습니다"})
	if err != nil || edited.Body != "확인 후 수정했습니다" {
		t.Fatalf("UpdateIssueComment() = %+v, %v", edited, err)
	}
	if err = projects.DeleteIssueComment(ctx, f.member, f.project, issue.ID, second.ID); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("viewer DeleteIssueComment error = %v, want ErrForbidden", err)
	}
	if err = projects.DeleteIssueComment(ctx, f.leader, f.project, issue.ID, comment.ID); err != nil {
		t.Fatalf("manager DeleteIssueComment error = %v", err)
	}
	if err = projects.DeleteIssueComment(ctx, f.leader, f.project, issue.ID, comment.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("repeat DeleteIssueComment error = %v, want ErrNotFound", err)
	}

	// 이슈를 지우면 댓글도 함께 지워지고, 권한 있는 EDITOR는 남의 이슈를 고칠 수 있습니다.
	if err = projects.Grant(ctx, f.leader, f.project, f.member, model.EditorAccess); err != nil {
		t.Fatal(err)
	}
	if updated, err = projects.UpdateIssue(ctx, f.member, f.project, leaderIssue.ID, model.UpdateIssue{Title: &newTitle}); err != nil || updated.Title != newTitle {
		t.Fatalf("editor UpdateIssue = %+v, %v", updated, err)
	}
	if err = projects.DeleteIssue(ctx, f.member, f.project, issue.ID); err != nil {
		t.Fatalf("author DeleteIssue error = %v", err)
	}
	var left int
	if err = pool.QueryRow(ctx, `SELECT count(*) FROM project_issue_comments WHERE issue_id=$1`, issue.ID).Scan(&left); err != nil || left != 0 {
		t.Fatalf("comments left after issue delete = %d, %v", left, err)
	}
	if _, err = projects.Issue(ctx, f.leader, f.project, issue.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("deleted Issue() error = %v, want ErrNotFound", err)
	}
}
