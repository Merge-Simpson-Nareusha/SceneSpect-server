package config

import (
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

// # 신뢰 프록시 주소 검증 기능
func parseTrustedProxies(raw string) ([]string, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}

	var proxies []string
	for _, proxy := range strings.Split(raw, ",") {
		proxy = strings.TrimSpace(proxy)
		if proxy == "" {
			return nil, errors.New("TRUSTED_PROXIES must contain only IP addresses or CIDRs")
		}
		if net.ParseIP(proxy) == nil {
			if _, _, err := net.ParseCIDR(proxy); err != nil {
				return nil, errors.New("TRUSTED_PROXIES must contain only IP addresses or CIDRs")
			}
		}
		proxies = append(proxies, proxy)
	}
	return proxies, nil
}

func validateDiscordDeliveryConfig(c *Config) error {
	configured := c.DiscordBotToken != "" || c.DiscordChannelID != "" || c.DiscordPasswordResetChannelID != ""
	if !configured {
		return nil
	}
	if c.Environment != "development" {
		return errors.New("Discord authentication delivery is only available when APP_ENV=development")
	}
	if c.DiscordBotToken == "" {
		return errors.New("DISCORD_BOT_TOKEN is required when a Discord channel is configured")
	}
	if c.DiscordChannelID == "" && c.DiscordPasswordResetChannelID == "" {
		return errors.New("at least one Discord channel ID must be configured")
	}
	if c.DiscordChannelID == "" && c.SMTPHost == "console" {
		return errors.New("DISCORD_CHANNEL_ID is required when SMTP_HOST=console to deliver signup codes to Discord")
	}
	if c.DiscordPasswordResetChannelID != "" && c.DiscordPasswordResetChannelID == c.DiscordChannelID {
		return errors.New("DISCORD_PASSWORD_RESET_CHANNEL_ID must be a separate private channel")
	}
	for _, channel := range []struct{ name, id string }{
		{name: "DISCORD_CHANNEL_ID", id: c.DiscordChannelID},
		{name: "DISCORD_PASSWORD_RESET_CHANNEL_ID", id: c.DiscordPasswordResetChannelID},
	} {
		if channel.id == "" {
			continue
		}
		for _, r := range channel.id {
			if r < '0' || r > '9' {
				return fmt.Errorf("%s must contain only digits", channel.name)
			}
		}
	}
	if strings.ContainsAny(c.DiscordBotToken, " \t\r\n") {
		return errors.New("DISCORD_BOT_TOKEN must not contain whitespace")
	}
	return nil
}

func validateCORSOrigins(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return errors.New("CORS_ORIGINS must contain at least one exact http(s) origin")
	}
	for _, candidate := range strings.Split(raw, ",") {
		candidate = strings.TrimSpace(candidate)
		u, err := url.Parse(candidate)
		if candidate == "" || err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || (u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("CORS_ORIGINS must be a comma-separated list of exact http(s) origins without trailing slashes")
		}
	}
	return nil
}

func validatePasswordResetPageURL(raw string, production bool) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "http" && u.Scheme != "https") || u.Path != "/password/reset" {
		return errors.New("PASSWORD_RESET_PAGE_URL must be an absolute http(s) /password/reset URL without query or fragment")
	}
	if production && u.Scheme != "https" {
		return errors.New("production requires HTTPS PASSWORD_RESET_PAGE_URL")
	}
	return nil
}

func corsOriginsAreHTTPS(raw string) bool {
	for _, candidate := range strings.Split(raw, ",") {
		u, err := url.Parse(strings.TrimSpace(candidate))
		if err != nil || u.Scheme != "https" {
			return false
		}
	}
	return true
}

func validTailnetHTTPOrigin(raw string) bool {
	origin, err := url.Parse(raw)
	if err != nil || origin.Scheme != "http" || !strings.HasSuffix(strings.ToLower(origin.Hostname()), ".ts.net") ||
		origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.ForceQuery || strings.Contains(raw, "#") {
		return false
	}
	port, err := strconv.ParseUint(origin.Port(), 10, 16)
	return err == nil && port > 0
}

func validateFusionConfig(c *Config) error {
	if c.FusionAPIBaseURL == "" && c.FusionAPIKey == "" {
		return nil
	}
	if c.FusionAPIBaseURL == "" || c.FusionAPIKey == "" {
		return errors.New("FUSION_API_BASE_URL and FUSION_API_KEY must be configured together")
	}
	u, err := url.Parse(c.FusionAPIBaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" ||
		u.Path != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("FUSION_API_BASE_URL must be an http(s) origin")
	}
	if c.Environment == "production" && u.Scheme != "https" {
		return errors.New("production requires HTTPS FUSION_API_BASE_URL")
	}
	if strings.ContainsAny(c.FusionAPIKey, " \t\r\n") {
		return errors.New("FUSION_API_KEY must not contain whitespace")
	}
	return nil
}

func validateOAuthConfig(config *OAuthConfig) error {
	if (config.Google.ClientID == "") != (config.Google.ClientSecret == "") {
		return errors.New("OAUTH_GOOGLE_CLIENT_ID and OAUTH_GOOGLE_CLIENT_SECRET must be configured together")
	}
	if (config.Kakao.ClientID == "") != (config.Kakao.ClientSecret == "") {
		return errors.New("OAUTH_KAKAO_CLIENT_ID and OAUTH_KAKAO_CLIENT_SECRET must be configured together")
	}
	if config.X.ClientSecret != "" && config.X.ClientID == "" {
		return errors.New("OAUTH_X_CLIENT_ID is required when OAUTH_X_CLIENT_SECRET is set")
	}
	appleSet := config.Apple.ClientID != "" || config.Apple.TeamID != "" || config.Apple.KeyID != "" || os.Getenv("OAUTH_APPLE_PRIVATE_KEY_B64") != ""
	if appleSet {
		if config.Apple.ClientID == "" || config.Apple.TeamID == "" || config.Apple.KeyID == "" {
			return errors.New("Apple OAuth requires OAUTH_APPLE_CLIENT_ID, OAUTH_APPLE_TEAM_ID and OAUTH_APPLE_KEY_ID")
		}
		key, err := base64.StdEncoding.DecodeString(os.Getenv("OAUTH_APPLE_PRIVATE_KEY_B64"))
		if err != nil || len(key) == 0 {
			return errors.New("OAUTH_APPLE_PRIVATE_KEY_B64 must contain a base64-encoded PEM private key")
		}
		block, _ := pem.Decode(key)
		if block == nil {
			return errors.New("OAUTH_APPLE_PRIVATE_KEY_B64 does not contain a PEM private key")
		}
		var privateKey *ecdsa.PrivateKey
		if parsed, parseErr := x509.ParsePKCS8PrivateKey(block.Bytes); parseErr == nil {
			privateKey, _ = parsed.(*ecdsa.PrivateKey)
		}
		if privateKey == nil {
			privateKey, err = x509.ParseECPrivateKey(block.Bytes)
		}
		if err != nil || privateKey == nil || privateKey.Curve.Params().BitSize != 256 {
			return errors.New("Apple OAuth private key must be a P-256 EC private key")
		}
		config.Apple.PrivateKeyPEM = key
	}
	return nil
}
