package service

import (
	"encoding/json"
	"testing"
)

func TestFusionSubtitleResultCanBeSaved(t *testing.T) {
	var upstream fusionResultResponse
	if err := json.Unmarshal([]byte(`{
		"shots": [{"shot_id":"S0001","start_ms":0,"end_ms":5000}],
		"events": [], "suppressed_events": [],
		"settings": {"analysis_unit":"shot","speech_unit":"shot","threshold":0.5,"yamnet":true},
		"subtitle_proofread": {"status":"partial","suggestions":[
			{"start":1.125,"end":2.75,"text":"날씨가\n조아요","suggested_text":"날씨가\n좋아요"}
		]}
	}`), &upstream); err != nil {
		t.Fatal(err)
	}
	result, err := upstream.toSceneSpect()
	if err != nil {
		t.Fatal(err)
	}
	analysis, err := parseFusionPayload(result.Analysis)
	if err != nil {
		t.Fatal(err)
	}
	proofread := analysis.SubtitleProofread
	if proofread == nil || proofread.Status != "partial" || len(proofread.Suggestions) != 1 {
		t.Fatalf("unexpected subtitle proofread: %#v", proofread)
	}
	item := proofread.Suggestions[0]
	if item.StartMS != 1125 || item.EndMS != 2750 || item.Original != "날씨가\n조아요" || item.Suggestion != "날씨가\n좋아요" {
		t.Fatalf("unexpected subtitle suggestion: %#v", item)
	}

	proofread.Suggestions[0].EndMS = 1125
	if err := validateSubtitleProofread(proofread); err == nil {
		t.Fatal("accepted an empty subtitle interval")
	}
}
