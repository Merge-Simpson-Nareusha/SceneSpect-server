package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

// maxAnalysisRequestBytes는 Fusion payload 상한에 {"analysis": ...} 감싸기 여유분을 더한 값입니다.
const maxAnalysisRequestBytes = model.MaxAnalysisBytes + 4<<10

func (h *ProjectHandler) GetAnalysis(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	analysis, err := h.service.Analysis(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"analysis": analysis})
}

func (h *ProjectHandler) GetAnalysisByID(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	analysis, err := h.service.AnalysisByID(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("analysisId"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"analysis": analysis})
}

func (h *ProjectHandler) AnalysisHistory(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	analyses, err := h.service.AnalysisHistory(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"analyses": analyses})
}

func (h *ProjectHandler) SaveAnalysis(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.SaveAnalysis
	if !response.BindJSONWithLimit(c, &input, maxAnalysisRequestBytes) {
		return
	}
	analysis, err := h.service.SaveAnalysis(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"), input.Analysis)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"analysis": analysis})
}

func (h *ProjectHandler) ReviewAnalysisEvent(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.ReviewAnalysisEvent
	if !response.BindJSON(c, &input) {
		return
	}
	event, err := h.service.ReviewAnalysisEvent(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"), c.Param("eventId"), input)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"event": event})
}

func (h *ProjectHandler) AnalysisReviews(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	reviews, err := h.service.AnalysisReviews(c.Request.Context(), user.ID, c.Param("projectId"), c.Query("status"), c.Query("versionId"), c.Query("limit"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"reviews": reviews})
}
