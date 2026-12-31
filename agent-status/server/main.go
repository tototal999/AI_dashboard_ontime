package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	listenAddr = "127.0.0.1:47100"
	staleAfter = 30 * time.Minute
	keepDays   = 7 // status files older than this are deleted
)

//go:embed web
var webFS embed.FS

type Session struct {
	Tool       string `json:"tool"`
	SessionID  string `json:"session_id"`
	Cwd        string `json:"cwd"`
	Branch     string `json:"branch"`
	State      string `json:"state"`
	Event      string `json:"event"`
	Label      string `json:"label"`
	Title      string `json:"title"`
	Goal       string `json:"goal"`
	NextAction string `json:"next_action"` // the 下一步： line of the agent's last reply: what this session does next
	Steps      []Step `json:"steps"`
	ContextTokens int  `json:"context_tokens"` // tokens in the context after the last model call; 0 when unknown
	ContextWindow int  `json:"context_window"` // as recorded; contextWindow fills 1M for Claude Code and Antigravity
	Compact       bool `json:"compact"`        // context is large enough to suggest /compact
	TokenUsage    *TokenUsage `json:"token_usage,omitempty"` // Antigravity only: figures from its transcript
	Docs       []Doc  `json:"docs"`
	Git        *GitInfo `json:"git,omitempty"` // nil when cwd is not in a git repo
	AgeSeconds int64  `json:"age_seconds"`
}

// GitInfo is what local git says about the session's project; no network.
type GitInfo struct {
	Repo     string `json:"repo"` // owner/name on GitHub, "" when origin is not on github.com
	URL      string `json:"url"`  // https://github.com/owner/name
	Branch   string `json:"branch"`
	Upstream bool   `json:"upstream"` // false: no upstream, so ahead/behind are unknown
	Ahead    int    `json:"ahead"`
	Behind   int    `json:"behind"`
	Changes  int    `json:"changes"` // files with uncommitted changes, untracked included
	Commit   string `json:"commit"`  // short hash of HEAD
	Subject  string `json:"subject"`
	Time     int64  `json:"time"` // HEAD commit time, unix seconds
	Tag      string `json:"tag"`  // nearest tag reachable from HEAD
}

