package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	listenAddr = "127.0.0.1:47100"
	staleAfter = 30 * time.Minute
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
	Steps      []Step `json:"steps"`
	AgeSeconds int64  `json:"age_seconds"`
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
	sort.SliceStable(sessions, func(i, j int) bool {
		oi, oj := orderOf(sessions[i].State), orderOf(sessions[j].State)
		if oi != oj {
			return oi < oj
		}
		return sessions[i].AgeSeconds < sessions[j].AgeSeconds
	})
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

// readmeGoal returns the first sentence of the first body paragraph in
// <cwd>\README.md, skipping headings, images, lists, tables, HTML and code blocks.
func readmeGoal(cwd string) string {
	b, err := os.ReadFile(filepath.Join(cwd, "README.md"))
	if err != nil {
		return ""
	}
	inCode := false
	for _, line := range strings.Split(strings.TrimPrefix(string(b), "\xef\xbb\xbf"), "\n") {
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
	url := "http://" + listenAddr + "/"

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		// Port in use: assume another copy is running, just open the page.
		openBrowser(url)
		return
	}

	mux := http.NewServeMux()
	web, _ := fs.Sub(webFS, "web")
	mux.Handle("/", http.FileServer(http.FS(web)))
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		sessions := readSessions(dir, time.Now())
		titles := codexTitles(filepath.Join(codexHome, "session_index.jsonl"))
		for i := range sessions {
			if sessions[i].Tool == "codex" {
				sessions[i].Title = titles[sessions[i].SessionID]
			}
			if sessions[i].Goal == "" && sessions[i].Cwd != "" {
				sessions[i].Goal = readmeGoal(sessions[i].Cwd)
			}
		}
		json.NewEncoder(w).Encode(sessions)
	})

	fmt.Println("Agent Status 運作中:", url)
	fmt.Println("狀態目錄:", dir)
	fmt.Println("關閉此視窗即停止")
	openBrowser(url)
	if err := http.Serve(ln, mux); err != nil {
		fmt.Println("服務停止:", err)
	}
}
