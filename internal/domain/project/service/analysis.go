package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

const (
	maxAnalysisShots        = 20_000
	maxAnalysisEvents       = 5_000
	maxEvidencePerEvent     = 1_000
	maxTranscriptTextRunes  = 4_000
	maxReviewNoteRunes      = 2_000
	defaultAnalysisReviews  = 200
	maxAnalysisReviewsLimit = 500
)

var eventIDPattern = regexp.MustCompile(`^E[0-9]{4,}$`)

// Fusion payload v1.0 원문 구조입니다. 필수 필드가 빠졌는지 구분하려고 포인터를 씁니다.
type fusionPayload struct {
	SubtitleProofread *model.SubtitleProofread `json:"subtitle_proofread,omitempty"`
	SchemaVersion     *string                  `json:"schema_version"`
	Shots             []fusionShot             `json:"shots"`
	Events            []fusionEvent            `json:"events"`
	Settings          *fusionSettings          `json:"settings"`
}

type fusionShot struct {
	ShotID    *string `json:"shot_id"`
	StartMS   *int64  `json:"start_ms"`
	EndMS     *int64  `json:"end_ms"`
	StartTime *string `json:"start_time"`
	EndTime   *string `json:"end_time"`
}

type fusionEvent struct {
	EventID        *string            `json:"event_id"`
	ShotID         *string            `json:"shot_id"`
	Label          *string            `json:"label"`
	StartMS        *int64             `json:"start_ms"`
	EndMS          *int64             `json:"end_ms"`
	StartTime      *string            `json:"start_time"`
	EndTime        *string            `json:"end_time"`
	VisualScore    json.RawMessage    `json:"visual_score"`
	Threshold      *float64           `json:"threshold"`
	EvidenceStatus *string            `json:"evidence_status"`
	AudioEvents    []fusionAudio      `json:"audio_events"`
	Transcript     []fusionTranscript `json:"transcript"`
	ReviewStatus   *string            `json:"review_status"`
}

type fusionAudio struct {
	Label   *string  `json:"label"`
	StartMS *int64   `json:"start_ms"`
	EndMS   *int64   `json:"end_ms"`
	Score   *float64 `json:"score"`
}

type fusionTranscript struct {
	StartMS *int64  `json:"start_ms"`
	EndMS   *int64  `json:"end_ms"`
	Text    *string `json:"text"`
}

type fusionSettings struct {
	AnalysisUnit    *string  `json:"analysis_unit"`
	SpeechUnit      *string  `json:"speech_unit"`
	Threshold       *float64 `json:"threshold"`
	YAMNetAvailable *bool    `json:"yamnet_available"`
	AudioUnit       *string  `json:"audio_unit"`
	AudioThreshold  *float64 `json:"audio_threshold"`
}

func invalidf(format string, args ...any) error {
	return fmt.Errorf("%w: %s", model.ErrInvalid, fmt.Sprintf(format, args...))
}

