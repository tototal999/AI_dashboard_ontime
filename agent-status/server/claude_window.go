package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
)

// claudeWindow is the auto-compact window set for the model the session runs, which is the
// limit Claude Code shows; 0 when none is set. claudeHome is the user's .claude folder.
func claudeWindow(claudeHome, sessionID string) int {
	raw, err := os.ReadFile(filepath.Join(claudeHome, "settings.json"))
	if err != nil {
		return 0
	}
	var settings struct {
		Model         string `json:"model"`
		ModelSettings map[string]struct {
			AutoCompactWindow int `json:"autoCompactWindow"`
		} `json:"modelSettings"`
	}
	if json.Unmarshal(raw, &settings) != nil {
		return 0
	}
	model := settings.Model
	if found, _ := filepath.Glob(filepath.Join(claudeHome, "projects", "*", sessionID+".jsonl")); len(found) > 0 {
		if m := lastClaudeModel(found[0]); m != "" {
			model = m
		}
	}
	return settings.ModelSettings[model].AutoCompactWindow
}

// lastClaudeModel is the model of the last main-conversation reply in the transcript's last 1 MB.
func lastClaudeModel(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > 1<<20 {
		f.Seek(-(1 << 20), io.SeekEnd)
	}
	model := ""
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 2*1024*1024)
	for sc.Scan() {
		if !bytes.Contains(sc.Bytes(), []byte(`"assistant"`)) {
			continue
		}
		var line struct {
			Type      string `json:"type"`
			Sidechain bool   `json:"isSidechain"`
			Message   struct {
				Model string `json:"model"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || line.Type != "assistant" || line.Sidechain {
			continue
		}
		if m := line.Message.Model; m != "" && m != "<synthetic>" {
			model = m
		}
	}
	return model
}
