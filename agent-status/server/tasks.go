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
	"path/filepath"
	"regexp"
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
	Author      string `json:"author"` // who created it, e.g. CORP\user01
	User        string `json:"user"`   // the account it runs as
	Group       string `json:"group"`  // purpose from task-groups.txt, "" = not listed
	// Progress is <dir>\task-progress\<name>.json as the task itself wrote it, see plan.md.
	Progress json.RawMessage `json:"progress,omitempty"`
}

type TaskReply struct {
	Tasks  []Task   `json:"tasks"`
	Groups []string `json:"groups"` // the groups in use, in task-groups.txt order
	Error  string   `json:"error,omitempty"`
}

// Task Scheduler result codes that are not failures.
const (
	resultRunning  = 0x41301
	resultNeverRun = 0x41303
	resultKilled   = 0x40010004 // DBG_TERMINATE_PROCESS: closed from outside, e.g. at log off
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
    author = [string]$t.Author; user = [string]$t.Principal.UserId
  }
}
ConvertTo-Json -InputObject @($r) -Compress -Depth 3`

// startTaskScript takes the task from environment variables, so no request text is put into the script.
const startTaskScript = `Start-ScheduledTask -TaskPath $env:AS_TASK_PATH -TaskName $env:AS_TASK_NAME -ErrorAction Stop`

// Another computer is read through the Schedule.Service COM object (RPC, the same way
// "schtasks /s" works), because Get-ScheduledTask -CimSession needs WinRM on that computer.
// It prints the same JSON as listTasksScript. The computer name comes from $env:AS_HOST.
const remoteListScript = `$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.Encoding]::UTF8
function U($d) { if ($d -and $d.Year -gt 2000) { [DateTimeOffset]::new($d).ToUnixTimeSeconds() } else { 0 } }
$states = @{ 0 = 'Unknown'; 1 = 'Disabled'; 2 = 'Queued'; 3 = 'Ready'; 4 = 'Running' }
$s = New-Object -ComObject Schedule.Service
$s.Connect($env:AS_HOST)
function W($f) { foreach ($t in $f.GetTasks(1)) { $t }; foreach ($sub in $f.GetFolders(0)) { if ($sub.Path -ne '\Microsoft') { W $sub } } }
$r = foreach ($t in W $s.GetFolder('\')) {
  [pscustomobject]@{
    path = $t.Path.Substring(0, $t.Path.Length - $t.Name.Length); name = $t.Name; task_state = $states[[int]$t.State]
    last_run = U $t.LastRunTime; next_run = U $t.NextRunTime; result = [int64]$t.LastTaskResult
    action = (($t.Definition.Actions | Where-Object { $_.Type -eq 0 } | ForEach-Object { ($_.Path + ' ' + $_.Arguments).Trim() }) -join "` + "`" + `n")
    description = [string]$t.Definition.RegistrationInfo.Description
    author = [string]$t.Definition.RegistrationInfo.Author; user = [string]$t.Definition.Principal.UserId
  }
}
ConvertTo-Json -InputObject @($r) -Compress -Depth 3`

// remoteStartScript starts one task on $env:AS_HOST; folder and name come from the environment too.
const remoteStartScript = `$ErrorActionPreference = 'Stop'
$s = New-Object -ComObject Schedule.Service
$s.Connect($env:AS_HOST)
$f = $env:AS_TASK_PATH.TrimEnd('\'); if (-not $f) { $f = '\' }
[void]$s.GetFolder($f).GetTask($env:AS_TASK_NAME).Run($null)`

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
		case t.Result == resultKilled:
			t.ResultText = "被終止（0x40010004）"
		default:
			t.ResultText = fmt.Sprintf("失敗（0x%X）", uint32(t.Result))
		}
		switch {
		case t.TaskState == "Disabled":
			t.State = "stale"
		case t.TaskState == "Running":
			t.State = "running"
		case t.Result == 0 || t.Result == resultNeverRun || t.Result == resultRunning || t.Result == resultKilled:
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
	ps   func(ctx context.Context, script string, env ...string) ([]byte, error)
	host string // "" = this computer
	// domain and user are the board's own Windows account; empty lists every task.
	domain, user string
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
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	script, env := listTasksScript, []string{}
	if l.host != "" {
		script, env = remoteListScript, []string{"AS_HOST=" + l.host}
	}
	out, err := l.ps(ctx, script, env...)
	var tasks []Task
	if err == nil {
		tasks, err = parseTasks(out)
	}
	if err == nil && l.user != "" {
		mine := []Task{}
		for _, t := range tasks {
			if l.isMine(t) {
				mine = append(mine, t)
			}
		}
		tasks = mine
	}
	if err != nil {
		// Keep the last good list and say why this read failed.
		l.last.Error = "讀不到排程: " + err.Error()
	} else {
		l.last = TaskReply{Tasks: tasks}
	}
	// From the end of the read: a slow one would be out of date already, and the requests that waited would each read again.
	l.at = now.Add(time.Since(start))
	return l.last
}

// isMine: created by this account, or runs as it. Other tasks come from installers
// (Adobe, Edge, Google) or Windows itself.
func (l *taskList) isMine(t Task) bool {
	me := l.domain + `\` + l.user
	return strings.EqualFold(t.Author, me) || strings.EqualFold(t.User, me) || strings.EqualFold(t.User, l.user)
}

func (l *taskList) forget() {
	l.Lock()
	l.at = time.Time{}
	l.Unlock()
}

// TaskHost is one other computer from remote-tasks.txt.
type TaskHost struct {
	Label string `json:"label"`
	Host  string `json:"host"`
	IP    string `json:"ip"` // filled by tasksHostsHandler only
}

// lookupIPv4 returns the first IPv4 address of host, or "" when it does not resolve in 2 seconds.
var lookupIPv4 = func(host string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ips, _ := net.DefaultResolver.LookupIP(ctx, "ip4", host)
	if len(ips) == 0 {
		return ""
	}
	return ips[0].String()
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)

// readTaskHosts reads <dir>\remote-tasks.txt: one "label=host" per line, e.g. "V:=PC-REMOTE-01".
// Lines starting with #, lines without =, host names with other characters and repeated labels are skipped.
func readTaskHosts(dir string) []TaskHost {
	hosts := []TaskHost{}
	data, err := os.ReadFile(filepath.Join(dir, "remote-tasks.txt"))
	if err != nil {
		return hosts
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\xef\xbb\xbf"), "\n") {
		label, host, ok := strings.Cut(strings.TrimSpace(line), "=")
		label, host = strings.TrimSpace(label), strings.TrimSpace(host)
		if !ok || strings.HasPrefix(label, "#") || label == "" || !hostName.MatchString(host) || seen[label] {
			continue
		}
		seen[label] = true
		hosts = append(hosts, TaskHost{Label: label, Host: host})
	}
	return hosts
}

// taskLists keeps one cached list per computer: "" is this one, others come from remote-tasks.txt.
type taskLists struct {
	dir          string
	domain, user string // passed to each taskList
	ps           func(ctx context.Context, script string, env ...string) ([]byte, error)
	sync.Mutex
	m map[string]*taskList
}

// pick returns nil for a label that is not in remote-tasks.txt.
func (ls *taskLists) pick(label string) *taskList {
	host := ""
	if label != "" {
		for _, h := range readTaskHosts(ls.dir) {
			if h.Label == label {
				host = h.Host
			}
		}
		if host == "" {
			return nil
		}
	}
	ls.Lock()
	defer ls.Unlock()
	if ls.m == nil {
		ls.m = map[string]*taskList{}
	}
	if ls.m[host] == nil {
		ls.m[host] = &taskList{ps: ls.ps, host: host, domain: ls.domain, user: ls.user}
	}
	return ls.m[host]
}

func tasksHostsHandler(ls *taskLists) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		hosts := readTaskHosts(ls.dir)
		for i := range hosts {
			hosts[i].IP = lookupIPv4(hosts[i].Host)
		}
		json.NewEncoder(w).Encode(hosts)
	}
}

// withGroups returns a copy of r whose tasks carry their group from <dir>\task-groups.txt:
// one "task name=group" per line, # for comments. The first line for a name wins, and
// groups keep the order of the file. The cached list behind r stays as it is.
func withGroups(r TaskReply, dir string) TaskReply {
	r.Groups = []string{}
	data, err := os.ReadFile(filepath.Join(dir, "task-groups.txt"))
	if err != nil {
		return r
	}
	groupOf := map[string]string{}
	order := []string{}
	for _, line := range strings.Split(strings.TrimPrefix(string(data), "\xef\xbb\xbf"), "\n") {
		name, group, _ := strings.Cut(strings.TrimSpace(line), "=")
		name, group = strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(group)
		if name == "" || strings.HasPrefix(name, "#") || group == "" || groupOf[name] != "" {
			continue
		}
		groupOf[name] = group
		order = append(order, group)
	}
	used := map[string]bool{}
	r.Tasks = append([]Task{}, r.Tasks...)
	for i := range r.Tasks {
		r.Tasks[i].Group = groupOf[strings.ToLower(r.Tasks[i].Name)]
		used[r.Tasks[i].Group] = true
	}
	for _, g := range order {
		if used[g] {
			r.Groups = append(r.Groups, g)
			used[g] = false
		}
	}
	return r
}

// withProgress returns a copy of r with the progress files of this computer's tasks.
func withProgress(r TaskReply, dir string) TaskReply {
	r.Tasks = append([]Task{}, r.Tasks...)
	for i := range r.Tasks {
		name := r.Tasks[i].Name
		if name == "" || filepath.Base(name) != name {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, "task-progress", name+".json"))
		if err == nil && json.Valid(data) {
			r.Tasks[i].Progress = data
		}
	}
	return r
}

func tasksHandler(ls *taskLists) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l := ls.pick(r.URL.Query().Get("host"))
		if l == nil {
			http.Error(w, "沒有這台主機", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		reply := withGroups(l.get(time.Now()), ls.dir)
		if l.host == "" {
			reply = withProgress(reply, ls.dir)
		}
		json.NewEncoder(w).Encode(reply)
	}
}

// boardPost answers and returns false unless r is a JSON POST from this board's own page:
// another site, or a project page sandboxed under /doc/ (Origin "null"), is refused,
// and the JSON content type makes the browser ask first before any cross-site POST.
func boardPost(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	_, port, _ := net.SplitHostPort(listenAddr)
	origin := strings.ToLower(r.Header.Get("Origin"))
	if origin != "http://127.0.0.1:"+port && origin != "http://localhost:"+port {
		http.Error(w, "forbidden", http.StatusForbidden)
		return false
	}
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
		http.Error(w, "unsupported media type", http.StatusUnsupportedMediaType)
		return false
	}
	return true
}

// tasksRunHandler starts one listed task.
func tasksRunHandler(ls *taskLists) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !boardPost(w, r) {
			return
		}
		var body struct {
			ID   string `json:"id"`
			Host string `json:"host"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		l := ls.pick(body.Host)
		if l == nil {
			http.Error(w, "沒有這台主機", http.StatusNotFound)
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
		script, env := startTaskScript, []string{"AS_TASK_PATH=" + task.Path, "AS_TASK_NAME=" + task.Name}
		if l.host != "" {
			script, env = remoteStartScript, append([]string{"AS_HOST=" + l.host}, env...)
		}
		if _, err := l.ps(ctx, script, env...); err != nil {
			http.Error(w, "啟動失敗: "+err.Error(), http.StatusInternalServerError)
			return
		}
		l.forget()
		w.WriteHeader(http.StatusNoContent)
	}
}
