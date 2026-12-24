package main

import (
	"bytes"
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

// TARS is the company LLM. Its address is kept out of the repository, in <dir>\tars.txt.
const tarsTimeout = 30 * time.Second

type tarsConfig struct{ URL, Model string }

// readTars reads "url=" (the chat completions address) and "model=" from tars.txt.
// It returns an empty config when the file or one of the two is missing.
func readTars(dir string) tarsConfig {
	data, err := os.ReadFile(filepath.Join(dir, "tars.txt"))
	if err != nil {
		return tarsConfig{}
	}
	var c tarsConfig
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\xef\xbb\xbf"), "\n") {
		key, val, _ := strings.Cut(line, "=")
		switch strings.TrimSpace(key) {
		case "url":
			c.URL = strings.TrimSpace(val)
		case "model":
			c.Model = strings.TrimSpace(val)
		}
	}
	u, err := url.Parse(c.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || c.Model == "" {
		return tarsConfig{}
	}
	return c
}

// TarsCheck is the result of one question to TARS.
type TarsCheck struct {
	Alive bool   `json:"alive"`
	At    int64  `json:"at"` // unix seconds
	Ms    int64  `json:"ms"`
	Reply string `json:"reply"`
	Error string `json:"error"`
}

// checkTars asks one short question. Only a real answer counts as alive: the gateway
// answers on its own while the model behind it is down.
func checkTars(c tarsConfig, timeout time.Duration) *TarsCheck {
	start := time.Now()
	reply, err := askTars(c, timeout)
	r := &TarsCheck{Alive: err == nil, At: time.Now().Unix(), Ms: time.Since(start).Milliseconds(), Reply: reply}
	if err != nil {
		r.Error = err.Error()
	}
	return r
}

// postQuestion sends the short question and returns the HTTP status and the body.
func postQuestion(c tarsConfig, timeout time.Duration) (int, []byte, error) {
	body, _ := json.Marshal(map[string]any{
		"model":      c.Model,
		"messages":   []map[string]string{{"role": "user", "content": "請只回答這五個字：我還活著。"}},
		"stream":     false,
		"max_tokens": 32,
	})
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer EMPTY")
	req.Header.Set("User-Agent", "AgentStatus")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, tarsError(err, timeout)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return 0, nil, tarsError(err, timeout)
	}
	return res.StatusCode, raw, nil
}

func askTars(c tarsConfig, timeout time.Duration) (string, error) {
	status, raw, err := postQuestion(c, timeout)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("閘道回覆 HTTP %d", status)
	}
	var v struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &v) != nil || len(v.Choices) == 0 || strings.TrimSpace(v.Choices[0].Message.Content) == "" {
		return "", errors.New("回覆 HTTP 200，但沒有回答內容")
	}
	return strings.TrimSpace(v.Choices[0].Message.Content), nil
}

func tarsError(err error, timeout time.Duration) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%d 秒內沒有回應", int(timeout.Seconds()))
	}
	return fmt.Errorf("連不到: %w", err)
}

type tarsReply struct {
	Configured bool       `json:"configured"`
	URL        string     `json:"url"`
	Model      string     `json:"model"`
	Last       *TarsCheck `json:"last"` // nil = not checked since the board started
}

// tarsBoard keeps the last check for the Tars tab.
type tarsBoard struct {
	dir    string
	asking sync.Mutex // one question at a time
	mu     sync.Mutex
	last   *TarsCheck
}

func (b *tarsBoard) write(w http.ResponseWriter, c tarsConfig) {
	b.mu.Lock()
	last := b.last
	b.mu.Unlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(tarsReply{Configured: c != tarsConfig{}, URL: c.URL, Model: c.Model, Last: last})
}

func (b *tarsBoard) status(w http.ResponseWriter, r *http.Request) {
	b.write(w, readTars(b.dir))
}

func (b *tarsBoard) check(w http.ResponseWriter, r *http.Request) {
	if !boardPost(w, r) {
		return
	}
	c := readTars(b.dir)
	if c == (tarsConfig{}) {
		http.Error(w, "沒有設定 tars.txt", http.StatusNotFound)
		return
	}
	b.asking.Lock()
	defer b.asking.Unlock()
	last := checkTars(c, tarsTimeout)
	b.mu.Lock()
	b.last = last
	b.mu.Unlock()
	b.write(w, c)
}
