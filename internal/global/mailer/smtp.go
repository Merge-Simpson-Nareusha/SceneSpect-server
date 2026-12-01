package mailer

import (
	"crypto/tls"
	"fmt"
	"mime"
	"net"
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
	return s.send(to, "SceneSpect 이메일 인증번호", fmt.Sprintf("인증번호는 %s입니다. 5분 안에 입력해 주세요.\n", code))
}

// # 비밀번호 재설정 메일 전송 기능
func (s SMTP) PasswordReset(to, token string) error {
	resetLink, err := passwordResetLink(s.PasswordResetPageURL, token)
	if err != nil {
		return err
	}
	body := fmt.Sprintf("비밀번호 재설정 링크:\n%s\n\n이 링크는 15분 동안 유효하며 한 번만 사용할 수 있습니다.\n요청하지 않았다면 이 메일을 무시해 주세요.\n", resetLink)
	return s.send(to, "SceneSpect 비밀번호 재설정", body)
}

func (s SMTP) TeamInvitation(to, teamName, token string) error {
	origin, err := url.Parse(s.WebOrigin)
	if err != nil {
		return err
	}
	link := origin.ResolveReference(&url.URL{Path: "/teams/invite", Fragment: token})
	body := fmt.Sprintf("%s 팀에 초대받았습니다.\n\n%s\n\n초대받은 이메일로 로그인하거나 가입한 뒤 초대를 수락해 주세요. 링크는 24시간 동안 유효합니다.\n", teamName, link)
	return s.send(to, "SceneSpect 팀 초대", body)
}

// # SMTP 메일 발송 기능
func (s SMTP) send(to, subject, body string) error {
	addr := net.JoinHostPort(s.Host, s.Port)
	msg := []byte("From: " + s.From + "\r\n" + "To: " + to + "\r\n" + "Subject: " + mime.QEncoding.Encode("UTF-8", subject) + "\r\n" + "Content-Type: text/plain; charset=UTF-8\r\n\r\n" + body)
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
	if err = c.Mail(s.From); err != nil {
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
