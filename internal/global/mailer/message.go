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

//go:embed templates/scenespect-mark.png
var scenespectMark []byte

var messageTemplate = template.Must(template.New("message").Parse(messageHTML))

type message struct {
	Title, Text, Note string
	Code              string
	Action, URL       string
}

func (m message) plainText() string {
	action := "인증 코드: " + m.Code
	if m.URL != "" {
		action = m.Action + ": " + m.URL
	}
	return strings.Join([]string{m.Title, m.Text, action, m.Note}, "\n\n") + "\n"
}

func (m message) encode(from, to *mail.Address) ([]byte, error) {
	var html bytes.Buffer
	if err := messageTemplate.Execute(&html, m); err != nil {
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
	markPart, err := related.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"image/png"},
		"Content-Transfer-Encoding": {"base64"},
		"Content-Id":                {"<scenespect-mark@sspect.live>"},
		"Content-Disposition":       {"inline"},
	})
	if err != nil {
		return nil, err
	}
	encodedMark := base64.StdEncoding.EncodeToString(scenespectMark)
	for start := 0; start < len(encodedMark); start += 76 {
		if _, err := fmt.Fprintf(markPart, "%s\r\n", encodedMark[start:min(start+76, len(encodedMark))]); err != nil {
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
