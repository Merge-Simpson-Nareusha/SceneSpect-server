package repository

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

// DB의 settings·shots·audio_events·transcript JSONB는 Fusion payload와 같은 snake_case 키로 저장합니다.
// API 응답 필드 이름이 바뀌어도 저장된 값을 그대로 읽을 수 있게 API 모델과 분리합니다.
type storedSettings struct {
	AnalysisUnit    string   `json:"analysis_unit"`
	SpeechUnit      string   `json:"speech_unit"`
	Threshold       float64  `json:"threshold"`
	YAMNetAvailable bool     `json:"yamnet_available"`
	AudioUnit       *string  `json:"audio_unit,omitempty"`
	AudioThreshold  *float64 `json:"audio_threshold,omitempty"`

	Subtitles *storedSubtitles `json:"subtitle_proofread,omitempty"`
}

type storedSubtitles struct {
	Status      string             `json:"status"`
	Suggestions []storedSuggestion `json:"suggestions"`
}

type storedSuggestion struct {
	StartMS    *int64 `json:"start_ms"`
	EndMS      *int64 `json:"end_ms"`
	Original   string `json:"original"`
	Suggestion string `json:"suggestion"`
}

type storedShot struct {
	ShotID  string `json:"shot_id"`
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
}

type storedAudio struct {
	Label   string  `json:"label"`
	StartMS int64   `json:"start_ms"`
	EndMS   int64   `json:"end_ms"`
	Score   float64 `json:"score"`
}

type storedTranscript struct {
	StartMS int64  `json:"start_ms"`
	EndMS   int64  `json:"end_ms"`
	Text    string `json:"text"`
}

const analysisEventColumns = `e.id,e.analysis_id,e.source_event_id,e.shot_id,e.label,e.start_ms,e.end_ms,e.visual_score,e.threshold,
	e.evidence_status,e.audio_events,e.transcript,e.review_status,e.review_note,e.reviewed_by,e.reviewed_at`

const analysisResultColumns = `r.id,r.project_id,r.version_id,r.schema_version,r.settings,r.shots,r.is_current,r.created_by,r.created_at`

// SaveAnalysis는 새 결과 ID와 이벤트 ID를 부여해 저장하고, 같은 버전의 이전 결과는 이력으로 돌립니다.
func (r *PostgresRepository) SaveAnalysis(ctx context.Context, userID, projectID, versionID string, input model.NewAnalysis) (model.AnalysisResult, error) {
	settings, err := json.Marshal(toStoredSettings(input.Settings, input.SubtitleProofread))
	if err != nil {
		return model.AnalysisResult{}, err
	}
	shots := make([]storedShot, len(input.Shots))
	for i, shot := range input.Shots {
		shots[i] = storedShot{ShotID: shot.ShotID, StartMS: shot.StartMS, EndMS: shot.EndMS}
	}
	shotsJSON, err := json.Marshal(shots)
	if err != nil {
		return model.AnalysisResult{}, err
	}
	result := model.AnalysisResult{
		SubtitleProofread: input.SubtitleProofread,
		ID:                uuid.NewString(),
		ProjectID:         projectID,
		VersionID:         versionID,
		SchemaVersion:     input.SchemaVersion,
		IsCurrent:         true,
		Settings:          input.Settings,
		Shots:             input.Shots,
		Events:            make([]model.AnalysisEvent, len(input.Events)),
		CreatedBy:         &userID,
	}
	rows := make([][]any, len(input.Events))
	for i, event := range input.Events {
		event.ID = uuid.NewString()
		event.AnalysisID = result.ID
		event.ReviewStatus = model.ReviewPending
		audioJSON, err := json.Marshal(toStoredAudio(event.AudioEvents))
		if err != nil {
			return model.AnalysisResult{}, err
		}
		transcriptJSON, err := json.Marshal(toStoredTranscript(event.Transcript))
		if err != nil {
			return model.AnalysisResult{}, err
		}
		rows[i] = []any{event.ID, event.AnalysisID, event.SourceEventID, event.ShotID, event.Label, event.StartMS, event.EndMS,
			event.VisualScore, event.Threshold, event.EvidenceStatus, audioJSON, transcriptJSON, event.ReviewStatus}
		result.Events[i] = event
		result.Summary.Add(event.ReviewStatus)
	}

	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return model.AnalysisResult{}, err
	}
	defer tx.Rollback(ctx)
	if err = requireProjectEditor(ctx, tx, userID, projectID); err != nil {
		return model.AnalysisResult{}, err
	}
	var lockedVersion string
	if err = tx.QueryRow(ctx, `SELECT id FROM project_versions WHERE project_id=$1 AND id=$2 FOR UPDATE`, projectID, versionID).Scan(&lockedVersion); err != nil {
		return model.AnalysisResult{}, normalizeError(err)
	}
	if _, err = tx.Exec(ctx, `UPDATE project_analysis_results SET is_current=false WHERE version_id=$1 AND is_current`, versionID); err != nil {
		return model.AnalysisResult{}, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO project_analysis_results(id,project_id,version_id,schema_version,settings,shots,is_current,created_by)
		VALUES($1,$2,$3,$4,$5,$6,true,$7) RETURNING created_at`,
		result.ID, projectID, versionID, result.SchemaVersion, settings, shotsJSON, userID).Scan(&result.CreatedAt)
	if err != nil {
		return model.AnalysisResult{}, normalizeError(err)
	}
	if len(rows) > 0 {
		_, err = tx.CopyFrom(ctx, pgx.Identifier{"project_analysis_events"},
			[]string{"id", "analysis_id", "source_event_id", "shot_id", "label", "start_ms", "end_ms",
				"visual_score", "threshold", "evidence_status", "audio_events", "transcript", "review_status"},
			pgx.CopyFromRows(rows))
		if err != nil {
			return model.AnalysisResult{}, normalizeError(err)
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE project_versions SET analysis_status='COMPLETED',updated_at=now() WHERE id=$1`, versionID); err != nil {
		return model.AnalysisResult{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return model.AnalysisResult{}, normalizeError(err)
	}
	// 조회 API와 같은 순서(시작 시각, payload event_id)로 돌려줍니다.
	slices.SortStableFunc(result.Events, func(a, b model.AnalysisEvent) int {
		return cmp.Or(cmp.Compare(a.StartMS, b.StartMS), strings.Compare(a.SourceEventID, b.SourceEventID))
	})
	return result, nil
}

