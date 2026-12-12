package repository

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/service"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/migrations"
)

// 이 테스트는 실제 PostgreSQL에서 분석 결과 SQL을 확인합니다. 마이그레이션을 적용하므로
// 운영 DB가 아닌 빈 테스트 DB 주소를 SCENESPECT_TEST_DATABASE_URL에 넣어 실행합니다.
func analysisTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	databaseURL := os.Getenv("SCENESPECT_TEST_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("SCENESPECT_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	if err := migrations.Up(ctx, databaseURL); err != nil {
		t.Fatalf("migrations: %v", err)
	}
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

type analysisFixture struct {
	leader, member, project, version string
}

func newAnalysisFixture(t *testing.T, pool *pgxpool.Pool) analysisFixture {
	t.Helper()
	ctx := context.Background()
	suffix := uuid.NewString()[:8]
	f := analysisFixture{leader: uuid.NewString(), member: uuid.NewString(), project: uuid.NewString(), version: uuid.NewString()}
	team := uuid.NewString()
	statements := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users(id,email,username,nickname) VALUES($1,$2,$3,$3),($4,$5,$6,$6)`,
			[]any{f.leader, "leader-" + suffix + "@example.test", "leader-" + suffix, f.member, "member-" + suffix + "@example.test", "member-" + suffix}},
		{`INSERT INTO teams(id,name,join_code,created_by) VALUES($1,$2,$3,$4)`, []any{team, "team-" + suffix, suffix, f.leader}},
		{`INSERT INTO team_members(team_id,user_id,nickname,role) VALUES($1,$2,'leader','LEADER'),($1,$3,'member','MEMBER')`, []any{team, f.leader, f.member}},
		{`INSERT INTO projects(id,team_id,name,created_by) VALUES($1,$2,'analysis',$3)`, []any{f.project, team, f.leader}},
		{`INSERT INTO project_versions(id,project_id,version_number,file_name,video_url,is_current,created_by)
			VALUES($1,$2,1,'clip.mp4','/media/clip.mp4',true,$3)`, []any{f.version, f.project, f.leader}},
	}
	for _, statement := range statements {
		if _, err := pool.Exec(ctx, statement.sql, statement.args...); err != nil {
			t.Fatalf("fixture %q: %v", statement.sql, err)
		}
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM teams WHERE id=$1`, team)
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id IN ($1,$2)`, f.leader, f.member)
	})
	return f
}

func sampleNewAnalysis(firstLabel string) model.NewAnalysis {
	score := 0.91
	audioThreshold := 0.3
	audioUnit := "shot"
	return model.NewAnalysis{
		SchemaVersion: "1.0",
		Settings:      model.AnalysisSettings{AnalysisUnit: "shot", SpeechUnit: "shot", Threshold: 0.5, YAMNetAvailable: true, AudioUnit: &audioUnit, AudioThreshold: &audioThreshold},
		Shots: []model.AnalysisShot{
			{ShotID: "S0001", StartMS: 0, EndMS: 972, StartTime: "00:00:00.000", EndTime: "00:00:00.972"},
			{ShotID: "S0002", StartMS: 972, EndMS: 5428, StartTime: "00:00:00.972", EndTime: "00:00:05.428"},
		},
		Events: []model.AnalysisEvent{
			{SourceEventID: "E0002", ShotID: "S0002", Label: firstLabel, StartMS: 972, EndMS: 5428, VisualScore: &score, Threshold: 0.5,
				EvidenceStatus: "visual_only", AudioEvents: []model.AudioEvidence{}, Transcript: []model.TranscriptSegment{{StartMS: 1462, EndMS: 2742, Text: " 그만해"}}},
			{SourceEventID: "E0001", ShotID: "S0001", Label: model.LabelUnverifiedImpact, StartMS: 100, EndMS: 900, Threshold: 0.3,
				EvidenceStatus: "audio_only_unverified", AudioEvents: []model.AudioEvidence{{Label: "Slap, smack", StartMS: 120, EndMS: 600, Score: 0.42}}, Transcript: []model.TranscriptSegment{}},
		},
	}
}

func TestAnalysisResultLifecycle(t *testing.T) {
	pool := analysisTestPool(t)
	f := newAnalysisFixture(t, pool)
	repository := NewPostgresRepository(pool)
	ctx := context.Background()

	if _, err := repository.SaveAnalysis(ctx, f.member, f.project, f.version, sampleNewAnalysis(model.LabelPhysicalViolenceCandidate)); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("member SaveAnalysis() error = %v, want ErrForbidden", err)
	}
	if _, err := repository.SaveAnalysis(ctx, f.leader, f.project, uuid.NewString(), sampleNewAnalysis(model.LabelPhysicalViolenceCandidate)); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("unknown version SaveAnalysis() error = %v, want ErrNotFound", err)
	}
	if _, err := repository.CurrentAnalysis(ctx, f.project, f.version); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("CurrentAnalysis() before save error = %v, want ErrNotFound", err)
	}

	first, err := repository.SaveAnalysis(ctx, f.leader, f.project, f.version, sampleNewAnalysis(model.LabelPhysicalViolenceCandidate))
	if err != nil {
		t.Fatalf("SaveAnalysis() error = %v", err)
	}
	if first.Events[0].SourceEventID != "E0001" || first.Summary.Pending != 2 || !first.IsCurrent {
		t.Fatalf("saved result = %+v", first)
	}
	stored, err := repository.CurrentAnalysis(ctx, f.project, f.version)
	if err != nil {
		t.Fatalf("CurrentAnalysis() error = %v", err)
	}
	if stored.ID != first.ID || len(stored.Events) != 2 || stored.Events[0].ID != first.Events[0].ID || stored.Events[1].ID != first.Events[1].ID {
		t.Fatalf("stored = %+v, saved = %+v", stored, first)
	}
	audioOnly, visual := stored.Events[0], stored.Events[1]
	if audioOnly.VisualScore != nil || len(audioOnly.AudioEvents) != 1 || audioOnly.AudioEvents[0].Label != "Slap, smack" || len(audioOnly.Transcript) != 0 {
		t.Fatalf("audio-only event = %+v", audioOnly)
	}
	if visual.VisualScore == nil || *visual.VisualScore != 0.91 || visual.Transcript[0].Text != " 그만해" || visual.EndTime != "00:00:05.428" {
		t.Fatalf("visual event = %+v", visual)
	}
	if stored.Settings.AudioThreshold == nil || *stored.Settings.AudioThreshold != 0.3 || stored.Shots[1].StartTime != "00:00:00.972" {
		t.Fatalf("settings = %+v shots = %+v", stored.Settings, stored.Shots)
	}
	var status string
	if err = pool.QueryRow(ctx, `SELECT analysis_status FROM project_versions WHERE id=$1`, f.version).Scan(&status); err != nil || status != "COMPLETED" {
		t.Fatalf("analysis_status = %q, err = %v", status, err)
	}

	note := "실제 폭행 장면"
	confirmed, err := repository.ReviewAnalysisEvent(ctx, f.leader, f.project, f.version, model.AnalysisEventRef{SourceEventID: "E0002"}, model.ReviewConfirmed, &note)
	if err != nil {
		t.Fatalf("ReviewAnalysisEvent(source id) error = %v", err)
	}
	if confirmed.ID != visual.ID || confirmed.ReviewStatus != model.ReviewConfirmed || confirmed.ReviewNote != note || confirmed.ReviewedBy == nil || *confirmed.ReviewedBy != f.leader || confirmed.ReviewedAt == nil {
		t.Fatalf("confirmed = %+v", confirmed)
	}
	if _, err = repository.ReviewAnalysisEvent(ctx, f.member, f.project, f.version, model.AnalysisEventRef{ID: visual.ID}, model.ReviewDismissed, nil); !errors.Is(err, model.ErrForbidden) {
		t.Fatalf("member review error = %v, want ErrForbidden", err)
	}
	if _, err = repository.ReviewAnalysisEvent(ctx, f.leader, f.project, f.version, model.AnalysisEventRef{SourceEventID: "E9999"}, model.ReviewDismissed, nil); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("unknown event review error = %v, want ErrNotFound", err)
	}

	pending, err := repository.AnalysisReviews(ctx, f.project, model.AnalysisReviewQuery{Status: model.ReviewPending, Limit: 10})
	if err != nil {
		t.Fatalf("AnalysisReviews() error = %v", err)
	}
	if len(pending) != 1 || pending[0].Event.ID != audioOnly.ID || pending[0].Version.FileName != "clip.mp4" || pending[0].Version.VersionNumber != 1 || len(pending[0].Event.AudioEvents) != 1 {
		t.Fatalf("pending reviews = %+v", pending)
	}

	// 재분석하면 새 결과가 현재 결과가 되고, 이전 결과와 검토 기록은 이력으로 남습니다.
	second, err := repository.SaveAnalysis(ctx, f.leader, f.project, f.version, sampleNewAnalysis(model.LabelPhysicalViolenceCandidate))
	if err != nil {
		t.Fatalf("second SaveAnalysis() error = %v", err)
	}
	history, err := repository.AnalysisHistory(ctx, f.project, f.version)
	if err != nil {
		t.Fatalf("AnalysisHistory() error = %v", err)
	}
	if len(history) != 2 || history[0].ID != second.ID || !history[0].IsCurrent || history[1].ID != first.ID || history[1].IsCurrent {
		t.Fatalf("history = %+v", history)
	}
	if history[1].Summary != (model.AnalysisReviewSummary{Total: 2, Pending: 1, Confirmed: 1}) || history[0].Summary.Pending != 2 {
		t.Fatalf("history summaries = %+v / %+v", history[0].Summary, history[1].Summary)
	}
	old, err := repository.AnalysisByID(ctx, f.project, first.ID)
	if err != nil || old.IsCurrent || old.Summary.Confirmed != 1 {
		t.Fatalf("AnalysisByID(old) = %+v, err = %v", old, err)
	}
	if _, err = repository.AnalysisByID(ctx, uuid.NewString(), first.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("AnalysisByID(other project) error = %v, want ErrNotFound", err)
	}

	// payload event_id는 현재 결과에서만 찾으므로 새 결과의 E0002가 바뀝니다.
	reviewed, err := repository.ReviewAnalysisEvent(ctx, f.leader, f.project, f.version, model.AnalysisEventRef{SourceEventID: "E0002"}, model.ReviewDismissed, nil)
	if err != nil || reviewed.AnalysisID != second.ID || reviewed.ReviewNote != "" {
		t.Fatalf("review on current result = %+v, err = %v", reviewed, err)
	}
	// 서비스 이벤트 ID는 이력 결과의 이벤트도 가리킬 수 있고, pending으로 되돌리면 검토자 정보를 지웁니다.
	reopened, err := repository.ReviewAnalysisEvent(ctx, f.leader, f.project, f.version, model.AnalysisEventRef{ID: visual.ID}, model.ReviewPending, nil)
	if err != nil || reopened.AnalysisID != first.ID || reopened.ReviewedBy != nil || reopened.ReviewedAt != nil || reopened.ReviewNote != note {
		t.Fatalf("reopened = %+v, err = %v", reopened, err)
	}

	all, err := repository.AnalysisReviews(ctx, f.project, model.AnalysisReviewQuery{Limit: 10, VersionID: f.version})
	if err != nil || len(all) != 2 {
		t.Fatalf("all current reviews = %+v, err = %v", all, err)
	}
	for _, review := range all {
		if review.Event.AnalysisID != second.ID {
			t.Fatalf("review from non-current result: %+v", review)
		}
	}
	limited, err := repository.AnalysisReviews(ctx, f.project, model.AnalysisReviewQuery{Limit: 1})
	if err != nil || len(limited) != 1 {
		t.Fatalf("limited reviews = %+v, err = %v", limited, err)
	}
}

func TestAnalysisWithoutEvents(t *testing.T) {
	pool := analysisTestPool(t)
	f := newAnalysisFixture(t, pool)
	repository := NewPostgresRepository(pool)
	ctx := context.Background()

	input := sampleNewAnalysis(model.LabelPhysicalViolenceCandidate)
	input.Events = nil
	input.Settings.AudioUnit, input.Settings.AudioThreshold = nil, nil
	saved, err := repository.SaveAnalysis(ctx, f.leader, f.project, f.version, input)
	if err != nil {
		t.Fatalf("SaveAnalysis() error = %v", err)
	}
	stored, err := repository.CurrentAnalysis(ctx, f.project, f.version)
	if err != nil || stored.ID != saved.ID || len(stored.Events) != 0 || stored.Events == nil || stored.Settings.AudioThreshold != nil {
		t.Fatalf("stored = %+v, err = %v", stored, err)
	}
	if _, err = repository.AnalysisHistory(ctx, f.project, uuid.NewString()); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("AnalysisHistory(unknown version) error = %v, want ErrNotFound", err)
	}
}

// Fusion payload 원문 JSON이 검증·저장·조회를 거쳐 API 응답 형태로 나오는지 확인합니다.
func TestFusionPayloadRoundTrip(t *testing.T) {
	pool := analysisTestPool(t)
	f := newAnalysisFixture(t, pool)
	projects := service.NewProjectService(NewPostgresRepository(pool))
	ctx := context.Background()
	payload := json.RawMessage(`{
		"schema_version": "1.0",
		"shots": [{"shot_id": "S0002", "start_ms": 972, "end_ms": 5428, "start_time": "00:00:00.972", "end_time": "00:00:05.428"}],
		"events": [{
			"event_id": "E0002", "shot_id": "S0002", "label": "physical_violence_candidate",
			"start_ms": 972, "end_ms": 5428, "start_time": "00:00:00.972", "end_time": "00:00:05.428",
			"visual_score": 1.0, "threshold": 0.5, "evidence_status": "audio_not_run",
			"audio_events": [], "transcript": [{"start_ms": 1462, "end_ms": 2742, "text": "그만해"}],
			"review_status": "pending"
		}],
		"settings": {"analysis_unit": "shot", "speech_unit": "shot", "threshold": 0.5, "yamnet_available": false}
	}`)

	saved, err := projects.SaveAnalysis(ctx, f.leader, f.project, f.version, payload)
	if err != nil {
		t.Fatalf("SaveAnalysis() error = %v", err)
	}
	current, err := projects.Analysis(ctx, f.leader, f.project, f.version)
	if err != nil || current.ID != saved.ID {
		t.Fatalf("Analysis() = %+v, err = %v", current, err)
	}
	body, err := json.Marshal(current)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err = json.Unmarshal(body, &decoded); err != nil {
		t.Fatal(err)
	}
	event := decoded["events"].([]any)[0].(map[string]any)
	if event["id"] != saved.Events[0].ID || event["sourceEventId"] != "E0002" || event["startTime"] != "00:00:00.972" ||
		event["visualScore"] != 1.0 || event["reviewStatus"] != "pending" || event["reviewedBy"] != nil {
		t.Fatalf("event JSON = %s", body)
	}
	settings := decoded["settings"].(map[string]any)
	if settings["yamnetAvailable"] != false || settings["audioThreshold"] != nil {
		t.Fatalf("settings JSON = %v", settings)
	}
	if _, ok := decoded["video"]; ok {
		t.Fatalf("response must not carry video metadata: %s", body)
	}
}

func TestSubtitleResultPersistsPerAnalysis(t *testing.T) {
	pool := analysisTestPool(t)
	f := newAnalysisFixture(t, pool)
	repo := NewPostgresRepository(pool)
	ctx := t.Context()
	input := sampleNewAnalysis(model.LabelPhysicalViolenceCandidate)
	input.SubtitleProofread = &model.SubtitleProofread{Status: "succeeded", Suggestions: []model.SubtitleSuggestion{
		{StartMS: new(int64(0)), EndMS: new(int64(1250)), Original: "안녕\n하세여", Suggestion: "안녕\n하세요"},
	}}
	check := func(got model.AnalysisResult, err error) {
		t.Helper()
		s := got.SubtitleProofread
		if err != nil || s == nil || s.Status != "succeeded" || len(s.Suggestions) != 1 {
			t.Fatalf("missing subtitles: %v", err)
		}
		row := s.Suggestions[0]
		if *row.StartMS != 0 || *row.EndMS != 1250 || row.Original != "안녕\n하세여" || row.Suggestion != "안녕\n하세요" {
			t.Fatalf("unexpected subtitle: %+v", row)
		}
	}
	first, err := repo.SaveAnalysis(ctx, f.leader, f.project, f.version, input)
	check(first, err)
	check(repo.CurrentAnalysis(ctx, f.project, f.version))
	input.SubtitleProofread = nil
	if _, err = repo.SaveAnalysis(ctx, f.leader, f.project, f.version, input); err != nil {
		t.Fatal(err)
	}
	current, err := repo.CurrentAnalysis(ctx, f.project, f.version)
	if err != nil || current.SubtitleProofread != nil || current.ID == first.ID {
		t.Fatalf("subtitles leaked into another analysis: %v", err)
	}
	check(repo.AnalysisByID(ctx, f.project, first.ID))
	if _, err = repo.AnalysisByID(ctx, uuid.NewString(), first.ID); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("wrong project: %v", err)
	}
}
