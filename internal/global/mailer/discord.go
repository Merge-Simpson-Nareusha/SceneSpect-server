package mailer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"
)

const discordMessageEndpoint = "https://discord.com/api/v10/channels/%s/messages"

var discordHTTPClient = &http.Client{
	Timeout: 8 * time.Second,
	CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// DiscordSignupVerification은 개발 중 허용된 테스트 계정의 가입 코드를 비공개 채널에 전달합니다.
// 이 임시 경로는 이메일 소유권을 검증하지 않으므로 개발 환경에서만 구성해야 합니다.
type DiscordSignupVerification struct {
	botToken     string
	channelID    string
	allowedEmail map[string]struct{}
}

type discordMessage struct {
	Content         string          `json:"content"`
	AllowedMentions allowedMentions `json:"allowed_mentions"`
}

type allowedMentions struct {
	Parse []string `json:"parse"`
}

// NewDiscordSignupVerification은 테스트 이메일 허용 목록을 복사해 발송기를 만듭니다.
func NewDiscordSignupVerification(botToken, channelID string, allowlist []string) DiscordSignupVerification {
	allowed := make(map[string]struct{}, len(allowlist))
	for _, email := range allowlist {
		allowed[strings.ToLower(strings.TrimSpace(email))] = struct{}{}
	}
	return DiscordSignupVerification{botToken: botToken, channelID: channelID, allowedEmail: allowed}
}

// Verification은 허용된 이메일의 인증 코드만 지정된 Discord 채널로 게시합니다.
func (s DiscordSignupVerification) Verification(to, code string) error {
	email := strings.ToLower(strings.TrimSpace(to))
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || s.botToken == "" || s.channelID == "" {
		return errors.New("Discord 가입 코드 설정 또는 이메일이 올바르지 않습니다")
	}
	if _, ok := s.allowedEmail[email]; !ok {
		return errors.New("이 이메일은 Discord 개발 인증 허용 목록에 없습니다")
	}
	if len(code) != 6 {
		return errors.New("인증 코드 형식이 올바르지 않습니다")
	}
	for _, digit := range code {
		if digit < '0' || digit > '9' {
			return errors.New("인증 코드 형식이 올바르지 않습니다")
		}
	}

	content := fmt.Sprintf(
		"[개발용 회원가입 인증]\n이메일: %s\n인증 코드: %s\n만료: 5분\n이 코드는 임시 테스트용이며 이메일 소유권을 확인하지 않습니다.",
		maskEmail(email), code,
	)
	body, err := json.Marshal(discordMessage{Content: content, AllowedMentions: allowedMentions{Parse: []string{}}})
	if err != nil {
		return errors.New("Discord 인증 메시지를 만들지 못했습니다")
	}

	request, err := http.NewRequest(http.MethodPost, fmt.Sprintf(discordMessageEndpoint, s.channelID), bytes.NewReader(body))
	if err != nil {
		return errors.New("Discord 인증 메시지 요청을 만들지 못했습니다")
	}
	request.Header.Set("Authorization", "Bot "+s.botToken)
	request.Header.Set("Content-Type", "application/json")

	response, err := discordHTTPClient.Do(request)
	if err != nil {
		return errors.New("Discord 인증 메시지를 전송하지 못했습니다")
	}
	defer response.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("Discord 인증 메시지 전송 실패 (HTTP %d)", response.StatusCode)
	}
	return nil
}

func maskEmail(email string) string {
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 || parts[0] == "" {
		return "***"
	}
	return string([]rune(parts[0])[0]) + "***@" + parts[1]
}
