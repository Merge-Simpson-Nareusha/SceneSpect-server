package service

import (
	"encoding/json"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

const maxAnalysisBytes = 8 << 20

type analysisDocument struct {
	SchemaVersion string `json:"schema_version"`
	Video         struct {
		FileName   string `json:"file_name"`
		DurationMS int64  `json:"duration_ms"`
	} `json:"video"`
	Shots []struct {
		ShotID  string `json:"shot_id"`
		StartMS int64  `json:"start_ms"`
		EndMS   int64  `json:"end_ms"`
	} `json:"shots"`
	Events []struct {
		EventID      string `json:"event_id"`
		ShotID       string `json:"shot_id"`
		Label        string `json:"label"`
		StartMS      int64  `json:"start_ms"`
		EndMS        int64  `json:"end_ms"`
		ReviewStatus string `json:"review_status"`
	} `json:"events"`
}

// validateAnalysis checks the fields the API relies on while keeping the submitted
// JSON intact so AI-specific fields can evolve without a database migration.
func validateAnalysis(raw json.RawMessage) error {
	if len(raw) == 0 || len(raw) > maxAnalysisBytes {
		return model.ErrInvalid
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return model.ErrInvalid
	}
	for _, key := range []string{"schema_version", "video", "shots", "events"} {
		if len(fields[key]) == 0 || string(fields[key]) == "null" {
			return model.ErrInvalid
		}
	}
	var document analysisDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		return model.ErrInvalid
	}
	if document.SchemaVersion != "1.0" || !validText(document.Video.FileName, 1, 255) || document.Video.DurationMS <= 0 {
		return model.ErrInvalid
	}
	shotIDs := make(map[string]struct{}, len(document.Shots))
	for _, shot := range document.Shots {
		if !validText(shot.ShotID, 1, 100) || shot.StartMS < 0 || shot.EndMS <= shot.StartMS || shot.EndMS > document.Video.DurationMS {
			return model.ErrInvalid
		}
		if _, exists := shotIDs[shot.ShotID]; exists {
			return model.ErrInvalid
		}
		shotIDs[shot.ShotID] = struct{}{}
	}
	eventIDs := make(map[string]struct{}, len(document.Events))
	for _, event := range document.Events {
		if !validText(event.EventID, 1, 100) || !validText(event.ShotID, 1, 100) || !validText(event.Label, 1, 100) || event.StartMS < 0 || event.EndMS <= event.StartMS || event.EndMS > document.Video.DurationMS {
			return model.ErrInvalid
		}
		if _, exists := shotIDs[event.ShotID]; !exists {
			return model.ErrInvalid
		}
		if event.ReviewStatus != "" && event.ReviewStatus != "pending" && event.ReviewStatus != "confirmed" && event.ReviewStatus != "dismissed" {
			return model.ErrInvalid
		}
		if _, exists := eventIDs[event.EventID]; exists {
			return model.ErrInvalid
		}
		eventIDs[event.EventID] = struct{}{}
	}
	return nil
}
