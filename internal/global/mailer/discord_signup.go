package mailer

// DiscordSignupSender는 회원가입 인증 코드만 Discord로 보내고,
// 다른 메일 흐름은 기존 발송기에 맡깁니다.
type DiscordSignupSender struct {
	Fallback Sender
	Discord  interface {
		Verification(to, code string) error
	}
}

func (s DiscordSignupSender) Verification(to, code string) error {
	return s.Discord.Verification(to, code)
}

func (s DiscordSignupSender) PasswordReset(to, token string) error {
	return s.Fallback.PasswordReset(to, token)
}
