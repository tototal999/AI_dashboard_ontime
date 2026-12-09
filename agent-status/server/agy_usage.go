package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const msgAgyMissing = "找不到 Antigravity CLI（agy）。請安裝 agy 並登入，看板 5 分鐘內會自動更新"

// parseAgyUsage reads the output of `agy -p /usage --output-format json`.
// agy reports the remaining fraction; the card shows the used percent.
func parseAgyUsage(out []byte) (*Usage, error) {
	var r struct {
		Status   string `json:"status"`
		Response string `json:"response"`
		Command  struct {
			Data struct {
				Groups []struct {
					Name    string `json:"name"`
					Buckets []struct {
						Window    string  `json:"window"`
						Remaining float64 `json:"remaining_fraction"`
						ResetTime string  `json:"reset_time"`
					} `json:"buckets"`
				} `json:"groups"`
			} `json:"data"`
		} `json:"command"`
	}
	if err := json.Unmarshal(out, &r); err != nil {
		return nil, errors.New("agy /usage 的輸出看不懂: " + err.Error())
	}
	if r.Status != "SUCCESS" {
		return nil, errors.New("agy /usage 失敗: " + strings.TrimSpace(r.Response))
	}
	u := &Usage{}
	for _, g := range r.Command.Data.Groups {
		grp := Group{Name: g.Name}
		for _, b := range g.Buckets {
			w := &Window{Percent: (1 - b.Remaining) * 100}
			if t, err := time.Parse(time.RFC3339Nano, b.ResetTime); err == nil {
				w.ResetsAt = t.Unix()
			}
			switch b.Window {
			case "5h":
				grp.FiveHour = w
			case "weekly":
				grp.Weekly = w
			}
		}
		u.Groups = append(u.Groups, grp)
	}
	if len(u.Groups) == 0 {
		return nil, errors.New("agy /usage 沒有回傳用量資料")
	}
	return u, nil
}

// fetchAgyUsage runs the read-only /usage command; it starts no agent and spends no tokens.
func fetchAgyUsage() (*Usage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "agy", "-p", "/usage", "--output-format", "json")
	cmd.Env = append(os.Environ(), "AGY_CLI_DISABLE_AUTO_UPDATE=true")
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New(msgAgyMissing)
		}
		if ctx.Err() != nil {
			return nil, errors.New("agy 60 秒沒有回應" + msgRetry)
		}
		if u, perr := parseAgyUsage(out); perr == nil {
			return u, nil
		}
		return nil, errors.New("執行 agy 失敗: " + err.Error())
	}
	return parseAgyUsage(out)
}

var agyUsage struct {
	sync.Mutex
	last *Usage
}

// pollAgyUsage works like pollClaudeUsage: a failed reading keeps the last good numbers and adds the error.
func pollAgyUsage() {
	for {
		u, err := fetchAgyUsage()
		now := time.Now().Unix()
		agyUsage.Lock()
		if err == nil {
			u.UpdatedAt = now
			agyUsage.last = u
		} else if agyUsage.last != nil {
			c := *agyUsage.last
			c.Error = err.Error()
			agyUsage.last = &c
		} else {
			agyUsage.last = &Usage{Error: err.Error(), UpdatedAt: now}
		}
		agyUsage.Unlock()
		time.Sleep(claudeUsageEvery)
	}
}

func currentAgyUsage() *Usage {
	agyUsage.Lock()
	defer agyUsage.Unlock()
	return agyUsage.last
}
