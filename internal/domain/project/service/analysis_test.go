package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

const (
	testProjectID = "11111111-1111-4111-8111-111111111111"
	testVersionID = "22222222-2222-4222-8222-222222222222"
	testEventID   = "33333333-3333-4333-8333-333333333333"
)

// fusionSample은 Fusion Service Payload v1.0 스키마를 만족하는 예시입니다.
func fusionSample() map[string]any {
	return map[string]any{
		"schema_version": "1.0",
		"shots": []any{
			map[string]any{"shot_id": "S0001", "start_ms": 0, "end_ms": 972, "start_time": "00:00:00.000", "end_time": "00:00:00.972"},
			map[string]any{"shot_id": "S0002", "start_ms": 972, "end_ms": 5428, "start_time": "00:00:00.972", "end_time": "00:00:05.428"},
		},
		"events": []any{
			map[string]any{
				"event_id": "E0001", "shot_id": "S0001", "label": "unverified_impact",
				"start_ms": 100, "end_ms": 900, "start_time": "00:00:00.100", "end_time": "00:00:00.900",
				"visual_score": nil, "threshold": 0.3, "evidence_status": "audio_only_unverified",
				"audio_events":  []any{map[string]any{"label": "Slap, smack", "start_ms": 120, "end_ms": 600, "score": 0.42}},
				"transcript":    []any{},
				"review_status": "pending",
			},
			map[string]any{
				"event_id": "E0002", "shot_id": "S0002", "label": "physical_violence_candidate",
				"start_ms": 972, "end_ms": 5428, "start_time": "00:00:00.972", "end_time": "00:00:05.428",
				"visual_score": 0.91, "threshold": 0.5, "evidence_status": "visual_only",
				"audio_events":  []any{},
				"transcript":    []any{map[string]any{"start_ms": 1462, "end_ms": 2742, "text": " 그만해"}},
				"review_status": "pending",
			},
		},
		"settings": map[string]any{
			"analysis_unit": "shot", "speech_unit": "shot", "threshold": 0.5, "yamnet_available": true,
			"audio_unit": "shot", "audio_threshold": 0.3,
		},
	}
}

