package mailer

import (
	"errors"
	"net/mail"
	"strings"
)

// DiscordPasswordReset sends development reset tokens to a dedicated private channel.
type DiscordPasswordReset struct {
	botToken  string
	channelID string
}

func NewDiscordPasswordReset(botToken, channelID string) DiscordPasswordReset {
	return DiscordPasswordReset{botToken: botToken, channelID: channelID}
}

// PasswordReset posts the same one-time token used by the SMTP flow.
func (s DiscordPasswordReset) PasswordReset(to, token string) error {
	email := strings.ToLower(strings.TrimSpace(to))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || s.botToken == "" || s.channelID == "" {
		return errors.New("Discord 비밀번호 재설정 설정 또는 이메일이 올바르지 않습니다")
	}
	if len(token) != 43 {
		return errors.New("비밀번호 재설정 토큰 형식이 올바르지 않습니다")
	}
	for _, char := range token {
		if !(char >= 'a' && char <= 'z') && !(char >= 'A' && char <= 'Z') && !(char >= '0' && char <= '9') && char != '-' && char != '_' {
			return errors.New("비밀번호 재설정 토큰 형식이 올바르지 않습니다")
		}
	}

	content := "[개발용 비밀번호 재설정]\n이메일: " + maskEmail(email) +
		"\n재설정 토큰: " + token +
		"\n만료: 15분\n이 토큰은 계정 비밀번호를 변경할 수 있습니다. 개발팀 전용 비공개 채널에서만 사용하세요."
	return sendDiscordMessage(s.botToken, s.channelID, content)
}
