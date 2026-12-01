package main

import (
	"testing"
	"time"
)

func TestParseAgyUsage(t *testing.T) {
	out := `{"conversation_id":"","status":"SUCCESS","response":"...","command":{"name":"usage","data":{"description":"...","groups":[` +
		`{"name":"Gemini Models","buckets":[` +
		`{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.5,"reset_time":"2026-12-04T09:24:41Z"},` +
		`{"id":"gemini-5h","window":"5h","remaining_fraction":0.75,"reset_time":"2026-12-01T06:18:38Z"}]},` +
		`{"name":"Claude and GPT models","buckets":[` +
		`{"id":"3p-weekly","window":"weekly","remaining_fraction":1,"reset_time":"2026-12-08T03:02:09Z"},` +
		`{"id":"3p-5h","window":"5h","remaining_fraction":0,"reset_time":"2026-12-01T08:02:09Z"}]}]}}}`
	u, err := parseAgyUsage([]byte(out))
	if err != nil || u == nil {
		t.Fatalf("parse failed: %v", err)
	}
	if len(u.Groups) != 2 {
		t.Fatalf("groups = %+v, want 2", u.Groups)
	}
	at := func(s string) int64 { v, _ := time.Parse(time.RFC3339, s); return v.Unix() }
	want := []struct {
		name         string
		five, weekly float64
		fiveAt, wkAt int64
	}{
		{"Gemini Models", 25, 50, at("2026-12-01T06:18:38Z"), at("2026-12-04T09:24:41Z")},
		{"Claude and GPT models", 100, 0, at("2026-12-01T08:02:09Z"), at("2026-12-08T03:02:09Z")},
	}
	for i, w := range want {
		g := u.Groups[i]
		if g.Name != w.name {
			t.Errorf("group %d name = %q, want %q", i, g.Name, w.name)
		}
		if g.FiveHour == nil || g.FiveHour.Percent != w.five || g.FiveHour.ResetsAt != w.fiveAt {
			t.Errorf("%s five hour = %+v, want %v%% at %d", w.name, g.FiveHour, w.five, w.fiveAt)
		}
		if g.Weekly == nil || g.Weekly.Percent != w.weekly || g.Weekly.ResetsAt != w.wkAt {
			t.Errorf("%s weekly = %+v, want %v%% at %d", w.name, g.Weekly, w.weekly, w.wkAt)
		}
	}

	for name, bad := range map[string]string{
		"not json":  `not json`,
		"failed":    `{"status":"ERROR","response":"not signed in"}`,
		"no groups": `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[]}}}`,
	} {
		if u, err := parseAgyUsage([]byte(bad)); err == nil {
			t.Errorf("%s: want error, got %+v", name, u)
		}
	}
}

func TestFetchAgyUsageMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := fetchAgyUsage(); err == nil || err.Error() != msgAgyMissing {
		t.Errorf("err = %v, want %q", err, msgAgyMissing)
	}
}
