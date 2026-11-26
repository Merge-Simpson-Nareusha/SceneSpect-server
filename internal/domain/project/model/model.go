package model

import (
	"encoding/json"
	"time"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

var (
	ErrInvalid   = response.ErrInvalid
	ErrConflict  = response.ErrConflict
	ErrForbidden = response.ErrForbidden
	ErrNotFound  = response.ErrNotFound
)

type AccessLevel string
type Visibility string

const (
	ViewerAccess  AccessLevel = "VIEWER"
	EditorAccess  AccessLevel = "EDITOR"
	ManagerAccess AccessLevel = "MANAGER"
)

const (
	TeamVisibility     Visibility = "TEAM"
	SelectedVisibility Visibility = "SELECTED"
)

type ProjectStatus string

const (
	InProgressStatus ProjectStatus = "IN_PROGRESS"
	PausedStatus     ProjectStatus = "PAUSED"
	CompletedStatus  ProjectStatus = "COMPLETED"
)

func (s ProjectStatus) Valid() bool {
	switch s {
	case InProgressStatus, PausedStatus, CompletedStatus:
		return true
	default:
		return false
	}
}

func (s *ProjectStatus) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	status := ProjectStatus(value)
	if !status.Valid() {
		return ErrInvalid
	}
	*s = status
	return nil
}

type RequestStatus string

const (
	PendingStatus  RequestStatus = "PENDING"
	AcceptedStatus RequestStatus = "ACCEPTED"
	RejectedStatus RequestStatus = "REJECTED"
)

type Project struct {
	ID           string        `json:"id"`
	TeamID       string        `json:"teamId"`
	Name         string        `json:"name"`
	Description  string        `json:"description"`
	ThumbnailURL *string       `json:"thumbnailUrl,omitempty"`
	VideoURL     *string       `json:"videoUrl,omitempty"`
	Visibility   Visibility    `json:"visibility"`
	Status       ProjectStatus `json:"status"`
	CreatedBy    string        `json:"createdBy"`
	AccessLevel  AccessLevel   `json:"accessLevel"`
	CreatedAt    time.Time     `json:"createdAt"`
	UpdatedAt    time.Time     `json:"updatedAt"`
}

type AnalysisStatus string

const AnalysisNotConfigured AnalysisStatus = "NOT_CONFIGURED"

type ProjectVersion struct {
	ID             string         `json:"id"`
	ProjectID      string         `json:"projectId"`
	VersionNumber  int            `json:"versionNumber"`
	FileName       string         `json:"fileName"`
	VideoURL       string         `json:"videoUrl"`
	IsCurrent      bool           `json:"isCurrent"`
	AnalysisStatus AnalysisStatus `json:"analysisStatus"`
	CreatedBy      string         `json:"createdBy"`
	CreatedAt      time.Time      `json:"createdAt"`
}

type CreateProject struct {
	Name          string     `json:"name" binding:"required"`
	Description   string     `json:"description"`
	ThumbnailURL  *string    `json:"thumbnailUrl"`
	VideoURL      *string    `json:"videoUrl"`
	VideoFileName string     `json:"videoFileName"`
	Visibility    Visibility `json:"visibility"`
}

type CreateVersion struct {
	VideoURL string `json:"videoUrl" binding:"required"`
	FileName string `json:"fileName"`
}

type SetCurrentVersion struct {
	VersionID string `json:"versionId" binding:"required"`
}

type ChecklistItem struct {
	ID      string `json:"id" binding:"required"`
	Label   string `json:"label" binding:"required"`
	Checked bool   `json:"checked"`
}

type SaveChecklist struct {
	Items []ChecklistItem `json:"items" binding:"required"`
}

type ApprovalSettings struct {
	ProjectID               string    `json:"projectId"`
	VersionApprovalRequired bool      `json:"versionApprovalRequired"`
	UpdatedAt               time.Time `json:"updatedAt"`
}

type UpdateApprovalSettings struct {
	VersionApprovalRequired *bool `json:"versionApprovalRequired" binding:"required"`
}

type UpdateProject struct {
	Name         *string       `json:"name"`
	Description  *string       `json:"description"`
	ThumbnailURL *string       `json:"thumbnailUrl"`
	Visibility   Visibility    `json:"visibility"`
	Status       ProjectStatus `json:"status"`
}

type AccessRequest struct {
	ID          string        `json:"id"`
	ProjectID   string        `json:"projectId"`
	UserID      string        `json:"userId"`
	Nickname    string        `json:"nickname,omitempty"`
	AccessLevel AccessLevel   `json:"accessLevel"`
	Message     string        `json:"message"`
	Status      RequestStatus `json:"status"`
	CreatedAt   time.Time     `json:"createdAt"`
}

type DeleteRequest struct {
	ID        string        `json:"id"`
	ProjectID string        `json:"projectId"`
	UserID    string        `json:"userId"`
	Nickname  string        `json:"nickname,omitempty"`
	Message   string        `json:"message"`
	Status    RequestStatus `json:"status"`
	CreatedAt time.Time     `json:"createdAt"`
}

type ReviewRequest struct {
	Accept bool `json:"accept"`
}

type GrantAccess struct {
	AccessLevel AccessLevel `json:"accessLevel" binding:"required"`
}

type RequestAccess struct {
	AccessLevel AccessLevel `json:"accessLevel"`
	Message     string      `json:"message"`
}

type RequestDeletion struct {
	Message string `json:"message"`
}

type ProjectMember struct {
	UserID      string      `json:"userId"`
	Nickname    string      `json:"nickname"`
	AvatarURL   string      `json:"avatarUrl,omitempty"`
	TeamRole    string      `json:"teamRole"`
	AccessLevel AccessLevel `json:"accessLevel,omitempty"`
	GrantedAt   *time.Time  `json:"grantedAt,omitempty"`
}