// parseFusionPayload는 Fusion payload v1.0을 스키마대로 검증해 저장용 값으로 바꿉니다.
// 스키마가 additionalProperties: false이므로 정의되지 않은 필드(video 등)는 거절합니다.
// 오류 문구에 문제 필드 위치를 넣어 분석 서버 쪽에서 바로 고칠 수 있게 합니다.
func parseFusionPayload(raw json.RawMessage) (model.NewAnalysis, error) {
	if len(raw) == 0 {
		return model.NewAnalysis{}, invalidf("analysis가 비어 있습니다")
	}
	if len(raw) > model.MaxAnalysisBytes {
		return model.NewAnalysis{}, invalidf("analysis는 %d MiB 이하여야 합니다", model.MaxAnalysisBytes>>20)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	var payload fusionPayload
	if err := decoder.Decode(&payload); err != nil {
		return model.NewAnalysis{}, decodeError(err)
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return model.NewAnalysis{}, invalidf("analysis 뒤에 다른 값이 있습니다")
	}
	return validateFusionPayload(payload)
}

func validateFusionPayload(payload fusionPayload) (model.NewAnalysis, error) {
	if payload.SchemaVersion == nil {
		return model.NewAnalysis{}, invalidf("schema_version이 필요합니다")
	}
	if *payload.SchemaVersion != model.AnalysisSchemaVersion {
		return model.NewAnalysis{}, invalidf("schema_version은 %q여야 합니다", model.AnalysisSchemaVersion)
	}
	if payload.Shots == nil {
		return model.NewAnalysis{}, invalidf("shots 배열이 필요합니다")
	}
	if payload.Events == nil {
		return model.NewAnalysis{}, invalidf("events 배열이 필요합니다")
	}
	if payload.Settings == nil {
		return model.NewAnalysis{}, invalidf("settings가 필요합니다")
	}
	settings, err := parseSettings(*payload.Settings)
	if err != nil {
		return model.NewAnalysis{}, err
	}
	if len(payload.Shots) > maxAnalysisShots {
		return model.NewAnalysis{}, invalidf("shots는 %d개 이하여야 합니다", maxAnalysisShots)
	}
	if len(payload.Events) > maxAnalysisEvents {
		return model.NewAnalysis{}, invalidf("events는 %d개 이하여야 합니다", maxAnalysisEvents)
	}

	if err := validateSubtitleProofread(payload.SubtitleProofread); err != nil {
		return model.NewAnalysis{}, err
	}
	result := model.NewAnalysis{
		SubtitleProofread: payload.SubtitleProofread,
		SchemaVersion:     *payload.SchemaVersion,
		Settings:          settings,
		Shots:             make([]model.AnalysisShot, 0, len(payload.Shots)),
		Events:            make([]model.AnalysisEvent, 0, len(payload.Events)),
	}
	shotIDs := make(map[string]struct{}, len(payload.Shots))
	for i, shot := range payload.Shots {
		path := fmt.Sprintf("shots[%d]", i)
		if shot.ShotID == nil || !validText(*shot.ShotID, 1, 100) {
			return model.NewAnalysis{}, invalidf("%s.shot_id는 1~100자 문자열이어야 합니다", path)
		}
		if _, exists := shotIDs[*shot.ShotID]; exists {
			return model.NewAnalysis{}, invalidf("%s.shot_id %q가 중복됩니다", path, *shot.ShotID)
		}
		shotIDs[*shot.ShotID] = struct{}{}
		start, end, err := parseInterval(path, shot.StartMS, shot.EndMS)
		if err != nil {
			return model.NewAnalysis{}, err
		}
		if err = checkTimestamps(path, start, end, shot.StartTime, shot.EndTime); err != nil {
			return model.NewAnalysis{}, err
		}
		result.Shots = append(result.Shots, model.AnalysisShot{
			ShotID: *shot.ShotID, StartMS: start, EndMS: end,
			StartTime: model.FormatTimestamp(start), EndTime: model.FormatTimestamp(end),
		})
	}

	eventIDs := make(map[string]struct{}, len(payload.Events))
	for i, event := range payload.Events {
		path := fmt.Sprintf("events[%d]", i)
		parsed, err := parseEvent(path, event, settings, shotIDs)
		if err != nil {
			return model.NewAnalysis{}, err
		}
		if _, exists := eventIDs[parsed.SourceEventID]; exists {
			return model.NewAnalysis{}, invalidf("%s.event_id %q가 중복됩니다", path, parsed.SourceEventID)
		}
		eventIDs[parsed.SourceEventID] = struct{}{}
		result.Events = append(result.Events, parsed)
	}
	return result, nil
}

func validateSubtitleProofread(result *model.SubtitleProofread) error {
	if result == nil {
		return nil
	}
	switch result.Status {
	case "succeeded", "partial", "failed":
	default:
		return invalidf("subtitle_proofread.status가 올바르지 않습니다")
	}
	if result.Suggestions == nil || len(result.Suggestions) > maxAnalysisEvents {
		return invalidf("subtitle_proofread.suggestions는 %d개 이하 배열이어야 합니다", maxAnalysisEvents)
	}
	for i, item := range result.Suggestions {
		if item.StartMS < 0 || item.EndMS <= item.StartMS ||
			!validText(strings.ReplaceAll(item.Original, "\n", " "), 1, maxTranscriptTextRunes) ||
			!validText(strings.ReplaceAll(item.Suggestion, "\n", " "), 1, maxTranscriptTextRunes) ||
			strings.TrimSpace(item.Original) == strings.TrimSpace(item.Suggestion) {
			return invalidf("subtitle_proofread.suggestions[%d]의 시간 또는 문구가 올바르지 않습니다", i)
		}
	}
	return nil
}

func decodeError(err error) error {
	var typeError *json.UnmarshalTypeError
	if errors.As(err, &typeError) {
		field := typeError.Field
		if field == "" {
			field = "analysis"
		}
		return invalidf("%s 필드의 형식이 올바르지 않습니다(%s 값은 받을 수 없음)", field, typeError.Value)
	}
	var syntaxError *json.SyntaxError
	if errors.As(err, &syntaxError) {
		return invalidf("JSON 문법 오류(%d번째 바이트)", syntaxError.Offset)
	}
	if name, ok := strings.CutPrefix(err.Error(), "json: unknown field "); ok {
		return invalidf("정의되지 않은 필드 %s는 받을 수 없습니다", name)
	}
	return invalidf("analysis는 JSON 객체여야 합니다")
}

func parseSettings(input fusionSettings) (model.AnalysisSettings, error) {
	if input.AnalysisUnit == nil || *input.AnalysisUnit != "shot" {
		return model.AnalysisSettings{}, invalidf(`settings.analysis_unit은 "shot"이어야 합니다`)
	}
	if input.SpeechUnit == nil || *input.SpeechUnit != "shot" {
		return model.AnalysisSettings{}, invalidf(`settings.speech_unit은 "shot"이어야 합니다`)
	}
	if input.Threshold == nil || !unitInterval(*input.Threshold) {
		return model.AnalysisSettings{}, invalidf("settings.threshold는 0~1 사이 숫자여야 합니다")
	}
	if input.YAMNetAvailable == nil {
		return model.AnalysisSettings{}, invalidf("settings.yamnet_available이 필요합니다")
	}
	if input.AudioUnit != nil && *input.AudioUnit != "shot" && *input.AudioUnit != "whole" {
		return model.AnalysisSettings{}, invalidf(`settings.audio_unit은 "shot" 또는 "whole"이어야 합니다`)
	}
	if input.AudioThreshold != nil && !unitInterval(*input.AudioThreshold) {
		return model.AnalysisSettings{}, invalidf("settings.audio_threshold는 0~1 사이 숫자여야 합니다")
	}
	return model.AnalysisSettings{
		AnalysisUnit:    *input.AnalysisUnit,
		SpeechUnit:      *input.SpeechUnit,
		Threshold:       *input.Threshold,
		YAMNetAvailable: *input.YAMNetAvailable,
		AudioUnit:       input.AudioUnit,
		AudioThreshold:  input.AudioThreshold,
	}, nil
}

func parseEvent(path string, event fusionEvent, settings model.AnalysisSettings, shotIDs map[string]struct{}) (model.AnalysisEvent, error) {
	if event.EventID == nil || len(*event.EventID) > 100 || !eventIDPattern.MatchString(*event.EventID) {
		return model.AnalysisEvent{}, invalidf("%s.event_id는 E0001 같은 형식이어야 합니다", path)
	}
	if event.ShotID == nil {
		return model.AnalysisEvent{}, invalidf("%s.shot_id가 필요합니다", path)
	}
	if _, exists := shotIDs[*event.ShotID]; !exists {
		return model.AnalysisEvent{}, invalidf("%s.shot_id %q가 shots에 없습니다", path, *event.ShotID)
	}
	if event.Label == nil || (*event.Label != model.LabelPhysicalViolenceCandidate && *event.Label != model.LabelUnverifiedImpact) {
		return model.AnalysisEvent{}, invalidf("%s.label은 %s 또는 %s여야 합니다", path, model.LabelPhysicalViolenceCandidate, model.LabelUnverifiedImpact)
	}
	start, end, err := parseInterval(path, event.StartMS, event.EndMS)
	if err != nil {
		return model.AnalysisEvent{}, err
	}
	if err = checkTimestamps(path, start, end, event.StartTime, event.EndTime); err != nil {
		return model.AnalysisEvent{}, err
	}
	visualScore, err := parseVisualScore(path, *event.Label, event.VisualScore)
	if err != nil {
		return model.AnalysisEvent{}, err
	}
	if event.Threshold == nil || !unitInterval(*event.Threshold) {
		return model.AnalysisEvent{}, invalidf("%s.threshold는 0~1 사이 숫자여야 합니다", path)
	}
	// 후보 종류마다 어떤 설정 임계값을 썼는지 스키마가 정해 두었으므로 두 값이 같아야 합니다.
	if *event.Label == model.LabelPhysicalViolenceCandidate && *event.Threshold != settings.Threshold {
		return model.AnalysisEvent{}, invalidf("%s.threshold는 settings.threshold와 같아야 합니다", path)
	}
	if *event.Label == model.LabelUnverifiedImpact {
		if settings.AudioThreshold == nil {
			return model.AnalysisEvent{}, invalidf("%s가 unverified_impact이면 settings.audio_threshold가 필요합니다", path)
		}
		if *event.Threshold != *settings.AudioThreshold {
			return model.AnalysisEvent{}, invalidf("%s.threshold는 settings.audio_threshold와 같아야 합니다", path)
		}
	}
	if event.EvidenceStatus == nil || !validEvidenceStatus(*event.EvidenceStatus) {
		return model.AnalysisEvent{}, invalidf("%s.evidence_status는 audio_not_run, audio_supported, visual_only, audio_only_unverified 중 하나여야 합니다", path)
	}
	audioEvents, err := parseAudioEvents(path, event.AudioEvents)
	if err != nil {
		return model.AnalysisEvent{}, err
	}
	transcript, err := parseTranscript(path, event.Transcript)
	if err != nil {
		return model.AnalysisEvent{}, err
	}
	if event.ReviewStatus == nil || *event.ReviewStatus != model.ReviewPending {
		return model.AnalysisEvent{}, invalidf(`%s.review_status는 "pending"이어야 합니다`, path)
	}
	return model.AnalysisEvent{
		SourceEventID:  *event.EventID,
		ShotID:         *event.ShotID,
		Label:          *event.Label,
		StartMS:        start,
		EndMS:          end,
		StartTime:      model.FormatTimestamp(start),
		EndTime:        model.FormatTimestamp(end),
		VisualScore:    visualScore,
		Threshold:      *event.Threshold,
		EvidenceStatus: *event.EvidenceStatus,
		AudioEvents:    audioEvents,
		Transcript:     transcript,
		ReviewStatus:   model.ReviewPending,
	}, nil
}

// visual_score는 키가 꼭 있어야 하고, unverified_impact는 null, 영상 후보는 0~1 숫자입니다.
func parseVisualScore(path, label string, raw json.RawMessage) (*float64, error) {
	if len(raw) == 0 {
		return nil, invalidf("%s.visual_score가 필요합니다(없으면 null)", path)
	}
	if string(raw) == "null" {
		if label == model.LabelPhysicalViolenceCandidate {
			return nil, invalidf("%s.visual_score는 physical_violence_candidate에서 null일 수 없습니다", path)
		}
		return nil, nil
	}
	var score float64
	if err := json.Unmarshal(raw, &score); err != nil || !unitInterval(score) {
		return nil, invalidf("%s.visual_score는 0~1 사이 숫자 또는 null이어야 합니다", path)
	}
	if label == model.LabelUnverifiedImpact {
		return nil, invalidf("%s.visual_score는 unverified_impact에서 null이어야 합니다", path)
	}
	return &score, nil
}

func parseAudioEvents(path string, input []fusionAudio) ([]model.AudioEvidence, error) {
	if input == nil {
		return nil, invalidf("%s.audio_events 배열이 필요합니다(근거가 없으면 [])", path)
	}
	if len(input) > maxEvidencePerEvent {
		return nil, invalidf("%s.audio_events는 %d개 이하여야 합니다", path, maxEvidencePerEvent)
	}
	audioEvents := make([]model.AudioEvidence, 0, len(input))
	for i, audio := range input {
		itemPath := fmt.Sprintf("%s.audio_events[%d]", path, i)
		if audio.Label == nil || !validText(*audio.Label, 1, 100) {
			return nil, invalidf("%s.label은 1~100자 문자열이어야 합니다", itemPath)
		}
		start, end, err := parseInterval(itemPath, audio.StartMS, audio.EndMS)
		if err != nil {
			return nil, err
		}
		if audio.Score == nil || !unitInterval(*audio.Score) {
			return nil, invalidf("%s.score는 0~1 사이 숫자여야 합니다", itemPath)
		}
		audioEvents = append(audioEvents, model.AudioEvidence{Label: *audio.Label, StartMS: start, EndMS: end, Score: *audio.Score})
	}
	return audioEvents, nil
}

func parseTranscript(path string, input []fusionTranscript) ([]model.TranscriptSegment, error) {
	if input == nil {
		return nil, invalidf("%s.transcript 배열이 필요합니다(전사가 없으면 [])", path)
	}
	if len(input) > maxEvidencePerEvent {
		return nil, invalidf("%s.transcript는 %d개 이하여야 합니다", path, maxEvidencePerEvent)
	}
	transcript := make([]model.TranscriptSegment, 0, len(input))
	for i, segment := range input {
		itemPath := fmt.Sprintf("%s.transcript[%d]", path, i)
		start, end, err := parseInterval(itemPath, segment.StartMS, segment.EndMS)
		if err != nil {
			return nil, err
		}
		// 전사문은 모델 산출물을 그대로 보여 줘야 하므로 앞뒤 공백을 다듬지 않습니다.
		if segment.Text == nil || !utf8.ValidString(*segment.Text) || utf8.RuneCountInString(*segment.Text) > maxTranscriptTextRunes {
			return nil, invalidf("%s.text는 %d자 이하 문자열이어야 합니다", itemPath, maxTranscriptTextRunes)
		}
		transcript = append(transcript, model.TranscriptSegment{StartMS: start, EndMS: end, Text: *segment.Text})
	}
	return transcript, nil
}

func parseInterval(path string, start, end *int64) (int64, int64, error) {
	if start == nil || *start < 0 {
		return 0, 0, invalidf("%s.start_ms는 0 이상 정수여야 합니다", path)
	}
	if end == nil || *end <= *start {
		return 0, 0, invalidf("%s.end_ms는 start_ms보다 큰 정수여야 합니다", path)
	}
	return *start, *end, nil
}

// start_time·end_time은 ms에서 계산한 표시값이므로 ms 값과 일치하는지 확인합니다.
func checkTimestamps(path string, start, end int64, startTime, endTime *string) error {
	if startTime == nil || !timestampMatches(*startTime, start) {
		return invalidf("%s.start_time은 start_ms와 같은 HH:MM:SS.mmm 값이어야 합니다", path)
	}
	if endTime == nil || !timestampMatches(*endTime, end) {
		return invalidf("%s.end_time은 end_ms와 같은 HH:MM:SS.mmm 값이어야 합니다", path)
	}
	return nil
}

func timestampMatches(value string, ms int64) bool {
	// 스키마는 시간이 세 자리 이상이거나 앞에 0이 더 붙은 표기도 허용합니다.
	// 시간 필드를 정수로 다시 변환하지 않아 큰 값에서도 연산이 넘치지 않습니다.
	const shortest = len("00:00:00.000")
	for len(value) > shortest && value[0] == '0' {
		value = value[1:]
	}
	return ms >= 0 && value == model.FormatTimestamp(ms)
}

func unitInterval(value float64) bool {
	return value >= 0 && value <= 1
}

func validEvidenceStatus(status string) bool {
	switch status {
	case "audio_not_run", "audio_supported", "visual_only", "audio_only_unverified":
		return true
	}
	return false
}

func validReviewStatus(status string) bool {
	return status == model.ReviewPending || status == model.ReviewConfirmed || status == model.ReviewDismissed
}

// 검토 메모는 여러 줄을 허용하되 그 밖의 제어 문자는 막습니다.
func validReviewNote(note string) bool {
	if !utf8.ValidString(note) || utf8.RuneCountInString(note) > maxReviewNoteRunes {
		return false
	}
	for _, char := range note {
		if char == '\n' || char == '\t' {
			continue
		}
		if unicode.IsControl(char) || unicode.Is(unicode.Cf, char) {
			return false
		}
	}
	return true
}

func validUUID(value string) bool {
	_, err := uuid.Parse(value)
	return err == nil && len(value) == len("550e8400-e29b-41d4-a716-446655440000")
}

func (s *ProjectService) Analysis(ctx context.Context, userID, projectID, versionID string) (model.AnalysisResult, error) {
	if !validUUID(projectID) || !validUUID(versionID) {
		return model.AnalysisResult{}, model.ErrNotFound
	}
	if _, err := s.repository.Get(ctx, userID, projectID); err != nil {
		return model.AnalysisResult{}, err
	}
	return s.repository.CurrentAnalysis(ctx, projectID, versionID)
}

func (s *ProjectService) AnalysisByID(ctx context.Context, userID, projectID, analysisID string) (model.AnalysisResult, error) {
	if !validUUID(projectID) || !validUUID(analysisID) {
		return model.AnalysisResult{}, model.ErrNotFound
	}
	if _, err := s.repository.Get(ctx, userID, projectID); err != nil {
		return model.AnalysisResult{}, err
	}
	return s.repository.AnalysisByID(ctx, projectID, analysisID)
}

func (s *ProjectService) AnalysisHistory(ctx context.Context, userID, projectID, versionID string) ([]model.AnalysisOverview, error) {
	if !validUUID(projectID) || !validUUID(versionID) {
		return nil, model.ErrNotFound
	}
	if _, err := s.repository.Get(ctx, userID, projectID); err != nil {
		return nil, err
	}
	return s.repository.AnalysisHistory(ctx, projectID, versionID)
}

// SaveAnalysis는 Fusion payload를 새 분석 결과로 저장하고 그 버전의 현재 결과로 지정합니다.
// 이전 결과와 검토 기록은 이력으로 남습니다.
func (s *ProjectService) SaveAnalysis(ctx context.Context, userID, projectID, versionID string, raw json.RawMessage) (model.AnalysisResult, error) {
	if !validUUID(projectID) || !validUUID(versionID) {
		return model.AnalysisResult{}, model.ErrNotFound
	}
	analysis, err := parseFusionPayload(raw)
	if err != nil {
		return model.AnalysisResult{}, err
	}
	return s.repository.SaveAnalysis(ctx, userID, projectID, versionID, analysis)
}

// ReviewAnalysisEvent의 eventID는 서비스 이벤트 ID(UUID)를 권장합니다. 이전 클라이언트와의
// 호환을 위해 E0001 같은 payload event_id도 받으며, 이때는 그 버전의 현재 결과에서 찾습니다.
func (s *ProjectService) ReviewAnalysisEvent(ctx context.Context, userID, projectID, versionID, eventID string, input model.ReviewAnalysisEvent) (model.AnalysisEvent, error) {
	if !validUUID(projectID) || !validUUID(versionID) {
		return model.AnalysisEvent{}, model.ErrNotFound
	}
	var ref model.AnalysisEventRef
	switch {
	case validUUID(eventID):
		ref.ID = strings.ToLower(eventID)
	case len(eventID) <= 100 && eventIDPattern.MatchString(eventID):
		ref.SourceEventID = eventID
	default:
		return model.AnalysisEvent{}, model.ErrNotFound
	}
	status := strings.TrimSpace(input.ReviewStatus)
	if !validReviewStatus(status) {
		return model.AnalysisEvent{}, invalidf("reviewStatus는 pending, confirmed, dismissed 중 하나여야 합니다")
	}
	var note *string
	if input.ReviewNote != nil {
		trimmed := strings.TrimSpace(*input.ReviewNote)
		if !validReviewNote(trimmed) {
			return model.AnalysisEvent{}, invalidf("reviewNote는 %d자 이하여야 합니다", maxReviewNoteRunes)
		}
		note = &trimmed
	}
	return s.repository.ReviewAnalysisEvent(ctx, userID, projectID, versionID, ref, status, note)
}

// AnalysisReviews는 각 버전의 현재 분석 결과에서 검토 상태별 이벤트 목록을 돌려줍니다.
// status 기본값은 pending이고, all이면 모든 상태를 돌려줍니다.
func (s *ProjectService) AnalysisReviews(ctx context.Context, userID, projectID, status, versionID, limit string) ([]model.AnalysisReview, error) {
	if !validUUID(projectID) {
		return nil, model.ErrNotFound
	}
	query := model.AnalysisReviewQuery{Status: model.ReviewPending, Limit: defaultAnalysisReviews}
	switch status = strings.TrimSpace(status); {
	case status == "":
	case status == "all":
		query.Status = ""
	case validReviewStatus(status):
		query.Status = status
	default:
		return nil, invalidf("status는 pending, confirmed, dismissed, all 중 하나여야 합니다")
	}
	if versionID = strings.TrimSpace(versionID); versionID != "" {
		if !validUUID(versionID) {
			return nil, invalidf("versionId는 UUID여야 합니다")
		}
		query.VersionID = strings.ToLower(versionID)
	}
	if limit = strings.TrimSpace(limit); limit != "" {
		parsed, err := strconv.Atoi(limit)
		if err != nil || parsed < 1 || parsed > maxAnalysisReviewsLimit {
			return nil, invalidf("limit는 1~%d 사이 정수여야 합니다", maxAnalysisReviewsLimit)
		}
		query.Limit = parsed
	}
	if _, err := s.repository.Get(ctx, userID, projectID); err != nil {
		return nil, err
	}
	return s.repository.AnalysisReviews(ctx, projectID, query)
}