// githubRepo turns an origin URL into owner/name and its web page. Only github.com
// counts. User and password in the URL (an embedded token) never reach the result.
func githubRepo(remote string) (repo, url string) {
	r := strings.TrimSpace(remote)
	var path string
	if strings.HasPrefix(r, "git@github.com:") {
		path = strings.TrimPrefix(r, "git@github.com:")
	} else {
		u, err := neturl.Parse(r)
		if err != nil || !strings.EqualFold(u.Hostname(), "github.com") {
			return "", ""
		}
		path = strings.TrimPrefix(u.Path, "/")
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	owner, name, ok := strings.Cut(path, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", ""
	}
	return path, "https://github.com/" + path
}

// git runs one read-only git command in dir. GIT_OPTIONAL_LOCKS=0 keeps
// "git status" from refreshing the index, so the board never takes index.lock.
func git(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := gitCmd(ctx, dir, args...).Output()
	return strings.TrimRight(string(out), "\r\n"), err
}

func gitCmd(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0")
	hideWindow(cmd)
	return cmd
}

// gitInfo reads branch, upstream distance, uncommitted files, HEAD and the
// nearest tag from local git. nil when cwd is not inside a git repo.
func gitInfo(cwd string) *GitInfo {
	st, err := git(cwd, "status", "--porcelain=v2", "--branch")
	if err != nil {
		return nil
	}
	g := &GitInfo{}
	for _, line := range strings.Split(st, "\n") {
		switch {
		case strings.HasPrefix(line, "# branch.head "):
			g.Branch = strings.TrimPrefix(line, "# branch.head ")
		case strings.HasPrefix(line, "# branch.upstream "):
			g.Upstream = true
		case strings.HasPrefix(line, "# branch.ab "):
			f := strings.Fields(strings.TrimPrefix(line, "# branch.ab "))
			if len(f) == 2 {
				g.Ahead, _ = strconv.Atoi(strings.TrimPrefix(f[0], "+"))
				g.Behind, _ = strconv.Atoi(strings.TrimPrefix(f[1], "-"))
			}
		case line != "" && !strings.HasPrefix(line, "#"):
			g.Changes++
		}
	}
	if remote, err := git(cwd, "remote", "get-url", "origin"); err == nil {
		g.Repo, g.URL = githubRepo(remote)
	}
	if log, err := git(cwd, "log", "-1", "--format=%h%x1f%s%x1f%ct"); err == nil {
		if f := strings.SplitN(log, "\x1f", 3); len(f) == 3 {
			g.Commit, g.Subject = f[0], f[1]
			g.Time, _ = strconv.ParseInt(f[2], 10, 64)
		}
	}
	if tag, err := git(cwd, "describe", "--tags", "--abbrev=0"); err == nil {
		g.Tag = tag
	}
	return g
}

// gitCache keeps gitInfo per folder for gitTTL; the page asks every 3 seconds
// and each lookup runs four git commands. An expired entry is returned as it is
// while one goroutine reads git again, so a slow folder does not hold up the page.
var gitCache = struct {
	sync.Mutex
	m map[string]gitEntry
}{m: map[string]gitEntry{}}

type gitEntry struct {
	at      time.Time
	info    *GitInfo
	loading bool
}

const gitTTL = 30 * time.Second

// gitLoad is gitInfo; tests replace it.
var gitLoad = gitInfo

// cleanOld deletes status files not updated for keepDays, with their lock files,
// and lock files whose status file is gone. A session that never sent SessionEnd
// leaves both behind. A lock keeps the time it was created, so its age alone says nothing.
func cleanOld(dir string, now time.Time) {
	limit := now.Add(-keepDays * 24 * time.Hour)
	old := func(p string) bool {
		info, err := os.Stat(p)
		return err == nil && info.ModTime().Before(limit)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, f := range files {
		if old(f) {
			os.Remove(f)
			os.Remove(f + ".lock")
		}
	}
	locks, _ := filepath.Glob(filepath.Join(dir, "*.json.lock"))
	for _, l := range locks {
		if old(l) && !fileExists(strings.TrimSuffix(l, ".lock")) {
			os.Remove(l)
		}
	}
}

func cachedGitInfo(cwd string, now time.Time) *GitInfo {
	gitCache.Lock()
	e, ok := gitCache.m[cwd]
	if ok && !e.loading && now.Sub(e.at) >= gitTTL {
		e.loading = true
		gitCache.m[cwd] = e
		go func() {
			info := gitLoad(cwd)
			gitCache.Lock()
			gitCache.m[cwd] = gitEntry{at: time.Now(), info: info}
			gitCache.Unlock()
		}()
	}
	gitCache.Unlock()
	if ok {
		return e.info
	}
	// First time for this folder: read git now, outside the lock.
	info := gitLoad(cwd)
	gitCache.Lock()
	gitCache.m[cwd] = gitEntry{at: now, info: info}
	gitCache.Unlock()
	return info
}

type Doc struct {
	Label string `json:"label"`
	Group string `json:"group"` // 文件, 圖 or 其他
	Path  string `json:"path"`  // "" when nothing was found for a category
	URL   string `json:"url"` // "" when the file does not exist
}

type Step struct {
	Content string `json:"content"`
	Status  string `json:"status"`
}

var stateOrder = map[string]int{"blocked": 0, "waiting": 1, "running": 2, "stale": 3}

// readSessions reads every *.json in dir, skips unreadable files,
// hides entries last updated before 00:00 today (local time of now)
// and marks long-silent running sessions as stale.
func readSessions(dir string, now time.Time) []Session {
	y, m, d := now.Date()
	dayStart := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sessions := []Session{}
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		if info.ModTime().Before(dayStart) {
			continue
		}
		age := now.Sub(info.ModTime())
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var s Session
		if json.Unmarshal(b, &s) != nil {
			continue
		}
		if age < 0 {
			age = 0
		}
		s.AgeSeconds = int64(age.Seconds())
		if s.State == "running" && age > staleAfter {
			s.State = "stale"
		}
		sessions = append(sessions, s)
	}
	sortSessions(sessions)
	return sessions
}

func sortSessions(sessions []Session) {
	sort.SliceStable(sessions, func(i, j int) bool {
		oi, oj := orderOf(sessions[i].State), orderOf(sessions[j].State)
		if oi != oj {
			return oi < oj
		}
		return sessions[i].AgeSeconds < sessions[j].AgeSeconds
	})
}

// boardSessions is what the board lists: status files from the hooks, but Codex sessions
// from Codex's own databases. Codex status files a hook may still write are left out.
// While Codex is closed none of its sessions are listed.
func boardSessions(dir, codexHome string, now time.Time, codexOpen bool) []Session {
	sessions := []Session{}
	for _, s := range readSessions(dir, now) {
		if s.Tool != "codex" {
			sessions = append(sessions, s)
		}
	}
	if codexOpen {
		sessions = append(sessions, readCodexSessions(codexHome, now)...)
	}
	sortSessions(sessions)
	return sessions
}

// codexTitles maps Codex thread id to the title Codex desktop shows.
// session_index.jsonl is append-only, so a later line wins.
func codexTitles(path string) map[string]string {
	titles := map[string]string{}
	b, err := os.ReadFile(path)
	if err != nil {
		return titles
	}
	for _, line := range strings.Split(string(b), "\n") {
		var e struct {
			ID   string `json:"id"`
			Name string `json:"thread_name"`
		}
		if json.Unmarshal([]byte(line), &e) == nil && e.ID != "" && e.Name != "" {
			titles[e.ID] = e.Name
		}
	}
	return titles
}

var agyTitleRe = regexp.MustCompile(`title:("(?:[^"\\]|\\.)*")`)

// agyTitle reads the conversation title Antigravity keeps in annotations\<id>.pbtxt.
func agyTitle(dir, id string) string {
	b, err := os.ReadFile(filepath.Join(dir, id+".pbtxt"))
	if err != nil {
		return ""
	}
	m := agyTitleRe.FindSubmatch(b)
	if m == nil {
		return ""
	}
	s, err := strconv.Unquote(string(m[1]))
	if err != nil {
		return ""
	}
	return s
}

// TokenUsage is what the Antigravity adapter reads from transcript.jsonl when the agent stops.
type TokenUsage struct {
	Model                string `json:"model"`
	ModelCalls           int    `json:"model_calls"`
	ContextTokens        int    `json:"context_tokens"`
	LastInputTokens      int    `json:"last_input_tokens"`
	LastCacheReadTokens  int    `json:"last_cache_read_tokens"`
	TotalInputTokens     int    `json:"total_input_tokens"`
	TotalCacheReadTokens int    `json:"total_cache_read_tokens"`
	TotalOutputTokens    int    `json:"total_output_tokens"`
	CacheMissSpike       bool   `json:"cache_miss_spike"`
	AlertLevel           string `json:"alert_level"` // ok, or warn at 300K (suggest /compact)
}

// sessionCompact says whether to suggest /compact for the session. Antigravity's alert
// level is not used: status files written before 300K still carry the old 60K/100K levels.
func sessionCompact(s Session) bool {
	return compactAdvised(s.Tool, s.ContextTokens)
}

// compactAdvised says when to suggest /compact: Codex at 250K, since every call
// re-reads the whole context; Claude Code and Antigravity (1M windows) at 300K.
func compactAdvised(tool string, tokens int) bool {
	if tool == "codex" {
		return tokens >= 250_000
	}
	return tokens >= 300_000
}

// mostContextFirst lists the sessions by context size, largest first; equal sizes keep their order.
func mostContextFirst(sessions []Session) {
	sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].ContextTokens > sessions[j].ContextTokens })
}

