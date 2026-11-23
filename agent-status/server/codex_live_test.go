package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const rlLine = `{"id":2,"result":{"ordinaryUsageAllowed":false,"accountId":"acct-b","rateLimits":{"limitId":"codex","primary":{"usedPercent":100,"windowDurationMins":300,"resetsAt":1795419488},"secondary":{"usedPercent":69,"windowDurationMins":10080,"resetsAt":1795653383},"planType":"plus"}}}`

func TestParseCodexRateLimits(t *testing.T) {
	u, err := parseCodexRateLimits([]byte(rlLine))
	ok := err == nil && u != nil && u.Plan == "plus" &&
		u.FiveHour != nil && u.FiveHour.Percent == 100 && u.FiveHour.ResetsAt == 1795419488 &&
		u.Weekly != nil && u.Weekly.Percent == 69 && u.Weekly.ResetsAt == 1795653383 && u.UpdatedAt > 0
	qa(t, "解析出 plus、100% 與 69%", ok, fmt.Sprintf("%+v %v", u, err))
	_, err = parseCodexRateLimits([]byte(`{"id":2,"error":{"code":-32600,"message":"not logged in"}}`))
	qa(t, "error 回應回傳錯誤", err != nil && strings.Contains(err.Error(), "not logged in"), err)
}

func TestCodexAccount(t *testing.T) {
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, "auth.json"), `{"auth_mode":"chatgpt","tokens":{"account_id":"acct-a","access_token":"secret"}}`)
	got := codexAccount(filepath.Join(home, "auth.json"))
	qa(t, "讀到 auth.json 的 account_id", got == "acct-a", got)
	got = codexAccount(filepath.Join(home, "missing.json"))
	qa(t, "沒有 auth.json 回空字串", got == "", got)
}

func TestCodexLiveSwitch(t *testing.T) {
	orig := codexFetch
	defer func() { codexFetch = orig }()
	home := t.TempDir()
	auth := filepath.Join(home, "auth.json")
	mustWrite(t, auth, `{"tokens":{"account_id":"acct-a"}}`)
	release := make(chan struct{}, 4)
	var fail error
	var calls atomic.Int32
	codexFetch = func() (*Usage, error) {
		calls.Add(1)
		<-release
		if fail != nil {
			return nil, fail
		}
		id := codexAccount(auth)
		return &Usage{Plan: "plus", FiveHour: &Window{Percent: map[string]float64{"acct-a": 30, "acct-b": 100}[id]}}, nil
	}
	c := &codexLive{home: home}
	wait := func(want float64) *Usage {
		var u *Usage
		for i := 0; i < 100; i++ {
			if u = c.get(); u != nil && u.FiveHour != nil && u.FiveHour.Percent == want {
				return u
			}
			time.Sleep(10 * time.Millisecond)
		}
		return u
	}
	u := c.get()
	qa(t, "第一次讀取中，不回舊數字", u != nil && u.FiveHour == nil && u.Loading, fmt.Sprintf("%+v", u))
	release <- struct{}{}
	u = wait(30)
	qa(t, "讀完顯示帳號 A 的 30%", u != nil && u.FiveHour != nil && u.FiveHour.Percent == 30, fmt.Sprintf("%+v", u))

	mustWrite(t, auth, `{"tokens":{"account_id":"acct-b"}}`)
	u = c.get()
	qa(t, "切換帳號後不回帳號 A 的數字", u != nil && u.FiveHour == nil && u.Loading, fmt.Sprintf("%+v", u))
	release <- struct{}{}
	u = wait(100)
	qa(t, "重查後顯示帳號 B 的 100%", u != nil && u.FiveHour != nil && u.FiveHour.Percent == 100 && u.Error == "", fmt.Sprintf("%+v", u))

	// Live query fails: fall back to the last reading in the session logs, marked as such.
	mustWrite(t, filepath.Join(home, "sessions", "2026", "11", "23", "r.jsonl"),
		`{"timestamp":"2026-11-23T05:46:37.458Z","payload":{"rate_limits":{"primary":{"used_percent":55.0,"resets_at":1795429613},"plan_type":"plus"}}}`)
	mustWrite(t, auth, `{"tokens":{"account_id":"acct-c"}}`)
	fail = errors.New("app-server down")
	c.get()
	release <- struct{}{}
	u = wait(55)
	qa(t, "查詢失敗退回 log 並標示", u != nil && u.FiveHour != nil && u.FiveHour.Percent == 55 && strings.Contains(u.Error, "app-server down"), fmt.Sprintf("%+v", u))
	before := calls.Load()
	for i := 0; i < 5; i++ {
		c.get()
	}
	time.Sleep(50 * time.Millisecond)
	qa(t, "失敗後不會每次請求都重查", calls.Load() == before, calls.Load()-before)
}
