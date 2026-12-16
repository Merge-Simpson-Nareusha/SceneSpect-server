package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Environment, Address, DatabaseURL, RedisURL          string
	JWTKey, CodeKey                                      []byte
	Issuer, Audience, WebOrigin, CORSOrigins, APIBaseURL string
	PasswordResetPageURL, TailnetHTTPOrigin              string
	TrustedProxies                                       []string
	AccessTTL, RefreshTTL                                time.Duration
	CookieSecure                                         bool
	BcryptCost                                           int
	SMTPHost, SMTPPort, SMTPUser, SMTPPassword, MailFrom string
	SMTPInsecure                                         bool
	DiscordBotToken, DiscordChannelID                    string
	DiscordPasswordResetChannelID                        string
	MediaStorageDir                                      string
	MediaMaxImageBytes                                   int64
	MediaMaxVideoBytes                                   int64
	MediaVideoUserQuotaBytes                             int64
	MediaVideoUploadMiBPerSecond                         int64
	FusionAPIBaseURL, FusionAPIKey                       string
	FusionUploadTimeout                                  time.Duration
	FusionPreflightTimeout                               time.Duration
	FusionPreflightRetries                               int
	OAuth                                                OAuthConfig
}

type OAuthProviderConfig struct {
	ClientID     string
	ClientSecret string
}

type OAuthAppleConfig struct {
	ClientID      string
	TeamID        string
	KeyID         string
	PrivateKeyPEM []byte
}

type OAuthConfig struct {
	Google OAuthProviderConfig
	Kakao  OAuthProviderConfig
	X      OAuthProviderConfig
	Apple  OAuthAppleConfig
}

