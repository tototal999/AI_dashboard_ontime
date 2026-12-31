package main

import (
	"context"
	"testing"
	"time"
)

// A request that waited for a slow read takes its answer; the 10 seconds count from the end of the read.
func TestTaskListSlowRead(t *testing.T) {
	reads := 0
	l := &taskList{host: "PC-REMOTE-01", ps: func(context.Context, string, ...string) ([]byte, error) {
		reads++
		time.Sleep(300 * time.Millisecond)
		return []byte("[]"), nil
	}}
	now := time.Now()
	l.get(now)
	for _, c := range []struct {
		name  string
		after time.Duration
		want  int
	}{{"10.1 s after the start, 9.8 s after the end", 10100 * time.Millisecond, 1}, {"12 s after the start", 12 * time.Second, 2}} {
		l.get(now.Add(c.after))
		status := "PASS"
		if reads != c.want {
			status = "FAIL"
			t.Fail()
		}
		t.Logf("QA_RESULT|STATUS:%s|%s|EXPECTED:%d reads|ACTUAL:%d reads", status, c.name, c.want, reads)
	}
}
