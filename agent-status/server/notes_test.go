package main

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeNotes makes a settings folder and a notes folder with made-up notes.
func fakeNotes(t *testing.T) (*notesBoard, string) {
	t.Helper()
	dir, md := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(dir, "po-notes.txt"), []byte("\xef\xbb\xbfdir = "+md+"\r\n"), 0o644)
	os.Mkdir(filepath.Join(md, "images"), 0o755)
	os.Mkdir(filepath.Join(md, "_bak"), 0o755)
	os.Mkdir(filepath.Join(md, "files"), 0o755)
	for name, body := range map[string]string{
		"001_alpha.md":     "# Alpha\n\n> **語意用途**：說明匯率怎麼補\n\n內文\n  select DEMO_TABLE from x\n",
		"002_有 空白.md":      "# 測試 匯率\n\n> **語意用途**：別的事\n",
		"003_gamma.md":     "# Gamma\n\n沒有用途\n這裡提到匯率 demo_table\n<img src=x onerror=alert(1)>\n",
		"_index.md":        "# 匯率 索引\n",
		"notes.txt":        "匯率",
		"_bak/001_a.md":    "# 匯率 舊版\n",
		"images/001_1.png": "PNG",
		"images/001_2.emf": "EMF",
		"files/001_1_報告.html": "<script>1</script>",
		"files/001_2_a.sql": "select 1",
		"files/other.sql": "no",
	} {
		os.WriteFile(filepath.Join(md, filepath.FromSlash(name)), []byte(body), 0o644)
	}
	return &notesBoard{dir: dir}, md
}

func findNotes(b *notesBoard, q string) (got noteList) {
	w := httptest.NewRecorder()
	b.search(w, httptest.NewRequest("GET", "/api/notes?q="+strings.ReplaceAll(q, " ", "%20"), nil))
	json.Unmarshal(w.Body.Bytes(), &got)
	return
}

func noteFiles(l noteList) string {
	var s []string
	for _, n := range l.Items {
		s = append(s, n.File[:3])
	}
	return strings.Join(s, ",")
}

func TestNotesSearch(t *testing.T) {
	b, md := fakeNotes(t)
	for _, c := range []struct{ q, want string }{
		{"匯率", "002,001,003"}, // title, then purpose, then text; no _index.md and no _bak
		{"DEMO_table", "001,003"},
		{"demo_table 匯率", "001,003"}, // every word, in any order
		{"沒有這個字", ""},
		{"", ""},
	} {
		got := findNotes(b, c.q)
		if !got.Configured || got.Error != "" || noteFiles(got) != c.want || got.Total != len(got.Items) {
			t.Errorf("%q: got %q %+v, want %q", c.q, noteFiles(got), got, c.want)
		}
	}
	got := findNotes(b, "demo_table")
	if len(got.Items) != 2 || got.Items[0].Title != "Alpha" || got.Items[0].Purpose != "說明匯率怎麼補" || got.Items[0].Line != "select DEMO_TABLE from x" {
		t.Errorf("item: %+v", got.Items)
	}
	// A note edited, added or removed outside the board shows up in the next search.
	path := filepath.Join(md, "003_gamma.md")
	os.WriteFile(path, []byte("# Gamma\n新內容\n"), 0o644)
	os.Chtimes(path, time.Now(), time.Now().Add(time.Minute))
	os.WriteFile(filepath.Join(md, "004_new.md"), []byte("# 新內容\n"), 0o644)
	os.Remove(filepath.Join(md, "001_alpha.md"))
	if got := noteFiles(findNotes(b, "新內容")); got != "004,003" {
		t.Errorf("after edit: %q", got)
	}
	if got := noteFiles(findNotes(b, "匯率")); got != "002" {
		t.Errorf("after delete: %q", got)
	}
}

func TestNotesLimit(t *testing.T) {
	b, md := fakeNotes(t)
	for i := 100; i < 100+notesMaxItems+5; i++ {
		os.WriteFile(filepath.Join(md, string(rune('0'+i/100))+string(rune('0'+i/10%10))+string(rune('0'+i%10))+"_x.md"), []byte("# many\n"), 0o644)
	}
	if got := findNotes(b, "many"); got.Total != notesMaxItems+5 || len(got.Items) != notesMaxItems {
		t.Errorf("total %d, items %d", got.Total, len(got.Items))
	}
}

