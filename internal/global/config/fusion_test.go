package config

import (
	"testing"
	"time"
)

func TestFusionUploadTimeout(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  time.Duration
	}{
		{"", 2 * time.Hour}, {"7200", 2 * time.Hour}, {"90", 90 * time.Second},
		{"1", time.Second}, {"2147483", 2147483 * time.Second},
		{"0", 0}, {"-5", 0}, {"01", 0}, {"2h", 0}, {"2147484", 0},
	} {
		t.Setenv("FUSION_UPLOAD_TIMEOUT_SECONDS", tc.value)
		got, err := fusionUploadTimeout()
		if got != tc.want || (err != nil) != (tc.want == 0) {
			t.Errorf("timeout %q: got %v, %v, want %v", tc.value, got, err, tc.want)
		}
	}
}

func TestFusionPreflightSettings(t *testing.T) {
	for _, tc := range []struct {
		seconds, retries string
		timeout          time.Duration
		extra            int
	}{
		{"", "", 15 * time.Second, 2}, {"1", "0", time.Second, 0}, {"60", "1", time.Minute, 1},
		{"0", "", 0, 0}, {"61", "", 0, 0}, {"01", "", 0, 0}, {"15s", "", 0, 0},
		{"", "-1", 0, 0}, {"", "3", 0, 0}, {"", "02", 0, 0}, {"", "invalid", 0, 0},
	} {
		t.Setenv("FUSION_PREFLIGHT_TIMEOUT_SECONDS", tc.seconds)
		t.Setenv("FUSION_PREFLIGHT_RETRIES", tc.retries)
		timeout, extra, err := fusionPreflightSettings()
		if timeout != tc.timeout || extra != tc.extra || (err != nil) != (tc.timeout == 0) {
			t.Errorf("settings %q/%q: %v %d %v", tc.seconds, tc.retries, timeout, extra, err)
		}
	}
}
