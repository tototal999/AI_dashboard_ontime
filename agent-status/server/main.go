package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"time"
)

const (
	listenAddr = "127.0.0.1:47100"
	staleAfter = 30 * time.Minute
	hideAfter  = 12 * time.Hour
)

//go:embed web/index.html
var webFS embed.FS

type Session struct {
	Tool       string `json:"tool"`
	SessionID  string `json:"session_id"`
	Cwd        string `json:"cwd"`
	Branch     string `json:"branch"`
	State      string `json:"state"`
	Event      string `json:"event"`
	Label      string `json:"label"`
	AgeSeconds int64  `json:"age_seconds"`
}

var stateOrder = map[string]int{"blocked": 0, "waiting": 1, "running": 2, "stale": 3}

// readSessions reads every *.json in dir, skips unreadable files,
// hides entries older than hideAfter and marks long-silent running sessions as stale.
func readSessions(dir string, now time.Time) []Session {
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sessions := []Session{}
	for _, f := range files {
		info, err := os.Stat(f)
		if err != nil {
			continue
		}
		age := now.Sub(info.ModTime())
		if age > hideAfter {
			continue
		}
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
	url := "http://" + listenAddr + "/"

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		// Port in use: assume another copy is running, just open the page.
		openBrowser(url)
		return
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, _ := webFS.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(readSessions(dir, time.Now()))
	})

	fmt.Println("Agent Status 運作中:", url)
	fmt.Println("狀態目錄:", dir)
	fmt.Println("關閉此視窗即停止")
	openBrowser(url)
	if err := http.Serve(ln, mux); err != nil {
		fmt.Println("服務停止:", err)
	}
}
