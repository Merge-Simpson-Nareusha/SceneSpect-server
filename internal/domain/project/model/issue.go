package model

import (
	"encoding/json"
	"time"
)

// IssueStatus는 사용자가 작성한 이슈의 처리 상태입니다.
type IssueStatus string

const (
	IssueOpen     IssueStatus = "OPEN"
	IssueResolved IssueStatus = "RESOLVED"
)

func (s IssueStatus) Valid() bool { return s == IssueOpen || s == IssueResolved }

// Issue는 영상 버전에 사용자가 직접 남긴 이슈입니다.
type Issue struct {
	ID             string      `json:"id"`
	ProjectID      string      `json:"projectId"`
	VersionID      string      `json:"versionId"`
	Title          string      `json:"title"`
	Description    string      `json:"description"`
	Status         IssueStatus `json:"status"`
	StartMS        *int64      `json:"startMs"`
	EndMS          *int64      `json:"endMs"`
	CreatedBy      string      `json:"createdBy"`
	AuthorNickname string      `json:"authorNickname"`
	ResolvedBy     *string     `json:"resolvedBy"`
	ResolvedAt     *time.Time  `json:"resolvedAt"`
	CommentCount   int         `json:"commentCount"`
	CreatedAt      time.Time   `json:"createdAt"`
	UpdatedAt      time.Time   `json:"updatedAt"`
}

// IssueComment는 이슈에 달린 댓글입니다.
type IssueComment struct {
	ID             string    `json:"id"`
	IssueID        string    `json:"issueId"`
	Body           string    `json:"body"`
	CreatedBy      string    `json:"createdBy"`
	AuthorNickname string    `json:"authorNickname"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

type CreateIssue struct {
	Title       string `json:"title" binding:"required"`
	Description string `json:"description"`
	StartMS     *int64 `json:"startMs"`
	EndMS       *int64 `json:"endMs"`
}

// UpdateIssue는 보낸 필드만 바꿉니다. startMs와 endMs는 둘 다 null을 보내면 구간을 지웁니다.
type UpdateIssue struct {
	Title       *string      `json:"title"`
	Description *string      `json:"description"`
	Status      *IssueStatus `json:"status"`
	StartMS     OptionalInt  `json:"startMs"`
	EndMS       OptionalInt  `json:"endMs"`
}

// IssueQuery는 이슈 목록 조회 조건입니다. 빈 값은 조건 없음입니다.
type IssueQuery struct {
	VersionID string
	Status    IssueStatus
}

type CreateIssueComment struct {
	Body string `json:"body" binding:"required"`
}

type UpdateIssueComment struct {
	Body string `json:"body" binding:"required"`
}

// OptionalInt는 JSON에서 필드 생략, null, 값을 구분합니다.
type OptionalInt struct {
	Set   bool
	Value *int64
}

func (o *OptionalInt) UnmarshalJSON(data []byte) error {
	o.Set = true
	if string(data) == "null" {
		o.Value = nil
		return nil
	}
	var value int64
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	o.Value = &value
	return nil
}

// IssueChange는 서비스가 기존 값과 합쳐 검증한 뒤 저장소에 넘기는 이슈 변경 값입니다.
type IssueChange struct {
	Title       string
	Description string
	Status      IssueStatus
	StartMS     *int64
	EndMS       *int64
}
