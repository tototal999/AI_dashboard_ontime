package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func writeHqai(t *testing.T, text string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "hq-ai01.txt"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// fakeGateway answers each model in its own way, like the real gateway did on 2026-12-24.
func fakeGateway(t *testing.T, calls *atomic.Int64) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Path == "/v1/models" {
			io.WriteString(w, `{"data":[{"id":"good","max_input_tokens":262144},{"id":"thinks"},{"id":"down"},{"id":"alias"},{"id":"empty"}]}`)
			return
		}
		var b struct{ Model string }
		json.NewDecoder(r.Body).Decode(&b)
		switch b.Model {
		case "good":
			io.WriteString(w, `{"model":"good","choices":[{"message":{"content":"我還活著"}}]}`)
		case "thinks":
			io.WriteString(w, `{"model":"thinks","choices":[{"finish_reason":"length","message":{"content":"","reasoning_content":"The user asks"}}]}`)
		case "down":
			w.WriteHeader(500)
			io.WriteString(w, `{"error":{"message":"OpenAIException - Connection error.\n\nLiteLLM: no fallback"}}`)
		case "alias":
			io.WriteString(w, `{"model":"Other/Model","choices":[{"message":{"content":"ok"}}]}`)
		default:
			io.WriteString(w, `{"model":"empty","choices":[{"message":{"content":""}}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestReadHqai(t *testing.T) {
	qaEq(t, "url, trailing slash cut", "http://h:4000/v1", readHqai(writeHqai(t, "\xef\xbb\xbf# note\r\nurl = http://h:4000/v1/\r\n")))
	qaEq(t, "no file", "", readHqai(t.TempDir()))
	qaEq(t, "not http", "", readHqai(writeHqai(t, "url=file:///c:/x")))
}

func TestCheckHqai(t *testing.T) {
	var calls atomic.Int64
	srv := fakeGateway(t, &calls)
	got := checkHqai(srv.URL+"/v1", 5*time.Second)
	qaEq(t, "list error", "", got.Error)
	qaEq(t, "model count", 5, len(got.Models))
	if len(got.Models) != 5 {
		return
	}
	names := ""
	for _, m := range got.Models {
		names += m.ID + " "
	}
	qaEq(t, "gateway order is kept", "good thinks down alias empty ", names)
	good, thinks, down, alias, empty := got.Models[0], got.Models[1], got.Models[2], got.Models[3], got.Models[4]
	qaEq(t, "good", "true 我還活著", boolText(good.Alive)+" "+good.Reply)
	qaEq(t, "good: max input", int64(262144), good.MaxInput)
	qaEq(t, "good: same model is not repeated", "", good.AnsweredBy)
	qaEq(t, "reasoning only counts as alive", true, thinks.Alive)
	qaEq(t, "reasoning only is marked", true, thinks.Unfinished)
	qaEq(t, "HTTP 500: alive", false, down.Alive)
	qaEq(t, "HTTP 500: first line of the reason", "閘道回覆 HTTP 500：OpenAIException - Connection error.", down.Error)
	qaEq(t, "other model answered", "Other/Model", alias.AnsweredBy)
	qaEq(t, "empty answer: alive", false, empty.Alive)

	bad := httptest.NewServer(http.NotFoundHandler())
	defer bad.Close()
	got = checkHqai(bad.URL, time.Second)
	qaEq(t, "list fails: error", true, strings.Contains(got.Error, "HTTP 404"))
	qaEq(t, "list fails: no models", 0, len(got.Models))
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func TestHqaiHandlers(t *testing.T) {
	var calls atomic.Int64
	srv := fakeGateway(t, &calls)
	b := &hqaiBoard{dir: writeHqai(t, "url="+srv.URL+"/v1")}
	do := func(h http.HandlerFunc, method, origin string) (int, hqaiReply) {
		r := httptest.NewRequest(method, "/api/hq-ai01", strings.NewReader("{}"))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h(w, r)
		var v hqaiReply
		json.Unmarshal(w.Body.Bytes(), &v)
		return w.Code, v
	}
	const good = "http://127.0.0.1:47100"
	_, v := do(b.status, "GET", "")
	qaEq(t, "status before a check", true, v.Configured && v.Last == nil)
	code, _ := do(b.check, "GET", good)
	qaEq(t, "check by GET", http.StatusMethodNotAllowed, code)
	code, _ = do(b.check, "POST", "https://evil.example")
	qaEq(t, "check from other site", http.StatusForbidden, code)
	qaEq(t, "refused checks ask nothing", int64(0), calls.Load())
	code, v = do(b.check, "POST", good)
	qaEq(t, "check", http.StatusOK, code)
	qaEq(t, "check: models", true, v.Last != nil && len(v.Last.Models) == 5)
	_, v = do(b.status, "GET", "")
	qaEq(t, "status keeps the last check", true, v.Last != nil && len(v.Last.Models) == 5)
	code, _ = do((&hqaiBoard{dir: t.TempDir()}).check, "POST", good)
	qaEq(t, "check without hq-ai01.txt", http.StatusNotFound, code)
}
