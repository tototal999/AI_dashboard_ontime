package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeStatus(t *testing.T, dir, name, body string, age time.Duration, now time.Time) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	mt := now.Add(-age)
	if err := os.Chtimes(p, mt, mt); err != nil {
		t.Fatal(err)
	}
}

func TestReadSessions(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeStatus(t, dir, "a.json", `{"tool":"claude","session_id":"a","state":"running","cwd":"/專案/甲"}`, 1*time.Minute, now)
	writeStatus(t, dir, "b.json", `{"tool":"codex","session_id":"b","state":"blocked"}`, 5*time.Minute, now)
	writeStatus(t, dir, "c.json", `{"tool":"claude","session_id":"c","state":"waiting"}`, 2*time.Minute, now)
	writeStatus(t, dir, "d.json", `{"tool":"claude","session_id":"d","state":"running"}`, 45*time.Minute, now)
	writeStatus(t, dir, "e.json", `{"tool":"claude","session_id":"e","state":"waiting"}`, 13*time.Hour, now)
	writeStatus(t, dir, "f.json", `{"tool":"claude","session_id":"f","sta`, 1*time.Minute, now)
	writeStatus(t, dir, "g.json.123.tmp", `{"tool":"claude","session_id":"g","state":"blocked"}`, 1*time.Minute, now)
	writeStatus(t, dir, "h.json", `{"tool":"codex","session_id":"h","state":"blocked"}`, 1*time.Minute, now)

	got := readSessions(dir, now)

	wantIDs := []string{"h", "b", "c", "a", "d"}
	wantStates := []string{"blocked", "blocked", "waiting", "running", "stale"}
	if len(got) != len(wantIDs) {
		t.Fatalf("count: expected %d, actual %d (%+v)", len(wantIDs), len(got), got)
	}
	for i := range wantIDs {
		if got[i].SessionID != wantIDs[i] || got[i].State != wantStates[i] {
			t.Errorf("row %d: expected %s/%s, actual %s/%s", i, wantIDs[i], wantStates[i], got[i].SessionID, got[i].State)
		}
	}
	if got[3].Cwd != "/專案/甲" {
		t.Errorf("utf-8 cwd: expected /專案/甲, actual %q", got[3].Cwd)
	}
}

func TestReadSessionsMissingDir(t *testing.T) {
	got := readSessions(filepath.Join(t.TempDir(), "nope"), time.Now())
	if got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil slice, actual %#v", got)
	}
}
