package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeTars(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tars.txt"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func qaEq(t *testing.T, name string, want, got any) {
	t.Helper()
	status := "PASS"
	if want != got {
		status = "FAIL"
		t.Fail()
	}
	t.Logf("QA_RESULT|STATUS:%s|%s|EXPECTED:%v|ACTUAL:%v", status, name, want, got)
}

func TestReadTars(t *testing.T) {
	c := readTars(writeTars(t, "\xef\xbb\xbf# note\r\nurl = http://h:8000/v1/chat/completions\r\nmodel=m-1\r\n"))
	qaEq(t, "url", "http://h:8000/v1/chat/completions", c.URL)
	qaEq(t, "model", "m-1", c.Model)
	qaEq(t, "no file", tarsConfig{}, readTars(t.TempDir()))
	qaEq(t, "not http", tarsConfig{}, readTars(writeTars(t, "url=file:///c:/x\nmodel=m")))
	qaEq(t, "no model", tarsConfig{}, readTars(writeTars(t, "url=http://h/")))
}

func TestCheckTars(t *testing.T) {
	const ok = `{"choices":[{"message":{"content":" 我還活著 "}}]}`
	cases := []struct {
		name  string
		code  int
		body  string
		alive bool
		text  string // part of reply or error
	}{
		{"answers", 200, ok, true, "我還活著"},
		{"gateway up, model down", 502, "<html>502 Bad Gateway</html>", false, "HTTP 502"},
		{"200 without an answer", 200, `{"choices":[]}`, false, "沒有回答"},
		{"200 with empty answer", 200, `{"choices":[{"message":{"content":""}}]}`, false, "沒有回答"},
		{"200 but html", 200, "<html>login</html>", false, "沒有回答"},
	}
	for _, c := range cases {
		var agent, method, model string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var b struct{ Model string }
			raw, _ := io.ReadAll(r.Body)
			json.Unmarshal(raw, &b)
			agent, method, model = r.UserAgent(), r.Method, b.Model
			w.WriteHeader(c.code)
			io.WriteString(w, c.body)
		}))
		got := checkTars(tarsConfig{URL: srv.URL, Model: "m-1"}, time.Second)
		srv.Close()
		qaEq(t, c.name+": alive", c.alive, got.Alive)
		qaEq(t, c.name+": text", true, strings.Contains(got.Reply+got.Error, c.text))
		qaEq(t, c.name+": request", "POST AgentStatus m-1", method+" "+agent+" "+model)
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	got := checkTars(tarsConfig{URL: url, Model: "m"}, time.Second)
	qaEq(t, "host down: alive", false, got.Alive)
	qaEq(t, "host down: text", true, strings.Contains(got.Error, "連不到"))

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer slow.Close()
	got = checkTars(tarsConfig{URL: slow.URL, Model: "m"}, 50*time.Millisecond)
	qaEq(t, "timeout: alive", false, got.Alive)
	qaEq(t, "timeout: text", true, strings.Contains(got.Error, "沒有回應"))
}

func TestTarsHandlers(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		io.WriteString(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer srv.Close()
	b := &tarsBoard{dir: writeTars(t, "url="+srv.URL+"\nmodel=m")}
	do := func(h http.HandlerFunc, method, origin, ctype string) (int, tarsReply) {
		r := httptest.NewRequest(method, "/api/tars", strings.NewReader("{}"))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", ctype)
		w := httptest.NewRecorder()
		h(w, r)
		var v tarsReply
		json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v
	}
	const good, js = "http://127.0.0.1:47100", "application/json"
	_, v := do(b.status, "GET", "", "")
	qaEq(t, "status before a check: configured", true, v.Configured)
	qaEq(t, "status before a check: no result", true, v.Last == nil)
	code, _ := do(b.check, "GET", good, js)
	qaEq(t, "check by GET", http.StatusMethodNotAllowed, code)
	code, _ = do(b.check, "POST", "https://evil.example", js)
	qaEq(t, "check from other site", http.StatusForbidden, code)
	code, _ = do(b.check, "POST", good, "text/plain")
	qaEq(t, "check as text/plain", http.StatusUnsupportedMediaType, code)
	qaEq(t, "refused checks ask nothing", 0, calls)
	code, v = do(b.check, "POST", good, js)
	qaEq(t, "check", http.StatusOK, code)
	qaEq(t, "check: alive", true, v.Last != nil && v.Last.Alive)
	_, v = do(b.status, "GET", "", "")
	qaEq(t, "status keeps the last check", true, v.Last != nil && v.Last.Alive)
	code, _ = do((&tarsBoard{dir: t.TempDir()}).check, "POST", good, js)
	qaEq(t, "check without tars.txt", http.StatusNotFound, code)
}
