package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The Codex card asks Codex itself for the signed-in account's limits through
// `codex app-server` (account/rateLimits/read). The session logs carry no
// account, so after an account switch their last reading belongs to the other one.

const codexRLRequest = `{"id":1,"method":"initialize","params":{"clientInfo":{"name":"agent-status","version":"1"}}}
{"method":"initialized"}
{"id":2,"method":"account/rateLimits/read","params":null}
`

// parseCodexRateLimits reads the account/rateLimits/read response line.
func parseCodexRateLimits(line []byte) (*Usage, error) {
	type window struct {
		UsedPercent float64 `json:"usedPercent"`
		ResetsAt    int64   `json:"resetsAt"`
	}
	var m struct {
		Result *struct {
			RateLimits struct {
				Primary   *window `json:"primary"`
				Secondary *window `json:"secondary"`
				PlanType  string  `json:"planType"`
			} `json:"rateLimits"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(line, &m); err != nil {
		return nil, err
	}
	if m.Error != nil {
		if strings.Contains(m.Error.Message, "authentication required") {
			return nil, errors.New(msgCodexLoggedOut)
		}
		return nil, errors.New("account/rateLimits/read 失敗: " + m.Error.Message)
	}
	if m.Result == nil {
		return nil, errors.New("account/rateLimits/read 沒有結果")
	}
	r := m.Result.RateLimits
	u := &Usage{Plan: r.PlanType, UpdatedAt: time.Now().Unix()}
	if r.Primary != nil {
		u.FiveHour = &Window{Percent: r.Primary.UsedPercent, ResetsAt: r.Primary.ResetsAt}
	}
	if r.Secondary != nil {
		u.Weekly = &Window{Percent: r.Secondary.UsedPercent, ResetsAt: r.Secondary.ResetsAt}
	}
	return u, nil
}

// codexAccount is the account_id of the account signed in to Codex; "" when unknown.
// Only that field is read; the tokens in the file are left alone.
func codexAccount(authPath string) string {
	b, err := os.ReadFile(authPath)
	if err != nil {
		return ""
	}
	var a struct {
		Tokens struct {
			AccountID string `json:"account_id"`
		} `json:"tokens"`
	}
	json.Unmarshal(b, &a)
	return a.Tokens.AccountID
}

// fetchCodexUsage runs `codex app-server` once. Stdin stays open until the answer
// arrives: app-server stops on end of input without answering pending requests.
// Closing stdin afterwards lets it exit by itself; on a timeout killTree ends it.
func fetchCodexUsage() (*Usage, error) {
	ctx, cancel := context.WithTimeout(context.Background(), codexTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, codexCmd[0], codexCmd[1:]...)
	hideWindow(cmd)
	killTree(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errors.New(msgCodexMissing)
		}
		return nil, errors.New("執行 codex 失敗: " + err.Error())
	}
	defer cmd.Wait()
	defer in.Close()
	io.WriteString(in, codexRLRequest)
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		var head struct {
			ID json.RawMessage `json:"id"`
		}
		if json.Unmarshal(sc.Bytes(), &head) == nil && string(head.ID) == "2" {
			in.Close()
			go io.Copy(io.Discard, out)
			return parseCodexRateLimits(sc.Bytes())
		}
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("Codex %d 秒沒有回應%s", int(codexTimeout.Seconds()), msgRetry)
	}
	return nil, errors.New("codex app-server 沒有回傳用量")
}

var codexFetch = fetchCodexUsage

// The command and its time limit; tests run a fake app-server instead.
var (
	codexCmd     = []string{"codex", "app-server"}
	codexTimeout = 60 * time.Second
)

// codexLive keeps the last live reading and the account it belongs to.
type codexLive struct {
	mu      sync.Mutex
	home    string
	last    *Usage
	account string
	loading bool
}

// get returns the reading when it belongs to the account signed in now. Otherwise
// it starts a refresh and says so, instead of showing the other account's numbers.
func (c *codexLive) get() *Usage {
	acct := codexAccount(filepath.Join(c.home, "auth.json"))
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.last != nil && c.account == acct {
		return c.last
	}
	if !c.loading {
		c.loading = true
		go c.refresh()
	}
	return &Usage{Loading: true}
}

// refresh reads the limits again. The reading is filed under the account in
// auth.json before the query, the same value get compares with, so an auth.json
// without account_id still settles. A switch during the query triggers another one.
// When the live query fails it shows the last reading in the session logs, which
// may belong to the other account, and says so.
func (c *codexLive) refresh() {
	acct := codexAccount(filepath.Join(c.home, "auth.json"))
	u, err := codexFetch()
	if err != nil {
		if u = codexUsage(filepath.Join(c.home, "sessions")); u != nil {
			u.Error = "即時查詢失敗，顯示 log 最後一筆（可能是另一個帳號）：" + err.Error()
		} else {
			u = &Usage{Error: err.Error(), UpdatedAt: time.Now().Unix()}
		}
	}
	c.mu.Lock()
	c.last, c.account, c.loading = u, acct, false
	c.mu.Unlock()
}

// poll refreshes now and every claudeUsageEvery, like the Claude reading.
func (c *codexLive) poll() {
	for {
		c.mu.Lock()
		busy := c.loading
		c.loading = true
		c.mu.Unlock()
		if !busy {
			c.refresh()
		}
		time.Sleep(claudeUsageEvery)
	}
}
