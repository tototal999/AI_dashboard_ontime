package main

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestHelperAppServer is not a test: fetchCodexUsage runs this test binary as a
// fake `codex app-server` when FAKE_APP_SERVER is set.
func TestHelperAppServer(t *testing.T) {
	mode := os.Getenv("FAKE_APP_SERVER")
	if mode == "" {
		t.Skip("helper process only")
	}
	if mode == "child" { // a grandchild like node.exe under codex.cmd
		time.Sleep(30 * time.Second)
		os.Exit(0)
	}
	if mode == "hang" {
		child := exec.Command(os.Args[0], "-test.run=^TestHelperAppServer$")
		child.Env = append(os.Environ(), "FAKE_APP_SERVER=child")
		child.Stdout = os.Stdout // holds the pipe, as node.exe does
		child.Start()
		os.WriteFile(os.Getenv("FAKE_CHILD_PID"), []byte(strconv.Itoa(child.Process.Pid)), 0o644)
	}
	sc := bufio.NewScanner(os.Stdin)
	for sc.Scan() {
		if mode == "noauth" && strings.Contains(sc.Text(), "account/rateLimits/read") {
			fmt.Println(`{"error":{"code":-32600,"message":"codex account authentication required to read rate limits"},"id":2}`)
		}
		if mode == "reply" && strings.Contains(sc.Text(), "account/rateLimits/read") {
			fmt.Println(`{"method":"remoteControl/status/changed","params":{}}`)
			fmt.Println(`{"jsonrpc":"2.0", "id": 2, "result":{"rateLimits":{"primary":{"usedPercent":40,"resetsAt":1795419488},"planType":"plus"}}}`)
		}
	}
	if mode == "hang" {
		time.Sleep(30 * time.Second)
	}
	os.Exit(0)
}

func fakeAppServer(t *testing.T, mode string) {
	origCmd, origTimeout := codexCmd, codexTimeout
	t.Cleanup(func() { codexCmd, codexTimeout = origCmd, origTimeout })
	codexCmd = []string{os.Args[0], "-test.run=^TestHelperAppServer$"}
	codexTimeout = 2 * time.Second
	t.Setenv("FAKE_APP_SERVER", mode)
}

func TestFetchCodexUsageReply(t *testing.T) {
	fakeAppServer(t, "reply")
	u, err := fetchCodexUsage()
	qa(t, "jsonrpc 在前、冒號後有空白的 id 2 回應也讀得到", err == nil && u != nil && u.FiveHour != nil && u.FiveHour.Percent == 40, fmt.Sprintf("%+v %v", u, err))
}

func TestFetchCodexUsageHang(t *testing.T) {
	fakeAppServer(t, "hang")
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("FAKE_CHILD_PID", pidFile)
	done := make(chan error, 1)
	start := time.Now()
	go func() { _, err := fetchCodexUsage(); done <- err }()
	select {
	case err := <-done:
		qa(t, "卡住時逾時後回傳錯誤", err != nil, fmt.Sprintf("%v after %s", err, time.Since(start).Round(time.Second)))
	case <-time.After(15 * time.Second):
		qa(t, "卡住時逾時後回傳錯誤", false, "15 秒還沒回來")
	}
	time.Sleep(500 * time.Millisecond)
	b, _ := os.ReadFile(pidFile)
	pid, _ := strconv.Atoi(string(b))
	alive := false
	if pid > 0 {
		out, _ := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH").Output()
		alive = strings.Contains(string(out), strconv.Itoa(pid))
		if alive {
			exec.Command("taskkill", "/F", "/PID", strconv.Itoa(pid)).Run()
		}
	}
	qa(t, "逾時後孫行程（像 node.exe）也被結束", pid > 0 && !alive, fmt.Sprintf("pid=%d alive=%v", pid, alive))
}

func TestCodexLiveNoAccount(t *testing.T) {
	orig := codexFetch
	defer func() { codexFetch = orig }()
	home := t.TempDir()
	mustWrite(t, filepath.Join(home, "auth.json"), `{"auth_mode":"apikey","OPENAI_API_KEY":"x"}`)
	calls := 0
	codexFetch = func() (*Usage, error) {
		calls++
		return &Usage{Plan: "plus", FiveHour: &Window{Percent: 12}}, nil
	}
	c := &codexLive{home: home}
	c.get()
	var u *Usage
	for i := 0; i < 100; i++ {
		if u = c.get(); u.FiveHour != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	qa(t, "auth.json 沒有 account_id 時仍顯示用量", u != nil && u.FiveHour != nil && u.FiveHour.Percent == 12, fmt.Sprintf("%+v", u))
	before := calls
	for i := 0; i < 5; i++ {
		c.get()
	}
	time.Sleep(50 * time.Millisecond)
	qa(t, "auth.json 沒有 account_id 時不會一直重查", calls == before, calls-before)
}
