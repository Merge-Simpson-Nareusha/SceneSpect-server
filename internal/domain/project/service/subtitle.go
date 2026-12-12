package service

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
)

// 검수 대상이 아닌 OCR 원본 목록과 디버그 정보는 보관하지 않습니다.
type fusionSubtitles struct {
	Status      string `json:"status"`
	Suggestions []struct {
		Start         *float64 `json:"start"`
		End           *float64 `json:"end"`
		Text          string   `json:"text"`
		SuggestedText string   `json:"suggested_text"`
	} `json:"suggestions"`
}

func (s *fusionSubtitles) payload() (*model.SubtitleProofread, error) {
	if s == nil {
		return nil, nil
	}
	// Fusion은 검수 프로세스가 실패하면 상태만 반환할 수 있습니다.
	if (s.Suggestions == nil && s.Status != "failed") || len(s.Suggestions) > maxAnalysisEvents {
		return nil, model.ErrFusionResponse
	}
	rows := make([]model.SubtitleSuggestion, len(s.Suggestions))
	// 시각 누락은 포인터로 구분하되 대량 결과의 시각은 한 번에 할당합니다.
	times := make([][2]int64, len(rows))
	for i, item := range s.Suggestions {
		if item.Start == nil || item.End == nil || *item.Start < 0 || *item.End <= *item.Start {
			return nil, model.ErrFusionResponse
		}
		start, end := math.Round(*item.Start*1000), math.Round(*item.End*1000)
		if start >= end || end >= float64(math.MaxInt64) {
			return nil, model.ErrFusionResponse
		}
		times[i] = [2]int64{int64(start), int64(end)}
		rows[i] = model.SubtitleSuggestion{
			StartMS: &times[i][0], EndMS: &times[i][1],
			Original: item.Text, Suggestion: item.SuggestedText,
		}
	}
	return &model.SubtitleProofread{Status: s.Status, Suggestions: rows}, nil
}

// Fusion 결과와 사용자가 다시 제출한 저장 요청 모두 같은 검증을 거칩니다.
func validateSubtitles(s *model.SubtitleProofread) error {
	if s == nil {
		return nil
	}
	switch s.Status {
	case "succeeded", "partial", "failed":
	default:
		return invalidf("subtitle_proofread.status가 올바르지 않습니다")
	}
	if s.Suggestions == nil || len(s.Suggestions) > maxAnalysisEvents {
		return invalidf("subtitle_proofread.suggestions는 %d개 이하의 배열이어야 합니다", maxAnalysisEvents)
	}
	sorted := true
	for i, row := range s.Suggestions {
		if row.StartMS == nil || row.EndMS == nil || *row.StartMS < 0 || *row.EndMS <= *row.StartMS {
			return invalidf("subtitle_proofread.suggestions[%d]의 시간 구간이 올바르지 않습니다", i)
		}
		if !validSubtitleText(row.Original) || !validSubtitleText(row.Suggestion) ||
			strings.TrimSpace(row.Original) == strings.TrimSpace(row.Suggestion) {
			return invalidf("subtitle_proofread.suggestions[%d]의 원문 또는 수정안이 올바르지 않습니다", i)
		}
		if i > 0 && *s.Suggestions[i-1].StartMS > *row.StartMS {
			sorted = false
		}
	}
	if !sorted {
		slices.SortStableFunc(s.Suggestions, func(a, b model.SubtitleSuggestion) int {
			return cmp.Compare(*a.StartMS, *b.StartMS)
		})
	}
	return nil
}

func validSubtitleText(text string) bool {
	if strings.TrimSpace(text) == "" || !utf8.ValidString(text) {
		return false
	}
	count := 0
	for _, char := range text {
		count++
		if count > maxTranscriptTextRunes || (char != '\n' && char != '\r' && unicode.IsControl(char)) || unicode.Is(unicode.Cf, char) {
			return false
		}
	}
	return true
}
