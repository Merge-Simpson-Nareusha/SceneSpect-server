package service

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

const (
	maxIssueDescription = 8000
	maxCommentBody      = 4000
	maxIssueTimeMS      = int64(7*24*60*60) * 1000
)

// validMultilineText는 줄바꿈과 탭을 허용하는 본문용 검증입니다. 앞뒤 공백은 호출 전에 제거합니다.
func validMultilineText(value string, min, max int) bool {
	if !utf8.ValidString(value) {
		return false
	}
	length := utf8.RuneCountInString(value)
	if length < min || length > max {
		return false
	}
	for _, char := range value {
		if char == '\n' || char == '\r' || char == '\t' {
			continue
		}
		if unicode.IsControl(char) || unicode.Is(unicode.Cf, char) {
			return false
		}
	}
	return true
}

func validIssuePosition(position *model.IssuePosition) bool {
	return position == nil || (position.X >= 0 && position.X <= 1 && position.Y >= 0 && position.Y <= 1)
}

func validIssueRange(start, end *int64) bool {
	if start == nil {
		return end == nil
	}
	if *start < 0 || *start > maxIssueTimeMS {
		return false
	}
	return end == nil || (*end >= *start && *end <= maxIssueTimeMS)
}

// issueAccess는 프로젝트 접근 권한을 확인하고 그 권한 수준을 돌려줍니다.
func (s *ProjectService) issueAccess(ctx context.Context, userID, projectID string) (model.AccessLevel, error) {
	if !validUUID(projectID) {
		return "", model.ErrNotFound
	}
	project, err := s.repository.Get(ctx, userID, projectID)
	if err != nil {
		return "", err
	}
	return project.AccessLevel, nil
}

func (s *ProjectService) Issues(ctx context.Context, userID, projectID string, query model.IssueQuery) ([]model.Issue, error) {
	if query.VersionID != "" && !validUUID(query.VersionID) {
		return nil, model.ErrInvalid
	}
	if query.Status != "" && !query.Status.Valid() {
		return nil, model.ErrInvalid
	}
	if _, err := s.issueAccess(ctx, userID, projectID); err != nil {
		return nil, err
	}
	return s.repository.Issues(ctx, projectID, query)
}

func (s *ProjectService) Issue(ctx context.Context, userID, projectID, issueID string) (model.Issue, error) {
	if _, err := s.issueAccess(ctx, userID, projectID); err != nil {
		return model.Issue{}, err
	}
	if !validUUID(issueID) {
		return model.Issue{}, model.ErrNotFound
	}
	return s.repository.Issue(ctx, projectID, issueID)
}

func (s *ProjectService) CreateIssue(ctx context.Context, userID, projectID, versionID string, input model.CreateIssue) (model.Issue, error) {
	input.Title = strings.TrimSpace(input.Title)
	input.Description = strings.TrimSpace(input.Description)
	if !validText(input.Title, 1, 200) || !validMultilineText(input.Description, 0, maxIssueDescription) || !validIssueRange(input.StartMS, input.EndMS) || !validIssuePosition(input.Position) {
		return model.Issue{}, model.ErrInvalid
	}
	if _, err := s.issueAccess(ctx, userID, projectID); err != nil {
		return model.Issue{}, err
	}
	if !validUUID(versionID) {
		return model.Issue{}, model.ErrNotFound
	}
	return s.repository.CreateIssue(ctx, userID, projectID, versionID, input)
}

// UpdateIssue는 작성자와 프로젝트 EDITOR·MANAGER만 이슈를 고칠 수 있습니다.
func (s *ProjectService) UpdateIssue(ctx context.Context, userID, projectID, issueID string, input model.UpdateIssue) (model.Issue, error) {
	level, err := s.issueAccess(ctx, userID, projectID)
	if err != nil {
		return model.Issue{}, err
	}
	if !validUUID(issueID) {
		return model.Issue{}, model.ErrNotFound
	}
	current, err := s.repository.Issue(ctx, projectID, issueID)
	if err != nil {
		return model.Issue{}, err
	}
	if current.CreatedBy != userID && level != model.EditorAccess && level != model.ManagerAccess {
		return model.Issue{}, model.ErrForbidden
	}
	change := model.IssueChange{Title: current.Title, Description: current.Description, Status: current.Status, StartMS: current.StartMS, EndMS: current.EndMS, Position: input.Position}
	if input.Title != nil {
		change.Title = strings.TrimSpace(*input.Title)
	}
	if input.Description != nil {
		change.Description = strings.TrimSpace(*input.Description)
	}
	if input.Status != nil {
		change.Status = *input.Status
	}
	if input.StartMS.Set {
		change.StartMS = input.StartMS.Value
	}
	if input.EndMS.Set {
		change.EndMS = input.EndMS.Value
	}
	if input.StartMS.Set && input.StartMS.Value == nil && !input.EndMS.Set {
		change.EndMS = nil
	}
	if !validText(change.Title, 1, 200) || !validMultilineText(change.Description, 0, maxIssueDescription) ||
		!change.Status.Valid() || !validIssueRange(change.StartMS, change.EndMS) || !validIssuePosition(change.Position.Value) {
		return model.Issue{}, model.ErrInvalid
	}
	return s.repository.UpdateIssue(ctx, userID, projectID, issueID, change)
}

