//go:build windows

package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// claude is claude.cmd when npm installed it: its child must end at the time limit too.
func TestClaudeUsageTimeout(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "claude.cmd"), "@ping -n 8 127.0.0.1\r\n")
	t.Setenv("PATH", dir+";"+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	start := time.Now()
	claudeUsageCmd(ctx).Output()
	took, status := time.Since(start), "PASS"
	if took > 4*time.Second {
		status = "FAIL"
		t.Fail()
	}
	t.Logf("QA_RESULT|STATUS:%s|claude.cmd ends at a 1 s limit|EXPECTED:under 4 s|ACTUAL:%.1f s", status, took.Seconds())
}
