package handler

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

func (h *TeamHandler) Invite(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.InviteTeamMember
	if !response.BindJSON(c, &input) {
		return
	}
	err := h.service.Invite(c.Request.Context(), user.ID, user.Nickname, c.Param("teamId"), input.Email)
	if errors.Is(err, model.ErrInvitationDelivery) {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": model.ErrInvitationDelivery.Error()})
		return
	}
	if err != nil {
		respondError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *TeamHandler) AcceptInvitation(c *gin.Context) {
	user, ok := middleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	var input model.AcceptInvitation
	if !response.BindJSON(c, &input) {
		return
	}
	teamID, err := h.service.AcceptInvitation(c.Request.Context(), user.ID, input.Token)
	switch {
	case errors.Is(err, model.ErrInvitationAccount):
		response.RespondError(c, http.StatusForbidden, err)
	case errors.Is(err, model.ErrInvitationExpired):
		response.RespondError(c, http.StatusGone, err)
	case err != nil:
		respondError(c, err)
	default:
		c.JSON(http.StatusOK, gin.H{"teamId": teamID})
	}
}
