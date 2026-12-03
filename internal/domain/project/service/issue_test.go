package service

import (
	"strings"
	"testing"
)

func TestValidIssueRange(t *testing.T) {
	ms := func(value int64) *int64 { return &value }
	for name, test := range map[string]struct {
		start, end *int64
		want       bool
	}{
		"구간 없음":        {nil, nil, true},
		"시작만":          {ms(0), nil, true},
		"시작과 끝":        {ms(1000), ms(1000), true},
		"끝이 시작보다 앞":    {ms(1000), ms(999), false},
		"시작 없이 끝만":     {nil, ms(10), false},
		"음수 시작":        {ms(-1), nil, false},
		"허용 길이를 넘는 끝":  {ms(0), ms(maxIssueTimeMS + 1), false},
		"허용 길이를 넘는 시작": {ms(maxIssueTimeMS + 1), nil, false},
	} {
		if got := validIssueRange(test.start, test.end); got != test.want {
			t.Errorf("%s: validIssueRange() = %v, want %v", name, got, test.want)
		}
	}
}

func TestValidMultilineText(t *testing.T) {
	if !validMultilineText("첫째 줄\n둘째 줄\t끝", 1, 100) {
		t.Error("줄바꿈과 탭은 허용해야 합니다")
	}
	if validMultilineText("제어문자\x00", 0, 100) || validMultilineText("보이지 않는\u200b문자", 0, 100) {
		t.Error("제어 문자와 서식 문자는 거부해야 합니다")
	}
	if validMultilineText("", 1, 10) || validMultilineText(strings.Repeat("가", 11), 0, 10) {
		t.Error("길이 범위를 지켜야 합니다")
	}
}