// contextWindow is the session's context window: what Codex records or claudeWindow
// finds, else 1M for Claude Code and Antigravity.
func contextWindow(tool string, recorded int) int {
	if recorded == 0 && (tool == "claude" || tool == "antigravity") {
		return 1_000_000
	}
	return recorded
}

// readmeGoal returns the first sentence of the first body paragraph in
// <cwd>\README.md, skipping headings, images, lists, tables, HTML and code blocks.
func readmeGoal(cwd string) string {
	b, err := os.ReadFile(filepath.Join(cwd, "README.md"))
	if err != nil {
		return ""
	}
	inCode := false
	for _, line := range strings.Split(strings.TrimPrefix(fromANSI(b), "\xef\xbb\xbf"), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") {
			inCode = !inCode
			continue
		}
		if inCode || line == "" || strings.ContainsAny(line[:1], "#![<>|-*+") {
			continue
		}
		line = strings.NewReplacer("**", "", "`", "").Replace(line)
		if i := strings.Index(line, "。"); i >= 0 {
			line = line[:i+len("。")]
		}
		if r := []rune(line); len(r) > 120 {
			line = string(r[:120]) + "…"
		}
		return line
	}
	return ""
}

// docTypes are the file types /doc/ serves from a project folder.
var docTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".md": "text/plain; charset=utf-8",
	".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg",
	".gif": "image/gif", ".svg": "image/svg+xml", ".webp": "image/webp",
}

