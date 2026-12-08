package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

func (h *ProjectHandler) listIssues(c *gin.Context, versionID string) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	issues, err := h.service.Issues(c.Request.Context(), user.ID, c.Param("projectId"),
		model.IssueQuery{VersionID: versionID, Status: model.IssueStatus(c.Query("status"))})
	if err != nil {
		respondError(c, err)
		return
	}
	response.StreamJSON(c, http.StatusOK, gin.H{"issues": issues})
}

// Issues는 프로젝트의 이슈를 모아 보여 줍니다. versionId와 status 쿼리로 좁힐 수 있습니다.
func (h *ProjectHandler) Issues(c *gin.Context) { h.listIssues(c, c.Query("versionId")) }

func (h *ProjectHandler) VersionIssues(c *gin.Context) { h.listIssues(c, c.Param("versionId")) }

func (h *ProjectHandler) CreateIssue(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.CreateIssue
	if !response.BindJSON(c, &input) {
		return
	}
	issue, err := h.service.CreateIssue(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"), input)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"issue": issue})
}

func (h *ProjectHandler) GetIssue(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	issue, err := h.service.Issue(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("issueId"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"issue": issue})
}

func (h *ProjectHandler) UpdateIssue(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.UpdateIssue
	if !response.BindJSON(c, &input) {
		return
	}
	issue, err := h.service.UpdateIssue(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("issueId"), input)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"issue": issue})
}

func (h *ProjectHandler) DeleteIssue(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	if err := h.service.DeleteIssue(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("issueId")); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *ProjectHandler) IssueComments(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	comments, err := h.service.IssueComments(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("issueId"))
	if err != nil {
		respondError(c, err)
		return
	}
	response.StreamJSON(c, http.StatusOK, gin.H{"comments": comments})
}

func (h *ProjectHandler) CreateIssueComment(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.CreateIssueComment
	if !response.BindJSON(c, &input) {
		return
	}
	comment, err := h.service.CreateIssueComment(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("issueId"), input)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"comment": comment})
}

func (h *ProjectHandler) UpdateIssueComment(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.UpdateIssueComment
	if !response.BindJSON(c, &input) {
		return
	}
	comment, err := h.service.UpdateIssueComment(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("issueId"), c.Param("commentId"), input)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"comment": comment})
}

func (h *ProjectHandler) DeleteIssueComment(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	if err := h.service.DeleteIssueComment(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("issueId"), c.Param("commentId")); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}
