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
	ID             string         `json:"id"`
	ProjectID      string         `json:"projectId"`
	VersionID      string         `json:"versionId"`
	Title          string         `json:"title"`
	Description    string         `json:"description"`
	Status         IssueStatus    `json:"status"`
	StartMS        *int64         `json:"startMs"`
	EndMS          *int64         `json:"endMs"`
	Position       *IssuePosition `json:"position"`
	CreatedBy      string         `json:"createdBy"`
	AuthorNickname string         `json:"authorNickname"`
	ResolvedBy     *string        `json:"resolvedBy"`
	ResolvedAt     *time.Time     `json:"resolvedAt"`
	CommentCount   int            `json:"commentCount"`
	CreatedAt      time.Time      `json:"createdAt"`
	UpdatedAt      time.Time      `json:"updatedAt"`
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
	Title       string         `json:"title" binding:"required"`
	Description string         `json:"description"`
	StartMS     *int64         `json:"startMs"`
	EndMS       *int64         `json:"endMs"`
	Position    *IssuePosition `json:"position"`
}

// UpdateIssue는 보낸 필드만 바꿉니다. startMs와 endMs는 둘 다 null을 보내면 구간을 지웁니다.
type UpdateIssue struct {
	Title       *string          `json:"title"`
	Description *string          `json:"description"`
	Status      *IssueStatus     `json:"status"`
	StartMS     OptionalInt      `json:"startMs"`
	EndMS       OptionalInt      `json:"endMs"`
	Position    OptionalPosition `json:"position"`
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
	Position    OptionalPosition
}

// IssuePosition stores coordinates relative to the displayed video area.
type IssuePosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func (p *IssuePosition) UnmarshalJSON(data []byte) error {
	var axes struct {
		X *float64 `json:"x"`
		Y *float64 `json:"y"`
	}
	if err := json.Unmarshal(data, &axes); err != nil {
		return err
	}
	if axes.X == nil || axes.Y == nil {
		return ErrInvalid
	}
	p.X, p.Y = *axes.X, *axes.Y
	return nil
}

// OptionalPosition distinguishes an omitted PATCH field from an explicit null.
type OptionalPosition struct {
	Set   bool
	Value *IssuePosition
}

func (o *OptionalPosition) UnmarshalJSON(data []byte) error {
	o.Set = true
	return json.Unmarshal(data, &o.Value)
}
