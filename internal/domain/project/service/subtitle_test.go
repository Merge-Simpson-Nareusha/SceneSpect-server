package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

func subtitleFixture(t *testing.T, subtitles string) fusionResultResponse {
	t.Helper()
	var result fusionResultResponse
	raw := `{"shots":[],"events":[],"suppressed_events":[],
		"settings":{"analysis_unit":"shot","speech_unit":"shot","threshold":0.5,"yamnet":true},
		"subtitle_proofread":` + subtitles + `}`
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestSubtitleResultRoundTrip(t *testing.T) {
	raw := subtitleFixture(t, `{"status":"partial","segments":[{"text":"ignore"}],"suggestions":[
		{"start":1.1256,"end":2.75,"text":"날씨가\n조아요","suggested_text":"날씨가\n좋아요"},
		{"start":0,"end":0.5,"text":" 안녕하세여","suggested_text":" 안녕하세요"},
		{"start":0,"end":1,"text":"둘재","suggested_text":"둘째"}
	]}`)
	result, err := raw.toSceneSpect()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(result.Analysis), "ignore") {
		t.Fatal("unreviewed OCR content returned")
	}
	saved, err := parseFusionPayload(result.Analysis)
	if err != nil {
		t.Fatal(err)
	}
	sub := saved.SubtitleProofread
	if sub == nil || sub.Status != "partial" || len(sub.Suggestions) != 3 {
		t.Fatalf("unexpected subtitles: %+v", sub)
	}
	rows := sub.Suggestions
	if *rows[0].StartMS != 0 || rows[0].Original != " 안녕하세여" || rows[1].Original != "둘재" ||
		*rows[2].StartMS != 1126 || *rows[2].EndMS != 2750 || rows[2].Original != "날씨가\n조아요" || rows[2].Suggestion != "날씨가\n좋아요" {
		t.Fatalf("unexpected order, time or text: %+v", rows)
	}
}

func TestSubtitleFailureKeepsMainResult(t *testing.T) {
	for _, input := range []string{`{"status":"failed","error_code":"subtitle_timeout"}`, `{"status":"succeeded","suggestions":[]}`} {
		result, err := subtitleFixture(t, input).toSceneSpect()
		if err != nil {
			t.Fatal(err)
		}
		a, err := parseFusionPayload(result.Analysis)
		if err != nil || a.SubtitleProofread == nil || a.SubtitleProofread.Suggestions == nil || len(a.SubtitleProofread.Suggestions) != 0 {
			t.Fatalf("expected empty suggestions: %v", err)
		}
	}
}

func TestSubtitleRejectsInvalidFusionIntervals(t *testing.T) {
	for _, times := range []string{`"start":-0.0001,"end":1`, `"start":0,"end":0.0001`, `"start":1,"end":1e100`, `"end":1`, `"start":1`} {
		result := subtitleFixture(t, `{"status":"partial","suggestions":[{`+times+`,"text":"전","suggested_text":"후"}]}`)
		if _, err := result.toSceneSpect(); !errors.Is(err, model.ErrFusionResponse) {
			t.Errorf("%s: %v", times, err)
		}
	}
}

func TestSubtitleRejectsInvalidSave(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(map[string]any, map[string]any)
	}{
		{"unknown status", func(s, row map[string]any) { s["status"] = "pending" }},
		{"missing list", func(s, row map[string]any) { delete(s, "suggestions") }},
		{"missing start", func(s, row map[string]any) { delete(row, "startMs") }},
		{"null end", func(s, row map[string]any) { row["endMs"] = nil }},
		{"empty interval", func(s, row map[string]any) { row["endMs"] = 0 }},
		{"negative", func(s, row map[string]any) { row["startMs"] = -1 }},
		{"empty", func(s, row map[string]any) { row["original"] = " \n " }},
		{"unchanged", func(s, row map[string]any) { row["suggestion"] = " 전 " }},
		{"control", func(s, row map[string]any) { row["suggestion"] = "후\x00" }},
		{"length", func(s, row map[string]any) { row["original"] = strings.Repeat("가", maxTranscriptTextRunes+1) }},
		{"count", func(s, row map[string]any) { s["suggestions"] = make([]model.SubtitleSuggestion, maxAnalysisEvents+1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			row := map[string]any{"startMs": 0, "endMs": 500, "original": "전", "suggestion": "후"}
			s := map[string]any{"status": "succeeded", "suggestions": []any{row}}
			tc.change(s, row)
			input := fusionSample()
			input["subtitle_proofread"] = s
			if _, err := parseFusionPayload(encodeSample(t, input)); !errors.Is(err, model.ErrInvalid) {
				t.Fatalf("invalid subtitle accepted: %v", err)
			}
		})
	}
}
