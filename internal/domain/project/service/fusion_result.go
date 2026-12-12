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

	SubtitleProofread *fusionSubtitles `json:"subtitle_proofread"`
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
	if len(r.Shots) > maxAnalysisShots || len(r.Events)+len(r.SuppressedEvents) > maxAnalysisEvents {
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
				// Fusion이 생략한 시각 점수는 저장 형식에서 명시적 null입니다.
				if event.VisualScore == nil {
					event.VisualScore = json.RawMessage("null")
				}
			}
			events = append(events, event)
		}
	}

	// 저장 API의 검증기를 재사용해 임계값, 타임코드, 근거와 보류 구간을 검증합니다.
	subtitles, err := r.SubtitleProofread.payload()
	if err != nil {
		return model.FusionResult{}, err
	}
	payload := fusionPayload{SchemaVersion: &version, Shots: r.Shots, Events: events, Settings: &settings, SubtitleProofread: subtitles}
	if _, err := validateFusionPayload(payload); err != nil {
		return model.FusionResult{}, model.ErrFusionResponse
	}
	payload.Events = events[:len(r.Events)]
	analysis, err := json.Marshal(payload)
	if err != nil || len(analysis) > model.MaxAnalysisBytes {
		return model.FusionResult{}, model.ErrFusionResponse
	}
	suppressed, err := json.Marshal(events[len(r.Events):])
	if err != nil {
		return model.FusionResult{}, model.ErrFusionResponse
	}
	// 두 배열을 다시 직렬화하지 않고 합산 상한을 확인합니다. 대괄호 한 쌍은
	// 중복되며 두 그룹에 모두 항목이 있으면 사이에 쉼표 하나가 들어갑니다.
	combinedBytes := len(analysis) + len(suppressed) - 2
	if len(r.Events) > 0 && len(r.SuppressedEvents) > 0 {
		combinedBytes++
	}
	if combinedBytes > model.MaxAnalysisBytes {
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
