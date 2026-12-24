package main

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskGroups(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "task-groups.txt"),
		"\xef\xbb\xbf# comment\r\nBad=備份\r\nOk = 日常 \r\nbad=重複的名稱\r\nnoequals\r\n=沒有名稱\r\nEmpty=\r\nGone=沒有這個排程\r\n")
	f := &fakePS{}
	ls := &taskLists{dir: dir, ps: f.run}
	get := func() (names string, groups string) {
		w := httptest.NewRecorder()
		tasksHandler(ls)(w, httptest.NewRequest("GET", "/api/tasks", nil))
		var r TaskReply
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		list := []string{}
		for _, x := range r.Tasks {
			list = append(list, x.Name+":"+x.Group)
		}
		return strings.Join(list, " "), strings.Join(r.Groups, ",")
	}
	names, groups := get()
	qaEq(t, "groups in file order, only those with a task", "備份,日常", groups)
	qaEq(t, "Bad (first line wins, case ignored)", true, strings.Contains(names, "Bad:備份"))
	qaEq(t, "Ok (spaces trimmed)", true, strings.Contains(names, "Ok:日常"))

	// The file is read on every request, while the task list itself stays cached.
	mustWrite(t, filepath.Join(dir, "task-groups.txt"), "Ok=日常\n")
	names, groups = get()
	qaEq(t, "changed file: groups", "日常", groups)
	qaEq(t, "changed file: Bad has no group now", true, strings.HasSuffix(names, "Bad:") || strings.Contains(names, "Bad: "))
	qaEq(t, "task list read once", 1, len(f.listed))

	ls = &taskLists{dir: t.TempDir(), ps: f.run}
	_, groups = get()
	qaEq(t, "no file: no groups", "", groups)
}
