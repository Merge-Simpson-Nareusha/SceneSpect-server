package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"os"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/project/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

type UseCase interface {
	Create(context.Context, string, string, model.CreateProject) (model.Project, error)
	List(context.Context, string, string, string, string) ([]model.Project, error)
	Versions(context.Context, string, string) ([]model.ProjectVersion, error)
	Version(context.Context, string, string, string) (model.ProjectVersion, error)
	CreateVersion(context.Context, string, string, model.CreateVersion) (model.ProjectVersion, error)
	SetCurrentVersion(context.Context, string, string, string) error
	Analysis(context.Context, string, string, string) (model.AnalysisResult, error)
	AnalysisByID(context.Context, string, string, string) (model.AnalysisResult, error)
	AnalysisHistory(context.Context, string, string, string) ([]model.AnalysisOverview, error)
	SaveAnalysis(context.Context, string, string, string, json.RawMessage) (model.AnalysisResult, error)
	ReviewAnalysisEvent(context.Context, string, string, string, string, model.ReviewAnalysisEvent) (model.AnalysisEvent, error)
	AnalysisReviews(context.Context, string, string, string, string, string) ([]model.AnalysisReview, error)
	Checklist(context.Context, string, string, string) ([]model.ChecklistItem, error)
	SaveChecklist(context.Context, string, string, string, []model.ChecklistItem) error
	Issues(context.Context, string, string, model.IssueQuery) ([]model.Issue, error)
	Issue(context.Context, string, string, string) (model.Issue, error)
	CreateIssue(context.Context, string, string, string, model.CreateIssue) (model.Issue, error)
	UpdateIssue(context.Context, string, string, string, model.UpdateIssue) (model.Issue, error)
	DeleteIssue(context.Context, string, string, string) error
	IssueComments(context.Context, string, string, string) ([]model.IssueComment, error)
	CreateIssueComment(context.Context, string, string, string, model.CreateIssueComment) (model.IssueComment, error)
	UpdateIssueComment(context.Context, string, string, string, string, model.UpdateIssueComment) (model.IssueComment, error)
	DeleteIssueComment(context.Context, string, string, string, string) error
	ApprovalSettings(context.Context, string, string) (model.ApprovalSettings, error)
	UpdateApprovalSettings(context.Context, string, string, bool) (model.ApprovalSettings, error)
	Get(context.Context, string, string) (model.Project, error)
	Update(context.Context, string, string, model.UpdateProject) (model.Project, error)
	Delete(context.Context, string, string) error
	Members(context.Context, string, string) ([]model.ProjectMember, error)
	Grant(context.Context, string, string, string, model.AccessLevel) error
	Revoke(context.Context, string, string, string) error
	RequestAccess(context.Context, string, string, model.RequestAccess) (model.AccessRequest, error)
	AccessRequests(context.Context, string, string) ([]model.AccessRequest, error)
	ReviewAccess(context.Context, string, string, string, bool) error
	RequestDeletion(context.Context, string, string, string) (model.DeleteRequest, error)
	DeleteRequests(context.Context, string, string) ([]model.DeleteRequest, error)
	ReviewDeletion(context.Context, string, string, string, bool) error
}

type VideoStore interface {
	SignVideoURL(string) (string, error)
	NormalizeVideoURL(string, string) (string, error)
	OpenVideo(string) (*os.File, error)
}

type ProjectHandler struct {
	service UseCase
	videos  VideoStore
}

func NewProjectHandler(service UseCase, videos VideoStore) *ProjectHandler {
	return &ProjectHandler{service: service, videos: videos}
}