func encodeSample(t *testing.T, payload map[string]any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func sampleEvent(payload map[string]any, index int) map[string]any {
	return payload["events"].([]any)[index].(map[string]any)
}

func TestParseFusionPayloadAcceptsSchemaExample(t *testing.T) {
	analysis, err := parseFusionPayload(encodeSample(t, fusionSample()))
	if err != nil {
		t.Fatalf("parseFusionPayload() error = %v", err)
	}
	if analysis.SchemaVersion != "1.0" || len(analysis.Shots) != 2 || len(analysis.Events) != 2 {
		t.Fatalf("analysis = %+v", analysis)
	}
	if analysis.Settings.AudioThreshold == nil || *analysis.Settings.AudioThreshold != 0.3 || !analysis.Settings.YAMNetAvailable {
		t.Fatalf("settings = %+v", analysis.Settings)
	}
	audioOnly, visual := analysis.Events[0], analysis.Events[1]
	if audioOnly.SourceEventID != "E0001" || audioOnly.VisualScore != nil || len(audioOnly.AudioEvents) != 1 || audioOnly.AudioEvents[0].Score != 0.42 {
		t.Fatalf("audio-only event = %+v", audioOnly)
	}
	if visual.VisualScore == nil || *visual.VisualScore != 0.91 || visual.ReviewStatus != model.ReviewPending {
		t.Fatalf("visual event = %+v", visual)
	}
	if visual.Transcript[0].Text != " 그만해" {
		t.Fatalf("transcript text = %q, want the model output unchanged", visual.Transcript[0].Text)
	}
	if visual.StartTime != "00:00:00.972" || visual.EndTime != "00:00:05.428" {
		t.Fatalf("event times = %s-%s", visual.StartTime, visual.EndTime)
	}
}

func TestParseFusionPayloadAllowsOptionalAudioSettingsToBeAbsent(t *testing.T) {
	payload := fusionSample()
	settings := payload["settings"].(map[string]any)
	delete(settings, "audio_unit")
	delete(settings, "audio_threshold")
	settings["yamnet_available"] = false
	payload["events"] = []any{sampleEvent(payload, 1)}
	sampleEvent(payload, 0)["evidence_status"] = "audio_not_run"

	analysis, err := parseFusionPayload(encodeSample(t, payload))
	if err != nil {
		t.Fatalf("parseFusionPayload() error = %v", err)
	}
	if analysis.Settings.AudioUnit != nil || analysis.Settings.AudioThreshold != nil {
		t.Fatalf("settings = %+v, want no audio settings", analysis.Settings)
	}
}

func TestParseFusionPayloadRejectsSchemaViolations(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(map[string]any)
		want   string
	}{
		{"video metadata is not part of the payload", func(p map[string]any) {
			p["video"] = map[string]any{"file_name": "a.mp4", "duration_ms": 1000}
		}, `"video"`},
		{"settings required", func(p map[string]any) { delete(p, "settings") }, "settings가 필요"},
		{"events required", func(p map[string]any) { delete(p, "events") }, "events 배열"},
		{"shots must not be null", func(p map[string]any) { p["shots"] = nil }, "shots 배열"},
		{"schema version", func(p map[string]any) { p["schema_version"] = "2.0" }, "schema_version"},
		{"unknown settings key", func(p map[string]any) { p["settings"].(map[string]any)["model"] = "x" }, `"model"`},
		{"analysis unit", func(p map[string]any) { p["settings"].(map[string]any)["analysis_unit"] = "whole" }, "analysis_unit"},
		{"audio unit", func(p map[string]any) { p["settings"].(map[string]any)["audio_unit"] = "clip" }, "audio_unit"},
		{"yamnet flag required", func(p map[string]any) { delete(p["settings"].(map[string]any), "yamnet_available") }, "yamnet_available"},
		{"shot time display mismatch", func(p map[string]any) {
			p["shots"].([]any)[1].(map[string]any)["start_time"] = "00:00:00.973"
		}, "shots[1].start_time"},
		{"duplicate shot", func(p map[string]any) { p["shots"].([]any)[1].(map[string]any)["shot_id"] = "S0001" }, "중복"},
		{"event id format", func(p map[string]any) { sampleEvent(p, 0)["event_id"] = "EV1" }, "events[0].event_id"},
		{"duplicate event id", func(p map[string]any) { sampleEvent(p, 1)["event_id"] = "E0001" }, "중복"},
		{"unknown shot reference", func(p map[string]any) { sampleEvent(p, 1)["shot_id"] = "S9999" }, "shots에 없습니다"},
		{"label enum", func(p map[string]any) { sampleEvent(p, 1)["label"] = "violence" }, "events[1].label"},
		{"visual score key required", func(p map[string]any) { delete(sampleEvent(p, 1), "visual_score") }, "visual_score가 필요"},
		{"unverified impact has no visual score", func(p map[string]any) { sampleEvent(p, 0)["visual_score"] = 0.4 }, "null이어야"},
		{"visual candidate needs a score", func(p map[string]any) { sampleEvent(p, 1)["visual_score"] = nil }, "null일 수 없습니다"},
		{"visual score range", func(p map[string]any) { sampleEvent(p, 1)["visual_score"] = 1.2 }, "visual_score"},
		{"visual threshold follows settings", func(p map[string]any) { sampleEvent(p, 1)["threshold"] = 0.6 }, "settings.threshold"},
		{"audio threshold follows settings", func(p map[string]any) { sampleEvent(p, 0)["threshold"] = 0.5 }, "settings.audio_threshold와"},
		{"unverified impact needs audio threshold", func(p map[string]any) {
			delete(p["settings"].(map[string]any), "audio_threshold")
		}, "audio_threshold가 필요"},
		{"evidence status enum", func(p map[string]any) { sampleEvent(p, 1)["evidence_status"] = "unknown" }, "evidence_status"},
		{"audio events must be an array", func(p map[string]any) { sampleEvent(p, 0)["audio_events"] = nil }, "audio_events 배열"},
		{"audio score range", func(p map[string]any) {
			sampleEvent(p, 0)["audio_events"].([]any)[0].(map[string]any)["score"] = 1.5
		}, "audio_events[0].score"},
		{"transcript required", func(p map[string]any) { delete(sampleEvent(p, 1), "transcript") }, "transcript 배열"},
		{"transcript key set is closed", func(p map[string]any) {
			sampleEvent(p, 1)["transcript"].([]any)[0].(map[string]any)["speaker"] = "A"
		}, `"speaker"`},
		{"fusion output is pending", func(p map[string]any) { sampleEvent(p, 1)["review_status"] = "confirmed" }, "review_status"},
		{"integer milliseconds", func(p map[string]any) { sampleEvent(p, 1)["start_ms"] = 972.5 }, "start_ms"},
		{"end after start", func(p map[string]any) {
			event := sampleEvent(p, 1)
			event["end_ms"] = 972
			event["end_time"] = "00:00:00.972"
		}, "end_ms"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			payload := fusionSample()
			test.mutate(payload)
			_, err := parseFusionPayload(encodeSample(t, payload))
			if !errors.Is(err, model.ErrInvalid) {
				t.Fatalf("error = %v, want ErrInvalid", err)
			}
			if !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %q, want it to mention %q", err, test.want)
			}
		})
	}
}

