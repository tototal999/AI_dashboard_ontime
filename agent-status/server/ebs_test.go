package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadEbs(t *testing.T) {
	dir := t.TempDir()
	if got := readEbs(dir); got != "" {
		t.Errorf("no file: got %q", got)
	}
	os.WriteFile(filepath.Join(dir, "ebs-query.txt"), []byte("\xef\xbb\xbfscript = C:\\x y\\query.py\r\n"), 0o644)
	if got := readEbs(dir); got != `C:\x y\query.py` {
		t.Errorf("got %q", got)
	}
}

func TestHeaderComment(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"block", "PROCEDURE X (A OUT NUMBER) /* one line */\nIS\n   /*=====\n   program name: x\n     detail\n   -------\n   modified by : jim\n   =====*/\nBEGIN", "program name: x\n  detail\n\nmodified by : jim"},
		{"hint is not a comment", "SELECT /*+ parallel(a\nb\nc\nd) */ 1", ""},
		{"dashes", "PROCEDURE X IS\n-- daily job\n-- for PO\nBEGIN\n-- later", "daily job\nfor PO"},
		{"none", "PROCEDURE X IS\nBEGIN\nNULL;\nEND;", ""},
		{"disabled code", "SELECT A\n/* CASE\n WHEN B\n THEN C\nEND */\nFROM T", ""},
		{"note inside the code", "TRIGGER X\nBEGIN\n-- update the total\nNULL;", ""},
		{"block far below", "PROCEDURE X IS\n" + strings.Repeat("NULL;\n", 100) + "/*\na\nb\nc\n*/", ""},
		{"cut off", "/*\na\nb\nc", "a\nb\nc\n…"},
	} {
		if got := headerComment(c.src); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// fakeEbs answers like query.py and counts how often the object list is read.
func fakeEbs(t *testing.T, lists *int) *ebsBoard {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ebs-query.txt"), []byte("script=q.py"), 0o644)
	return &ebsBoard{dir: dir, run: func(script, db, sql string) (*ebsRows, error) {
		switch {
		case script != "q.py":
			t.Errorf("script %q", script)
		case strings.Contains(sql, "all_objects"):
			*lists++
			return &ebsRows{Synced: "2026-12-24 12:31:09", Rows: [][]any{
				{"SUNONDEMO0001_1_P", "PROCEDURE", "VALID", "2026-08-11 11:43:59"},
				{"SUNONDEMO0001_P", "PROCEDURE", "VALID", "2026-08-11 11:45:31"},
				{"SUNON_A_SUNONDEMO0001_P", "PROCEDURE", "INVALID", ""},
				{"SUNON_X_V", "VIEW", "VALID", "2026-08-11 11:45:31"},
			}}, nil
		case db == "analysis" && strings.Contains(sql, "SUNONDEMO0001_P'"):
			return &ebsRows{Rows: [][]any{{"2026-09-27 19:47:59", float64(1), "同步採購單", nil}}}, nil
		case db == "analysis":
			return &ebsRows{Rows: [][]any{}}, nil
		case strings.Contains(sql, "all_dependencies") && strings.Contains(sql, "= 'SUNONDEMO0001_P'"):
			return &ebsRows{Rows: [][]any{{"APPS", "SUNON_CALLER_PKG", "PACKAGE"}, {"OTHER", "CALLER_V", "VIEW"}}}, nil
		case strings.Contains(sql, "all_dependencies"):
			return nil, errors.New("snapshot busy")
		case db == "prod_prgman" && strings.Contains(sql, "sunon_custom_all") && strings.Contains(sql, "'SUNONDEMO0001_P'"):
			return &ebsRows{Rows: [][]any{{"SUNONDEMO0001_P:示範", "需求說明", nil, "user01", "王小明"}}}, nil
		case db == "prod_prgman" && strings.Contains(sql, "fnd_conc_programs") && strings.Contains(sql, "'SUNONDEMO0001_P'"):
			return &ebsRows{Rows: [][]any{{"DEMO_CP", "示範報表", "Y"}, {"DEMO_OLD", "舊的", "N"}}}, nil
		case db == "prod_prgman":
			return &ebsRows{Rows: [][]any{}}, nil
		case db == "prod":
			return &ebsRows{Rows: [][]any{{"PROCEDURE", "PROCEDURE X IS\n"}, {"PROCEDURE", "/*\na\nb\nc\n*/\n"}}}, nil
		}
		return nil, errors.New("unexpected " + sql)
	}}
}

func getEbs(h http.HandlerFunc, url string, v any) int {
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest("GET", url, nil))
	json.Unmarshal(w.Body.Bytes(), v)
	return w.Code
}

func TestEbsSearch(t *testing.T) {
	lists := 0
	b := fakeEbs(t, &lists)
	var got ebsList
	getEbs(b.search, "/api/ebs?q=sunondemo0001_p", &got)
	if !got.Configured || got.Total != 2 || got.Items[0].Name != "SUNONDEMO0001_P" || got.Items[1].Status != "INVALID" {
		t.Errorf("exact name must come first: %+v", got)
	}
	getEbs(b.search, "/api/ebs?q=0001", &got)
	if got.Total != 3 || lists != 1 {
		t.Errorf("total %d, list read %d times, want 3 and 1", got.Total, lists)
	}
	for query, want := range map[string]int{"q=0001&type=PROCEDURE": 3, "q=0001&type=VIEW": 0, "type=VIEW": 1, "q=": 0} {
		if getEbs(b.search, "/api/ebs?"+query, &got); got.Total != want {
			t.Errorf("%s: total %d, want %d", query, got.Total, want)
		}
	}
	var none ebsList
	getEbs((&ebsBoard{dir: t.TempDir()}).search, "/api/ebs?q=x", &none)
	if none.Configured {
		t.Error("configured without ebs-query.txt")
	}
}

