package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeStatus(t *testing.T, dir, name, body string, age time.Duration, now time.Time) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	mt := now.Add(-age)
	if err := os.Chtimes(p, mt, mt); err != nil {
		t.Fatal(err)
	}
}

func TestReadSessions(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 14, 20, 0, 0, 0, time.Local)
	writeStatus(t, dir, "a.json", `{"tool":"claude","session_id":"a","state":"running","cwd":"/專案/甲","goal":"加金額檢核","steps":[{"content":"讀程式","status":"completed"},{"content":"改寫","status":"in_progress"}]}`, 1*time.Minute, now)
	writeStatus(t, dir, "b.json", `{"tool":"codex","session_id":"b","state":"blocked","title":"用中文狠狠吐槽我","next_action":"核准 shell"}`, 5*time.Minute, now)
	writeStatus(t, dir, "c.json", `{"tool":"claude","session_id":"c","state":"waiting"}`, 2*time.Minute, now)
	writeStatus(t, dir, "d.json", `{"tool":"claude","session_id":"d","state":"running"}`, 45*time.Minute, now)
	writeStatus(t, dir, "e.json", `{"tool":"claude","session_id":"e","state":"waiting"}`, 13*time.Hour, now)
	writeStatus(t, dir, "f.json", `{"tool":"claude","session_id":"f","sta`, 1*time.Minute, now)
	writeStatus(t, dir, "g.json.123.tmp", `{"tool":"claude","session_id":"g","state":"blocked"}`, 1*time.Minute, now)
	writeStatus(t, dir, "h.json", `{"tool":"codex","session_id":"h","state":"blocked"}`, 1*time.Minute, now)
	// i: yesterday 23:59, hidden. j: today 00:00 exactly, shown. e: today 07:00, shown.
	writeStatus(t, dir, "i.json", `{"tool":"claude","session_id":"i","state":"waiting"}`, 20*time.Hour+time.Minute, now)
	writeStatus(t, dir, "j.json", `{"tool":"claude","session_id":"j","state":"waiting"}`, 20*time.Hour, now)

	got := readSessions(dir, now)

	wantIDs := []string{"h", "b", "c", "e", "j", "a", "d"}
	wantStates := []string{"blocked", "blocked", "waiting", "waiting", "waiting", "running", "stale"}
	if len(got) != len(wantIDs) {
		t.Fatalf("count: expected %d, actual %d (%+v)", len(wantIDs), len(got), got)
	}
	for i := range wantIDs {
		if got[i].SessionID != wantIDs[i] || got[i].State != wantStates[i] {
			t.Errorf("row %d: expected %s/%s, actual %s/%s", i, wantIDs[i], wantStates[i], got[i].SessionID, got[i].State)
		}
	}
	if got[5].Cwd != "/專案/甲" {
		t.Errorf("utf-8 cwd: expected /專案/甲, actual %q", got[5].Cwd)
	}
	if got[1].Title != "用中文狠狠吐槽我" || got[1].NextAction != "核准 shell" {
		t.Errorf("title/next_action: actual %q %q", got[1].Title, got[1].NextAction)
	}
	if got[5].Goal != "加金額檢核" || len(got[5].Steps) != 2 || got[5].Steps[1].Status != "in_progress" {
		t.Errorf("goal/steps: actual %q %+v", got[5].Goal, got[5].Steps)
	}
}

func TestCodexTitles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "session_index.jsonl")
	body := "{\"id\":\"t1\",\"thread_name\":\"舊標題\"}\r\n{\"id\":\"t2\",\"thread_name\":\"別的\"}\r\nnot json\r\n{\"id\":\"t1\",\"thread_name\":\"用中文狠狠吐槽我\"}\r\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	got := codexTitles(p)
	if got["t1"] != "用中文狠狠吐槽我" || got["t2"] != "別的" || len(got) != 2 {
		t.Errorf("titles: actual %v", got)
	}
	if len(codexTitles(filepath.Join(t.TempDir(), "nope"))) != 0 {
		t.Error("missing file: expected empty map")
	}
}

