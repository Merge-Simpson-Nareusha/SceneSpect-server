package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

func (h *ProjectHandler) GetApprovalSettings(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	settings, err := h.service.ApprovalSettings(c.Request.Context(), user.ID, c.Param("projectId"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"settings": settings})
}

func (h *ProjectHandler) UpdateApprovalSettings(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.UpdateApprovalSettings
	if !response.BindJSON(c, &input) {
		return
	}
	if input.VersionApprovalRequired == nil {
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return
	}
	settings, err := h.service.UpdateApprovalSettings(c.Request.Context(), user.ID, c.Param("projectId"), *input.VersionApprovalRequired)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"settings": settings})
}
