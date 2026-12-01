package mailer

import (
	"errors"
	"log"
)

// DiscordSignupSender는 개발용 Discord와 설정된 SMTP에 같은 인증 정보를 전달합니다.
type DiscordSignupSender struct {
	Fallback  Sender
	SendEmail bool
	Discord   interface {
		Verification(to, code string) error
	}
	PasswordResetDiscord interface {
		PasswordReset(to, token string) error
	}
}

func (s DiscordSignupSender) Verification(to, code string) error {
	if s.Discord == nil {
		return s.Fallback.Verification(to, code)
	}
	discordErr := s.Discord.Verification(to, code)
	if !s.SendEmail {
		return discordErr
	}
	return deliveryResult("가입 인증 코드", s.Fallback.Verification(to, code), discordErr)
}

func (s DiscordSignupSender) PasswordReset(to, token string) error {
	if s.PasswordResetDiscord == nil {
		return s.Fallback.PasswordReset(to, token)
	}
	discordErr := s.PasswordResetDiscord.PasswordReset(to, token)
	if !s.SendEmail {
		return discordErr
	}
	return deliveryResult("비밀번호 재설정", s.Fallback.PasswordReset(to, token), discordErr)
}

func deliveryResult(kind string, emailErr, discordErr error) error {
	if emailErr != nil {
		log.Printf("%s SMTP 발송 실패", kind)
	}
	if discordErr != nil {
		log.Printf("%s Discord 발송 실패", kind)
	}
	if emailErr == nil || discordErr == nil {
		return nil
	}
	return errors.Join(emailErr, discordErr)
}