func TestParseFusionPayloadRejectsTrailingDataAndNonObjects(t *testing.T) {
	raw := append(encodeSample(t, fusionSample()), []byte(` {}`)...)
	for _, input := range []json.RawMessage{raw, json.RawMessage(`[]`), json.RawMessage(`"1.0"`), nil} {
		if _, err := parseFusionPayload(input); !errors.Is(err, model.ErrInvalid) {
			t.Fatalf("parseFusionPayload(%.20s) error = %v, want ErrInvalid", input, err)
		}
	}
}

func TestTimestampMatchesSchemaPattern(t *testing.T) {
	tests := []struct {
		value string
		ms    int64
		want  bool
	}{
		{"00:00:05.428", 5428, true},
		{"000:00:01.000", 1000, true},
		{"000100:00:00.000", 360_000_000, true},
		{"00:00:05.427", 5428, false},
		{"a00:00:01.000", 1000, false},
		{model.FormatTimestamp(1<<63 - 1), 1<<63 - 1, true},
		{"100:00:00.000", 360_000_000, true},
		{"01:02:03.004", 3_723_004, true},
		{"00:00:01.00", 1000, false},
		{"00:60:00.000", 3_600_000, false},
		{"0:00:01.000", 1000, false},
		{"99999999999999999999:00:00.000", 1000, false},
	}
	for _, test := range tests {
		if got := timestampMatches(test.value, test.ms); got != test.want {
			t.Errorf("timestampMatches(%q, %d) = %v, want %v", test.value, test.ms, got, test.want)
		}
	}
	if got := model.FormatTimestamp(360_000_000 + 61_001); got != "100:01:01.001" {
		t.Fatalf("FormatTimestamp() = %q", got)
	}
}

type analysisRepositoryStub struct {
	Repository
	saved     *model.NewAnalysis
	reviewRef model.AnalysisEventRef
	status    string
	note      *string
	query     model.AnalysisReviewQuery
}

func (s *analysisRepositoryStub) Get(context.Context, string, string) (model.Project, error) {
	return model.Project{}, nil
}

func (s *analysisRepositoryStub) SaveAnalysis(_ context.Context, _, _, _ string, input model.NewAnalysis) (model.AnalysisResult, error) {
	s.saved = &input
	return model.AnalysisResult{ID: "saved"}, nil
}

func (s *analysisRepositoryStub) ReviewAnalysisEvent(_ context.Context, _, _, _ string, ref model.AnalysisEventRef, status string, note *string) (model.AnalysisEvent, error) {
	s.reviewRef, s.status, s.note = ref, status, note
	return model.AnalysisEvent{ID: ref.ID}, nil
}

func (s *analysisRepositoryStub) AnalysisReviews(_ context.Context, _ string, query model.AnalysisReviewQuery) ([]model.AnalysisReview, error) {
	s.query = query
	return nil, nil
}

func TestSaveAnalysisValidatesBeforeStoring(t *testing.T) {
	repository := &analysisRepositoryStub{}
	service := NewProjectService(repository)
	payload := fusionSample()
	payload["video"] = map[string]any{"file_name": "a.mp4"}

	if _, err := service.SaveAnalysis(context.Background(), "user", testProjectID, testVersionID, encodeSample(t, payload)); !errors.Is(err, model.ErrInvalid) {
		t.Fatalf("SaveAnalysis() error = %v, want ErrInvalid", err)
	}
	if repository.saved != nil {
		t.Fatal("invalid payload reached the repository")
	}
	if _, err := service.SaveAnalysis(context.Background(), "user", testProjectID, "not-a-uuid", encodeSample(t, fusionSample())); !errors.Is(err, model.ErrNotFound) {
		t.Fatalf("SaveAnalysis(bad version) error = %v, want ErrNotFound", err)
	}
	if _, err := service.SaveAnalysis(context.Background(), "user", testProjectID, testVersionID, encodeSample(t, fusionSample())); err != nil {
		t.Fatalf("SaveAnalysis() error = %v", err)
	}
	if repository.saved == nil || len(repository.saved.Events) != 2 {
		t.Fatalf("saved = %+v", repository.saved)
	}
}