// # 환경 설정 로드 기능
func Load() (Config, error) {
	webOrigin := env("WEB_ORIGIN", "https://localhost:5173")
	c := Config{
		Environment: env("APP_ENV", "development"), Address: env("HTTP_ADDR", ":8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"), RedisURL: os.Getenv("REDIS_URL"),
		Issuer: "scenespect-api", Audience: "scenespect-web", WebOrigin: webOrigin,
		TailnetHTTPOrigin:    strings.TrimSpace(os.Getenv("TAILNET_HTTP_ORIGIN")),
		PasswordResetPageURL: env("PASSWORD_RESET_PAGE_URL", strings.TrimRight(webOrigin, "/")+"/password/reset"),
		CORSOrigins:          env("CORS_ORIGINS", webOrigin),
		APIBaseURL:           env("API_BASE_URL", "http://localhost:8080"), MediaStorageDir: env("MEDIA_STORAGE_DIR", "./uploads"),
		SMTPHost: os.Getenv("SMTP_HOST"), SMTPPort: env("SMTP_PORT", "587"),
		SMTPUser: os.Getenv("SMTP_USER"), SMTPPassword: os.Getenv("SMTP_PASSWORD"), MailFrom: os.Getenv("MAIL_FROM"),
		DiscordBotToken: os.Getenv("DISCORD_BOT_TOKEN"), DiscordChannelID: os.Getenv("DISCORD_CHANNEL_ID"),
		DiscordPasswordResetChannelID: os.Getenv("DISCORD_PASSWORD_RESET_CHANNEL_ID"),
		FusionAPIBaseURL:              strings.TrimRight(env("FUSION_API_BASE_URL", ""), "/"),
		FusionAPIKey:                  os.Getenv("FUSION_API_KEY"),
		OAuth: OAuthConfig{
			Google: OAuthProviderConfig{ClientID: os.Getenv("OAUTH_GOOGLE_CLIENT_ID"), ClientSecret: os.Getenv("OAUTH_GOOGLE_CLIENT_SECRET")},
			Kakao:  OAuthProviderConfig{ClientID: os.Getenv("OAUTH_KAKAO_CLIENT_ID"), ClientSecret: os.Getenv("OAUTH_KAKAO_CLIENT_SECRET")},
			X:      OAuthProviderConfig{ClientID: os.Getenv("OAUTH_X_CLIENT_ID"), ClientSecret: os.Getenv("OAUTH_X_CLIENT_SECRET")},
			Apple:  OAuthAppleConfig{ClientID: os.Getenv("OAUTH_APPLE_CLIENT_ID"), TeamID: os.Getenv("OAUTH_APPLE_TEAM_ID"), KeyID: os.Getenv("OAUTH_APPLE_KEY_ID")},
		},
	}
	var err error
	if c.TrustedProxies, err = parseTrustedProxies(os.Getenv("TRUSTED_PROXIES")); err != nil {
		return c, err
	}
	if c.JWTKey, err = secret("JWT_SECRET"); err != nil {
		return c, err
	}
	if c.CodeKey, err = secret("CODE_SECRET"); err != nil {
		return c, err
	}
	if string(c.JWTKey) == string(c.CodeKey) {
		return c, errors.New("JWT_SECRET and CODE_SECRET must differ")
	}
	if c.CookieSecure, err = strconv.ParseBool(env("COOKIE_SECURE", "true")); err != nil {
		return c, fmt.Errorf("COOKIE_SECURE: %w", err)
	}
	if c.SMTPInsecure, err = strconv.ParseBool(env("SMTP_ALLOW_INSECURE", "false")); err != nil {
		return c, fmt.Errorf("SMTP_ALLOW_INSECURE: %w", err)
	}
	if c.BcryptCost, err = strconv.Atoi(env("BCRYPT_COST", "12")); err != nil || c.BcryptCost < 10 || c.BcryptCost > 14 {
		return c, errors.New("BCRYPT_COST must be between 10 and 14")
	}
	if c.MediaMaxImageBytes, err = strconv.ParseInt(env("MEDIA_MAX_IMAGE_BYTES", "5242880"), 10, 64); err != nil || c.MediaMaxImageBytes < 1024 || c.MediaMaxImageBytes > 20*1024*1024 {
		return c, errors.New("MEDIA_MAX_IMAGE_BYTES must be between 1024 and 20971520")
	}
	if c.MediaMaxVideoBytes, err = strconv.ParseInt(env("MEDIA_MAX_VIDEO_BYTES", "2147483648"), 10, 64); err != nil || c.MediaMaxVideoBytes < 1024*1024 || c.MediaMaxVideoBytes > 2*1024*1024*1024 {
		return c, errors.New("MEDIA_MAX_VIDEO_BYTES must be between 1048576 and 2147483648")
	}
	if c.MediaVideoUserQuotaBytes, err = strconv.ParseInt(env("MEDIA_VIDEO_USER_QUOTA_BYTES", "8589934592"), 10, 64); err != nil || c.MediaVideoUserQuotaBytes < c.MediaMaxVideoBytes {
		return c, errors.New("MEDIA_VIDEO_USER_QUOTA_BYTES must be at least MEDIA_MAX_VIDEO_BYTES")
	}
	// auto(기본값)는 -1로 두고, 서버 시작 시 사용 가능한 CPU 수로 계산합니다(media.AutoVideoUploadMiBPerSecond).
	if raw := env("MEDIA_VIDEO_UPLOAD_MIB_PER_SEC", "auto"); raw == "auto" {
		c.MediaVideoUploadMiBPerSecond = -1
	} else if c.MediaVideoUploadMiBPerSecond, err = strconv.ParseInt(raw, 10, 64); err != nil || c.MediaVideoUploadMiBPerSecond < 0 || c.MediaVideoUploadMiBPerSecond > 10240 {
		return c, errors.New("MEDIA_VIDEO_UPLOAD_MIB_PER_SEC must be auto, 0 (unlimited) or up to 10240")
	}
	if c.FusionUploadTimeout, err = fusionUploadTimeout(); err != nil {
		return c, err
	}
	if c.FusionPreflightTimeout, c.FusionPreflightRetries, err = fusionPreflightSettings(); err != nil {
		return c, err
	}
	if c.AccessTTL, err = time.ParseDuration(env("ACCESS_TOKEN_TTL", "15m")); err != nil || c.AccessTTL < time.Minute || c.AccessTTL > 30*time.Minute {
		return c, errors.New("ACCESS_TOKEN_TTL must be between 1m and 30m")
	}
	if c.RefreshTTL, err = time.ParseDuration(env("REFRESH_TOKEN_TTL", "336h")); err != nil || c.RefreshTTL < time.Hour || c.RefreshTTL > 30*24*time.Hour {
		return c, errors.New("REFRESH_TOKEN_TTL must be between 1h and 720h")
	}
	if c.DatabaseURL == "" || c.RedisURL == "" || c.SMTPHost == "" || c.MailFrom == "" {
		return c, errors.New("DATABASE_URL, REDIS_URL, SMTP_HOST and MAIL_FROM are required")
	}
	if err = validateDiscordDeliveryConfig(&c); err != nil {
		return c, err
	}
	if err = validateCORSOrigins(c.CORSOrigins); err != nil {
		return c, err
	}
	u, err := url.Parse(c.WebOrigin)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return c, errors.New("WEB_ORIGIN must be an exact http(s) origin without a trailing slash")
	}
	if c.Environment != "development" && c.Environment != "test" && c.Environment != "production" {
		return c, errors.New("APP_ENV must be development, test or production")
	}
	if err = validatePasswordResetPageURL(c.PasswordResetPageURL, c.Environment == "production"); err != nil {
		return c, err
	}
	apiURL, err := url.Parse(c.APIBaseURL)
	if err != nil || apiURL.Host == "" || apiURL.User != nil || apiURL.RawQuery != "" || apiURL.Fragment != "" || apiURL.Path != "" || (apiURL.Scheme != "http" && apiURL.Scheme != "https") {
		return c, errors.New("API_BASE_URL must be an exact http(s) origin without a trailing slash")
	}
	if c.TailnetHTTPOrigin != "" && !validTailnetHTTPOrigin(c.TailnetHTTPOrigin) {
		return c, errors.New("TAILNET_HTTP_ORIGIN must be an exact HTTP .ts.net origin with a port")
	}
	if err = validateFusionConfig(&c); err != nil {
		return c, err
	}
	if err = validateOAuthConfig(&c.OAuth); err != nil {
		return c, err
	}
	if c.Environment == "production" && (!c.CookieSecure || c.SMTPInsecure || u.Scheme != "https" || apiURL.Scheme != "https" || !corsOriginsAreHTTPS(c.CORSOrigins)) {
		return c, errors.New("production requires secure cookies, HTTPS WEB_ORIGIN, CORS_ORIGINS and API_BASE_URL, and SMTP STARTTLS")
	}
	return c, nil
}

