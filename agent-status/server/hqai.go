package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// hq-ai01 is the company model gateway. Its address is kept out of the repository, in <dir>\hq-ai01.txt.

// readHqai reads "url=" (the address that ends in /v1) from hq-ai01.txt; "" when it is not set.
func readHqai(dir string) string {
	data, err := os.ReadFile(filepath.Join(dir, "hq-ai01.txt"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\xef\xbb\xbf"), "\n") {
		key, val, _ := strings.Cut(line, "=")
		if strings.TrimSpace(key) != "url" {
			continue
		}
		val = strings.TrimRight(strings.TrimSpace(val), "/")
		if u, err := url.Parse(val); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" {
			return val
		}
	}
	return ""
}

// HqaiModel is one model of the gateway and its answer to one question.
type HqaiModel struct {
	ID         string `json:"id"`
	MaxInput   int64  `json:"max_input"` // 0 = the gateway does not say
	Alive      bool   `json:"alive"`
	Ms         int64  `json:"ms"`
	Reply      string `json:"reply"`
	Unfinished bool   `json:"unfinished"`  // it was still reasoning when the token limit ended the answer
	AnsweredBy string `json:"answered_by"` // set when the answer names another model
	Error      string `json:"error"`
}

// HqaiCheck is one round of questions. Error is set when the model list itself failed.
type HqaiCheck struct {
	At     int64       `json:"at"` // unix seconds
	Error  string      `json:"error"`
	Models []HqaiModel `json:"models"`
}

// checkHqai lists the models and asks each one the same short question, all at once.
func checkHqai(base string, timeout time.Duration) *HqaiCheck {
	models, err := listHqai(base, timeout)
	if err != nil {
		return &HqaiCheck{At: time.Now().Unix(), Error: err.Error(), Models: []HqaiModel{}}
	}
	var wg sync.WaitGroup
	for i := range models {
		wg.Add(1)
		go func(m *HqaiModel) {
			defer wg.Done()
			start := time.Now()
			err := askHqai(base, m, timeout)
			m.Ms = time.Since(start).Milliseconds()
			m.Alive = err == nil
			if err != nil {
				m.Error = err.Error()
			}
		}(&models[i])
	}
	wg.Wait()
	return &HqaiCheck{At: time.Now().Unix(), Models: models}
}

func listHqai(base string, timeout time.Duration) ([]HqaiModel, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "AgentStatus")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, tarsError(err, timeout)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return nil, tarsError(err, timeout)
	}
	if res.StatusCode != http.StatusOK {
		return nil, gatewayError(res.StatusCode, raw)
	}
	var v struct {
		Data []struct {
			ID       string `json:"id"`
			MaxInput int64  `json:"max_input_tokens"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &v) != nil || len(v.Data) == 0 {
		return nil, errors.New("回覆 HTTP 200，但沒有模型清單")
	}
	models := make([]HqaiModel, len(v.Data))
	for i, d := range v.Data {
		models[i] = HqaiModel{ID: d.ID, MaxInput: d.MaxInput}
	}
	return models, nil
}

// askHqai fills in the answer. A reasoning model can use up the token limit before its
// answer starts; the model did respond, so that counts as alive.
func askHqai(base string, m *HqaiModel, timeout time.Duration) error {
	status, raw, err := postQuestion(tarsConfig{URL: base + "/chat/completions", Model: m.ID}, timeout)
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return gatewayError(status, raw)
	}
	var v struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content   string `json:"content"`
				Reasoning string `json:"reasoning_content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &v) != nil || len(v.Choices) == 0 {
		return errors.New("回覆 HTTP 200，但沒有回答內容")
	}
	msg := v.Choices[0].Message
	m.Reply = strings.TrimSpace(msg.Content)
	m.Unfinished = m.Reply == "" && strings.TrimSpace(msg.Reasoning) != ""
	if m.Reply == "" && !m.Unfinished {
		return errors.New("回覆 HTTP 200，但沒有回答內容")
	}
	if v.Model != m.ID {
		m.AnsweredBy = v.Model
	}
	return nil
}

// gatewayError adds the first line of the gateway's own reason to the HTTP status.
func gatewayError(status int, raw []byte) error {
	var v struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	json.Unmarshal(raw, &v)
	reason, _, _ := strings.Cut(strings.TrimSpace(v.Error.Message), "\n")
	if reason == "" {
		return fmt.Errorf("閘道回覆 HTTP %d", status)
	}
	if r := []rune(reason); len(r) > 200 {
		reason = string(r[:200]) + "…"
	}
	return fmt.Errorf("閘道回覆 HTTP %d：%s", status, reason)
}

type hqaiReply struct {
	Configured bool       `json:"configured"`
	URL        string     `json:"url"`
	Last       *HqaiCheck `json:"last"` // nil = not checked since the board started
}

// hqaiBoard keeps the last round for the hq-ai01 tab.
type hqaiBoard struct {
	dir    string
	asking sync.Mutex // one round at a time
	mu     sync.Mutex
	last   *HqaiCheck
}

func (b *hqaiBoard) write(w http.ResponseWriter, base string) {
	b.mu.Lock()
	last := b.last
	b.mu.Unlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(hqaiReply{Configured: base != "", URL: base, Last: last})
}

func (b *hqaiBoard) status(w http.ResponseWriter, r *http.Request) {
	b.write(w, readHqai(b.dir))
}

func (b *hqaiBoard) check(w http.ResponseWriter, r *http.Request) {
	if !boardPost(w, r) {
		return
	}
	base := readHqai(b.dir)
	if base == "" {
		http.Error(w, "沒有設定 hq-ai01.txt", http.StatusNotFound)
		return
	}
	b.asking.Lock()
	defer b.asking.Unlock()
	last := checkHqai(base, tarsTimeout)
	b.mu.Lock()
	b.last = last
	b.mu.Unlock()
	b.write(w, base)
}
