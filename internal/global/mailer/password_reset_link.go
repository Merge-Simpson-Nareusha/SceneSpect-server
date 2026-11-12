package mailer

import (
	"errors"
	"net/url"
)

func passwordResetLink(pageURL, token string) (string, error) {
	page, err := url.Parse(pageURL)
	if err != nil || page.Host == "" || (page.Scheme != "http" && page.Scheme != "https") || page.Path != "/password/reset" || page.RawQuery != "" || page.Fragment != "" {
		return "", errors.New("비밀번호 재설정 페이지 URL이 올바르지 않습니다")
	}
	if token == "" {
		return "", errors.New("비밀번호 재설정 토큰이 비어 있습니다")
	}
	query := page.Query()
	query.Set("token", token)
	page.RawQuery = query.Encode()
	return page.String(), nil
}