func (h *ProjectHandler) Register(routes *gin.RouterGroup, auth gin.HandlerFunc) {
	teams := routes.Group("/teams/:teamId", auth)
	teams.GET("/projects", h.List)
	teams.POST("/projects", h.Create)
	teams.GET("/project-access-requests", h.AccessRequests)
	teams.PATCH("/project-access-requests/:requestId", h.ReviewAccess)
	teams.GET("/project-delete-requests", h.DeleteRequests)
	teams.PATCH("/project-delete-requests/:requestId", h.ReviewDeletion)

	projects := routes.Group("/projects", auth)
	projects.GET("/:projectId", h.Get)
	projects.GET("/:projectId/versions", h.Versions)
	projects.POST("/:projectId/versions", h.CreateVersion)
	projects.GET("/:projectId/versions/:versionId", h.Version)
	projects.GET("/:projectId/versions/:versionId/download", h.DownloadVersion)
	projects.PUT("/:projectId/versions/current", h.SetCurrentVersion)
	projects.GET("/:projectId/versions/:versionId/analysis", h.GetAnalysis)
	projects.PUT("/:projectId/versions/:versionId/analysis", h.SaveAnalysis)
	projects.GET("/:projectId/versions/:versionId/analyses", h.AnalysisHistory)
	projects.PATCH("/:projectId/versions/:versionId/analysis/events/:eventId", h.ReviewAnalysisEvent)
	projects.GET("/:projectId/analyses/:analysisId", h.GetAnalysisByID)
	projects.GET("/:projectId/analysis-reviews", h.AnalysisReviews)
	projects.GET("/:projectId/versions/:versionId/checklist", h.GetChecklist)
	projects.PUT("/:projectId/versions/:versionId/checklist", h.SaveChecklist)
	projects.GET("/:projectId/issues", h.Issues)
	projects.GET("/:projectId/versions/:versionId/issues", h.VersionIssues)
	projects.POST("/:projectId/versions/:versionId/issues", h.CreateIssue)
	projects.GET("/:projectId/issues/:issueId", h.GetIssue)
	projects.PATCH("/:projectId/issues/:issueId", h.UpdateIssue)
	projects.DELETE("/:projectId/issues/:issueId", h.DeleteIssue)
	projects.GET("/:projectId/issues/:issueId/comments", h.IssueComments)
	projects.POST("/:projectId/issues/:issueId/comments", h.CreateIssueComment)
	projects.PATCH("/:projectId/issues/:issueId/comments/:commentId", h.UpdateIssueComment)
	projects.DELETE("/:projectId/issues/:issueId/comments/:commentId", h.DeleteIssueComment)
	projects.GET("/:projectId/approval-settings", h.GetApprovalSettings)
	projects.PATCH("/:projectId/approval-settings", h.UpdateApprovalSettings)
	projects.PATCH("/:projectId", h.Update)
	projects.DELETE("/:projectId", h.Delete)
	projects.GET("/:projectId/members", h.Members)
	projects.PUT("/:projectId/permissions/:userId", h.Grant)
	projects.DELETE("/:projectId/permissions/:userId", h.Revoke)
	projects.POST("/:projectId/access-requests", h.RequestAccess)
	projects.POST("/:projectId/delete-requests", h.RequestDeletion)
}

func (h *ProjectHandler) Versions(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	versions, err := h.service.Versions(c.Request.Context(), user.ID, c.Param("projectId"))
	if err != nil {
		respondError(c, err)
		return
	}
	if err := h.signVersionURLs(versions); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"versions": versions})
}

func (h *ProjectHandler) Version(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	version, err := h.service.Version(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("versionId"))
	if err != nil {
		respondError(c, err)
		return
	}
	if err := h.signVersionURL(&version); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"version": version})
}

func (h *ProjectHandler) CreateVersion(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.CreateVersion
	if !response.BindJSON(c, &input) {
		return
	}
	videoURL, err := h.videos.NormalizeVideoURL(input.VideoURL, user.ID)
	if err != nil {
		response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
		return
	}
	input.VideoURL = videoURL
	version, err := h.service.CreateVersion(c.Request.Context(), user.ID, c.Param("projectId"), input)
	if err != nil {
		respondError(c, err)
		return
	}
	if err := h.signVersionURL(&version); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"version": version})
}

func (h *ProjectHandler) SetCurrentVersion(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.SetCurrentVersion
	if !response.BindJSON(c, &input) {
		return
	}
	if err := h.service.SetCurrentVersion(c.Request.Context(), user.ID, c.Param("projectId"), input.VersionID); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *ProjectHandler) Create(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.CreateProject
	if !response.BindJSON(c, &input) {
		return
	}
	if input.VideoURL != nil {
		videoURL, err := h.videos.NormalizeVideoURL(*input.VideoURL, user.ID)
		if err != nil {
			response.RespondError(c, http.StatusBadRequest, response.ErrInvalid)
			return
		}
		input.VideoURL = &videoURL
	}
	project, err := h.service.Create(c.Request.Context(), user.ID, c.Param("teamId"), input)
	if err != nil {
		respondError(c, err)
		return
	}
	if err := h.signProjectURL(&project); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"project": project})
}