func (r *PostgresRepository) CurrentAnalysis(ctx context.Context, projectID, versionID string) (model.AnalysisResult, error) {
	return r.analysis(ctx, `SELECT `+analysisResultColumns+` FROM project_analysis_results r
		WHERE r.project_id=$1 AND r.version_id=$2 AND r.is_current`, projectID, versionID)
}

func (r *PostgresRepository) AnalysisByID(ctx context.Context, projectID, analysisID string) (model.AnalysisResult, error) {
	return r.analysis(ctx, `SELECT `+analysisResultColumns+` FROM project_analysis_results r
		WHERE r.project_id=$1 AND r.id=$2`, projectID, analysisID)
}

func (r *PostgresRepository) analysis(ctx context.Context, query string, args ...any) (model.AnalysisResult, error) {
	var result model.AnalysisResult
	var settings, shots []byte
	err := r.Pool.QueryRow(ctx, query, args...).Scan(&result.ID, &result.ProjectID, &result.VersionID, &result.SchemaVersion,
		&settings, &shots, &result.IsCurrent, &result.CreatedBy, &result.CreatedAt)
	if err != nil {
		return model.AnalysisResult{}, normalizeError(err)
	}
	if result.Settings, result.SubtitleProofread, err = fromStoredSettings(settings); err != nil {
		return model.AnalysisResult{}, err
	}
	if result.Shots, err = fromStoredShots(shots); err != nil {
		return model.AnalysisResult{}, err
	}
	rows, err := r.Pool.Query(ctx, `SELECT `+analysisEventColumns+` FROM project_analysis_events e
		WHERE e.analysis_id=$1 ORDER BY e.start_ms,e.source_event_id`, result.ID)
	if err != nil {
		return model.AnalysisResult{}, err
	}
	defer rows.Close()
	result.Events = make([]model.AnalysisEvent, 0)
	for rows.Next() {
		event, err := scanAnalysisEvent(rows)
		if err != nil {
			return model.AnalysisResult{}, err
		}
		result.Events = append(result.Events, event)
		result.Summary.Add(event.ReviewStatus)
	}
	return result, rows.Err()
}