func TestNotesGroups(t *testing.T) {
	b, md := fakeNotes(t)
	if got := findNotes(b, ""); len(got.Groups) != 0 {
		t.Errorf("no po-groups.txt: %+v", got.Groups)
	}
	os.WriteFile(filepath.Join(b.dir, "po-groups.txt"), []byte("\xef\xbb\xbf# 說明=x\r\n請購 = 請購, PR\r\n空的=\r\n採購=採購,PO\r\n匯率=匯率\r\n沒用到=zzz\r\n"), 0o644)
	for name, body := range map[string]string{
		"004_a.md": "# pr轉PO\n",                           // both: the first one in the text wins
		"005_b.md": "# PO轉PR\n",                           // not the first one in the file
		"006_c.md": "# PRICE 與 SPO\n",                     // part of a longer word
		"007_d.md": "# 說明\n\n> **語意用途**：查 PO_LINES 的請購\n", // the purpose counts when the title says nothing
		"008_e.md": "# PO_單\n\n> **語意用途**：請購\n",           // the title goes first
	} {
		os.WriteFile(filepath.Join(md, name), []byte(body), 0o644)
	}
	got, s := findNotes(b, ""), ""
	for _, g := range got.Groups {
		s += g.Name + ":" + noteFiles(noteList{Items: g.Items}) + " "
	}
	if want := "請購:004,007 採購:005,008 匯率:001,002 其他:003,006 "; s != want || got.Total != 8 {
		t.Errorf("got %q total %d, want %q", s, got.Total, want)
	}
	if got := findNotes(b, "PO"); len(got.Groups) != 0 || len(got.Items) == 0 {
		t.Errorf("a search is not grouped: %+v", got)
	}
}

func TestNotesRecent(t *testing.T) {
	b, md := fakeNotes(t)
	os.WriteFile(filepath.Join(b.dir, "po-groups.txt"), []byte("匯率=匯率\n"), 0o644)
	days := func(name string, n float64) string {
		at := time.Now().Add(-time.Duration(n * 24 * float64(time.Hour)))
		os.Chtimes(filepath.Join(md, name), at, at)
		return at.Format("2006-01-02")
	}
	days("001_alpha.md", 1)
	days("002_有 空白.md", 7.1)
	date := days("003_gamma.md", 6.9)
	for _, c := range []struct{ q, want string }{
		{"&recent=1", "003,001"}, // highest number first, not by date or subject
		{"匯率&recent=1", "003,001"},
		{"alpha&recent=1", "001"},
		{"測試&recent=1", ""},
		{"匯率", "002,001,003"}, // without the filter nothing changes
	} {
		got := findNotes(b, c.q)
		if noteFiles(got) != c.want || got.Total != len(got.Items) || len(got.Groups) != 0 {
			t.Errorf("%q: got %q total %d groups %d, want %q", c.q, noteFiles(got), got.Total, len(got.Groups), c.want)
		}
	}
	if got := findNotes(b, "&recent=1"); len(got.Items) == 0 || got.Items[0].Date != date {
		t.Errorf("date: %+v, want %s", got.Items, date)
	}
}

// Deleting moves the note to _bak, and only a DELETE for a note does it.
func TestNotesDelete(t *testing.T) {
	b, md := fakeNotes(t)
	call := func(method, file string) int {
		w := httptest.NewRecorder()
		b.search(w, httptest.NewRequest(method, "/api/notes?file="+url.QueryEscape(file), nil))
		return w.Code
	}
	for _, m := range []string{"GET", "POST"} {
		call(m, "001_alpha.md")
	}
	for _, file := range []string{"", "_index.md", "notes.txt", "009_none.md", "_bak/001_a.md", `001_..\..\x.md`, "files/001_2_a.sql"} {
		if code := call("DELETE", file); code != 404 {
			t.Errorf("%q: %d, want 404", file, code)
		}
	}
	if got := findNotes(b, "匯率"); got.Total != 3 {
		t.Errorf("nothing deleted yet: %d", got.Total)
	}
	body, _ := os.ReadFile(filepath.Join(md, "002_有 空白.md"))
	if code := call("DELETE", "002_有 空白.md"); code != 204 {
		t.Errorf("delete: %d", code)
	}
	if got := noteFiles(findNotes(b, "匯率")); got != "001,003" {
		t.Errorf("after delete: %q", got)
	}
	kept, _ := filepath.Glob(filepath.Join(md, "_bak", "002_有 空白.md.deleted.*"))
	if len(kept) != 1 {
		t.Fatalf("kept in _bak: %v", kept)
	}
	if got, _ := os.ReadFile(kept[0]); string(got) != string(body) {
		t.Errorf("content changed: %q", got)
	}
}

func TestNotesNotSet(t *testing.T) {
	b := &notesBoard{dir: t.TempDir()}
	if got := findNotes(b, "x"); got.Configured || got.Items == nil {
		t.Errorf("no file: %+v", got)
	}
	os.WriteFile(filepath.Join(b.dir, "po-notes.txt"), []byte("dir="+filepath.Join(b.dir, "gone")), 0o644)
	if got := findNotes(b, "x"); !got.Configured || got.Error == "" {
		t.Errorf("folder missing: %+v", got)
	}
}

