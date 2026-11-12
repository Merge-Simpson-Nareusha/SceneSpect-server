package middleware

import (
	"strings"
	"testing"
)

// bearerToken은 기존 strings.Fields 기반 판정과 결과가 같아야 합니다.
func TestBearerTokenMatchesFieldsBehavior(t *testing.T) {
	headers := []string{
		"Bearer abc", "bearer abc", "  Bearer   abc  ", "Bearer\tabc", "Bearer", "Bearer ",
		"Bearer abc def", "Basic abc", "", "Bearerabc", "Bearer　abc", "Token abc",
	}
	for _, header := range headers {
		parts := strings.Fields(header)
		wantOK := len(parts) == 2 && strings.EqualFold(parts[0], "Bearer")
		got, ok := bearerToken(header)
		if ok != wantOK || (ok && got != parts[1]) {
			t.Errorf("%q: got %q,%v want ok=%v", header, got, ok, wantOK)
		}
	}
	if allocs := testing.AllocsPerRun(100, func() { _, _ = bearerToken("Bearer some.jwt.token") }); allocs != 0 {
		t.Errorf("allocs = %v, want 0", allocs)
	}
}
