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