func (r *PostgresRepository) AnalysisHistory(ctx context.Context, projectID, versionID string) ([]model.AnalysisOverview, error) {
	rows, err := r.Pool.Query(ctx, `SELECT r.id,r.version_id,r.schema_version,r.is_current,r.created_by,r.created_at,
			count(e.id),
			count(e.id) FILTER (WHERE e.review_status='pending'),
			count(e.id) FILTER (WHERE e.review_status='confirmed'),
			count(e.id) FILTER (WHERE e.review_status='dismissed')
		FROM project_analysis_results r LEFT JOIN project_analysis_events e ON e.analysis_id=r.id
		WHERE r.project_id=$1 AND r.version_id=$2
		GROUP BY r.id ORDER BY r.created_at DESC,r.id`, projectID, versionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := make([]model.AnalysisOverview, 0)
	for rows.Next() {
		var item model.AnalysisOverview
		if err := rows.Scan(&item.ID, &item.VersionID, &item.SchemaVersion, &item.IsCurrent, &item.CreatedBy, &item.CreatedAt,
			&item.Summary.Total, &item.Summary.Pending, &item.Summary.Confirmed, &item.Summary.Dismissed); err != nil {
			return nil, err
		}
		history = append(history, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(history) == 0 {
		// 결과가 없을 때만 버전이 실제로 있는지 확인해 빈 이력과 없는 버전을 구분합니다.
		if _, err := r.Version(ctx, projectID, versionID); err != nil {
			return nil, err
		}
	}
	return history, nil
}

func (r *PostgresRepository) ReviewAnalysisEvent(ctx context.Context, userID, projectID, versionID string, ref model.AnalysisEventRef, status string, note *string) (model.AnalysisEvent, error) {
	tx, err := r.Pool.Begin(ctx)
	if err != nil {
		return model.AnalysisEvent{}, err
	}
	defer tx.Rollback(ctx)
	if err = requireProjectEditor(ctx, tx, userID, projectID); err != nil {
		return model.AnalysisEvent{}, err
	}
	var eventID, sourceEventID *string
	if ref.ID != "" {
		eventID = &ref.ID
	} else {
		sourceEventID = &ref.SourceEventID
	}
	// 서비스 이벤트 ID는 그 버전의 모든 결과(이력 포함)에서 찾고,
	// payload event_id는 재분석마다 다시 매겨지므로 현재 결과에서만 찾습니다.
	row := tx.QueryRow(ctx, `UPDATE project_analysis_events e SET
			review_status=$4::text,
			review_note=COALESCE($5::text,e.review_note),
			reviewed_by=CASE WHEN $4::text='pending' THEN NULL ELSE $6::uuid END,
			reviewed_at=CASE WHEN $4::text='pending' THEN NULL ELSE now() END
		FROM project_analysis_results r
		WHERE r.id=e.analysis_id AND r.project_id=$1 AND r.version_id=$2
			AND (($3::uuid IS NOT NULL AND e.id=$3::uuid) OR ($7::text IS NOT NULL AND r.is_current AND e.source_event_id=$7::text))
		RETURNING `+analysisEventColumns, projectID, versionID, eventID, status, note, userID, sourceEventID)
	event, err := scanAnalysisEvent(row)
	if err != nil {
		return model.AnalysisEvent{}, normalizeError(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return model.AnalysisEvent{}, normalizeError(err)
	}
	return event, nil
}

func (r *PostgresRepository) AnalysisReviews(ctx context.Context, projectID string, query model.AnalysisReviewQuery) ([]model.AnalysisReview, error) {
	var versionID *string
	if query.VersionID != "" {
		versionID = &query.VersionID
	}
	rows, err := r.Pool.Query(ctx, `SELECT v.id,v.version_number,v.file_name,v.video_url,v.is_current,`+analysisEventColumns+`
		FROM project_analysis_results r
		JOIN project_versions v ON v.id=r.version_id
		JOIN project_analysis_events e ON e.analysis_id=r.id
		WHERE r.project_id=$1 AND r.is_current
			AND ($2::text='' OR e.review_status=$2::text)
			AND ($3::uuid IS NULL OR r.version_id=$3::uuid)
		ORDER BY v.version_number DESC,e.start_ms,e.source_event_id
		LIMIT $4`, projectID, query.Status, versionID, query.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reviews := make([]model.AnalysisReview, 0)
	for rows.Next() {
		var review model.AnalysisReview
		var audio, transcript []byte
		event := &review.Event
		if err := rows.Scan(&review.Version.ID, &review.Version.VersionNumber, &review.Version.FileName, &review.Version.VideoURL, &review.Version.IsCurrent,
			&event.ID, &event.AnalysisID, &event.SourceEventID, &event.ShotID, &event.Label, &event.StartMS, &event.EndMS,
			&event.VisualScore, &event.Threshold, &event.EvidenceStatus, &audio, &transcript,
			&event.ReviewStatus, &event.ReviewNote, &event.ReviewedBy, &event.ReviewedAt); err != nil {
			return nil, err
		}
		if err := finishAnalysisEvent(event, audio, transcript); err != nil {
			return nil, err
		}
		reviews = append(reviews, review)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return reviews, nil
}

func scanAnalysisEvent(row pgx.Row) (model.AnalysisEvent, error) {
	var event model.AnalysisEvent
	var audio, transcript []byte
	var reviewedAt *time.Time
	if err := row.Scan(&event.ID, &event.AnalysisID, &event.SourceEventID, &event.ShotID, &event.Label, &event.StartMS, &event.EndMS,
		&event.VisualScore, &event.Threshold, &event.EvidenceStatus, &audio, &transcript,
		&event.ReviewStatus, &event.ReviewNote, &event.ReviewedBy, &reviewedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return model.AnalysisEvent{}, model.ErrNotFound
		}
		return model.AnalysisEvent{}, err
	}
	event.ReviewedAt = reviewedAt
	return event, finishAnalysisEvent(&event, audio, transcript)
}

func finishAnalysisEvent(event *model.AnalysisEvent, audio, transcript []byte) error {
	event.StartTime = model.FormatTimestamp(event.StartMS)
	event.EndTime = model.FormatTimestamp(event.EndMS)
	var storedAudioEvents []storedAudio
	if err := json.Unmarshal(audio, &storedAudioEvents); err != nil {
		return err
	}
	event.AudioEvents = make([]model.AudioEvidence, len(storedAudioEvents))
	for i, item := range storedAudioEvents {
		event.AudioEvents[i] = model.AudioEvidence{Label: item.Label, StartMS: item.StartMS, EndMS: item.EndMS, Score: item.Score}
	}
	var storedSegments []storedTranscript
	if err := json.Unmarshal(transcript, &storedSegments); err != nil {
		return err
	}
	event.Transcript = make([]model.TranscriptSegment, len(storedSegments))
	for i, item := range storedSegments {
		event.Transcript[i] = model.TranscriptSegment{StartMS: item.StartMS, EndMS: item.EndMS, Text: item.Text}
	}
	return nil
}

func toStoredSettings(settings model.AnalysisSettings, subtitles *model.SubtitleProofread) storedSettings {
	stored := storedSettings{
		AnalysisUnit:    settings.AnalysisUnit,
		SpeechUnit:      settings.SpeechUnit,
		Threshold:       settings.Threshold,
		YAMNetAvailable: settings.YAMNetAvailable,
		AudioUnit:       settings.AudioUnit,
		AudioThreshold:  settings.AudioThreshold,
	}
	if subtitles != nil {
		rows := make([]storedSuggestion, len(subtitles.Suggestions))
		for i, item := range subtitles.Suggestions {
			rows[i] = storedSuggestion(item)
		}
		stored.Subtitles = &storedSubtitles{Status: subtitles.Status, Suggestions: rows}
	}
	return stored
}

func fromStoredSettings(raw []byte) (model.AnalysisSettings, *model.SubtitleProofread, error) {
	var stored storedSettings
	if err := json.Unmarshal(raw, &stored); err != nil {
		return model.AnalysisSettings{}, nil, err
	}
	var subtitles *model.SubtitleProofread
	if stored.Subtitles != nil {
		rows := make([]model.SubtitleSuggestion, len(stored.Subtitles.Suggestions))
		for i, item := range stored.Subtitles.Suggestions {
			rows[i] = model.SubtitleSuggestion(item)
		}
		subtitles = &model.SubtitleProofread{Status: stored.Subtitles.Status, Suggestions: rows}
	}
	return model.AnalysisSettings{
		AnalysisUnit:    stored.AnalysisUnit,
		SpeechUnit:      stored.SpeechUnit,
		Threshold:       stored.Threshold,
		YAMNetAvailable: stored.YAMNetAvailable,
		AudioUnit:       stored.AudioUnit,
		AudioThreshold:  stored.AudioThreshold,
	}, subtitles, nil
}

func fromStoredShots(raw []byte) ([]model.AnalysisShot, error) {
	var stored []storedShot
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, err
	}
	shots := make([]model.AnalysisShot, len(stored))
	for i, shot := range stored {
		shots[i] = model.AnalysisShot{
			ShotID: shot.ShotID, StartMS: shot.StartMS, EndMS: shot.EndMS,
			StartTime: model.FormatTimestamp(shot.StartMS), EndTime: model.FormatTimestamp(shot.EndMS),
		}
	}
	return shots, nil
}

func toStoredAudio(items []model.AudioEvidence) []storedAudio {
	stored := make([]storedAudio, len(items))
	for i, item := range items {
		stored[i] = storedAudio{Label: item.Label, StartMS: item.StartMS, EndMS: item.EndMS, Score: item.Score}
	}
	return stored
}

func toStoredTranscript(items []model.TranscriptSegment) []storedTranscript {
	stored := make([]storedTranscript, len(items))
	for i, item := range items {
		stored[i] = storedTranscript{StartMS: item.StartMS, EndMS: item.EndMS, Text: item.Text}
	}
	return stored
}