// DeleteIssue는 작성자와 프로젝트 MANAGER만 이슈를 지울 수 있습니다.
func (s *ProjectService) DeleteIssue(ctx context.Context, userID, projectID, issueID string) error {
	level, err := s.issueAccess(ctx, userID, projectID)
	if err != nil {
		return err
	}
	if !validUUID(issueID) {
		return model.ErrNotFound
	}
	current, err := s.repository.Issue(ctx, projectID, issueID)
	if err != nil {
		return err
	}
	if current.CreatedBy != userID && level != model.ManagerAccess {
		return model.ErrForbidden
	}
	return s.repository.DeleteIssue(ctx, projectID, issueID)
}

func (s *ProjectService) IssueComments(ctx context.Context, userID, projectID, issueID string) ([]model.IssueComment, error) {
	if _, err := s.issueAccess(ctx, userID, projectID); err != nil {
		return nil, err
	}
	if !validUUID(issueID) {
		return nil, model.ErrNotFound
	}
	if _, err := s.repository.Issue(ctx, projectID, issueID); err != nil {
		return nil, err
	}
	return s.repository.IssueComments(ctx, projectID, issueID)
}

func (s *ProjectService) CreateIssueComment(ctx context.Context, userID, projectID, issueID string, input model.CreateIssueComment) (model.IssueComment, error) {
	input.Body = strings.TrimSpace(input.Body)
	if !validMultilineText(input.Body, 1, maxCommentBody) {
		return model.IssueComment{}, model.ErrInvalid
	}
	if _, err := s.issueAccess(ctx, userID, projectID); err != nil {
		return model.IssueComment{}, err
	}
	if !validUUID(issueID) {
		return model.IssueComment{}, model.ErrNotFound
	}
	return s.repository.CreateIssueComment(ctx, userID, projectID, issueID, input.Body)
}

// UpdateIssueComment는 댓글 작성자만 내용을 고칠 수 있습니다.
func (s *ProjectService) UpdateIssueComment(ctx context.Context, userID, projectID, issueID, commentID string, input model.UpdateIssueComment) (model.IssueComment, error) {
	input.Body = strings.TrimSpace(input.Body)
	if !validMultilineText(input.Body, 1, maxCommentBody) {
		return model.IssueComment{}, model.ErrInvalid
	}
	if _, err := s.issueAccess(ctx, userID, projectID); err != nil {
		return model.IssueComment{}, err
	}
	if !validUUID(issueID) || !validUUID(commentID) {
		return model.IssueComment{}, model.ErrNotFound
	}
	current, err := s.repository.IssueComment(ctx, projectID, issueID, commentID)
	if err != nil {
		return model.IssueComment{}, err
	}
	if current.CreatedBy != userID {
		return model.IssueComment{}, model.ErrForbidden
	}
	return s.repository.UpdateIssueComment(ctx, projectID, issueID, commentID, input.Body)
}

// DeleteIssueComment는 댓글 작성자와 프로젝트 MANAGER만 댓글을 지울 수 있습니다.
func (s *ProjectService) DeleteIssueComment(ctx context.Context, userID, projectID, issueID, commentID string) error {
	level, err := s.issueAccess(ctx, userID, projectID)
	if err != nil {
		return err
	}
	if !validUUID(issueID) || !validUUID(commentID) {
		return model.ErrNotFound
	}
	current, err := s.repository.IssueComment(ctx, projectID, issueID, commentID)
	if err != nil {
		return err
	}
	if current.CreatedBy != userID && level != model.ManagerAccess {
		return model.ErrForbidden
	}
	return s.repository.DeleteIssueComment(ctx, projectID, issueID, commentID)
}
