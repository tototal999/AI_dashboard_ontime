package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The limit on a Claude Code card is the auto-compact window set for the model that session runs.
func TestClaudeWindow(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(home, "projects", "C--demo")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, "settings.json"),
		`{"model":"model-a","modelSettings":{"model-a":{"autoCompactWindow":600000},"model-b":{"autoCompactWindow":400000}}}`)
	line := func(model, side string) string {
		return `{"type":"assistant","isSidechain":` + side + `,"message":{"model":"` + model + `"}}` + "\n"
	}
	mustWrite(t, filepath.Join(project, "a.jsonl"), line("model-a", "false"))
	mustWrite(t, filepath.Join(project, "b.jsonl"), line("model-a", "false")+line("model-b", "false"))
	mustWrite(t, filepath.Join(project, "side.jsonl"), line("model-a", "false")+line("model-b", "true")+line("<synthetic>", "false"))
	mustWrite(t, filepath.Join(project, "unset.jsonl"), line("model-c", "false"))

	for _, c := range []struct {
		name, home, id string
		want           int
	}{
		{"model of the session", home, "a", 600_000},
		{"model switched in the session", home, "b", 400_000},
		{"subagent and synthetic replies skipped", home, "side", 600_000},
		{"model without a setting", home, "unset", 1_000_000},
		{"no transcript: default model", home, "missing", 600_000},
		{"no settings file", t.TempDir(), "a", 1_000_000},
	} {
		got := contextWindow("claude", claudeWindow(c.home, c.id))
		status := "PASS"
		if got != c.want {
			status = "FAIL"
			t.Fail()
		}
		t.Logf("QA_RESULT|STATUS:%s|%s|EXPECTED:%d|ACTUAL:%d", status, c.name, c.want, got)
	}
}
