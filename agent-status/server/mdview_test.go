package main

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestDocMarkdownView(t *testing.T) {
	statusDir, proj := t.TempDir(), t.TempDir()
	mustWrite(t, filepath.Join(proj, "README.md"), "# 標題\n")
	cwd, _ := json.Marshal(proj)
	mustWrite(t, filepath.Join(statusDir, "claude-s1.json"), `{"tool":"claude","session_id":"s1","state":"waiting","cwd":`+string(cwd)+`}`)
	h := docHandler(statusDir)
	get := func(target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h(rec, httptest.NewRequest("GET", "http://127.0.0.1:47100"+target, nil))
		return rec
	}
	check := func(name string, ok bool, actual string) {
		status := "PASS"
		if !ok {
			status = "FAIL"
			t.Fail()
		}
		fmt.Printf("QA_RESULT|STATUS:%s|EXPECTED:%s|ACTUAL:%s\n", status, name, actual)
	}
	view := get("/doc/s1/README.md")
	check(".md 回 HTML 頁", view.Code == 200 && strings.HasPrefix(view.Header().Get("Content-Type"), "text/html"),
		fmt.Sprint(view.Code, " ", view.Header().Get("Content-Type")))
	check("頁面載入 marked 與 md-view.js", strings.Contains(view.Body.String(), `src="/marked.umd.js"`) && strings.Contains(view.Body.String(), `src="/md-view.js"`),
		fmt.Sprint(len(view.Body.String()), " bytes"))
	csp := view.Header().Get("Content-Security-Policy")
	check("CSP 擋掉 md 裡的 inline script", strings.Contains(csp, "script-src 'self';"), csp)
	raw := get("/doc/s1/README.md?raw=1")
	check("?raw=1 回原文", raw.Code == 200 && raw.Body.String() == "# 標題\n" && strings.HasPrefix(raw.Header().Get("Content-Type"), "text/plain"),
		fmt.Sprintf("%d %q %s", raw.Code, raw.Body.String(), raw.Header().Get("Content-Type")))
}
