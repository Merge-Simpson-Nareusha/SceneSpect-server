package mailer

// DiscordSignupSender는 개발용 Discord 발송을 선택적으로 사용하고,
// 설정되지 않은 메일 흐름은 기존 발송기에 맡깁니다.
type DiscordSignupSender struct {
	Fallback Sender
	Discord  interface {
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
	return s.Discord.Verification(to, code)
}

func (s DiscordSignupSender) PasswordReset(to, token string) error {
	if s.PasswordResetDiscord != nil {
		return s.PasswordResetDiscord.PasswordReset(to, token)
	}
	return s.Fallback.PasswordReset(to, token)
}