func (h *ProjectHandler) List(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	projects, err := h.service.List(c.Request.Context(), user.ID, c.Param("teamId"), c.Query("sort"), c.Query("query"))
	if err != nil {
		respondError(c, err)
		return
	}
	if err := h.signProjectURLs(projects); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"projects": projects})
}

func (h *ProjectHandler) Get(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	project, err := h.service.Get(c.Request.Context(), user.ID, c.Param("projectId"))
	if err != nil {
		respondError(c, err)
		return
	}
	if err := h.signProjectURL(&project); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"project": project})
}

func (h *ProjectHandler) Update(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.UpdateProject
	if !response.BindJSON(c, &input) {
		return
	}
	project, err := h.service.Update(c.Request.Context(), user.ID, c.Param("projectId"), input)
	if err != nil {
		respondError(c, err)
		return
	}
	if err := h.signProjectURL(&project); err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"project": project})
}

func (h *ProjectHandler) signProjectURL(project *model.Project) error {
	if project.VideoURL == nil || *project.VideoURL == "" {
		return nil
	}
	signedURL, err := h.videos.SignVideoURL(*project.VideoURL)
	if err != nil {
		return err
	}
	project.VideoURL = &signedURL
	return nil
}

func (h *ProjectHandler) signProjectURLs(projects []model.Project) error {
	for i := range projects {
		if err := h.signProjectURL(&projects[i]); err != nil {
			return err
		}
	}
	return nil
}

func (h *ProjectHandler) signVersionURL(version *model.ProjectVersion) error {
	signedURL, err := h.videos.SignVideoURL(version.VideoURL)
	if err != nil {
		return err
	}
	version.VideoURL = signedURL
	return nil
}

func (h *ProjectHandler) signVersionURLs(versions []model.ProjectVersion) error {
	for i := range versions {
		if err := h.signVersionURL(&versions[i]); err != nil {
			return err
		}
	}
	return nil
}

func (h *ProjectHandler) Delete(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	if err := h.service.Delete(c.Request.Context(), user.ID, c.Param("projectId")); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *ProjectHandler) Members(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	members, err := h.service.Members(c.Request.Context(), user.ID, c.Param("projectId"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"members": members})
}

func (h *ProjectHandler) Grant(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.GrantAccess
	if !response.BindJSON(c, &input) {
		return
	}
	if err := h.service.Grant(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("userId"), input.AccessLevel); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *ProjectHandler) Revoke(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	if err := h.service.Revoke(c.Request.Context(), user.ID, c.Param("projectId"), c.Param("userId")); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *ProjectHandler) RequestAccess(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.RequestAccess
	if !response.BindJSON(c, &input) {
		return
	}
	request, err := h.service.RequestAccess(c.Request.Context(), user.ID, c.Param("projectId"), input)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"request": request})
}

func (h *ProjectHandler) AccessRequests(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	requests, err := h.service.AccessRequests(c.Request.Context(), user.ID, c.Param("teamId"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"requests": requests})
}

func (h *ProjectHandler) ReviewAccess(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.ReviewRequest
	if !response.BindJSON(c, &input) {
		return
	}
	if err := h.service.ReviewAccess(c.Request.Context(), user.ID, c.Param("teamId"), c.Param("requestId"), input.Accept); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *ProjectHandler) RequestDeletion(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.RequestDeletion
	if !response.BindJSON(c, &input) {
		return
	}
	request, err := h.service.RequestDeletion(c.Request.Context(), user.ID, c.Param("projectId"), input.Message)
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"request": request})
}

func (h *ProjectHandler) DeleteRequests(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	requests, err := h.service.DeleteRequests(c.Request.Context(), user.ID, c.Param("teamId"))
	if err != nil {
		respondError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"requests": requests})
}

func (h *ProjectHandler) ReviewDeletion(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.ReviewRequest
	if !response.BindJSON(c, &input) {
		return
	}
	if err := h.service.ReviewDeletion(c.Request.Context(), user.ID, c.Param("teamId"), c.Param("requestId"), input.Accept); err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func respondError(c *gin.Context, err error) {
	response.RespondError(c, response.StatusFor(err), err)
}