func TestEbsObject(t *testing.T) {
	lists := 0
	b := fakeEbs(t, &lists)
	var got ebsDetail
	getEbs(b.object, "/api/ebs/object?name=SUNONDEMO0001_P&type=PROCEDURE", &got)
	if got.Report == nil || !got.Report.Current || got.Report.Summary != "同步採購單" || got.Header != "a\nb\nc" {
		t.Errorf("got %+v %+v", got, got.Report)
	}
	if len(got.Registered) != 1 || got.Registered[0] != (ebsRegistered{"SUNONDEMO0001_P:示範", "需求說明", "", "user01", "王小明"}) {
		t.Errorf("registered %+v", got.Registered)
	}
	if len(got.Concurrent) != 2 || got.Concurrent[0] != (ebsConcurrent{"DEMO_CP", "示範報表", true}) || got.Concurrent[1].Enabled {
		t.Errorf("concurrent %+v", got.Concurrent)
	}
	if len(got.UsedBy) != 2 || got.UsedBy[0] != (ebsUse{"APPS", "SUNON_CALLER_PKG", "PACKAGE"}) || got.UsedError != "" {
		t.Errorf("used by %+v %q", got.UsedBy, got.UsedError)
	}
	var none ebsDetail
	getEbs(b.object, "/api/ebs/object?name=SUNONDEMO0001_1_P&type=PROCEDURE", &none)
	if none.Report != nil {
		t.Errorf("report without a row: %+v", none.Report)
	}
	// One failed query does not hide the other answers.
	if none.UsedError != "snapshot busy" || none.Header != "a\nb\nc" || none.Registered == nil || len(none.Registered) != 0 || none.RegisteredError != "" {
		t.Errorf("got %+v", none)
	}
	for _, u := range []string{"name=X'%20OR%201=1&type=PROCEDURE", "name=SUNONX&type=TABLE", "name=&type=VIEW"} {
		if code := getEbs(b.object, "/api/ebs/object?"+u, &got); code != http.StatusBadRequest {
			t.Errorf("%s: HTTP %d, want 400", u, code)
		}
	}
}

func TestEbsSource(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "ebs-query.txt"), []byte("script=q.py"), 0o644)
	long := strings.Repeat("NULL;\n", 1000)
	b := &ebsBoard{dir: dir, run: func(script, db, sql string) (*ebsRows, error) {
		switch {
		case db != "prod" || !strings.Contains(sql, "LIMIT"):
			t.Errorf("db %q, sql %q", db, sql)
		case strings.Contains(sql, "'SUNON_DEMO_PKG'") && strings.Contains(sql, "'PACKAGE','PACKAGE BODY'"):
			return &ebsRows{Rows: [][]any{{"PACKAGE", "PACKAGE X IS\n"}, {"PACKAGE", "END;"}, {"PACKAGE BODY", long}, {"PACKAGE BODY", "END;"}}}, nil
		case strings.Contains(sql, "view_name = 'SUNON_X_V'") && !strings.Contains(sql, "substr"):
			return &ebsRows{Rows: [][]any{{"VIEW", "SELECT 1\nFROM dual"}}}, nil
		case strings.Contains(sql, "'SUNONBUSY_P'"):
			return nil, errors.New("snapshot busy")
		}
		return &ebsRows{Rows: [][]any{}}, nil
	}}
	get := func(name, typ string) (v ebsSource) {
		if code := getEbs(b.source, "/api/ebs/source?name="+name+"&type="+typ, &v); code != http.StatusOK {
			t.Errorf("%s: HTTP %d", name, code)
		}
		return
	}
	// Spec and body stay apart, because the line numbers of Oracle errors start at 1 in each.
	if got := get("SUNON_DEMO_PKG", "PACKAGE"); len(got.Parts) != 2 || got.Parts[0] != (ebsPart{"PACKAGE", "PACKAGE X IS\nEND;"}) || got.Parts[1] != (ebsPart{"PACKAGE BODY", long + "END;"}) {
		t.Errorf("package: %d parts", len(got.Parts))
	}
	if got := get("SUNON_X_V", "VIEW"); len(got.Parts) != 1 || got.Parts[0].Text != "SELECT 1\nFROM dual" {
		t.Errorf("view: %+v", got)
	}
	if got := get("SUNONBUSY_P", "PROCEDURE"); got.Error != "snapshot busy" {
		t.Errorf("error: %+v", got)
	}
	if got := get("SUNONGONE_P", "PROCEDURE"); got.Parts == nil || len(got.Parts) != 0 || got.Error != "" {
		t.Errorf("not found: %+v", got)
	}
	var v ebsSource
	for _, u := range []string{"name=X'%20OR%201=1&type=PROCEDURE", "name=SUNONX&type=TABLE"} {
		if code := getEbs(b.source, "/api/ebs/source?"+u, &v); code != http.StatusBadRequest {
			t.Errorf("%s: HTTP %d, want 400", u, code)
		}
	}
	if code := getEbs((&ebsBoard{dir: t.TempDir()}).source, "/api/ebs/source?name=SUNONX&type=VIEW", &v); code != http.StatusNotFound {
		t.Errorf("not configured: HTTP %d, want 404", code)
	}
}
