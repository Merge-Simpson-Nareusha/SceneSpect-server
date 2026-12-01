package service

import (
	"encoding/json"
	"fmt"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

type fusionResultResponse struct {
	Shots               []fusionShot          `json:"shots"`
	Events              []fusionResultEvent   `json:"events"`
	SuppressedEvents    []fusionResultEvent   `json:"suppressed_events"`
	DecodeFailedWindows []struct{}            `json:"decode_failed_windows"`
	Settings            *fusionResultSettings `json:"settings"`
}

type fusionResultEvent struct {
	fusionEvent
	EventType      *string            `json:"event_type"`
	TranscriptSpan []fusionTranscript `json:"transcript_span"`
}

type fusionResultSettings struct {
	fusionSettings
	YAMNet     *bool `json:"yamnet"`
	AudioTrack *bool `json:"audio_track"`
}

func (r fusionResultResponse) toSceneSpect() (model.FusionResult, error) {
	if r.Settings == nil || r.Events == nil || r.SuppressedEvents == nil {
		return model.FusionResult{}, model.ErrFusionResponse
	}
	if len(r.Events)+len(r.SuppressedEvents) > maxAnalysisEvents {
		return model.FusionResult{}, model.ErrFusionResponse
	}
	version := model.AnalysisSchemaVersion
	for i := range r.Shots {
		shot := &r.Shots[i]
		shot.StartTime, shot.EndTime = formattedFusionTime(shot.StartMS), formattedFusionTime(shot.EndMS)
	}
	settings := r.Settings.fusionSettings
	settings.YAMNetAvailable = r.Settings.YAMNet
	events := make([]fusionEvent, 0, len(r.Events)+len(r.SuppressedEvents))
	for _, group := range [][]fusionResultEvent{r.Events, r.SuppressedEvents} {
		for _, item := range group {
			event := item.fusionEvent
			id := fmt.Sprintf("E%04d", len(events)+1)
			event.EventID = &id
			event.Label = item.EventType
			event.StartTime, event.EndTime = formattedFusionTime(event.StartMS), formattedFusionTime(event.EndMS)
			event.Transcript = item.TranscriptSpan
			event.Threshold = settings.Threshold
			if event.Label != nil && *event.Label == model.LabelUnverifiedImpact {
				event.Threshold = settings.AudioThreshold
			}
			events = append(events, event)
		}
	}

	// 저장 API의 검증기를 재사용해 임계값, 타임코드, 근거와 보류 구간을 검증합니다.
	payload := fusionPayload{SchemaVersion: &version, Shots: r.Shots, Events: events, Settings: &settings}
	combined, err := json.Marshal(payload)
	if err != nil {
		return model.FusionResult{}, model.ErrFusionResponse
	}
	if _, err := parseFusionPayload(combined); err != nil {
		return model.FusionResult{}, model.ErrFusionResponse
	}
	analysis := combined
	if len(r.SuppressedEvents) != 0 {
		payload.Events = events[:len(r.Events)]
		analysis, err = json.Marshal(payload)
		if err != nil {
			return model.FusionResult{}, model.ErrFusionResponse
		}
	}
	suppressed, err := json.Marshal(events[len(r.Events):])
	if err != nil {
		return model.FusionResult{}, model.ErrFusionResponse
	}
	return model.FusionResult{
		Analysis:                analysis,
		SuppressedEvents:        suppressed,
		AudioTrack:              r.Settings.AudioTrack,
		DecodeFailedWindowCount: len(r.DecodeFailedWindows),
	}, nil
}

func formattedFusionTime(ms *int64) *string {
	if ms == nil || *ms < 0 {
		return nil
	}
	value := model.FormatTimestamp(*ms)
	return &value
}