func fusionPreflightSettings() (time.Duration, int, error) {
	raw := env("FUSION_PREFLIGHT_TIMEOUT_SECONDS", "15")
	seconds, err := strconv.Atoi(raw)
	if err != nil || seconds < 1 || seconds > 60 || strconv.Itoa(seconds) != raw {
		return 0, 0, errors.New("FUSION_PREFLIGHT_TIMEOUT_SECONDS must be between 1 and 60 without leading zeros")
	}
	raw = env("FUSION_PREFLIGHT_RETRIES", "2")
	retries, err := strconv.Atoi(raw)
	if err != nil || retries < 0 || retries > 2 || strconv.Itoa(retries) != raw {
		return 0, 0, errors.New("FUSION_PREFLIGHT_RETRIES must be 0, 1 or 2")
	}
	return time.Duration(seconds) * time.Second, retries, nil
}

func fusionUploadTimeout() (time.Duration, error) {
	raw := env("FUSION_UPLOAD_TIMEOUT_SECONDS", "7200")
	seconds, err := strconv.ParseUint(raw, 10, 32)
	// 웹 타이머도 같은 초 단위 설정을 밀리초로 변환해 사용합니다.
	if err != nil || raw[0] == '0' || seconds > 2_147_483 {
		return 0, errors.New("FUSION_UPLOAD_TIMEOUT_SECONDS must be between 1 and 2147483 without leading zeros")
	}
	return time.Duration(seconds) * time.Second, nil
}

// # 필수 비밀 설정 조회 기능
func secret(name string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(os.Getenv(name))
	if err != nil || len(b) < 32 {
		return nil, fmt.Errorf("%s must be base64 containing at least 32 random bytes", name)
	}
	return b, nil
}

// # 환경 변수 조회 기능
func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
