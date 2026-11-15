package main

import (
	"os"
	"path/filepath"
	"strings"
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
	now := time.Date(2026, 11, 14, 20, 0, 0, 0, time.Local)
	writeStatus(t, dir, "a.json", `{"tool":"claude","session_id":"a","state":"running","cwd":"/專案/甲","goal":"加金額檢核","steps":[{"content":"讀程式","status":"completed"},{"content":"改寫","status":"in_progress"}]}`, 1*time.Minute, now)
	writeStatus(t, dir, "b.json", `{"tool":"codex","session_id":"b","state":"blocked","title":"用中文狠狠吐槽我"}`, 5*time.Minute, now)
	writeStatus(t, dir, "c.json", `{"tool":"claude","session_id":"c","state":"waiting"}`, 2*time.Minute, now)
	writeStatus(t, dir, "d.json", `{"tool":"claude","session_id":"d","state":"running"}`, 45*time.Minute, now)
	writeStatus(t, dir, "e.json", `{"tool":"claude","session_id":"e","state":"waiting"}`, 13*time.Hour, now)
	writeStatus(t, dir, "f.json", `{"tool":"claude","session_id":"f","sta`, 1*time.Minute, now)
	writeStatus(t, dir, "g.json.123.tmp", `{"tool":"claude","session_id":"g","state":"blocked"}`, 1*time.Minute, now)
	writeStatus(t, dir, "h.json", `{"tool":"codex","session_id":"h","state":"blocked"}`, 1*time.Minute, now)
	// i: yesterday 23:59, hidden. j: today 00:00 exactly, shown. e: today 07:00, shown.
	writeStatus(t, dir, "i.json", `{"tool":"claude","session_id":"i","state":"waiting"}`, 20*time.Hour+time.Minute, now)
	writeStatus(t, dir, "j.json", `{"tool":"claude","session_id":"j","state":"waiting"}`, 20*time.Hour, now)

	got := readSessions(dir, now)

	wantIDs := []string{"h", "b", "c", "e", "j", "a", "d"}
	wantStates := []string{"blocked", "blocked", "waiting", "waiting", "waiting", "running", "stale"}
	if len(got) != len(wantIDs) {
		t.Fatalf("count: expected %d, actual %d (%+v)", len(wantIDs), len(got), got)
	}
	for i := range wantIDs {
		if got[i].SessionID != wantIDs[i] || got[i].State != wantStates[i] {
			t.Errorf("row %d: expected %s/%s, actual %s/%s", i, wantIDs[i], wantStates[i], got[i].SessionID, got[i].State)
		}
	}
	if got[5].Cwd != "/專案/甲" {
		t.Errorf("utf-8 cwd: expected /專案/甲, actual %q", got[5].Cwd)
	}
	if got[1].Title != "用中文狠狠吐槽我" {
		t.Errorf("title: actual %q", got[1].Title)
	}
	if got[5].Goal != "加金額檢核" || len(got[5].Steps) != 2 || got[5].Steps[1].Status != "in_progress" {
		t.Errorf("goal/steps: actual %q %+v", got[5].Goal, got[5].Steps)
	}
}

func TestCodexTitles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "session_index.jsonl")
	body := "{\"id\":\"t1\",\"thread_name\":\"舊標題\"}\r\n{\"id\":\"t2\",\"thread_name\":\"別的\"}\r\nnot json\r\n{\"id\":\"t1\",\"thread_name\":\"用中文狠狠吐槽我\"}\r\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got := codexTitles(p)
	if got["t1"] != "用中文狠狠吐槽我" || got["t2"] != "別的" || len(got) != 2 {
		t.Errorf("titles: actual %v", got)
	}
	if len(codexTitles(filepath.Join(t.TempDir(), "nope"))) != 0 {
		t.Error("missing file: expected empty map")
	}
}

func TestReadmeGoal(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"skip heading/image/code", "\xef\xbb\xbf# lang_analy\r\n\r\n![logo](a.png)\r\n```text\r\ncode line\r\n```\r\n使用者用**自然語言**描述想看的資訊，助手找出報表。第二句不要。\r\n", "使用者用自然語言描述想看的資訊，助手找出報表。"},
		{"skip list and table", "# T\n- item\n| a | b |\n<p>x</p>\n> quote\nPlain `code` goal\n", "Plain code goal"},
		{"only headings", "# T\n## U\n", ""},
	}
	for _, c := range cases {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(c.body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := readmeGoal(dir); got != c.want {
			t.Errorf("%s: expected %q, actual %q", c.name, c.want, got)
		}
	}
	long := t.TempDir()
	os.WriteFile(filepath.Join(long, "README.md"), []byte(strings.Repeat("字", 130)), 0o644)
	if got := []rune(readmeGoal(long)); len(got) != 121 || got[120] != '…' {
		t.Errorf("long: actual %d runes", len(got))
	}
	if readmeGoal(t.TempDir()) != "" {
		t.Error("missing README: expected empty")
	}
}

func TestReadSessionsMissingDir(t *testing.T) {
	got := readSessions(filepath.Join(t.TempDir(), "nope"), time.Now())
	if got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil slice, actual %#v", got)
	}
}
