package handler

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

type FusionAnalysisUseCase interface {
	StartTimeout() time.Duration
	Start(context.Context, string, string, string, model.FusionOptions) (model.FusionJob, error)
	Status(context.Context, string, string, string, string) (model.FusionJob, error)
	Result(context.Context, string, string, string, string) (model.FusionResult, error)
}

func RegisterFusionAnalysis(routes *gin.RouterGroup, auth gin.HandlerFunc, fusion FusionAnalysisUseCase) {
	jobs := routes.Group("/projects/:projectId/versions/:versionId/analysis-jobs", auth)
	jobs.Use(func(c *gin.Context) {
		if fusion == nil {
			c.AbortWithStatusJSON(http.StatusServiceUnavailable, gin.H{"error": model.ErrFusionUnavailable.Error()})
			return
		}
		c.Next()
	})

	jobs.POST("", func(c *gin.Context) {
		user, ok := middleware.CurrentUser(c)
		if !ok {
			response.Unauthorized(c)
			return
		}
		options, ok := bindFusionOptions(c)
		if !ok {
			return
		}
		// 사전 확인과 전송 기한에 파일 확인 및 응답 작성 여유를 더합니다.
		controller := http.NewResponseController(c.Writer)
		if err := controller.SetWriteDeadline(time.Now().Add(fusion.StartTimeout() + 15*time.Second)); err != nil {
			respondError(c, err)
			return
		}
		job, err := fusion.Start(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"), options)
		if err != nil {
			respondFusionError(c, err)
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"job": job})
	})

	jobs.GET("/:jobId", func(c *gin.Context) {
		user, ok := middleware.CurrentUser(c)
		if !ok {
			response.Unauthorized(c)
			return
		}
		job, err := fusion.Status(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"), c.Param("jobId"))
		if err != nil {
			respondFusionError(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"job": job})
	})

	jobs.GET("/:jobId/result", func(c *gin.Context) {
		user, ok := middleware.CurrentUser(c)
		if !ok {
			response.Unauthorized(c)
			return
		}
		result, err := fusion.Result(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"), c.Param("jobId"))
		if err != nil {
			respondFusionError(c, err)
			return
		}
		c.JSON(http.StatusOK, result)
	})
}

func bindFusionOptions(c *gin.Context) (model.FusionOptions, bool) {
	// 기존 클라이언트는 본문 없이 작업을 시작합니다.
	if c.Request.ContentLength == 0 || c.Request.Body == http.NoBody {
		return model.FusionOptions{}, true
	}
	var input map[string]*bool
	if !response.BindJSONWithLimit(c, &input, 1024) {
		return model.FusionOptions{}, false
	}
	if input != nil && len(input) == 0 {
		return model.FusionOptions{}, true
	}
	// 잘못된 필드명이나 null을 검수 비활성화로 처리하면 재업로드가 필요합니다.
	enabled := input["subtitleProofread"]
	if len(input) != 1 || enabled == nil {
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return model.FusionOptions{}, false
	}
	return model.FusionOptions{SubtitleProofread: *enabled}, true
}

func respondFusionError(c *gin.Context, err error) {
	var start *model.FusionStartError
	if errors.As(err, &start) {
		status, message := fusionStartFailure(start)
		if status != 0 {
			c.JSON(status, gin.H{"error": message, "stage": start.Stage})
			return
		}
	}
	switch {
	case errors.Is(err, model.ErrFusionUnavailable):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": model.ErrFusionUnavailable.Error()})
	case errors.Is(err, model.ErrFusionResponse):
		c.JSON(http.StatusBadGateway, gin.H{"error": model.ErrFusionResponse.Error()})
	case errors.Is(err, model.ErrFusionTimeout):
		c.JSON(http.StatusGatewayTimeout, gin.H{"error": model.ErrFusionTimeout.Error()})
	case errors.Is(err, model.ErrFusionVideoLimit):
		response.RespondError(c, http.StatusRequestEntityTooLarge, err)
	case errors.Is(err, model.ErrFusionVideoFormat):
		response.RespondError(c, http.StatusUnsupportedMediaType, err)
	case errors.Is(err, model.ErrFusionQueueFull):
		response.RespondError(c, http.StatusTooManyRequests, err)
	case errors.Is(err, model.ErrFusionNotFinished):
		response.RespondError(c, http.StatusConflict, err)
	default:
		respondError(c, err)
	}
}

func fusionStartFailure(start *model.FusionStartError) (int, string) {
	switch {
	case errors.Is(start, model.ErrFusionAuth):
		return http.StatusBadGateway, model.ErrFusionAuth.Error()
	case errors.Is(start, model.ErrFusionTimeout):
		switch start.Stage {
		case model.FusionStageReady:
			return http.StatusGatewayTimeout, "분석 서버의 준비 상태 확인 시간이 초과됐습니다. 영상은 전송되지 않았습니다"
		case model.FusionStageCapabilities:
			return http.StatusGatewayTimeout, "분석 서버의 용량 제한 확인 시간이 초과됐습니다. 영상은 전송되지 않았습니다"
		default:
			return http.StatusGatewayTimeout, "영상 전송 또는 분석 접수 응답 시간이 초과됐습니다. 다시 요청하기 전에 접수 여부를 확인해 주세요"
		}
	case errors.Is(start, model.ErrFusionUnavailable):
		if start.Stage == model.FusionStageUpload {
			return http.StatusServiceUnavailable, "영상 전송 중 분석 서버와 통신할 수 없습니다. 다시 요청하기 전에 접수 여부를 확인해 주세요"
		}
		return http.StatusServiceUnavailable, "분석 서버에 연결할 수 없거나 서버가 준비되지 않았습니다. 영상은 전송되지 않았습니다"
	case errors.Is(start, model.ErrFusionResponse):
		return http.StatusBadGateway, model.ErrFusionResponse.Error()
	default:
		return 0, ""
	}
}
