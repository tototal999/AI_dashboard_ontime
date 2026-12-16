package main

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// codexFixture builds a CODEX_HOME with state_5.sqlite, thread_history_1.sqlite and one rollout.
func codexFixture(t *testing.T, now time.Time) string {
	t.Helper()
	home := t.TempDir()
	rollout := filepath.Join(home, "rollout-a.jsonl")
	mustWrite(t, rollout, `{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"total_tokens":90000},"model_context_window":258400}}}
{"type":"event_msg","payload":{"type":"token_count","info":{"last_token_usage":{"total_tokens":120000},"model_context_window":258400}}}
{"type":"response_item","payload":{"type":"message"}}
`)
	st, err := sql.Open("sqlite", filepath.Join(home, "state_5.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	exec := func(db *sql.DB, q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(st, `CREATE TABLE threads (id TEXT, rollout_path TEXT, updated_at INTEGER, source TEXT, cwd TEXT, title TEXT, archived INTEGER)`)
	add := func(id, source string, updated time.Time, archived int) {
		exec(st, `INSERT INTO threads VALUES (?,?,?,?,?,?,?)`, id, filepath.Join(home, "rollout-"+id+".jsonl"),
			updated.Unix(), source, `\\?\C:\proj\`+id, "title "+id, archived)
	}
	add("a", "vscode", now.Add(-2*time.Minute), 0)
	add("b", "cli", now.Add(-5*time.Minute), 0)
	add("c", "vscode", now.Add(-40*time.Minute), 0)
	add("d", `{"subagent":{"other":"guardian"}}`, now.Add(-time.Minute), 0)
	add("e", "vscode", now.Add(-time.Minute), 1)
	add("f", "vscode", now.Add(-30*time.Hour), 0)

	h, err := sql.Open("sqlite", filepath.Join(home, "thread_history_1.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	exec(h, `CREATE TABLE thread_turns (thread_id TEXT, turn_id TEXT, rollout_ordinal INTEGER, status TEXT)`)
	exec(h, `CREATE TABLE thread_items (thread_id TEXT, item_type TEXT, item_json TEXT, rollout_ordinal INTEGER)`)
	exec(h, `INSERT INTO thread_turns VALUES ('a','t1',1,'inProgress'),('a','t2',5,'completed'),('b','t1',3,'inProgress'),('c','t1',3,'inProgress')`)
	msg := func(text string) string { b, _ := json.Marshal(map[string]string{"type": "agentMessage", "text": text}); return string(b) }
	exec(h, `INSERT INTO thread_items VALUES ('a','agentMessage',?,2),('a','agentMessage',?,6)`,
		msg("old\n下一步：舊的"), msg("結論\n**下一步**：跑 `go test`"))
	return home
}

func TestReadCodexSessions(t *testing.T) {
	now := time.Now()
	home := codexFixture(t, now)
	got := readCodexSessions(home, now)
	by := map[string]Session{}
	for _, s := range got {
		by[s.SessionID] = s
	}
	if len(got) != 3 || by["a"].SessionID == "" || by["b"].SessionID == "" || by["c"].SessionID == "" {
		t.Fatalf("expected sessions a, b, c only (no subagent, archived or old ones), actual %+v", got)
	}
	a := by["a"]
	if a.Tool != "codex" || a.State != "waiting" || a.Cwd != `C:\proj\a` || a.Label != "a" {
		t.Errorf("a: actual %+v", a)
	}
	if a.NextAction != "跑 go test" {
		t.Errorf("a next action: actual %q", a.NextAction)
	}
	if a.ContextTokens != 120000 || a.ContextWindow != 258400 {
		t.Errorf("a context: actual %d / %d", a.ContextTokens, a.ContextWindow)
	}
	if by["b"].State != "running" {
		t.Errorf("b: in progress 5 minutes ago should be running, actual %q", by["b"].State)
	}
	if by["c"].State != "stale" {
		t.Errorf("c: in progress 40 minutes ago should be stale, actual %q", by["c"].State)
	}
	if a.AgeSeconds < 110 || a.AgeSeconds > 130 {
		t.Errorf("a age: actual %d", a.AgeSeconds)
	}
}

// The board takes Codex sessions from Codex's databases, not from Codex status files.
func TestBoardSessions(t *testing.T) {
	now := time.Now()
	home := codexFixture(t, now)
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "claude-x.json"), `{"tool":"claude","session_id":"x","state":"blocked"}`)
	mustWrite(t, filepath.Join(dir, "codex-a.json"), `{"tool":"codex","session_id":"a","state":"blocked"}`)
	for _, c := range []struct {
		open bool
		want []string
	}{
		{true, []string{"x:blocked", "a:waiting", "b:running", "c:stale"}},
		// Codex closed: its threads from today are not listed.
		{false, []string{"x:blocked"}},
	} {
		var ids []string
		for _, s := range boardSessions(dir, home, now, c.open) {
			ids = append(ids, s.SessionID+":"+s.State)
		}
		if strings.Join(ids, ",") != strings.Join(c.want, ",") {
			t.Fatalf("open=%v: expected %v, actual %v", c.open, c.want, ids)
		}
	}
}

// Codex counts as open with a visible desktop window or a CLI codex.exe; in the tray it is closed.
func TestCodexOpenIn(t *testing.T) {
	desktop := []proc{
		{4492, 1, "explorer.exe"},
		{14776, 4492, "ChatGPT.exe"},
		{18412, 14776, "ChatGPT.exe"},
		{20896, 18412, "codex.exe"},
		{1436, 14776, "codex.exe"},
	}
	cli := []proc{{500, 1, "pwsh.exe"}, {501, 500, "codex.exe"}}
	chatgpt := []proc{{700, 1, "ChatGPT.exe"}}
	for _, c := range []struct {
		name    string
		procs   []proc
		windows map[uint32]bool
		want    bool
	}{
		{"tray, no window", desktop, map[uint32]bool{}, false},
		{"desktop window", desktop, map[uint32]bool{14776: true}, true},
		{"cli", cli, map[uint32]bool{}, true},
		{"chatgpt app without codex", chatgpt, map[uint32]bool{700: true}, false},
		{"nothing", nil, nil, false},
	} {
		if got := codexOpenIn(c.procs, c.windows); got != c.want {
			t.Errorf("%s: expected %v, actual %v", c.name, c.want, got)
		}
	}
}

func TestReadCodexSessionsMissing(t *testing.T) {
	got := readCodexSessions(filepath.Join(t.TempDir(), "nope"), time.Now())
	if got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil slice, actual %#v", got)
	}
}