// inside returns the file path for rel under root, or "" when rel escapes root.
func inside(root, rel string) string {
	full := filepath.Join(root, filepath.FromSlash(strings.ReplaceAll(rel, `\`, "/")))
	r, err := filepath.Rel(root, full)
	if err != nil || r == "." || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return ""
	}
	return full
}

// agentDocs reads <cwd>\.agent-docs, one "label=relative path" per line.
// A .md entry links to the .html next to it when md2html produced one.
func agentDocs(s Session) []Doc {
	b, err := os.ReadFile(filepath.Join(s.Cwd, ".agent-docs"))
	if err != nil {
		return nil
	}
	docs := []Doc{}
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\xef\xbb\xbf"), "\n") {
		label, rel, ok := strings.Cut(strings.TrimSpace(line), "=")
		label, rel = strings.TrimSpace(label), strings.TrimSpace(rel)
		if !ok || label == "" || rel == "" || strings.HasPrefix(label, "#") {
			continue
		}
		full := inside(s.Cwd, rel)
		if full == "" {
			continue
		}
		if strings.EqualFold(filepath.Ext(full), ".md") {
			if h := strings.TrimSuffix(full, filepath.Ext(full)) + ".html"; fileExists(h) {
				full = h
			}
		}
		docs = append(docs, docLink(s, label, full))
	}
	return docs
}

// docLink builds the Doc for an absolute file path under s.Cwd.
func docLink(s Session, label, full string) Doc {
	rel, _ := filepath.Rel(s.Cwd, full)
	d := Doc{Label: label, Path: rel}
	if fileExists(full) {
		parts := strings.Split(filepath.ToSlash(rel), "/")
		for i := range parts {
			parts[i] = neturl.PathEscape(parts[i])
		}
		d.URL = "/doc/" + neturl.PathEscape(s.SessionID) + "/" + strings.Join(parts, "/")
	}
	return d
}

// docRules are the fixed categories on the detail panel, in display order.
// exact matches a file name (or a slash path when it contains "/"), shallowest wins;
// contains matches .html file names, newest first, at most max files.
var docRules = []struct {
	label, group    string
	exact, contains []string
	max             int
}{
	{"README", "文件", []string{"readme.md"}, nil, 1},
	{"開發計畫", "文件", []string{"plan.md", "sd-spec.md"}, nil, 1},
	{"開發步驟", "文件", []string{"todo.md", "sd-plans.md"}, nil, 1},
	{"文件入口", "文件", []string{"docs/index.html"}, nil, 1},
	{"架構圖", "圖", nil, []string{"架構", "architecture"}, 3},
	{"流程圖", "圖", nil, []string{"流程", "flow"}, 3},
	{"資料模型", "圖", nil, []string{"資料模型", "erd", "data-model", "datamodel"}, 3},
	{"最近修改", "其他", nil, []string{""}, 3}, // any .html not listed above
}

// Folders the auto search never enters, and its limits.
var skipDirs = map[string]bool{".git": true, "node_modules": true, "venv": true, ".venv": true,
	"__pycache__": true, "old": true, "archive": true, "bak": true, "dist": true, "build": true, "bin": true, "obj": true}

const (
	autoMaxDepth = 3 // folder levels below cwd; docs\dev\x.html is 2
	autoMaxFiles = 5000
)

// autoDocs searches cwd for each docRules entry and returns the found files per rule.
func autoDocs(s Session) [][]Doc {
	type hit struct {
		path  string
		depth int
		mod   time.Time
	}
	hits := make([][]hit, len(docRules))
	seen := 0
	filepath.WalkDir(s.Cwd, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(s.Cwd, p)
		depth := strings.Count(rel, string(filepath.Separator))
		if d.IsDir() {
			if p != s.Cwd && (skipDirs[strings.ToLower(d.Name())] || depth >= autoMaxDepth) {
				return filepath.SkipDir
			}
			return nil
		}
		if seen++; seen > autoMaxFiles {
			return filepath.SkipAll
		}
		name := strings.ToLower(d.Name())
		if strings.Contains(name, ".old") || strings.Contains(name, "review") {
			return nil
		}
		relLower := strings.ToLower(filepath.ToSlash(rel))
		for i, r := range docRules {
			match := false
			for _, e := range r.exact {
				if relLower == e || (!strings.Contains(e, "/") && name == e) {
					match = true
				}
			}
			if filepath.Ext(name) == ".html" {
				for _, c := range r.contains {
					if strings.Contains(name, c) {
						match = true
					}
				}
			}
			if match {
				info, _ := d.Info()
				h := hit{path: p, depth: depth}
				if info != nil {
					h.mod = info.ModTime()
				}
				hits[i] = append(hits[i], h)
			}
		}
		return nil
	})

	out := make([][]Doc, len(docRules))
	used := map[string]bool{} // a file goes in the first category that lists it
	for i, r := range docRules {
		hs := hits[i]
		if len(r.exact) > 0 {
			sort.SliceStable(hs, func(a, b int) bool { return hs[a].depth < hs[b].depth })
		} else {
			sort.SliceStable(hs, func(a, b int) bool { return hs[a].mod.After(hs[b].mod) })
		}
		for j := 0; j < len(hs) && len(out[i]) < r.max; j++ {
			full := hs[j].path
			if used[full] {
				continue
			}
			used[full] = true
			if strings.EqualFold(filepath.Ext(full), ".md") {
				if h := strings.TrimSuffix(full, filepath.Ext(full)) + ".html"; fileExists(h) {
					full = h
					used[full] = true
				}
			}
			out[i] = append(out[i], docLink(s, r.label, full))
		}
	}
	return out
}

// projectDocs merges .agent-docs with the auto search. A .agent-docs label that
// equals a category replaces that category; other labels go to group 其他.
// Categories with no file come back with an empty Path. Folders in noAuto
// (and their subfolders) and the home folder itself get only their .agent-docs entries.
func projectDocs(s Session, home string, noAuto []string) []Doc {
	manual := agentDocs(s)
	c := filepath.Clean(s.Cwd)
	for _, d := range append([]string{home}, noAuto...) {
		d = filepath.Clean(d)
		if strings.EqualFold(c, d) || (d != filepath.Clean(home) && strings.HasPrefix(strings.ToLower(c), strings.ToLower(d)+string(filepath.Separator))) {
			for i := range manual {
				manual[i].Group = "其他"
			}
			return manual
		}
	}
	byLabel := map[string][]Doc{}
	for _, d := range manual {
		byLabel[d.Label] = append(byLabel[d.Label], d)
	}
	found := autoDocs(s)
	out := []Doc{}
	for i, r := range docRules {
		ds, ok := byLabel[r.label]
		if !ok {
			ds = found[i]
		}
		if len(ds) == 0 {
			ds = []Doc{{Label: r.label}}
		}
		for _, d := range ds {
			d.Group = r.group
			out = append(out, d)
		}
	}
	for _, d := range manual {
		if !isCategory(d.Label) {
			d.Group = "其他"
			out = append(out, d)
		}
	}
	return out
}

func isCategory(label string) bool {
	for _, r := range docRules {
		if r.label == label {
			return true
		}
	}
	return false
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// mdViewCSP lets the Markdown page run only this server's scripts, so a <script>
// or onclick inside a project's Markdown does not run on the board's origin.
const mdViewCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:"

// docSandboxCSP gives a project's own page an origin of its own. Its scripts still run,
// but they cannot read /api/status or another project's files.
// The page also gets no localStorage, so a theme chosen inside it is not remembered.
const docSandboxCSP = "sandbox allow-scripts allow-popups allow-popups-to-escape-sandbox allow-downloads allow-forms allow-modals"

func serveMdPage(w http.ResponseWriter) {
	page, _ := webFS.ReadFile("web/md.html")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", mdViewCSP)
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(page)
}

// docHandler serves /doc/<session_id>/<path>: files under the cwd of a
// session shown on today's board, limited to docTypes.
func docHandler(dir, codexHome string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sid, rel, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/doc/"), "/")
		for _, s := range boardSessions(dir, codexHome, time.Now(), true) {
			if s.SessionID != sid || s.Cwd == "" {
				continue
			}
			full := inside(s.Cwd, rel)
			ctype, ok := docTypes[strings.ToLower(filepath.Ext(full))]
			if full == "" || !ok || !fileExists(full) {
				break
			}
			// Markdown opens as a rendered page; md-view.js fetches the text again with ?raw=1.
			if strings.EqualFold(filepath.Ext(full), ".md") && r.URL.Query().Get("raw") == "" {
				serveMdPage(w)
				return
			}
			// ServeContent, not ServeFile: ServeFile redirects .../index.html to the folder.
			f, err := os.Open(full)
			if err != nil {
				break
			}
			defer f.Close()
			info, _ := f.Stat()
			w.Header().Set("Content-Type", ctype)
			w.Header().Set("Content-Security-Policy", docSandboxCSP)
			http.ServeContent(w, r, info.Name(), info.ModTime(), f)
			return
		}
		http.NotFound(w, r)
	}
}

// localOnly rejects requests whose Host is not this server. A web page that
// rebinds its own domain to 127.0.0.1 still sends that domain as Host.
func localOnly(h http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(listenAddr)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(r.Host)
		if host != "127.0.0.1:"+port && host != "localhost:"+port {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func orderOf(state string) int {
	if o, ok := stateOrder[state]; ok {
		return o
	}
	return len(stateOrder)
}

func openBrowser(url string) {
	if runtime.GOOS == "windows" {
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	}
}

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Println("找不到使用者目錄:", err)
		return
	}
	dir := filepath.Join(home, ".agent-status")
	codexHome := os.Getenv("CODEX_HOME")
	if codexHome == "" {
		codexHome = filepath.Join(home, ".codex")
	}
	// Same folders the hook skips: not projects, and too large to search.
	noAuto := []string{filepath.Join(home, ".claude"), filepath.Join(home, ".codex"),
		filepath.Join(home, "Documents", "Codex"), filepath.Join(home, ".gemini")}
	url := "http://" + listenAddr + "/"

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		// Port in use: assume another copy is running, just open the page.
		openBrowser(url)
		return
	}

	mux := http.NewServeMux()
	web, _ := fs.Sub(webFS, "web")
	files := http.FileServer(http.FS(web))
	// Embedded files carry no modification time, so tell the browser to ask again:
	// after a rebuild it would otherwise keep running the old page script.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		open := codexRunning()
		w.Header().Set("X-Codex-Running", strconv.FormatBool(open))
		sessions := boardSessions(dir, codexHome, time.Now(), open)
		titles := codexTitles(filepath.Join(codexHome, "session_index.jsonl"))
		for i := range sessions {
			if sessions[i].Tool == "codex" {
				sessions[i].Title = titles[sessions[i].SessionID]
			}
			if sessions[i].Tool == "antigravity" && sessions[i].Title == "" {
				sessions[i].Title = agyTitle(filepath.Join(home, ".gemini", "antigravity", "annotations"), sessions[i].SessionID)
			}
			sessions[i].Compact = sessionCompact(sessions[i])
			if sessions[i].Tool == "claude" {
				sessions[i].ContextWindow = claudeWindow(filepath.Join(home, ".claude"), sessions[i].SessionID)
			}
			sessions[i].ContextWindow = contextWindow(sessions[i].Tool, sessions[i].ContextWindow)
			if sessions[i].Goal == "" && sessions[i].Cwd != "" {
				sessions[i].Goal = readmeGoal(sessions[i].Cwd)
			}
			if sessions[i].Cwd != "" {
				sessions[i].Docs = projectDocs(sessions[i], home, noAuto)
				sessions[i].Git = cachedGitInfo(sessions[i].Cwd, time.Now())
			}
		}
		mostContextFirst(sessions)
		json.NewEncoder(w).Encode(sessions)
	})
	mux.HandleFunc("/doc/", docHandler(dir, codexHome))
	tasks := &taskLists{dir: dir, ps: runPowerShell, domain: os.Getenv("USERDOMAIN"), user: os.Getenv("USERNAME")}
	mux.HandleFunc("/api/tasks", tasksHandler(tasks))
	mux.HandleFunc("/api/tasks/hosts", tasksHostsHandler(tasks))
	mux.HandleFunc("/api/tasks/host", hostInfoHandler(tasks))
	mux.HandleFunc("/api/tasks/run", tasksRunHandler(tasks))
	tars := &tarsBoard{dir: dir}
	mux.HandleFunc("/api/tars", tars.status)
	mux.HandleFunc("/api/tars/check", tars.check)
	hqai := &hqaiBoard{dir: dir}
	mux.HandleFunc("/api/hq-ai01", hqai.status)
	mux.HandleFunc("/api/hq-ai01/check", hqai.check)
	ebs := &ebsBoard{dir: dir, run: runEbsQuery}
	mux.HandleFunc("/api/ebs", ebs.search)
	mux.HandleFunc("/api/ebs/object", ebs.object)
	mux.HandleFunc("/api/ebs/source", ebs.source)
	notes := &notesBoard{dir: dir}
	mux.HandleFunc("/api/notes", notes.search)
	mux.HandleFunc("/note/", notes.page)
	codex := &codexLive{home: codexHome}
	mux.HandleFunc("/api/usage", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(map[string]*Usage{
			"claude":      currentClaudeUsage(),
			"codex":       codex.get(),
			"antigravity": currentAgyUsage(),
		})
	})
	go pollClaudeUsage()
	go pollAgyUsage()
	go codex.poll()
	go func() {
		for {
			cleanOld(dir, time.Now())
			time.Sleep(24 * time.Hour)
		}
	}()

	fmt.Println("Agent Status 運作中:", url)
	fmt.Println("狀態目錄:", dir)
	openBrowser(url)
	if err := http.Serve(ln, localOnly(mux)); err != nil {
		fmt.Println("服務停止:", err)
	}
}
