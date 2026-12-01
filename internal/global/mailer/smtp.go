package mailer

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/mail"
	"net/smtp"
	"net/url"
	"time"
)

// SMTP는 실제 메일 서버에 연결하는 Sender 구현입니다.
// 인증 정보는 환경 설정에서 주입하며, AllowInsecure는 개발 환경 외에는 켜지 않아야 합니다.
type SMTP struct {
	Host, Port, User, Password, From string
	PasswordResetPageURL, WebOrigin  string
	AllowInsecure                    bool
}

// # 이메일 인증 코드 전송 기능
func (s SMTP) Verification(to, code string) error {
	return s.send(to, message{
		Title: "가입 이메일 인증",
		Text:  "SceneSpect 가입 화면에 아래 인증 코드를 입력해 주세요.",
		Code:  code,
		Note:  "코드는 5분 동안 유효합니다. 가입을 요청하지 않았다면 이 메일을 무시해 주세요.",
	})
}

// # 비밀번호 재설정 메일 전송 기능
func (s SMTP) PasswordReset(to, token string) error {
	resetLink, err := passwordResetLink(s.PasswordResetPageURL, token)
	if err != nil {
		return err
	}
	return s.send(to, message{
		Title:  "비밀번호 재설정",
		Text:   "아래 버튼을 눌러 SceneSpect 계정의 새 비밀번호를 설정해 주세요.",
		Action: "비밀번호 재설정",
		URL:    resetLink,
		Note:   "링크는 15분 동안 유효하며 한 번만 사용할 수 있습니다. 요청하지 않았다면 이 메일을 무시해 주세요.",
	})
}

func (s SMTP) TeamInvitation(to, teamName, token string) error {
	origin, err := url.Parse(s.WebOrigin)
	if err != nil {
		return err
	}
	link := origin.ResolveReference(&url.URL{Path: "/teams/invite", Fragment: token})
	return s.send(to, message{
		Title:  "팀 초대",
		Text:   fmt.Sprintf("%s 팀에 초대받았습니다. 이 메일을 받은 주소로 로그인하거나 가입한 뒤 초대를 수락해 주세요.", teamName),
		Action: "팀 초대 확인",
		URL:    link.String(),
		Note:   "초대 링크는 24시간 동안 유효합니다. 수락하면 일반 팀원으로 바로 가입됩니다.",
	})
}

// # SMTP 메일 발송 기능
func (s SMTP) send(to string, content message) error {
	addr := net.JoinHostPort(s.Host, s.Port)
	from, err := mail.ParseAddress(s.From)
	if err != nil {
		return err
	}
	from.Name = "SceneSpect"
	recipient := &mail.Address{Address: to}
	msg, err := content.encode(from, recipient)
	if err != nil {
		return err
	}
	auth := smtp.PlainAuth("", s.User, s.Password, s.Host)
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return err
	}
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok {
		if err = c.StartTLS(&tls.Config{ServerName: s.Host, MinVersion: tls.VersionTLS12, InsecureSkipVerify: s.AllowInsecure}); err != nil {
			return err
		}
	} else if !s.AllowInsecure {
		return fmt.Errorf("SMTP server does not support STARTTLS")
	}
	if s.User != "" {
		if err = c.Auth(auth); err != nil {
			return err
		}
	}
	if err = c.Mail(from.Address); err != nil {
		return err
	}
	if err = c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err = w.Write(msg); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
