package mailer

import (
	"bytes"
	_ "embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"
	"time"
)

//go:embed templates/message.html
var messageHTML string

//go:embed templates/scenespect-logo.png
var scenespectLogo []byte

//go:embed templates/noto-sans-kr.woff2
var messageFont []byte

var (
	messageTemplate = template.Must(template.New("message").Parse(messageHTML))
	// 고정 문구에 사용되는 글리프를 내장해 메일 열람 시 외부 글꼴 요청을 피합니다.
	messageFontURL = template.URL("data:font/woff2;base64," + base64.StdEncoding.EncodeToString(messageFont))
)

type message struct {
	Title, Text, Note                  string
	Greeting                           bool
	Code                               string
	Action, URL, Validity              string
	TeamInitial, TeamName, InviterName string
}

func (m message) plainText() string {
	action := "인증 코드: " + m.Code
	if m.URL != "" {
		action = m.Action + ": " + m.URL
	}
	text := m.Text
	if m.Greeting {
		text = "안녕하세요, Scene-Spect입니다.\n" + text
	}
	sections := []string{m.Title, text}
	if m.TeamName != "" {
		sections = append(sections, m.TeamName+"\n초대한 사람 · "+m.InviterName)
	}
	sections = append(sections, action, m.Validity, m.Note, "본 메일은 발신 전용으로 회신할 수 없습니다.")
	return strings.Join(sections, "\n\n") + "\n"
}

func (m message) encode(from, to *mail.Address) ([]byte, error) {
	var html bytes.Buffer
	data := struct {
		message
		FontURL template.URL
	}{message: m, FontURL: messageFontURL}
	if err := messageTemplate.Execute(&html, data); err != nil {
		return nil, err
	}
	var body bytes.Buffer
	alternative := multipart.NewWriter(&body)
	if err := writeTextPart(alternative, "text/plain; charset=UTF-8", []byte(m.plainText())); err != nil {
		return nil, err
	}
	var relatedBody bytes.Buffer
	related := multipart.NewWriter(&relatedBody)
	if err := writeTextPart(related, "text/html; charset=UTF-8", html.Bytes()); err != nil {
		return nil, err
	}
	logoPart, err := related.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"image/png"},
		"Content-Transfer-Encoding": {"base64"},
		"Content-Id":                {"<scenespect-logo@sspect.live>"},
		"Content-Disposition":       {"inline"},
	})
	if err != nil {
		return nil, err
	}
	encodedLogo := base64.StdEncoding.EncodeToString(scenespectLogo)
	for start := 0; start < len(encodedLogo); start += 76 {
		if _, err := fmt.Fprintf(logoPart, "%s\r\n", encodedLogo[start:min(start+76, len(encodedLogo))]); err != nil {
			return nil, err
		}
	}
	if err := related.Close(); err != nil {
		return nil, err
	}
	relatedType := mime.FormatMediaType("multipart/related", map[string]string{
		"boundary": related.Boundary(),
		"type":     "text/html",
	})
	htmlPart, err := alternative.CreatePart(textproto.MIMEHeader{"Content-Type": {relatedType}})
	if err != nil {
		return nil, err
	}
	if _, err = htmlPart.Write(relatedBody.Bytes()); err != nil {
		return nil, err
	}
	if err = alternative.Close(); err != nil {
		return nil, err
	}

	contentType := mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": alternative.Boundary()})
	var email bytes.Buffer
	fmt.Fprintf(&email, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMIME-Version: 1.0\r\nContent-Type: %s\r\n\r\n",
		from.String(), to.String(), mime.QEncoding.Encode("UTF-8", "SceneSpect "+m.Title), time.Now().Format(time.RFC1123Z), contentType)
	email.Write(body.Bytes())
	return email.Bytes(), nil
}

func writeTextPart(parts *multipart.Writer, mediaType string, body []byte) error {
	part, err := parts.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {mediaType},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return err
	}
	writer := quotedprintable.NewWriter(part)
	if _, err := writer.Write(body); err != nil {
		return err
	}
	return writer.Close()
}