func TestReviewAnalysisEventResolvesEventReference(t *testing.T) {
	note := "  확인함\n다음 버전에서 다시 볼 것  "
	tests := []struct {
		eventID string
		want    model.AnalysisEventRef
		err     error
	}{
		{strings.ToUpper(testEventID), model.AnalysisEventRef{ID: testEventID}, nil},
		{"E0002", model.AnalysisEventRef{SourceEventID: "E0002"}, nil},
		{"shot-1", model.AnalysisEventRef{}, model.ErrNotFound},
	}
	for _, test := range tests {
		repository := &analysisRepositoryStub{}
		service := NewProjectService(repository)
		_, err := service.ReviewAnalysisEvent(context.Background(), "user", testProjectID, testVersionID, test.eventID,
			model.ReviewAnalysisEvent{ReviewStatus: " confirmed ", ReviewNote: &note})
		if !errors.Is(err, test.err) {
			t.Fatalf("eventID %q: error = %v, want %v", test.eventID, err, test.err)
		}
		if test.err != nil {
			continue
		}
		if repository.reviewRef != test.want || repository.status != model.ReviewConfirmed {
			t.Fatalf("eventID %q: ref = %+v status = %q", test.eventID, repository.reviewRef, repository.status)
		}
		if repository.note == nil || *repository.note != "확인함\n다음 버전에서 다시 볼 것" {
			t.Fatalf("note = %v", repository.note)
		}
	}

	service := NewProjectService(&analysisRepositoryStub{})
	if _, err := service.ReviewAnalysisEvent(context.Background(), "user", testProjectID, testVersionID, "E0002",
		model.ReviewAnalysisEvent{ReviewStatus: "approved"}); !errors.Is(err, model.ErrInvalid) {
		t.Fatalf("unknown status error = %v, want ErrInvalid", err)
	}
	bad := "a\x00b"
	if _, err := service.ReviewAnalysisEvent(context.Background(), "user", testProjectID, testVersionID, "E0002",
		model.ReviewAnalysisEvent{ReviewStatus: "dismissed", ReviewNote: &bad}); !errors.Is(err, model.ErrInvalid) {
		t.Fatalf("control character note error = %v, want ErrInvalid", err)
	}
}

func TestAnalysisReviewsQueryDefaults(t *testing.T) {
	tests := []struct {
		status, versionID, limit string
		want                     model.AnalysisReviewQuery
		err                      error
	}{
		{"", "", "", model.AnalysisReviewQuery{Status: model.ReviewPending, Limit: 200}, nil},
		{"all", testVersionID, "50", model.AnalysisReviewQuery{Status: "", VersionID: testVersionID, Limit: 50}, nil},
		{"dismissed", "", "500", model.AnalysisReviewQuery{Status: model.ReviewDismissed, Limit: 500}, nil},
		{"done", "", "", model.AnalysisReviewQuery{}, model.ErrInvalid},
		{"", "v1", "", model.AnalysisReviewQuery{}, model.ErrInvalid},
		{"", "", "0", model.AnalysisReviewQuery{}, model.ErrInvalid},
		{"", "", "501", model.AnalysisReviewQuery{}, model.ErrInvalid},
	}
	for _, test := range tests {
		repository := &analysisRepositoryStub{}
		_, err := NewProjectService(repository).AnalysisReviews(context.Background(), "user", testProjectID, test.status, test.versionID, test.limit)
		if !errors.Is(err, test.err) {
			t.Fatalf("%+v: error = %v, want %v", test, err, test.err)
		}
		if test.err == nil && repository.query != test.want {
			t.Fatalf("%+v: query = %+v", test, repository.query)
		}
	}
}

// Swagger의 저장 요청 예시가 실제 검증을 통과해야 문서와 구현이 어긋나지 않습니다.
func TestDocumentedFusionExampleIsAccepted(t *testing.T) {
	source, err := os.ReadFile("../../../docs/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := yaml.YAMLToJSON(source)
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err = json.Unmarshal(spec, &document); err != nil {
		t.Fatal(err)
	}
	var operation struct {
		RequestBody struct {
			Content map[string]struct {
				Example struct {
					Analysis json.RawMessage `json:"analysis"`
				} `json:"example"`
			} `json:"content"`
		} `json:"requestBody"`
	}
	if err = json.Unmarshal(document.Paths["/api/v1/projects/{projectId}/versions/{versionId}/analysis"]["put"], &operation); err != nil {
		t.Fatal(err)
	}
	example := operation.RequestBody.Content["application/json"].Example.Analysis
	analysis, err := parseFusionPayload(example)
	if err != nil {
		t.Fatalf("documented example rejected: %v", err)
	}
	if len(analysis.Events) != 1 || len(analysis.Events[0].AudioEvents) != 1 {
		t.Fatalf("analysis = %+v", analysis)
	}
}
