package model

import (
	"encoding/json"
	"fmt"
	"time"
)

// AnalysisSchemaVersion은 서비스가 받는 Fusion payload 버전입니다.
const AnalysisSchemaVersion = "1.0"

// MaxAnalysisBytes는 Fusion payload 하나의 상한입니다. 전사문이 긴 영상도 들어가도록
// 일반 JSON 요청(1 MiB)보다 크게 둡니다.
const MaxAnalysisBytes = 8 << 20

const (
	ReviewPending   = "pending"
	ReviewConfirmed = "confirmed"
	ReviewDismissed = "dismissed"
)

const (
	LabelPhysicalViolenceCandidate = "physical_violence_candidate"
	LabelUnverifiedImpact          = "unverified_impact"
)

// AnalysisSettings는 Fusion이 후보를 만들 때 쓴 설정입니다.
type AnalysisSettings struct {
	AnalysisUnit    string   `json:"analysisUnit"`
	SpeechUnit      string   `json:"speechUnit"`
	Threshold       float64  `json:"threshold"`
	YAMNetAvailable bool     `json:"yamnetAvailable"`
	AudioUnit       *string  `json:"audioUnit"`
	AudioThreshold  *float64 `json:"audioThreshold"`
}

type AnalysisShot struct {
	ShotID    string `json:"shotId"`
	StartMS   int64  `json:"startMs"`
	EndMS     int64  `json:"endMs"`
	StartTime string `json:"startTime"`
	EndTime   string `json:"endTime"`
}

type AudioEvidence struct {
	Label   string  `json:"label"`
	StartMS int64   `json:"startMs"`
	EndMS   int64   `json:"endMs"`
	Score   float64 `json:"score"`
}

type TranscriptSegment struct {
	StartMS int64  `json:"startMs"`
	EndMS   int64  `json:"endMs"`
	Text    string `json:"text"`
}

// AnalysisEvent는 담당자가 확인할 후보 구간과 근거입니다. ID는 서비스가 부여하고,
// SourceEventID는 Fusion payload 안의 event_id(재분석마다 다시 매겨짐)입니다.
type AnalysisEvent struct {
	ID             string              `json:"id"`
	AnalysisID     string              `json:"analysisId"`
	SourceEventID  string              `json:"sourceEventId"`
	ShotID         string              `json:"shotId"`
	Label          string              `json:"label"`
	StartMS        int64               `json:"startMs"`
	EndMS          int64               `json:"endMs"`
	StartTime      string              `json:"startTime"`
	EndTime        string              `json:"endTime"`
	VisualScore    *float64            `json:"visualScore"`
	Threshold      float64             `json:"threshold"`
	EvidenceStatus string              `json:"evidenceStatus"`
	AudioEvents    []AudioEvidence     `json:"audioEvents"`
	Transcript     []TranscriptSegment `json:"transcript"`
	ReviewStatus   string              `json:"reviewStatus"`
	ReviewNote     string              `json:"reviewNote"`
	ReviewedBy     *string             `json:"reviewedBy"`
	ReviewedAt     *time.Time          `json:"reviewedAt"`
}

type AnalysisReviewSummary struct {
	Total     int `json:"total"`
	Pending   int `json:"pending"`
	Confirmed int `json:"confirmed"`
	Dismissed int `json:"dismissed"`
}

// Add는 이벤트 하나의 검토 상태를 집계에 더합니다.
func (s *AnalysisReviewSummary) Add(status string) {
	s.Total++
	switch status {
	case ReviewPending:
		s.Pending++
	case ReviewConfirmed:
		s.Confirmed++
	case ReviewDismissed:
		s.Dismissed++
	}
}

// SubtitleProofread는 영상 전체 분석과 별개로 완료되거나 실패할 수 있습니다.
type SubtitleProofread struct {
	Status      string               `json:"status"`
	Suggestions []SubtitleSuggestion `json:"suggestions"`
}

type SubtitleSuggestion struct {
	// 0초에 시작하는 자막과 누락된 시각을 구분합니다.
	StartMS    *int64 `json:"startMs"`
	EndMS      *int64 `json:"endMs"`
	Original   string `json:"original"`
	Suggestion string `json:"suggestion"`
}

// AnalysisResult는 서비스가 결과 ID를 부여해 저장한 분석 결과 하나입니다.
// 영상 파일 정보는 payload가 아니라 VersionID로 연결된 영상 버전에서 가져옵니다.
type AnalysisResult struct {
	ID            string                `json:"id"`
	ProjectID     string                `json:"projectId"`
	VersionID     string                `json:"versionId"`
	SchemaVersion string                `json:"schemaVersion"`
	IsCurrent     bool                  `json:"isCurrent"`
	Settings      AnalysisSettings      `json:"settings"`
	Shots         []AnalysisShot        `json:"shots"`
	Events        []AnalysisEvent       `json:"events"`
	Summary       AnalysisReviewSummary `json:"summary"`
	CreatedBy     *string               `json:"createdBy"`
	CreatedAt     time.Time             `json:"createdAt"`

	SubtitleProofread *SubtitleProofread `json:"subtitleProofread,omitempty"`
}

// AnalysisOverview는 분석 이력 목록에 쓰는 요약입니다.
type AnalysisOverview struct {
	ID            string                `json:"id"`
	VersionID     string                `json:"versionId"`
	SchemaVersion string                `json:"schemaVersion"`
	IsCurrent     bool                  `json:"isCurrent"`
	Summary       AnalysisReviewSummary `json:"summary"`
	CreatedBy     *string               `json:"createdBy"`
	CreatedAt     time.Time             `json:"createdAt"`
}

// NewAnalysis는 검증을 마친 Fusion payload입니다. Events의 ID와 검토 필드는 저장할 때 채웁니다.
type NewAnalysis struct {
	SchemaVersion string
	Settings      AnalysisSettings
	Shots         []AnalysisShot
	Events        []AnalysisEvent

	SubtitleProofread *SubtitleProofread
}

type AnalysisReviewVersion struct {
	ID            string `json:"id"`
	VersionNumber int    `json:"versionNumber"`
	FileName      string `json:"fileName"`
	VideoURL      string `json:"videoUrl"`
	IsCurrent     bool   `json:"isCurrent"`
}

// AnalysisReview는 검토 목록의 한 줄로, 이벤트와 연결된 영상 버전 정보를 함께 담습니다.
type AnalysisReview struct {
	Version AnalysisReviewVersion `json:"version"`
	Event   AnalysisEvent         `json:"event"`
}

// AnalysisReviewQuery의 Status가 빈 문자열이면 모든 검토 상태를 돌려줍니다.
type AnalysisReviewQuery struct {
	Status    string
	VersionID string
	Limit     int
}

// AnalysisEventRef는 서비스 이벤트 ID 또는 현재 결과 안의 payload event_id 중 하나로 이벤트를 가리킵니다.
type AnalysisEventRef struct {
	ID            string
	SourceEventID string
}

type SaveAnalysis struct {
	Analysis json.RawMessage `json:"analysis" binding:"required"`
}

type ReviewAnalysisEvent struct {
	ReviewStatus string  `json:"reviewStatus" binding:"required"`
	ReviewNote   *string `json:"reviewNote"`
}

// FormatTimestamp는 ms를 Fusion payload와 같은 HH:MM:SS.mmm 문자열로 바꿉니다.
func FormatTimestamp(ms int64) string {
	hours := ms / 3_600_000
	minutes := ms / 60_000 % 60
	seconds := ms / 1000 % 60
	return fmt.Sprintf("%02d:%02d:%02d.%03d", hours, minutes, seconds, ms%1000)
}
