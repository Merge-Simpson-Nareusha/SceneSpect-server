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
	Start(context.Context, string, string, string) (model.FusionJob, error)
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
		// 영상 전송과 readiness 확인에만 일반 API보다 긴 응답 기한을 허용합니다.
		controller := http.NewResponseController(c.Writer)
		if err := controller.SetWriteDeadline(time.Now().Add(model.FusionUploadTimeout + 45*time.Second)); err != nil {
			respondError(c, err)
			return
		}
		job, err := fusion.Start(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"))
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

func respondFusionError(c *gin.Context, err error) {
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
