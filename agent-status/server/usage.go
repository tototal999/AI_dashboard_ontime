package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Window is one usage limit: how much of it is used and when it resets.
type Window struct {
	Percent  float64 `json:"percent"`
	ResetsAt int64   `json:"resets_at"` // unix seconds
}

// Group is the limits shared by one group of models.
type Group struct {
	Name     string  `json:"name"`
	FiveHour *Window `json:"five_hour,omitempty"`
	Weekly   *Window `json:"weekly,omitempty"`
}

// Usage is the plan usage of one tool.
type Usage struct {
	Plan      string  `json:"plan"`
	FiveHour  *Window `json:"five_hour,omitempty"`
	Weekly    *Window `json:"weekly,omitempty"`
	Groups    []Group `json:"groups,omitempty"`  // Antigravity: one pair of limits per model group
	UpdatedAt int64   `json:"updated_at"`        // unix seconds of the reading
	Error     string  `json:"error,omitempty"`   // why the last reading failed
	Loading   bool    `json:"loading,omitempty"` // no reading for the signed-in account yet
}

const claudeUsageEvery = 5 * time.Minute

// Messages for the usage card that tell the user what to do.
const (
	msgClaudeMissing   = "找不到 Claude Code。請安裝並打開 Claude Code 登入，看板 5 分鐘內會自動更新"
	msgClaudeLoggedOut = "Claude Code 沒有登入。請打開 Claude Code 登入，看板 5 分鐘內會自動更新"
	msgClaudeNoLimits  = "這個帳號沒有方案用量限制（例如用 API key 登入）"
	msgCodexMissing    = "找不到 Codex。請安裝並打開 Codex 登入，看板 5 分鐘內會自動更新"
	msgCodexLoggedOut  = "Codex 沒有登入。請打開 Codex 登入，看板 5 分鐘內會自動更新"
	msgRetry           = "，5 分鐘後會再試"
)

// parseClaudeUsage reads the get_usage control response from `claude -p` stream-json output.
func parseClaudeUsage(out []byte) (*Usage, error) {
	type limit struct {
		Utilization float64 `json:"utilization"`
		ResetsAt    string  `json:"resets_at"`
	}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		var msg struct {
			Type     string `json:"type"`
			Response struct {
				Subtype  string `json:"subtype"`
				Error    string `json:"error"`
				Response struct {
					Plan      string `json:"subscription_type"`
					Available bool   `json:"rate_limits_available"`
					Limits    struct {
						FiveHour *limit `json:"five_hour"`
						SevenDay *limit `json:"seven_day"`
					} `json:"rate_limits"`
				} `json:"response"`
			} `json:"response"`
		}
		if json.Unmarshal(sc.Bytes(), &msg) != nil || msg.Type != "control_response" {
			continue
		}
		if msg.Response.Subtype != "success" {
			return nil, errors.New("get_usage 失敗: " + msg.Response.Error)
		}
		r := msg.Response.Response
		if !r.Available {
			// Without a login get_usage still succeeds, with no plan.
			if r.Plan == "" {
				return nil, errors.New(msgClaudeLoggedOut)
			}
			return nil, errors.New(msgClaudeNoLimits)
		}
		window := func(l *limit) *Window {
			if l == nil {
				return nil
			}
			w := &Window{Percent: l.Utilization}
			if t, err := time.Parse(time.RFC3339Nano, l.ResetsAt); err == nil {
				w.ResetsAt = t.Unix()
			}
			return w
		}
		return &Usage{Plan: r.Plan, FiveHour: window(r.Limits.FiveHour), Weekly: window(r.Limits.SevenDay)}, nil
	}
	return nil, errors.New("claude 沒有回傳 get_usage 結果")
}

