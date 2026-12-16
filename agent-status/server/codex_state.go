package main

import (
	"bufio"
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// Codex desktop runs hooks in a sandbox that cannot write the status folder,
// so Codex sessions are read from Codex's own databases and rollouts instead.

var codexNextLine = regexp.MustCompile(`^\s*\**下一步\**\s*[:：]\s*(.*)$`)

// openCodexDB opens one of Codex's SQLite files read-only; nil when it does not exist.
func openCodexDB(path string) *sql.DB {
	if !fileExists(path) {
		return nil
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		return nil
	}
	return db
}

// proc is one entry of the process list.
type proc struct {
	pid, parent uint32
	name        string
}

// codexOpenIn tells whether Codex is open: a codex.exe started by the Codex desktop app
// (ChatGPT.exe) counts only while one of those ChatGPT.exe has a visible window,
// so the app in the tray is closed; any other codex.exe is the CLI and counts.
// windows holds the pids that own a visible window.
func codexOpenIn(procs []proc, windows map[uint32]bool) bool {
	byPID := map[uint32]proc{}
	for _, p := range procs {
		byPID[p.pid] = p
	}
	for _, p := range procs {
		if !strings.EqualFold(p.name, "codex.exe") {
			continue
		}
		app := false
		q, ok := byPID[p.parent]
		for i := 0; i < 10 && ok && strings.EqualFold(q.name, "ChatGPT.exe"); i++ {
			app = true
			if windows[q.pid] {
				return true
			}
			q, ok = byPID[q.parent]
		}
		if !app {
			return true
		}
	}
	return false
}

// readCodexSessions lists the Codex threads updated today: not archived, not subagents.
// The state comes from the last turn: in progress is running (stale after staleAfter), else waiting.
// Codex records no pending approval, so a Codex session is never blocked.
func readCodexSessions(codexHome string, now time.Time) []Session {
	sessions := []Session{}
	st := openCodexDB(filepath.Join(codexHome, "state_5.sqlite"))
	if st == nil {
		return sessions
	}
	defer st.Close()
	y, m, d := now.Date()
	dayStart := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	rows, err := st.Query(`SELECT id, rollout_path, updated_at, cwd FROM threads
		WHERE archived = 0 AND updated_at >= ? AND source NOT LIKE '{"subagent"%'`, dayStart.Unix())
	if err != nil {
		return sessions
	}
	type thread struct {
		id, rollout, cwd string
		updated          int64
	}
	var threads []thread
	for rows.Next() {
		var th thread
		if rows.Scan(&th.id, &th.rollout, &th.updated, &th.cwd) == nil {
			threads = append(threads, th)
		}
	}
	rows.Close()

	hist := openCodexDB(filepath.Join(codexHome, "thread_history_1.sqlite"))
	if hist != nil {
		defer hist.Close()
	}
	for _, th := range threads {
		age := now.Sub(time.Unix(th.updated, 0))
		if age < 0 {
			age = 0
		}
		s := Session{Tool: "codex", SessionID: th.id, Cwd: strings.TrimPrefix(th.cwd, `\\?\`),
			State: "waiting", AgeSeconds: int64(age.Seconds())}
		if len(th.id) > 6 {
			s.Label = th.id[len(th.id)-6:]
		} else {
			s.Label = th.id
		}
		if hist != nil {
			var status, text string
			hist.QueryRow(`SELECT status FROM thread_turns WHERE thread_id = ? ORDER BY rollout_ordinal DESC LIMIT 1`, th.id).Scan(&status)
			if status == "inProgress" {
				s.State = "running"
				if age > staleAfter {
					s.State = "stale"
				}
			}
			var item string
			if hist.QueryRow(`SELECT item_json FROM thread_items WHERE thread_id = ? AND item_type = 'agentMessage'
				ORDER BY rollout_ordinal DESC LIMIT 1`, th.id).Scan(&item) == nil {
				var msg struct {
					Text string `json:"text"`
				}
				json.Unmarshal([]byte(item), &msg)
				text = msg.Text
			}
			s.NextAction = codexNextAction(text)
		}
		s.ContextTokens, s.ContextWindow = codexContext(strings.TrimPrefix(th.rollout, `\\?\`))
		sessions = append(sessions, s)
	}
	return sessions
}

// codexNextAction is the last 下一步： line of a reply, as the hook reads it.
func codexNextAction(text string) string {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if m := codexNextLine.FindStringSubmatch(lines[i]); m != nil {
			a := strings.TrimSpace(strings.NewReplacer("**", "", "`", "").Replace(m[1]))
			if r := []rune(a); len(r) > 200 {
				a = string(r[:200])
			}
			return a
		}
	}
	return ""
}

// codexContext is the context size after the last model call and the window, from the rollout's last token_count.
func codexContext(path string) (int, int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > 1<<20 {
		f.Seek(-(1 << 20), io.SeekEnd)
	}
	tokens, window := 0, 0
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		if !bytes.Contains(sc.Bytes(), []byte(`"token_count"`)) {
			continue
		}
		var line struct {
			Type    string `json:"type"`
			Payload struct {
				Type string `json:"type"`
				Info *struct {
					Last struct {
						Total int `json:"total_tokens"`
					} `json:"last_token_usage"`
					Window int `json:"model_context_window"`
				} `json:"info"`
			} `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || line.Type != "event_msg" || line.Payload.Type != "token_count" || line.Payload.Info == nil {
			continue
		}
		tokens, window = line.Payload.Info.Last.Total, line.Payload.Info.Window
	}
	return tokens, window
}
