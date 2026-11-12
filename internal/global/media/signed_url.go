package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const VideoURLTTL = time.Hour

// SignVideoURL creates a short-lived URL that can be used by native browser
// video playback, including its subsequent Range requests.
func (s *Store) SignVideoURL(value string) (string, error) {
	path, filename, err := parseVideoURL(value)
	if err != nil {
		return "", err
	}
	expiresAt := time.Now().Add(VideoURLTTL).Unix()
	query := url.Values{}
	query.Set("expires", strconv.FormatInt(expiresAt, 10))
	query.Set("signature", s.videoSignature("playback", filename, "", expiresAt))
	return path.Path + "?" + query.Encode(), nil
}

// SignUploadURL creates a short-lived preview URL that can only be registered
// by the user who uploaded the file.
func (s *Store) SignUploadURL(value, userID string) (string, error) {
	path, filename, err := parseVideoURL(value)
	if err != nil || strings.TrimSpace(userID) == "" {
		return "", errors.New("invalid video upload URL")
	}
	expiresAt := time.Now().Add(VideoURLTTL).Unix()
	query := url.Values{}
	query.Set("expires", strconv.FormatInt(expiresAt, 10))
	query.Set("signature", s.videoSignature("upload", filename, userID, expiresAt))
	query.Set("subject", userID)
	return path.Path + "?" + query.Encode(), nil
}

// NormalizeVideoURL accepts only an unexpired upload URL issued to the current
// user, then stores its stable path without the temporary capability.
func (s *Store) NormalizeVideoURL(value, userID string) (string, error) {
	parsed, filename, err := parseVideoURL(value)
	if err != nil || strings.TrimSpace(userID) == "" {
		return "", errors.New("invalid signed video URL")
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil || len(query) != 3 || len(query["expires"]) != 1 || len(query["signature"]) != 1 || len(query["subject"]) != 1 || query.Get("subject") != userID {
		return "", errors.New("invalid signed video URL")
	}
	expiresAt, err := strconv.ParseInt(query.Get("expires"), 10, 64)
	if err != nil || !s.isValidExpiry(expiresAt) || !s.validVideoSignature("upload", filename, userID, expiresAt, query.Get("signature")) {
		return "", errors.New("invalid signed video URL")
	}
	return parsed.Path, nil
}

func (s *Store) VerifyVideoURL(filename string, query url.Values) bool {
	if !validFilename(filename) || !strings.HasSuffix(filename, ".mp4") || len(query["expires"]) != 1 || len(query["signature"]) != 1 {
		return false
	}
	expiresAt, err := strconv.ParseInt(query.Get("expires"), 10, 64)
	if err != nil || !s.isValidExpiry(expiresAt) {
		return false
	}
	switch {
	case len(query) == 2:
		return s.validVideoSignature("playback", filename, "", expiresAt, query.Get("signature"))
	case len(query) == 3 && len(query["subject"]) == 1 && strings.TrimSpace(query.Get("subject")) != "":
		return s.validVideoSignature("upload", filename, query.Get("subject"), expiresAt, query.Get("signature"))
	default:
		return false
	}
}

func parseVideoURL(value string) (*url.URL, string, error) {
	parsed, err := url.ParseRequestURI(value)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || parsed.Fragment != "" || !strings.HasPrefix(parsed.Path, "/media/") {
		return nil, "", errors.New("invalid video URL")
	}
	filename := strings.TrimPrefix(parsed.Path, "/media/")
	if !validFilename(filename) || !strings.HasSuffix(filename, ".mp4") {
		return nil, "", errors.New("invalid video URL")
	}
	return parsed, filename, nil
}

func (s *Store) isValidExpiry(expiresAt int64) bool {
	now := time.Now()
	return expiresAt > now.Unix() && expiresAt <= now.Add(VideoURLTTL).Unix()
}

func (s *Store) videoSignature(scope, filename, subject string, expiresAt int64) string {
	mac := hmac.New(sha256.New, s.signingKey)
	_, _ = fmt.Fprintf(mac, "%s\n%s\n%s\n%d", scope, filename, subject, expiresAt)
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Store) validVideoSignature(scope, filename, subject string, expiresAt int64, signature string) bool {
	provided, err := hex.DecodeString(signature)
	if err != nil || len(provided) != sha256.Size {
		return false
	}
	expected, _ := hex.DecodeString(s.videoSignature(scope, filename, subject, expiresAt))
	return hmac.Equal(provided, expected)
}