// fetchClaudeUsage asks Claude Code for the plan usage. It sends no prompt, so it spends no tokens.
// Hooks are off, or the SessionStart hook would add this run to the board.
func fetchClaudeUsage() (*Usage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := claudeUsageCmd(ctx)
	cmd.Stdin = strings.NewReader(`{"type":"control_request","request_id":"usage","request":{"subtype":"get_usage"}}` + "\n")
	out, err := cmd.Output()
	u, perr := parseClaudeUsage(out)
	if perr != nil && err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New(msgClaudeMissing)
		}
		if ctx.Err() != nil {
			return nil, errors.New("Claude Code 60 秒沒有回應" + msgRetry)
		}
		return nil, errors.New("執行 claude 失敗: " + err.Error())
	}
	return u, perr
}

func claudeUsageCmd(ctx context.Context) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "claude", "-p", "--input-format", "stream-json", "--output-format", "stream-json",
		"--verbose", "--settings", `{"disableAllHooks":true}`)
	hideWindow(cmd)
	killTree(cmd)
	return cmd
}

var claudeUsage struct {
	sync.Mutex
	last *Usage
}

// pollClaudeUsage refreshes the Claude reading now and every claudeUsageEvery.
// A failed reading keeps the last good numbers and adds the error.
func pollClaudeUsage() {
	for {
		u, err := fetchClaudeUsage()
		now := time.Now().Unix()
		claudeUsage.Lock()
		if err == nil {
			u.UpdatedAt = now
			claudeUsage.last = u
		} else if claudeUsage.last != nil {
			c := *claudeUsage.last
			c.Error = err.Error()
			claudeUsage.last = &c
		} else {
			claudeUsage.last = &Usage{Error: err.Error(), UpdatedAt: now}
		}
		claudeUsage.Unlock()
		time.Sleep(claudeUsageEvery)
	}
}

func currentClaudeUsage() *Usage {
	claudeUsage.Lock()
	defer claudeUsage.Unlock()
	return claudeUsage.last
}

// codexUsage reads the last rate_limits that Codex wrote into its session logs.
// Codex writes them after each model turn, so the reading is as old as the last turn.
func codexUsage(sessionsDir string) *Usage {
	type log struct {
		path string
		mod  time.Time
	}
	var logs []log
	filepath.WalkDir(sessionsDir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".jsonl") {
			if info, e := d.Info(); e == nil {
				logs = append(logs, log{p, info.ModTime()})
			}
		}
		return nil
	})
	// Newest first; a log without rate limits falls back to the next one.
	for len(logs) > 0 {
		n := 0
		for i := range logs {
			if logs[i].mod.After(logs[n].mod) {
				n = i
			}
		}
		if u := codexUsageIn(logs[n].path); u != nil {
			return u
		}
		logs = append(logs[:n], logs[n+1:]...)
	}
	return nil
}

func codexUsageIn(path string) *Usage {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	// The last reading is near the end; long logs are read from their last 1MB.
	if info, err := f.Stat(); err == nil && info.Size() > 1<<20 {
		f.Seek(-(1 << 20), io.SeekEnd)
	}
	type limit struct {
		UsedPercent float64 `json:"used_percent"`
		ResetsAt    int64   `json:"resets_at"`
	}
	var found *Usage
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		if !bytes.Contains(sc.Bytes(), []byte(`"rate_limits"`)) {
			continue
		}
		var line struct {
			Timestamp string `json:"timestamp"`
			Payload   struct {
				Limits *struct {
					Primary   *limit `json:"primary"`
					Secondary *limit `json:"secondary"`
					Plan      string `json:"plan_type"`
				} `json:"rate_limits"`
			} `json:"payload"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || line.Payload.Limits == nil {
			continue
		}
		l := line.Payload.Limits
		u := &Usage{Plan: l.Plan}
		if l.Primary != nil {
			u.FiveHour = &Window{Percent: l.Primary.UsedPercent, ResetsAt: l.Primary.ResetsAt}
		}
		if l.Secondary != nil {
			u.Weekly = &Window{Percent: l.Secondary.UsedPercent, ResetsAt: l.Secondary.ResetsAt}
		}
		if t, err := time.Parse(time.RFC3339Nano, line.Timestamp); err == nil {
			u.UpdatedAt = t.Unix()
		}
		found = u
	}
	return found
}
