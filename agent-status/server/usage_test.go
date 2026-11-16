package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestParseClaudeUsage(t *testing.T) {
	out := `{"type":"system","subtype":"hook_started"}
not json
{"type":"control_response","response":{"subtype":"success","request_id":"u1","response":{"subscription_type":"pro","rate_limits_available":true,"rate_limits":{"five_hour":{"utilization":57,"resets_at":"2026-11-16T12:59:59.593868+00:00"},"seven_day":{"utilization":13.5,"resets_at":"2026-11-23T03:59:59.593887+00:00"}}}}}
`
	u, err := parseClaudeUsage([]byte(out))
	if err != nil || u == nil {
		t.Fatalf("parse failed: %v", err)
	}
	if u.Plan != "pro" {
		t.Errorf("plan = %q, want pro", u.Plan)
	}
	if u.FiveHour == nil || u.FiveHour.Percent != 57 || u.FiveHour.ResetsAt != 1794833999 {
		t.Errorf("five hour = %+v, want 57%% at 1794833999", u.FiveHour)
	}
	if u.Weekly == nil || u.Weekly.Percent != 13.5 || u.Weekly.ResetsAt != 1795406399 {
		t.Errorf("weekly = %+v, want 13.5%% at 1795406399", u.Weekly)
	}

	for name, bad := range map[string]string{
		"no response":    `{"type":"system"}`,
		"error response": `{"type":"control_response","response":{"subtype":"error","error":"unknown"}}`,
		"no limits":      `{"type":"control_response","response":{"subtype":"success","response":{"rate_limits_available":false}}}`,
	} {
		if u, err := parseClaudeUsage([]byte(bad)); err == nil {
			t.Errorf("%s: want error, got %+v", name, u)
		}
	}
}

func TestCodexUsage(t *testing.T) {
	dir := t.TempDir()
	day1 := filepath.Join(dir, "2026", "11", "15")
	day2 := filepath.Join(dir, "2026", "11", "16")
	old := `{"timestamp":"2026-11-15T01:00:00.000Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":5.0,"window_minutes":300,"resets_at":1794700000},"secondary":{"used_percent":1.0,"window_minutes":10080,"resets_at":1795100000},"plan_type":"plus"}}}`
	newer := `{"timestamp":"2026-11-16T08:20:00.000Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":90.0,"window_minutes":300,"resets_at":1794828428},"secondary":{"used_percent":40.0,"window_minutes":10080,"resets_at":1795167025},"plan_type":"plus"}}}
{"timestamp":"2026-11-16T08:23:30.031Z","type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":100.0,"window_minutes":300,"resets_at":1794828428},"secondary":{"used_percent":42.0,"window_minutes":10080,"resets_at":1795167025},"plan_type":"plus"}}}
{"timestamp":"2026-11-16T08:23:31.000Z","type":"event_msg","payload":{"type":"token_count","rate_limits":null}}
{"timestamp":"2026-11-16T08:23:32.000Z","type":"response_item","payload":{"type":"message"}}`
	mustWrite(t, filepath.Join(day1, "rollout-a.jsonl"), old)
	mustWrite(t, filepath.Join(day2, "rollout-b.jsonl"), newer)
	now := time.Now()
	os.Chtimes(filepath.Join(day1, "rollout-a.jsonl"), now.Add(-time.Hour), now.Add(-time.Hour))
	// A newer log without any rate limits must not hide the older reading.
	mustWrite(t, filepath.Join(day2, "rollout-c.jsonl"), `{"timestamp":"2026-11-16T09:00:00.000Z","type":"session_meta","payload":{}}`)
	os.Chtimes(filepath.Join(day2, "rollout-c.jsonl"), now.Add(time.Minute), now.Add(time.Minute))

	u := codexUsage(dir)
	if u == nil {
		t.Fatal("codexUsage returned nil")
	}
	if u.Plan != "plus" {
		t.Errorf("plan = %q, want plus", u.Plan)
	}
	if u.FiveHour == nil || u.FiveHour.Percent != 100 || u.FiveHour.ResetsAt != 1794828428 {
		t.Errorf("five hour = %+v, want 100%% at 1794828428", u.FiveHour)
	}
	if u.Weekly == nil || u.Weekly.Percent != 42 || u.Weekly.ResetsAt != 1795167025 {
		t.Errorf("weekly = %+v, want 42%% at 1795167025", u.Weekly)
	}
	if want := time.Date(2026, 11, 16, 8, 23, 30, 31e6, time.UTC).Unix(); u.UpdatedAt != want {
		t.Errorf("updated_at = %d, want %d", u.UpdatedAt, want)
	}

	if u := codexUsage(filepath.Join(dir, "missing")); u != nil {
		t.Errorf("missing folder: want nil, got %+v", u)
	}
}
