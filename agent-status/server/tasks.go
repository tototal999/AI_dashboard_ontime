package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Task is one Windows scheduled task outside \Microsoft\.
// State uses the board's keys so the stat cards and filter work as on the agent tabs:
// blocked = last run failed, waiting = fine, running = running now, stale = disabled.
type Task struct {
	ID          string `json:"id"` // folder + name, e.g. \Claude\session-check-hourly
	Path        string `json:"path"`
	Name        string `json:"name"`
	TaskState   string `json:"task_state"` // Ready, Running, Disabled, Queued
	State       string `json:"state"`
	LastRun     int64  `json:"last_run"` // unix seconds, 0 = never
	NextRun     int64  `json:"next_run"`
	Result      int64  `json:"result"`
	ResultText  string `json:"result_text"`
	Action      string `json:"action"`
	Description string `json:"description"`
}

type TaskReply struct {
	Tasks []Task `json:"tasks"`
	Error string `json:"error,omitempty"`
}

// Task Scheduler result codes that are not failures.
const (
	resultRunning  = 0x41301
	resultNeverRun = 0x41303
)

// listTasksScript prints every task outside \Microsoft\ as one JSON array.
const listTasksScript = `[Console]::OutputEncoding = [Text.Encoding]::UTF8
function U($d) { if ($d -and $d.Year -gt 2000) { [DateTimeOffset]::new($d).ToUnixTimeSeconds() } else { 0 } }
$r = foreach ($t in Get-ScheduledTask | Where-Object { $_.TaskPath -notlike '\Microsoft\*' }) {
  $i = $t | Get-ScheduledTaskInfo -ErrorAction SilentlyContinue
  [pscustomobject]@{
    path = $t.TaskPath; name = $t.TaskName; task_state = [string]$t.State
    last_run = U $i.LastRunTime; next_run = U $i.NextRunTime; result = [int64]$i.LastTaskResult
    action = (($t.Actions | ForEach-Object { ($_.Execute + ' ' + $_.Arguments).Trim() }) -join "` + "`" + `n")
    description = [string]$t.Description
  }
}
ConvertTo-Json -InputObject @($r) -Compress -Depth 3`

// startTaskScript takes the task from environment variables, so no request text is put into the script.
const startTaskScript = `Start-ScheduledTask -TaskPath $env:AS_TASK_PATH -TaskName $env:AS_TASK_NAME -ErrorAction Stop`

func parseTasks(out []byte) ([]Task, error) {
	var raw []Task
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, errors.New("排程清單看不懂: " + err.Error())
	}
	tasks := []Task{}
	for _, t := range raw {
		if strings.HasPrefix(strings.ToLower(t.Path), `\microsoft\`) {
			continue
		}
		t.ID = t.Path + t.Name
		switch {
		case t.Result == 0:
			t.ResultText = "成功"
		case t.Result == resultNeverRun:
			t.ResultText = "從未執行"
		case t.Result == resultRunning:
			t.ResultText = "執行中"
		default:
			t.ResultText = fmt.Sprintf("失敗（0x%X）", uint32(t.Result))
		}
		switch {
		case t.TaskState == "Disabled":
			t.State = "stale"
		case t.TaskState == "Running":
			t.State = "running"
		case t.Result == 0 || t.Result == resultNeverRun || t.Result == resultRunning:
			t.State = "waiting"
		default:
			t.State = "blocked"
		}
		tasks = append(tasks, t)
	}
	return tasks, nil
}

func runPowerShell(ctx context.Context, script string, env ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	cmd.Env = append(os.Environ(), env...)
	hideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return out, errors.New(strings.TrimSpace(string(ee.Stderr)))
		}
	}
	return out, err
}

// taskList caches the list for 10 seconds; reading it takes PowerShell about a second.
type taskList struct {
	ps func(ctx context.Context, script string, env ...string) ([]byte, error)
	sync.Mutex
	last TaskReply
	at   time.Time
}

func (l *taskList) get(now time.Time) TaskReply {
	l.Lock()
	defer l.Unlock()
	if !l.at.IsZero() && now.Sub(l.at) < 10*time.Second {
		return l.last
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := l.ps(ctx, listTasksScript)
	var tasks []Task
	if err == nil {
		tasks, err = parseTasks(out)
	}
	if err != nil {
		// Keep the last good list and say why this read failed.
		l.last.Error = "讀不到排程: " + err.Error()
	} else {
		l.last = TaskReply{Tasks: tasks}
	}
	l.at = now
	return l.last
}

func (l *taskList) forget() {
	l.Lock()
	l.at = time.Time{}
	l.Unlock()
}

func tasksHandler(l *taskList) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(l.get(time.Now()))
	}
}

// tasksRunHandler starts one listed task. Only this board's own page may call it:
// another site, or a project page sandboxed under /doc/ (Origin "null"), is refused,
// and the JSON content type makes the browser ask first before any cross-site POST.
func tasksRunHandler(l *taskList) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		_, port, _ := net.SplitHostPort(listenAddr)
		origin := strings.ToLower(r.Header.Get("Origin"))
		if origin != "http://127.0.0.1:"+port && origin != "http://localhost:"+port {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
			http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
			return
		}
		var body struct {
			ID string `json:"id"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var task *Task
		for _, t := range l.get(time.Now()).Tasks {
			if t.ID == body.ID {
				task = &t
				break
			}
		}
		if task == nil {
			http.Error(w, "沒有這個排程", http.StatusNotFound)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if _, err := l.ps(ctx, startTaskScript, "AS_TASK_PATH="+task.Path, "AS_TASK_NAME="+task.Name); err != nil {
			http.Error(w, "啟動失敗: "+err.Error(), http.StatusInternalServerError)
			return
		}
		l.forget()
		w.WriteHeader(http.StatusNoContent)
	}
}
