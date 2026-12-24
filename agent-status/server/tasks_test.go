package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
	// 0x40010004 (DBG_TERMINATE_PROCESS): the program was closed from outside, e.g. at log off. Not a failure.
	killed, _ := parseTasks([]byte(`[{"path":"\\","name":"K","task_state":"Ready","result":1073807364}]`))
	if len(killed) != 1 || killed[0].State != "waiting" || killed[0].ResultText != "被終止（0x40010004）" {
		t.Errorf("killed = %+v", killed)
	}
}

// Only tasks created by, or run as, the board's own Windows account are listed.
func TestTaskOwner(t *testing.T) {
	const owners = `[
{"path":"\\","name":"MadeByMe","task_state":"Ready","author":"corp\\USER01","user":"SYSTEM"},
{"path":"\\","name":"RunAsMe","task_state":"Ready","author":"","user":"user01"},
{"path":"\\","name":"RunAsMeFull","task_state":"Ready","author":"","user":"CORP\\user01"},
{"path":"\\","name":"Adobe","task_state":"Ready","author":"Adobe Systems Incorporated","user":""},
{"path":"\\","name":"Edge","task_state":"Ready","author":"","user":"SYSTEM"},
{"path":"\\Google\\","name":"Helper","task_state":"Ready","author":"PC-LOCAL-01\\user","user":"S-1-5-21-1-1001"},
{"path":"\\","name":"Other","task_state":"Ready","author":"ExplorerShellUnelevated","user":"otheradmin"}
]`
	tl := &taskList{ps: func(ctx context.Context, script string, env ...string) ([]byte, error) { return []byte(owners), nil },
		domain: "CORP", user: "user01"}
	var names []string
	for _, task := range tl.get(time.Now()).Tasks {
		names = append(names, task.Name)
	}
	if strings.Join(names, ",") != "MadeByMe,RunAsMe,RunAsMeFull" {
		t.Errorf("listed = %v", names)
	}
}

// fakePS stands in for powershell: it returns the list and records Start-ScheduledTask calls.
type fakePS struct{ started, listed []string }

func (f *fakePS) run(ctx context.Context, script string, env ...string) ([]byte, error) {
	if strings.Contains(script, "Start-ScheduledTask") || strings.Contains(script, ".Run(") {
		f.started = append(f.started, strings.Join(env, "|"))
		return nil, nil
	}
	f.listed = append(f.listed, strings.Join(env, "|"))
	return []byte(tasksJSON), nil
}

func TestTasksRunHandler(t *testing.T) {
	f := &fakePS{}
	h := tasksRunHandler(&taskLists{dir: t.TempDir(), ps: f.run})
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

// remote-tasks.txt lists other computers, one "label=host" per line.
func TestRemoteTasks(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "remote-tasks.txt"),
		"# comment\nV:=PC-REMOTE-01\nbad=host;calc\nnoequals\nV:=dup\n W: = srv2.corp \n")
	hosts := readTaskHosts(dir)
	if len(hosts) != 2 || hosts[0] != (TaskHost{Label: "V:", Host: "PC-REMOTE-01"}) || hosts[1] != (TaskHost{Label: "W:", Host: "srv2.corp"}) {
		t.Fatalf("hosts = %+v", hosts)
	}
	if got := readTaskHosts(t.TempDir()); len(got) != 0 {
		t.Errorf("no file: hosts = %+v", got)
	}

	f := &fakePS{}
	ls := &taskLists{dir: dir, ps: f.run}
	get := func(url string) (int, string) {
		w := httptest.NewRecorder()
		tasksHandler(ls)(w, httptest.NewRequest("GET", url, nil))
		return w.Code, w.Body.String()
	}
	if code, _ := get("/api/tasks?host=V:"); code != http.StatusOK {
		t.Fatalf("remote list: status %d", code)
	}
	if len(f.listed) != 1 || f.listed[0] != "AS_HOST=PC-REMOTE-01" {
		t.Errorf("remote list env = %v", f.listed)
	}
	if code, _ := get("/api/tasks"); code != http.StatusOK || len(f.listed) != 2 || f.listed[1] != "" {
		t.Errorf("local list: status %d, env %v", code, f.listed)
	}
	if code, _ := get("/api/tasks?host=X:"); code != http.StatusNotFound {
		t.Errorf("unknown host: status %d, want 404", code)
	}

	// The hosts reply adds each computer's IPv4 address; "" when the name does not resolve.
	lookup := lookupIPv4
	defer func() { lookupIPv4 = lookup }()
	lookupIPv4 = func(host string) string {
		if host == "PC-REMOTE-01" {
			return "10.1.2.3"
		}
		return ""
	}
	w := httptest.NewRecorder()
	tasksHostsHandler(ls)(w, httptest.NewRequest("GET", "/api/tasks/hosts", nil))
	if body := strings.TrimSpace(w.Body.String()); body != `[{"label":"V:","host":"PC-REMOTE-01","ip":"10.1.2.3"},{"label":"W:","host":"srv2.corp","ip":""}]` {
		t.Errorf("hosts reply = %s", body)
	}

	run := func(body string) int {
		r := httptest.NewRequest("POST", "/api/tasks/run", strings.NewReader(body))
		r.Header.Set("Origin", "http://127.0.0.1:47100")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		tasksRunHandler(ls)(w, r)
		return w.Code
	}
	if code := run(`{"id":"\\Claude\\Bad","host":"X:"}`); code != http.StatusNotFound {
		t.Errorf("run on unknown host: status %d, want 404", code)
	}
	if code := run(`{"id":"\\Claude\\Bad","host":"V:"}`); code != http.StatusNoContent {
		t.Fatalf("remote run: status %d, want 204", code)
	}
	if len(f.started) != 1 || f.started[0] != `AS_HOST=PC-REMOTE-01|AS_TASK_PATH=\Claude\|AS_TASK_NAME=Bad` {
		t.Errorf("started = %v", f.started)
	}
}
