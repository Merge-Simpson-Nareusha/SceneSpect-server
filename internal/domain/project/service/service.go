package service

import (
	"context"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

type Repository interface {
	Create(context.Context, string, string, model.CreateProject) (model.Project, error)
	List(context.Context, string, string, string, string) ([]model.Project, error)
	Versions(context.Context, string) ([]model.ProjectVersion, error)
	Version(context.Context, string, string) (model.ProjectVersion, error)
	CreateVersion(context.Context, string, string, model.CreateVersion) (model.ProjectVersion, error)
	SetCurrentVersion(context.Context, string, string, string) error
	CurrentAnalysis(context.Context, string, string) (model.AnalysisResult, error)
	AnalysisByID(context.Context, string, string) (model.AnalysisResult, error)
	AnalysisHistory(context.Context, string, string) ([]model.AnalysisOverview, error)
	SaveAnalysis(context.Context, string, string, string, model.NewAnalysis) (model.AnalysisResult, error)
	ReviewAnalysisEvent(context.Context, string, string, string, model.AnalysisEventRef, string, *string) (model.AnalysisEvent, error)
	AnalysisReviews(context.Context, string, model.AnalysisReviewQuery) ([]model.AnalysisReview, error)
	Checklist(context.Context, string, string) ([]model.ChecklistItem, error)
	SaveChecklist(context.Context, string, string, string, []model.ChecklistItem) error
	Issues(context.Context, string, model.IssueQuery) ([]model.Issue, error)
	Issue(context.Context, string, string) (model.Issue, error)
	CreateIssue(context.Context, string, string, string, model.CreateIssue) (model.Issue, error)
	UpdateIssue(context.Context, string, string, string, model.IssueChange) (model.Issue, error)
	DeleteIssue(context.Context, string, string) error
	IssueComments(context.Context, string, string) ([]model.IssueComment, error)
	IssueComment(context.Context, string, string, string) (model.IssueComment, error)
	CreateIssueComment(context.Context, string, string, string, string) (model.IssueComment, error)
	UpdateIssueComment(context.Context, string, string, string, string) (model.IssueComment, error)
	DeleteIssueComment(context.Context, string, string, string) error
	ApprovalSettings(context.Context, string, string) (model.ApprovalSettings, error)
	UpdateApprovalSettings(context.Context, string, string, bool) (model.ApprovalSettings, error)
	Get(context.Context, string, string) (model.Project, error)
	Update(context.Context, string, string, model.UpdateProject) (model.Project, error)
	Delete(context.Context, string, string) error
	Members(context.Context, string, string) ([]model.ProjectMember, error)
	Grant(context.Context, string, string, string, model.AccessLevel) error
	Revoke(context.Context, string, string, string) error
	RequestAccess(context.Context, string, string, model.AccessLevel, string) (model.AccessRequest, error)
	AccessRequests(context.Context, string, string) ([]model.AccessRequest, error)
	ReviewAccess(context.Context, string, string, string, bool) error
	RequestDeletion(context.Context, string, string, string) (model.DeleteRequest, error)
	DeleteRequests(context.Context, string, string) ([]model.DeleteRequest, error)
	ReviewDeletion(context.Context, string, string, string, bool) error
}

type ProjectService struct{ repository Repository }

func NewProjectService(repository Repository) *ProjectService {
	return &ProjectService{repository: repository}
}

func (s *ProjectService) Create(ctx context.Context, userID, teamID string, input model.CreateProject) (model.Project, error) {
	input.Name = strings.TrimSpace(input.Name)
	input.Description = strings.TrimSpace(input.Description)
	if input.VideoURL != nil && strings.TrimSpace(*input.VideoURL) == "" {
		input.VideoURL = nil
	}
	input.VideoFileName = strings.TrimSpace(input.VideoFileName)
	if input.VideoURL == nil {
		if input.VideoFileName != "" {
			return model.Project{}, model.ErrInvalid
		}
	} else {
		if input.VideoFileName == "" {
			input.VideoFileName = strings.TrimPrefix(*input.VideoURL, "/media/")
		}
		if !validFileName(input.VideoFileName) {
			return model.Project{}, model.ErrInvalid
		}
	}
	if input.Visibility == "" {
		input.Visibility = model.TeamVisibility
	}
	if !validText(input.Name, 1, 100) || !validText(input.Description, 0, 8000) || !validOptionalURL(input.ThumbnailURL) || !validOptionalVideoURL(input.VideoURL) || !validVisibility(input.Visibility) {
		return model.Project{}, model.ErrInvalid
	}
	return s.repository.Create(ctx, userID, teamID, input)
}

func (s *ProjectService) List(ctx context.Context, userID, teamID, sort, query string) ([]model.Project, error) {
	query = strings.TrimSpace(query)
	if sort == "" {
		sort = "recent"
	}
	if (sort != "recent" && sort != "name") || !validText(query, 0, 100) {
		return nil, model.ErrInvalid
	}
	return s.repository.List(ctx, userID, teamID, sort, query)
}

func (s *ProjectService) Versions(ctx context.Context, userID, projectID string) ([]model.ProjectVersion, error) {
	if _, err := s.repository.Get(ctx, userID, projectID); err != nil {
		return nil, err
	}
	return s.repository.Versions(ctx, projectID)
}

func (s *ProjectService) Version(ctx context.Context, userID, projectID, versionID string) (model.ProjectVersion, error) {
	if _, err := s.repository.Get(ctx, userID, projectID); err != nil {
		return model.ProjectVersion{}, err
	}
	return s.repository.Version(ctx, projectID, versionID)
}

func (s *ProjectService) CreateVersion(ctx context.Context, userID, projectID string, input model.CreateVersion) (model.ProjectVersion, error) {
	input.VideoURL = strings.TrimSpace(input.VideoURL)
	input.FileName = strings.TrimSpace(input.FileName)
	if input.FileName == "" {
		input.FileName = strings.TrimPrefix(input.VideoURL, "/media/")
	}
	videoURL := input.VideoURL
	if !validOptionalVideoURL(&videoURL) || !validFileName(input.FileName) {
		return model.ProjectVersion{}, model.ErrInvalid
	}
	return s.repository.CreateVersion(ctx, userID, projectID, input)
}

func (s *ProjectService) SetCurrentVersion(ctx context.Context, userID, projectID, versionID string) error {
	return s.repository.SetCurrentVersion(ctx, userID, projectID, versionID)
}

func (s *ProjectService) Checklist(ctx context.Context, userID, projectID, versionID string) ([]model.ChecklistItem, error) {
	if _, err := s.repository.Get(ctx, userID, projectID); err != nil {
		return nil, err
	}
	return s.repository.Checklist(ctx, projectID, versionID)
}

func (s *ProjectService) SaveChecklist(ctx context.Context, userID, projectID, versionID string, items []model.ChecklistItem) error {
	if len(items) > 100 {
		return model.ErrInvalid
	}
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		if !validText(item.ID, 1, 100) || !validText(item.Label, 1, 200) {
			return model.ErrInvalid
		}
		if _, exists := seen[item.ID]; exists {
			return model.ErrInvalid
		}
		seen[item.ID] = struct{}{}
	}
	return s.repository.SaveChecklist(ctx, userID, projectID, versionID, items)
}

