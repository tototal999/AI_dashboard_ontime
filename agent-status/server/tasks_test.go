package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const tasksJSON = `[
{"path":"\\","name":"Ok","task_state":"Ready","last_run":1796000000,"result":0,"next_run":1796100000,"action":"python a.py","description":"每日"},
{"path":"\\","name":"Never","task_state":"Ready","last_run":0,"result":267011,"next_run":0,"action":"agy update","description":""},
{"path":"\\Claude\\","name":"Bad","task_state":"Ready","last_run":1796000000,"result":2,"next_run":0,"action":"x","description":""},
{"path":"\\","name":"Neg","task_state":"Ready","last_run":1796000000,"result":-2147024894,"next_run":0,"action":"x","description":""},
{"path":"\\","name":"Run","task_state":"Running","last_run":1796000000,"result":267009,"next_run":0,"action":"x","description":""},
{"path":"\\","name":"Off","task_state":"Disabled","last_run":1796000000,"result":1,"next_run":0,"action":"x","description":""},
{"path":"\\Microsoft\\Windows\\","name":"Sys","task_state":"Ready","last_run":0,"result":0,"next_run":0,"action":"x","description":""}
]`

func TestParseTasks(t *testing.T) {
	got, err := parseTasks([]byte(tasksJSON))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(got) != 6 {
		t.Fatalf("got %d tasks, want 6 (Microsoft folder dropped)", len(got))
	}
	want := []struct{ name, state, result string }{
		{"Ok", "waiting", "成功"},
		{"Never", "waiting", "從未執行"},
		{"Bad", "blocked", "失敗（0x2）"},
		{"Neg", "blocked", "失敗（0x80070002）"},
		{"Run", "running", "執行中"},
		{"Off", "stale", "失敗（0x1）"},
	}
	for i, w := range want {
		g := got[i]
		if g.Name != w.name || g.State != w.state || g.ResultText != w.result {
			t.Errorf("task %d = %s/%s/%s, want %s/%s/%s", i, g.Name, g.State, g.ResultText, w.name, w.state, w.result)
		}
	}
	if got[0].ID != `\Ok` || got[2].ID != `\Claude\Bad` {
		t.Errorf("ids = %q, %q", got[0].ID, got[2].ID)
	}
	if empty, err := parseTasks([]byte("[]")); err != nil || len(empty) != 0 {
		t.Errorf("empty list: %v %v", empty, err)
	}
	if _, err := parseTasks([]byte("not json")); err == nil {
		t.Error("bad output: want error")
	}
}

// fakePS stands in for powershell: it returns the list and records Start-ScheduledTask calls.
type fakePS struct{ started []string }

func (f *fakePS) run(ctx context.Context, script string, env ...string) ([]byte, error) {
	if strings.Contains(script, "Start-ScheduledTask") {
		f.started = append(f.started, strings.Join(env, "|"))
		return nil, nil
	}
	return []byte(tasksJSON), nil
}

func TestTasksRunHandler(t *testing.T) {
	f := &fakePS{}
	tl := &taskList{ps: f.run}
	h := tasksRunHandler(tl)
	req := func(method, origin, ctype, body string) int {
		r := httptest.NewRequest(method, "/api/tasks/run", strings.NewReader(body))
		r.Host = "127.0.0.1:47100"
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if ctype != "" {
			r.Header.Set("Content-Type", ctype)
		}
		w := httptest.NewRecorder()
		h(w, r)
		return w.Code
	}
	const good = "http://127.0.0.1:47100"
	cases := []struct {
		name, method, origin, ctype, body string
		want                              int
	}{
		{"GET", "GET", good, "application/json", `{"id":"\\Ok"}`, http.StatusMethodNotAllowed},
		{"no origin", "POST", "", "application/json", `{"id":"\\Ok"}`, http.StatusForbidden},
		{"other site", "POST", "https://evil.example", "application/json", `{"id":"\\Ok"}`, http.StatusForbidden},
		{"sandboxed doc page", "POST", "null", "application/json", `{"id":"\\Ok"}`, http.StatusForbidden},
		{"text/plain", "POST", good, "text/plain", `{"id":"\\Ok"}`, http.StatusUnsupportedMediaType},
		{"bad json", "POST", good, "application/json", `{`, http.StatusBadRequest},
		{"unknown task", "POST", good, "application/json", `{"id":"\\Nope"}`, http.StatusNotFound},
		{"Microsoft task", "POST", good, "application/json", `{"id":"\\Microsoft\\Windows\\Sys"}`, http.StatusNotFound},
	}
	for _, c := range cases {
		if got := req(c.method, c.origin, c.ctype, c.body); got != c.want {
			t.Errorf("%s: status %d, want %d", c.name, got, c.want)
		}
	}
	if len(f.started) != 0 {
		t.Fatalf("rejected requests started tasks: %v", f.started)
	}
	if got := req("POST", "http://localhost:47100", "application/json", `{"id":"\\Claude\\Bad"}`); got != http.StatusNoContent {
		t.Fatalf("valid run: status %d, want 204", got)
	}
	if len(f.started) != 1 || f.started[0] != `AS_TASK_PATH=\Claude\|AS_TASK_NAME=Bad` {
		t.Errorf("started = %v", f.started)
	}
}

func TestTaskListCache(t *testing.T) {
	calls := 0
	tl := &taskList{ps: func(ctx context.Context, script string, env ...string) ([]byte, error) {
		calls++
		if calls == 3 {
			return nil, errors.New("boom")
		}
		return []byte(tasksJSON), nil
	}}
	now := time.Unix(1796000000, 0)
	tl.get(now)
	tl.get(now.Add(5 * time.Second))
	if calls != 1 {
		t.Errorf("within 10 s: %d calls, want 1", calls)
	}
	tl.get(now.Add(11 * time.Second))
	if calls != 2 {
		t.Errorf("after 10 s: %d calls, want 2", calls)
	}
	r := tl.get(now.Add(22 * time.Second))
	if r.Error == "" || len(r.Tasks) != 6 {
		t.Errorf("failed read: want old list plus error, got %d tasks, error %q", len(r.Tasks), r.Error)
	}
}
