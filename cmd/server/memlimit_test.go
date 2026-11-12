package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadMemoryLimit(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]struct {
		content string
		want    int64
		ok      bool
	}{
		"limited": {"536870912\n", 536870912, true},
		"v2-max":  {"max\n", 0, false},
		"v1-none": {"9223372036854771712\n", 0, false},
		"garbage": {"abc", 0, false},
	}
	for name, tc := range cases {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, ok := readMemoryLimit(path); got != tc.want || ok != tc.ok {
			t.Errorf("%s: got %d,%v want %d,%v", name, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := readMemoryLimit(filepath.Join(dir, "missing")); ok {
		t.Error("missing file should not report a limit")
	}
}