func (s *ProjectService) ApprovalSettings(ctx context.Context, userID, projectID string) (model.ApprovalSettings, error) {
	return s.repository.ApprovalSettings(ctx, userID, projectID)
}

func (s *ProjectService) UpdateApprovalSettings(ctx context.Context, userID, projectID string, required bool) (model.ApprovalSettings, error) {
	return s.repository.UpdateApprovalSettings(ctx, userID, projectID, required)
}

func (s *ProjectService) Get(ctx context.Context, userID, projectID string) (model.Project, error) {
	return s.repository.Get(ctx, userID, projectID)
}

func (s *ProjectService) Update(ctx context.Context, userID, projectID string, input model.UpdateProject) (model.Project, error) {
	if input.Status != "" && !input.Status.Valid() {
		return model.Project{}, model.ErrInvalid
	}
	if input.Name == nil {
		if input.Status == "" || input.Description != nil || input.ThumbnailURL != nil || input.Visibility != "" {
			return model.Project{}, model.ErrInvalid
		}
		return s.repository.Update(ctx, userID, projectID, input)
	}
	name := strings.TrimSpace(*input.Name)
	if !validText(name, 1, 100) || !validOptionalURL(input.ThumbnailURL) || (input.Visibility != "" && !validVisibility(input.Visibility)) {
		return model.Project{}, model.ErrInvalid
	}
	input.Name = &name
	if input.Description != nil {
		description := strings.TrimSpace(*input.Description)
		if !validText(description, 0, 8000) {
			return model.Project{}, model.ErrInvalid
		}
		input.Description = &description
	}
	return s.repository.Update(ctx, userID, projectID, input)
}

