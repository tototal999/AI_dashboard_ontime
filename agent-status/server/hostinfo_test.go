package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestHostInfo(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "remote-tasks.txt"), "V:=PC-REMOTE-01\nW:=PC-REMOTE-02\n")
	envs := []string{}
	ls := &taskLists{dir: dir, ps: func(ctx context.Context, script string, env ...string) ([]byte, error) {
		envs = append(envs, strings.Join(env, "|"))
		if len(env) > 0 && env[0] == "AS_HOST=PC-REMOTE-02" {
			return nil, errors.New("RPC 伺服器無法使用")
		}
		return []byte(`{"name":"PC-REMOTE-01","cpu":"Demo CPU","cores":8,"threads":16,"load":7,"ram":34359738368,"ram_free":17179869184,"disks":[{"name":"C:","label":"","size":100,"free":40}]}`), nil
	}}
	get := func(url string) (int, string) {
		w := httptest.NewRecorder()
		hostInfoHandler(ls)(w, httptest.NewRequest("GET", url, nil))
		return w.Code, w.Body.String()
	}
	code, body := get("/api/tasks/host?host=V:")
	var v HostInfo
	json.Unmarshal([]byte(body), &v)
	if code != http.StatusOK || v.CPU != "Demo CPU" || v.Threads != 16 || v.RAM != 34359738368 || len(v.Disks) != 1 || v.Disks[0].Free != 40 || v.At == 0 {
		t.Errorf("remote: status %d, %+v", code, v)
	}
	if code, _ := get("/api/tasks/host"); code != http.StatusOK {
		t.Errorf("this computer: status %d", code)
	}
	if code, body := get("/api/tasks/host?host=W:"); code != http.StatusBadGateway || !strings.Contains(body, "RPC 伺服器無法使用") {
		t.Errorf("unreachable: status %d, %s", code, body)
	}
	if code, _ := get("/api/tasks/host?host=X:"); code != http.StatusNotFound {
		t.Errorf("unknown host: status %d, want 404", code)
	}
	// The computer name reaches PowerShell only from remote-tasks.txt.
	if got := strings.Join(envs, ","); got != "AS_HOST=PC-REMOTE-01,AS_HOST=,AS_HOST=PC-REMOTE-02" {
		t.Errorf("env = %q", got)
	}
}
