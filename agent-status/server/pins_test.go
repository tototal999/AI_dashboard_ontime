package main

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPinsHandler(t *testing.T) {
	h := pinsHandler(t.TempDir())
	call := func(method, body string) (int, string) {
		req := httptest.NewRequest(method, "http://127.0.0.1:47100/api/pins", strings.NewReader(body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}
	check := func(name, expected, actual string) {
		status := "PASS"
		if expected != actual {
			status = "FAIL"
			t.Fail()
		}
		fmt.Printf("QA_RESULT|STATUS:%s|EXPECTED:%s %s|ACTUAL:%s\n", status, name, expected, actual)
	}
	code, body := call("GET", "")
	check("沒存過時 GET", "200 null", fmt.Sprint(code, " ", body))
	code, _ = call("PUT", `["a","b"]`)
	check("PUT 兩筆", "204", fmt.Sprint(code))
	code, body = call("GET", "")
	check("PUT 後 GET", `200 ["a","b"]`, fmt.Sprint(code, " ", body))
	code, _ = call("PUT", `{`)
	check("PUT 壞 JSON", "400", fmt.Sprint(code))
	code, _ = call("PUT", `[1]`)
	check("PUT 非字串", "400", fmt.Sprint(code))
	code, body = call("GET", "")
	check("壞資料沒覆蓋", `200 ["a","b"]`, fmt.Sprint(code, " ", body))
	code, _ = call("PUT", `[]`)
	check("PUT 清空", "204", fmt.Sprint(code))
	code, body = call("GET", "")
	check("清空後 GET", "200 []", fmt.Sprint(code, " ", body))
}
