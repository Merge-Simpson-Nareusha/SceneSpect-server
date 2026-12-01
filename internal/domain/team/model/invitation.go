package model

import "errors"

var (
	ErrInvitationExpired  = errors.New("초대 링크가 만료되었거나 이미 사용되었습니다")
	ErrInvitationAccount  = errors.New("초대받은 이메일을 인증한 계정으로 로그인해 주세요")
	ErrInvitationDelivery = errors.New("팀 초대 메일을 발송하지 못했습니다")
)

type InviteTeamMember struct {
	Email string `json:"email" binding:"required"`
}

type AcceptInvitation struct {
	Token string `json:"token" binding:"required"`
}
