package service

import (
	"context"
	"encoding/base64"
	"log"
	"time"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/team/model"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

const invitationTTL = 24 * time.Hour

func (s *TeamService) Invite(ctx context.Context, actorID, inviterName, teamID, recipient string) error {
	if _, err := uuid.Parse(teamID); err != nil {
		return model.ErrInvalid
	}
	email, err := security.NormalizeEmail(recipient)
	if err != nil {
		return err
	}
	if s.sendInvitation == nil {
		return model.ErrInvitationDelivery
	}
	if err := s.limitInvitations(ctx, "team-email-invite", actorID, 30, time.Hour); err != nil {
		return err
	}
	token, err := security.RandomToken()
	if err != nil {
		return err
	}
	name, err := s.repository.CreateInvitation(ctx, actorID, teamID, email, security.TokenHash(token), time.Now().Add(invitationTTL))
	if err != nil {
		return err
	}
	if err := s.sendInvitation(email, name, inviterName, token); err != nil {
		log.Print("팀 초대 SMTP 발송 실패")
		return model.ErrInvitationDelivery
	}
	return nil
}

func (s *TeamService) AcceptInvitation(ctx context.Context, userID, token string) (string, error) {
	if len(token) != base64.RawURLEncoding.EncodedLen(32) {
		return "", model.ErrInvalid
	}
	if _, err := base64.RawURLEncoding.Strict().DecodeString(token); err != nil {
		return "", model.ErrInvalid
	}
	return s.repository.AcceptInvitation(ctx, userID, security.TokenHash(token))
}
