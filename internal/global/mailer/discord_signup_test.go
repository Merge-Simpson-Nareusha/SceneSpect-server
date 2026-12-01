package mailer

import (
	"errors"
	"testing"
)

type recordedSender struct {
	verification [][2]string
	resets       [][2]string
	err          error
}

func (s *recordedSender) Verification(to, code string) error {
	s.verification = append(s.verification, [2]string{to, code})
	return s.err
}

func (s *recordedSender) PasswordReset(to, token string) error {
	s.resets = append(s.resets, [2]string{to, token})
	return s.err
}

func TestDiscordSignupSenderDeliversSamePayload(t *testing.T) {
	const email = "member@example.test"
	const code = "123456"
	const token = "reset-token"
	for _, sendEmail := range []bool{false, true} {
		smtp, discord := &recordedSender{}, &recordedSender{}
		sender := DiscordSignupSender{Fallback: smtp, SendEmail: sendEmail, Discord: discord, PasswordResetDiscord: discord}
		if err := sender.Verification(email, code); err != nil {
			t.Fatal(err)
		}
		if err := sender.PasswordReset(email, token); err != nil {
			t.Fatal(err)
		}
		for _, got := range []*recordedSender{discord, smtp} {
			if got == smtp && !sendEmail {
				if len(got.verification) != 0 || len(got.resets) != 0 {
					t.Fatal("SMTP/콘솔 전송이 비활성화되었는데 호출되었습니다")
				}
				continue
			}
			if len(got.verification) != 1 || got.verification[0] != [2]string{email, code} {
				t.Fatalf("가입 인증 코드 전송 불일치: %v", got.verification)
			}
			if len(got.resets) != 1 || got.resets[0] != [2]string{email, token} {
				t.Fatalf("재설정 링크 전송 불일치: %v", got.resets)
			}
		}
	}
}

func TestDiscordSignupSenderAttemptsBothChannelsOnFailure(t *testing.T) {
	smtpErr, discordErr := errors.New("smtp unavailable"), errors.New("discord unavailable")
	cases := []struct {
		name    string
		smtp    error
		discord error
	}{
		{"SMTP failure", smtpErr, nil},
		{"Discord failure", nil, discordErr},
		{"both fail", smtpErr, discordErr},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			smtp := &recordedSender{err: c.smtp}
			discord := &recordedSender{err: c.discord}
			sender := DiscordSignupSender{Fallback: smtp, SendEmail: true, Discord: discord, PasswordResetDiscord: discord}
			err := sender.PasswordReset("member@example.test", "reset-token")
			if len(smtp.resets) != 1 || len(discord.resets) != 1 {
				t.Fatal("설정된 두 채널 모두 발송을 시도해야 합니다")
			}
			if c.smtp == nil || c.discord == nil {
				if err != nil {
					t.Fatalf("한 채널이 성공했는데 오류 반환: %v", err)
				}
			} else if !errors.Is(err, smtpErr) || !errors.Is(err, discordErr) {
				t.Fatalf("두 채널 실패 원인이 필요합니다: %v", err)
			}
		})
	}
}
