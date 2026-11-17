package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func qa(t *testing.T, name string, ok bool, actual any) {
	status := "PASS"
	if !ok {
		status = "FAIL"
		t.Fail()
	}
	fmt.Printf("QA_RESULT|STATUS:%s|EXPECTED:%s|ACTUAL:%v\n", status, name, actual)
}

func TestCleanOld(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.Local)
	old, recent := now.Add(-8*24*time.Hour), now.Add(-6*24*time.Hour)
	put := func(name string, mod time.Time) {
		p := filepath.Join(dir, name)
		mustWrite(t, p, "{}")
		os.Chtimes(p, mod, mod)
	}
	put("claude-old.json", old)
	put("claude-old.json.lock", old)
	put("claude-orphan.json.lock", old) // its .json is gone
	put("claude-live.json", recent)
	put("claude-live.json.lock", old) // a lock keeps the time it was created
	put("claude-new.json.lock", recent)
	put(pinsFile, old)
	cleanOld(dir, now)
	for _, c := range []struct {
		name string
		keep bool
	}{
		{"claude-old.json", false}, {"claude-old.json.lock", false}, {"claude-orphan.json.lock", false},
		{"claude-live.json", true}, {"claude-live.json.lock", true}, {"claude-new.json.lock", true}, {pinsFile, true},
	} {
		exists := fileExists(filepath.Join(dir, c.name))
		qa(t, fmt.Sprintf("%s 留下=%v", c.name, c.keep), exists == c.keep, exists)
	}
}

func TestCachedGitInfo(t *testing.T) {
	orig := gitLoad
	defer func() { gitLoad = orig }()
	gitCache.Lock()
	gitCache.m = map[string]gitEntry{} // entries from an earlier run in this process
	gitCache.Unlock()
	calls := map[string]int{}
	block := make(chan struct{})
	slow := false
	var mu sync.Mutex
	gitLoad = func(cwd string) *GitInfo {
		mu.Lock()
		calls[cwd]++
		n, wait := calls[cwd], slow && cwd == "a"
		mu.Unlock()
		if wait {
			<-block
		}
		return &GitInfo{Commit: fmt.Sprintf("%s%d", cwd, n)}
	}
	get := func(cwd string, now time.Time) string {
		done := make(chan string, 1)
		go func() { done <- cachedGitInfo(cwd, now).Commit }()
		select {
		case c := <-done:
			return c
		case <-time.After(2 * time.Second):
			return "等了 2 秒沒回來"
		}
	}
	t0 := time.Now()
	got := get("a", t0)
	qa(t, "第一次讀到 a1", got == "a1", got)
	got = get("a", t0.Add(29*time.Second))
	qa(t, "30 秒內不重讀", got == "a1", got)
	mu.Lock()
	slow = true
	mu.Unlock()
	late := t0.Add(31 * time.Second)
	got = get("a", late)
	qa(t, "過期時先回舊值 a1，不等 git", got == "a1", got)
	got = get("b", late)
	qa(t, "a 還在讀的時候 b 不用等", got == "b1", got)
	close(block)
	got = ""
	for i := 0; i < 100 && got != "a2"; i++ {
		time.Sleep(20 * time.Millisecond)
		got = get("a", late)
	}
	qa(t, "背景讀完後換成 a2", got == "a2", got)
}