func TestAgyTitle(t *testing.T) {
	dir := t.TempDir()
	body := `title:"自動開立PR-2.Form3計算邏輯"  last_user_view_time:{seconds:1797304888  nanos:70000000}  pinned:true`
	if err := os.WriteFile(filepath.Join(dir, "a1.pbtxt"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a2.pbtxt"), []byte(`title:"say \"hi\""`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := agyTitle(dir, "a1"); got != "自動開立PR-2.Form3計算邏輯" {
		t.Errorf("a1: actual %q", got)
	}
	if got := agyTitle(dir, "a2"); got != `say "hi"` {
		t.Errorf("a2: actual %q", got)
	}
	if got := agyTitle(dir, "nope"); got != "" {
		t.Errorf("missing: actual %q", got)
	}
}

func TestReadmeGoal(t *testing.T) {
	cases := []struct{ name, body, want string }{
		{"skip heading/image/code", "\xef\xbb\xbf# lang_analy\r\n\r\n![logo](a.png)\r\n```text\r\ncode line\r\n```\r\n使用者用**自然語言**描述想看的資訊，助手找出報表。第二句不要。\r\n", "使用者用自然語言描述想看的資訊，助手找出報表。"},
		{"skip list and table", "# T\n- item\n| a | b |\n<p>x</p>\n> quote\nPlain `code` goal\n", "Plain code goal"},
		{"only headings", "# T\n## U\n", ""},
	}
	for _, c := range cases {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(c.body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := readmeGoal(dir); got != c.want {
			t.Errorf("%s: expected %q, actual %q", c.name, c.want, got)
		}
	}
	long := t.TempDir()
	os.WriteFile(filepath.Join(long, "README.md"), []byte(strings.Repeat("字", 130)), 0o644)
	if got := []rune(readmeGoal(long)); len(got) != 121 || got[120] != '…' {
		t.Errorf("long: actual %d runes", len(got))
	}
	if readmeGoal(t.TempDir()) != "" {
		t.Error("missing README: expected empty")
	}
}

func mustWrite(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAgentDocs(t *testing.T) {
	proj := t.TempDir()
	mustWrite(t, filepath.Join(proj, "docs", "dev", "開工順序.md"), "plan")
	mustWrite(t, filepath.Join(proj, "docs", "dev", "開工順序.html"), "<p>plan</p>")
	mustWrite(t, filepath.Join(proj, "todo.md"), "todo")
	mustWrite(t, filepath.Join(proj, ".agent-docs"), "\xef\xbb\xbf# 註解\r\n開發計畫=docs\\dev\\開工順序.md\r\n開發步驟 = todo.md\r\n沒有等號\r\n逃出=..\\secret.md\r\n缺檔=none.md\r\n")
	got := agentDocs(Session{SessionID: "s 1", Cwd: proj})
	want := []Doc{
		{Label: "開發計畫", Path: filepath.Join("docs", "dev", "開工順序.html"), URL: "/doc/s%201/docs/dev/%E9%96%8B%E5%B7%A5%E9%A0%86%E5%BA%8F.html"},
		{Label: "開發步驟", Path: "todo.md", URL: "/doc/s%201/todo.md"},
		{Label: "缺檔", Path: "none.md"},
	}
	if len(got) != len(want) {
		t.Fatalf("count: expected %d, actual %d (%+v)", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("doc %d: expected %+v, actual %+v", i, want[i], got[i])
		}
	}
	if agentDocs(Session{Cwd: t.TempDir()}) != nil {
		t.Error("no .agent-docs: expected nil")
	}
}

func TestProjectDocs(t *testing.T) {
	proj := t.TempDir()
	old := time.Now().Add(-time.Hour)
	mustWrite(t, filepath.Join(proj, "README.md"), "# root readme")
	mustWrite(t, filepath.Join(proj, "sub", "readme.md"), "deeper readme, loses")
	mustWrite(t, filepath.Join(proj, "plan.md"), "root plan")
	mustWrite(t, filepath.Join(proj, "plan.html"), "root plan html")
	mustWrite(t, filepath.Join(proj, "sub", "plan.md"), "deeper plan, loses")
	mustWrite(t, filepath.Join(proj, "docs", "index.html"), "入口")
	mustWrite(t, filepath.Join(proj, ".archify", "v1", "app-architecture-v1.html"), "old arch")
	os.Chtimes(filepath.Join(proj, ".archify", "v1", "app-architecture-v1.html"), old, old)
	mustWrite(t, filepath.Join(proj, ".archify", "v2", "app-architecture-v2.html"), "new arch")
	mustWrite(t, filepath.Join(proj, "docs", "使用者流程.html"), "flow")
	mustWrite(t, filepath.Join(proj, "docs", "使用者流程.old.html"), "skip .old")
	mustWrite(t, filepath.Join(proj, "docs", "使用者流程.md"), "md is not a diagram")
	mustWrite(t, filepath.Join(proj, "sql", "flow-REVIEW.html"), "skip review")
	mustWrite(t, filepath.Join(proj, "node_modules", "x", "流程.html"), "skip dir")
	mustWrite(t, filepath.Join(proj, "a", "b", "c", "d", "流程.html"), "too deep")
	mustWrite(t, filepath.Join(proj, "docs", "my.md"), "manual step")
	mustWrite(t, filepath.Join(proj, ".agent-docs"), "開發步驟=docs\\my.md\n測試報告=docs\\none.html\n")
	// 最近修改: newest 3 .html not already listed; bak\ and *review* are skipped everywhere.
	for i, name := range []string{"需求討論.html", filepath.Join("docs", "x1.html"), "x2.html", "x3.html"} {
		mustWrite(t, filepath.Join(proj, name), "recent")
		// x2, x3 are older than plan.html, which must not show again as its plan.md's html.
		at := time.Now().Add([]time.Duration{10, 9, -120, -121}[i] * time.Minute)
		os.Chtimes(filepath.Join(proj, name), at, at)
	}
	future := time.Now().Add(time.Hour)
	for _, name := range []string{filepath.Join("bak", "docs", "流程.html"), filepath.Join("docs", "使用者流程_REVIEW.html")} {
		mustWrite(t, filepath.Join(proj, name), "skip")
		os.Chtimes(filepath.Join(proj, name), future, future)
	}

	got := projectDocs(Session{SessionID: "s1", Cwd: proj}, "", nil)
	type row struct{ label, group, path string }
	want := []row{
		{"README", "文件", "README.md"},
		{"開發計畫", "文件", "plan.html"},
		{"開發步驟", "文件", filepath.Join("docs", "my.md")},
		{"文件入口", "文件", filepath.Join("docs", "index.html")},
		{"架構圖", "圖", filepath.Join(".archify", "v2", "app-architecture-v2.html")},
		{"架構圖", "圖", filepath.Join(".archify", "v1", "app-architecture-v1.html")},
		{"流程圖", "圖", filepath.Join("docs", "使用者流程.html")},
		{"資料模型", "圖", ""},
		{"最近修改", "其他", "需求討論.html"},
		{"最近修改", "其他", filepath.Join("docs", "x1.html")},
		{"最近修改", "其他", "x2.html"},
		{"測試報告", "其他", filepath.Join("docs", "none.html")},
	}
	if len(got) != len(want) {
		t.Fatalf("count: expected %d, actual %d (%+v)", len(want), len(got), got)
	}
	for i, w := range want {
		g := got[i]
		if g.Label != w.label || g.Group != w.group || g.Path != w.path {
			t.Errorf("row %d: expected %+v, actual %s/%s/%s", i, w, g.Label, g.Group, g.Path)
		}
		if (g.URL != "") != (w.path != "" && w.label != "測試報告") {
			t.Errorf("row %d: url %q", i, g.URL)
		}
	}

	// A folder listed in noAuto (or under it) gets only its .agent-docs entries.
	got = projectDocs(Session{SessionID: "s1", Cwd: filepath.Join(proj, "docs")}, "", []string{proj})
	if len(got) != 0 {
		t.Errorf("noAuto subfolder: expected 0 docs, actual %+v", got)
	}
	got = projectDocs(Session{SessionID: "s1", Cwd: proj}, "", []string{proj})
	if len(got) != 2 || got[0].Group != "其他" {
		t.Errorf("noAuto: expected 2 manual docs in 其他, actual %+v", got)
	}

	// Only the home folder itself is skipped: a project under home is still searched.
	home := filepath.Dir(proj)
	got = projectDocs(Session{SessionID: "s1", Cwd: proj}, home, nil)
	if len(got) != len(want) {
		t.Errorf("project under home: expected %d docs, actual %d", len(want), len(got))
	}
	got = projectDocs(Session{SessionID: "s1", Cwd: home}, home, nil)
	if len(got) != 0 {
		t.Errorf("home itself: expected 0 docs, actual %+v", got)
	}
}

func TestDocHandler(t *testing.T) {
	statusDir, proj := t.TempDir(), t.TempDir()
	mustWrite(t, filepath.Join(proj, "docs", "計畫.html"), "<p>計畫</p>")
	mustWrite(t, filepath.Join(proj, "app.exe"), "MZ")
	mustWrite(t, filepath.Join(proj, "docs", "index.html"), "<p>入口</p>")
	mustWrite(t, filepath.Join(filepath.Dir(proj), "outside.html"), "secret")
	cwd, _ := json.Marshal(proj)
	mustWrite(t, filepath.Join(statusDir, "claude-s1.json"), `{"tool":"claude","session_id":"s1","state":"waiting","cwd":`+string(cwd)+`}`)

	h := docHandler(statusDir, t.TempDir())
	cases := []struct {
		path  string
		code  int
		ctype string
	}{
		{"/doc/s1/docs/計畫.html", 200, "text/html; charset=utf-8"},
		{"/doc/s1/docs/index.html", 200, "text/html; charset=utf-8"},
		{"/doc/s1/app.exe", 404, ""},
		{"/doc/s1/../outside.html", 404, ""},
		{"/doc/s1/..%5Coutside.html", 404, ""},
		{"/doc/s1/docs/none.html", 404, ""},
		{"/doc/s1/docs", 404, ""},
		{"/doc/nobody/docs/計畫.html", 404, ""},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "http://127.0.0.1/x", nil)
		req.URL.Path = c.path
		if u, err := neturl.PathUnescape(c.path); err == nil {
			req.URL.Path = u
		}
		rec := httptest.NewRecorder()
		h(rec, req)
		if rec.Code != c.code {
			t.Errorf("%s: expected %d, actual %d", c.path, c.code, rec.Code)
		}
		if c.ctype != "" && rec.Header().Get("Content-Type") != c.ctype {
			t.Errorf("%s: content-type %q", c.path, rec.Header().Get("Content-Type"))
		}
	}
}

func TestLocalOnly(t *testing.T) {
	h := localOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	cases := []struct {
		host string
		code int
	}{
		{"127.0.0.1:47100", 200},
		{"localhost:47100", 200},
		{"LOCALHOST:47100", 200},
		{"evil.example.com", 403},
		{"evil.example.com:47100", 403},
		{"127.0.0.1:47100.evil.example.com", 403},
		{"127.0.0.1", 403},
		{"", 403},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "http://127.0.0.1:47100/api/status", nil)
		req.Host = c.host
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.code {
			t.Errorf("Host %q: expected %d, actual %d", c.host, c.code, rec.Code)
		}
	}
}

func TestGithubRepo(t *testing.T) {
	cases := []struct{ remote, repo, url string }{
		{"https://github.com/tototal999/AI_dashboard_ontime.git", "tototal999/AI_dashboard_ontime", "https://github.com/tototal999/AI_dashboard_ontime"},
		{"https://github.com/o/r", "o/r", "https://github.com/o/r"},
		{"https://user:secret-token@github.com/o/r.git", "o/r", "https://github.com/o/r"},
		{"git@github.com:o/r.git\n", "o/r", "https://github.com/o/r"},
		{"ssh://git@github.com/o/r.git", "o/r", "https://github.com/o/r"},
		{"https://GitHub.com/o/r/", "o/r", "https://github.com/o/r"},
		{"https://gitlab.com/o/r.git", "", ""},
		{"https://github.com.evil.example/o/r.git", "", ""},
		{"https://github.com/o", "", ""},
		{"https://github.com/o/r/extra", "", ""},
		{`C:\repos\up.git`, "", ""},
		{"", "", ""},
	}
	for _, c := range cases {
		repo, url := githubRepo(c.remote)
		if repo != c.repo || url != c.url {
			t.Errorf("%q: expected %q %q, actual %q %q", c.remote, c.repo, c.url, repo, url)
		}
	}
}

func TestGitInfo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	root := t.TempDir()
	up, work := filepath.Join(root, "up.git"), filepath.Join(root, "work")
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git(root, "init", "-q", "--bare", "-b", "main", up)
	git(root, "init", "-q", "-b", "main", work)
	mustWrite(t, filepath.Join(work, "a.txt"), "1")
	git(work, "add", ".")
	git(work, "commit", "-q", "-m", "first")
	git(work, "tag", "v0.1.0")
	git(work, "remote", "add", "origin", up)
	git(work, "push", "-q", "-u", "origin", "main")
	mustWrite(t, filepath.Join(work, "a.txt"), "2")
	git(work, "commit", "-q", "-am", "second: 中文訊息")
	mustWrite(t, filepath.Join(work, "new.txt"), "untracked")
	mustWrite(t, filepath.Join(work, "a.txt"), "3")
	git(work, "remote", "set-url", "origin", "https://user:secret-token@github.com/o/r.git")

	g := gitInfo(filepath.Join(work))
	if g == nil {
		t.Fatal("expected git info, actual nil")
	}
	if g.Repo != "o/r" || g.URL != "https://github.com/o/r" {
		t.Errorf("repo/url: %q %q", g.Repo, g.URL)
	}
	if g.Branch != "main" || !g.Upstream || g.Ahead != 1 || g.Behind != 0 {
		t.Errorf("branch/ahead/behind: %q upstream=%v +%d -%d", g.Branch, g.Upstream, g.Ahead, g.Behind)
	}
	if g.Changes != 2 {
		t.Errorf("changes: expected 2, actual %d", g.Changes)
	}
	if g.Subject != "second: 中文訊息" || len(g.Commit) < 7 || g.Time < time.Now().Add(-time.Hour).Unix() {
		t.Errorf("commit: %q %q %d", g.Commit, g.Subject, g.Time)
	}
	if g.Tag != "v0.1.0" {
		t.Errorf("tag: %q", g.Tag)
	}
	if strings.Contains(fmt.Sprintf("%+v", *g), "secret-token") {
		t.Errorf("token leaked: %+v", *g)
	}

	// Subfolder of a repo still reports the repo; a plain folder reports nil.
	mustWrite(t, filepath.Join(work, "docs", "x.md"), "x")
	if sub := gitInfo(filepath.Join(work, "docs")); sub == nil || sub.Repo != "o/r" {
		t.Errorf("subfolder: %+v", sub)
	}
	if plain := gitInfo(filepath.Join(root)); plain != nil {
		t.Errorf("plain folder: expected nil, actual %+v", *plain)
	}
	// A branch with no upstream: Upstream false.
	git(work, "checkout", "-q", "-b", "local-only")
	if lo := gitInfo(work); lo == nil || lo.Branch != "local-only" || lo.Upstream {
		t.Errorf("no upstream: %+v", lo)
	}
}

func TestReadSessionsMissingDir(t *testing.T) {
	got := readSessions(filepath.Join(t.TempDir(), "nope"), time.Now())
	if got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil slice, actual %#v", got)
	}
}

func TestCompactAdvised(t *testing.T) {
	cases := []struct {
		name, tool string
		tokens     int
		want       bool
	}{
		{"claude below 300K", "claude", 299_999, false},
		{"claude at 300K", "claude", 300_000, true},
		{"codex below 250K", "codex", 249_999, false},
		{"codex at 250K", "codex", 250_000, true},
		{"unknown", "claude", 0, false},
	}
	for _, c := range cases {
		got := compactAdvised(c.tool, c.tokens)
		status := "PASS"
		if got != c.want {
			status = "FAIL"
			t.Fail()
		}
		t.Logf("QA_RESULT|STATUS:%s|%s|EXPECTED:%v|ACTUAL:%v", status, c.name, c.want, got)
	}
	// Claude Code and Antigravity record no window: both are 1M. Codex keeps what it records.
	for _, c := range []struct {
		tool             string
		recorded, want int
	}{{"claude", 0, 1_000_000}, {"antigravity", 0, 1_000_000}, {"codex", 258_400, 258_400}, {"codex", 0, 0}} {
		got := contextWindow(c.tool, c.recorded)
		status := "PASS"
		if got != c.want {
			status = "FAIL"
			t.Fail()
		}
		t.Logf("QA_RESULT|STATUS:%s|window %s %d|EXPECTED:%d|ACTUAL:%d", status, c.tool, c.recorded, c.want, got)
	}
	dir := t.TempDir()
	now := time.Now()
	writeStatus(t, dir, "x.json", `{"tool":"claude","session_id":"x","state":"waiting","context_tokens":128283,"context_window":0}`, time.Minute, now)
	if got := readSessions(dir, now); len(got) != 1 || got[0].ContextTokens != 128283 {
		t.Errorf("context_tokens: actual %+v", got)
	}
}

func TestSessionCompactAntigravity(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	writeStatus(t, dir, "a.json", `{"tool":"antigravity","session_id":"a","state":"waiting","context_tokens":63000,"token_usage":{"model":"m","model_calls":3,"context_tokens":63000,"cache_miss_spike":true,"alert_level":"warn"}}`, time.Minute, now)
	writeStatus(t, dir, "b.json", `{"tool":"antigravity","session_id":"b","state":"waiting","context_tokens":50000,"token_usage":{"alert_level":"ok"}}`, 2*time.Minute, now)
	writeStatus(t, dir, "c.json", `{"tool":"claude","session_id":"c","state":"waiting","context_tokens":63000,"token_usage":null}`, 3*time.Minute, now)
	writeStatus(t, dir, "d.json", `{"tool":"antigravity","session_id":"d","state":"waiting","context_tokens":300000,"token_usage":{"alert_level":"ok"}}`, 4*time.Minute, now)
	got := readSessions(dir, now)
	// Antigravity follows the same 300K as Claude Code, whatever alert level an older adapter wrote.
	want := map[string]bool{"a": false, "b": false, "c": false, "d": true}
	for _, s := range got {
		actual := sessionCompact(s)
		status := "PASS"
		if actual != want[s.SessionID] {
			status = "FAIL"
			t.Fail()
		}
		t.Logf("QA_RESULT|STATUS:%s|%s|EXPECTED:%v|ACTUAL:%v", status, s.SessionID, want[s.SessionID], actual)
	}
	if len(got) != 4 || got[0].TokenUsage == nil || !got[0].TokenUsage.CacheMissSpike || got[0].TokenUsage.ModelCalls != 3 {
		t.Errorf("token_usage parse: actual %+v", got)
	}
}

func TestMostContextFirst(t *testing.T) {
	in := []Session{{SessionID: "a", ContextTokens: 50_000}, {SessionID: "b", ContextTokens: 260_000, Compact: true},
		{SessionID: "c", ContextTokens: 280_000}, {SessionID: "d"}, {SessionID: "e", ContextTokens: 50_000}}
	mostContextFirst(in)
	got := []string{}
	for _, s := range in {
		got = append(got, s.SessionID)
	}
	want := "c b a e d" // most context first, equal sizes keep their order
	status := "PASS"
	if strings.Join(got, " ") != want {
		status = "FAIL"
		t.Fail()
	}
	t.Logf("QA_RESULT|STATUS:%s|EXPECTED:%s|ACTUAL:%s", status, want, strings.Join(got, " "))
}
