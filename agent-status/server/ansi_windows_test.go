//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A README saved in Big5 (the ANSI code page on Traditional Chinese Windows)
// must show as Chinese, not as replacement characters.
func TestReadmeGoalBig5(t *testing.T) {
	dir := t.TempDir()
	// "# T\r\n\r\n中文說明。第二句" in Big5
	body := "# T\r\n\r\n\xa4\xa4\xa4\xe5\xbb\xa1\xa9\xfa\xa1\x43\xb2\xc4\xa4\x47\xa5\x79"
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got, want := readmeGoal(dir), "中文說明。"
	status := "PASS"
	if got != want {
		status = "FAIL"
		t.Fail()
	}
	t.Logf("QA_RESULT|STATUS:%s|EXPECTED:%q|ACTUAL:%q", status, want, got)
}
