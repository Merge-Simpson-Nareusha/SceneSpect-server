package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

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

func (h *ProjectHandler) SaveAnalysis(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.SaveAnalysis
	if !response.BindJSON(c, &input) {
		return
	}
	if err := h.service.SaveAnalysis(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"), input.Analysis); err != nil {
		respondError(c, err)
		return
	}
	analysis, err := h.service.Analysis(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"))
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
	analysis, err := h.service.ReviewAnalysisEvent(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"), c.Param("eventId"), input.ReviewStatus)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"analysis": analysis})
}