// An HTML file from a workbook opens apart from the board; every other type is a download.
func TestNotesFile(t *testing.T) {
	b, _ := fakeNotes(t)
	for _, c := range []struct {
		path, ctype string
		code        int
		download    bool
	}{
		{"/note/files/001_1_%E5%A0%B1%E5%91%8A.html", "text/html", 200, false},
		{"/note/files/001_2_a.sql", "application/octet-stream", 200, true},
		{"/note/files/other.sql", "", 404, false},
		{"/note/files/001_3_none.sql", "", 404, false},
		{"/note/files/..%5C001_alpha.md", "", 404, false},
		{"/note/files/001_1_..%5C..%5C001_alpha.md", "", 404, false},
		{"/note/files/001_1_..%2f001_alpha.md", "", 404, false},
	} {
		w := httptest.NewRecorder()
		b.page(w, httptest.NewRequest("GET", c.path, nil))
		h := w.Header()
		if w.Code != c.code || c.code == 200 && !strings.HasPrefix(h.Get("Content-Type"), c.ctype) || strings.HasPrefix(h.Get("Content-Disposition"), "attachment") != c.download {
			t.Errorf("%s: %d %q %q", c.path, w.Code, h.Get("Content-Type"), h.Get("Content-Disposition"))
		}
		csp := h.Get("Content-Security-Policy")
		if c.code == 200 && (!strings.HasPrefix(csp, "sandbox") || strings.Contains(csp, "same-origin") || !strings.Contains(csp, "connect-src 'none'") || !strings.Contains(csp, "form-action 'none'")) {
			t.Errorf("%s: CSP %q", c.path, csp)
		}
	}
}

func TestNotesPage(t *testing.T) {
	b, _ := fakeNotes(t)
	for _, c := range []struct {
		path, ctype, body string
		code              int
	}{
		{"/note/003_gamma.md", "text/html", "md-view.js", 200},
		{"/note/003_gamma.md?raw=1", "text/plain", "onerror", 200},
		{"/note/002_%E6%9C%89%20%E7%A9%BA%E7%99%BD.md?raw=1", "text/plain", "測試", 200},
		{"/note/images/001_1.png", "image/png", "PNG", 200},
		{"/note/images/001_2.emf", "", "", 404},
		{"/note/images/..%5C001_alpha.md", "", "", 404},
		{"/note/images/..%2f001_alpha.md", "", "", 404},
		{"/note/_index.md?raw=1", "", "", 404},
		{"/note/_bak/001_a.md?raw=1", "", "", 404},
		{"/note/001_..%5C..%5Cx.md?raw=1", "", "", 404},
		{"/note/009_none.md", "", "", 404},
		{"/note/", "", "", 404},
	} {
		w := httptest.NewRecorder()
		b.page(w, httptest.NewRequest("GET", c.path, nil))
		if w.Code != c.code || !strings.HasPrefix(w.Header().Get("Content-Type"), c.ctype) || !strings.Contains(w.Body.String(), c.body) {
			t.Errorf("%s: %d %s", c.path, w.Code, w.Header().Get("Content-Type"))
		}
		if csp := w.Header().Get("Content-Security-Policy"); w.Code == 200 && csp == "" {
			t.Errorf("%s: no CSP", c.path)
		} else if c.ctype == "text/html" && csp != mdViewCSP {
			t.Errorf("%s: CSP %q", c.path, csp)
		}
	}
}

// Numbers go past 999 without padding: 1000 comes after 999, and its files open too.
func TestNotesFourDigits(t *testing.T) {
	b, md := fakeNotes(t)
	os.WriteFile(filepath.Join(md, "999_y.md"), []byte("# 千號\n"), 0o644)
	os.WriteFile(filepath.Join(md, "1000_z.md"), []byte("# 千號\n"), 0o644)
	os.WriteFile(filepath.Join(md, "files", "1000_1_a.sql"), []byte("select 1"), 0o644)
	files := func(q string) string {
		s := []string{}
		for _, n := range findNotes(b, q).Items {
			s = append(s, n.File)
		}
		return strings.Join(s, ",")
	}
	code := func(path string) string {
		w := httptest.NewRecorder()
		b.page(w, httptest.NewRequest("GET", path, nil))
		return strconv.Itoa(w.Code)
	}
	for _, c := range []struct{ name, want, got string }{
		{"search order", "999_y.md,1000_z.md", files("千號")},
		{"recent order", "1000_z.md,999_y.md", files("千號&recent=1")},
		{"note page", "200", code("/note/1000_z.md?raw=1")},
		{"embedded file", "200", code("/note/files/1000_1_a.sql")},
		{"two digits stay out", "404", code("/note/files/10_1_a.sql")},
	} {
		status := "PASS"
		if c.got != c.want {
			status = "FAIL"
			t.Fail()
		}
		t.Logf("QA_RESULT|STATUS:%s|%s|EXPECTED:%s|ACTUAL:%s", status, c.name, c.want, c.got)
	}
}