func (s *ProjectService) Delete(ctx context.Context, userID, projectID string) error {
	return s.repository.Delete(ctx, userID, projectID)
}

func (s *ProjectService) Members(ctx context.Context, userID, projectID string) ([]model.ProjectMember, error) {
	return s.repository.Members(ctx, userID, projectID)
}

func (s *ProjectService) Grant(ctx context.Context, actorID, projectID, targetID string, level model.AccessLevel) error {
	return s.repository.Grant(ctx, actorID, projectID, targetID, level)
}

func (s *ProjectService) Revoke(ctx context.Context, actorID, projectID, targetID string) error {
	return s.repository.Revoke(ctx, actorID, projectID, targetID)
}

func (s *ProjectService) RequestAccess(ctx context.Context, userID, projectID string, input model.RequestAccess) (model.AccessRequest, error) {
	if input.AccessLevel == "" {
		input.AccessLevel = model.ViewerAccess
	}
	input.Message = strings.TrimSpace(input.Message)
	if !validText(input.Message, 0, 2000) {
		return model.AccessRequest{}, model.ErrInvalid
	}
	return s.repository.RequestAccess(ctx, userID, projectID, input.AccessLevel, input.Message)
}

func (s *ProjectService) AccessRequests(ctx context.Context, userID, teamID string) ([]model.AccessRequest, error) {
	return s.repository.AccessRequests(ctx, userID, teamID)
}

func (s *ProjectService) ReviewAccess(ctx context.Context, userID, teamID, requestID string, accept bool) error {
	return s.repository.ReviewAccess(ctx, userID, teamID, requestID, accept)
}

func (s *ProjectService) RequestDeletion(ctx context.Context, userID, projectID, message string) (model.DeleteRequest, error) {
	message = strings.TrimSpace(message)
	if !validText(message, 0, 2000) {
		return model.DeleteRequest{}, model.ErrInvalid
	}
	return s.repository.RequestDeletion(ctx, userID, projectID, message)
}

func (s *ProjectService) DeleteRequests(ctx context.Context, userID, teamID string) ([]model.DeleteRequest, error) {
	return s.repository.DeleteRequests(ctx, userID, teamID)
}

func (s *ProjectService) ReviewDeletion(ctx context.Context, userID, teamID, requestID string, accept bool) error {
	return s.repository.ReviewDeletion(ctx, userID, teamID, requestID, accept)
}

func validText(value string, min, max int) bool {
	if !utf8.ValidString(value) || value != strings.TrimSpace(value) {
		return false
	}
	length := utf8.RuneCountInString(value)
	if length < min || length > max {
		return false
	}
	for _, char := range value {
		if unicode.IsControl(char) || unicode.Is(unicode.Cf, char) {
			return false
		}
	}
	return true
}

func validOptionalURL(value *string) bool {
	if value == nil || strings.TrimSpace(*value) == "" {
		return true
	}
	if strings.HasPrefix(*value, "/media/") {
		return !strings.Contains(*value, "..") && !strings.ContainsAny(*value, "?#\\") && len(*value) <= 512
	}
	parsed, err := url.ParseRequestURI(*value)
	return err == nil && parsed.Host != "" && parsed.User == nil && parsed.Scheme == "https" && len(*value) <= 2048
}

func validOptionalVideoURL(value *string) bool {
	if value == nil || strings.TrimSpace(*value) == "" {
		return true
	}
	const prefix = "/media/"
	if !strings.HasPrefix(*value, prefix) || !strings.HasSuffix(*value, ".mp4") || strings.ContainsAny(*value, "?#\\") {
		return false
	}
	filename := strings.TrimPrefix(*value, prefix)
	_, err := uuid.Parse(strings.TrimSuffix(filename, ".mp4"))
	return err == nil && len(filename) == len("550e8400-e29b-41d4-a716-446655440000.mp4")
}

func validFileName(value string) bool {
	return validText(value, 1, 255) && !strings.ContainsAny(value, "/\\")
}

func validVisibility(visibility model.Visibility) bool {
	return visibility == model.TeamVisibility || visibility == model.SelectedVisibility
}
