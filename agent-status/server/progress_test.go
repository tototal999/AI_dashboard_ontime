package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestTaskProgress(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "task-progress")
	os.MkdirAll(sub, 0o755)
	const good = `{"at":1,"rows":[{"type":"VIEW","done":1,"all":2,"note":"","pending":[{"name":"V","state":"等待","reason":""}]}]}`
	os.WriteFile(filepath.Join(sub, "good.json"), []byte(good), 0o644)
	os.WriteFile(filepath.Join(sub, "broken.json"), []byte(`{"at":`), 0o644)
	os.WriteFile(filepath.Join(dir, "secret.json"), []byte(`{"at":2}`), 0o644)
	os.WriteFile(filepath.Join(dir, "remote-tasks.txt"), []byte("V:=HOST1"), 0o644)
	ps := func(ctx context.Context, script string, env ...string) ([]byte, error) {
		return []byte(`[{"path":"\\","name":"good"},{"path":"\\","name":"broken"},{"path":"\\","name":"none"},{"path":"\\","name":"../secret"}]`), nil
	}
	h := tasksHandler(&taskLists{dir: dir, ps: ps})
	get := func(query string) map[string]string {
		w := httptest.NewRecorder()
		h(w, httptest.NewRequest("GET", "/api/tasks"+query, nil))
		var v TaskReply
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
			t.Fatal(err)
		}
		m := map[string]string{}
		for _, x := range v.Tasks {
			m[x.Name] = string(x.Progress)
		}
		return m
	}
	m := get("")
	qaEq(t, "progress file is attached", good, m["good"])
	qaEq(t, "broken file is left out", "", m["broken"])
	qaEq(t, "no file", "", m["none"])
	qaEq(t, "name cannot leave the folder", "", m["../secret"])
	qaEq(t, "remote task of the same name", "", get("?host=V:")["good"])
}
