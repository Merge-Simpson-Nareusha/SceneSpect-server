package model

import (
	"encoding/json"
	"errors"
)

var (
	ErrFusionUnavailable = errors.New("Fusion 분석 서버를 사용할 수 없습니다")
	ErrFusionAuth        = errors.New("분석 서버가 연동 인증을 거부했습니다. 관리자에게 연동 설정 확인을 요청해 주세요")
	ErrFusionResponse    = errors.New("Fusion 분석 서버 응답이 올바르지 않습니다")
	ErrFusionTimeout     = errors.New("Fusion 분석 서버 요청 시간이 초과됐습니다")
	ErrFusionVideoLimit  = errors.New("Fusion 영상의 크기 또는 길이 제한을 초과했습니다")
	ErrFusionVideoFormat = errors.New("Fusion에서 지원하지 않는 영상 형식입니다")
	ErrFusionQueueFull   = errors.New("Fusion 분석 대기열이 가득 찼습니다")
	ErrFusionNotFinished = errors.New("완료된 분석 결과가 없습니다")
)

const (
	FusionStageReady        = "ready"
	FusionStageCapabilities = "capabilities"
	FusionStageUpload       = "upload"
)

type FusionStartError struct {
	Stage string
	Err   error
}

func (e *FusionStartError) Error() string { return e.Err.Error() }
func (e *FusionStartError) Unwrap() error { return e.Err }

type FusionOptions struct {
	SubtitleProofread bool
}

type FusionJob struct {
	ID             string  `json:"analysisId"`
	Status         string  `json:"status"`
	SubtitleStatus string  `json:"subtitleStatus,omitempty"`
	ErrorCode      *string `json:"errorCode,omitempty"`
}

type FusionResult struct {
	Analysis                json.RawMessage `json:"analysis"`
	SuppressedEvents        json.RawMessage `json:"suppressedEvents"`
	AudioTrack              *bool           `json:"audioTrack,omitempty"`
	DecodeFailedWindowCount int             `json:"decodeFailedWindowCount"`
}
