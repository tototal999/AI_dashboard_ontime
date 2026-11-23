package main

import (
	"fmt"
	"strings"
	"testing"
)

func errText(err error) string {
	if err == nil {
		return "<nil>"
	}
	return err.Error()
}

func TestFriendlyErrors(t *testing.T) {
	has := func(name string, err error, words ...string) {
		s := errText(err)
		ok := err != nil
		for _, w := range words {
			ok = ok && strings.Contains(s, w)
		}
		qa(t, name, ok, s)
	}

	// Claude Code answers get_usage without a login, with no plan and no limits.
	_, err := parseClaudeUsage([]byte(`{"type":"control_response","response":{"subtype":"success","response":{"subscription_type":null,"rate_limits_available":false,"rate_limits":null}}}`))
	has("Claude 沒登入：提醒打開 Claude Code 登入", err, "Claude Code 沒有登入", "打開 Claude Code")
	_, err = parseClaudeUsage([]byte(`{"type":"control_response","response":{"subtype":"success","response":{"subscription_type":"api","rate_limits_available":false}}}`))
	has("Claude 有登入但沒有方案限制：說明原因", err, "沒有方案用量限制")

	t.Setenv("PATH", t.TempDir()) // neither claude nor codex can be found
	_, err = fetchClaudeUsage()
	has("找不到 claude：提醒安裝並打開", err, "找不到 Claude Code", "打開 Claude Code")
	_, err = fetchCodexUsage()
	has("找不到 codex：提醒安裝並打開", err, "找不到 Codex", "打開 Codex")
}

func TestFriendlyCodexErrors(t *testing.T) {
	fakeAppServer(t, "noauth")
	_, err := fetchCodexUsage()
	s := errText(err)
	qa(t, "Codex 沒登入：提醒打開 Codex 登入", strings.Contains(s, "Codex 沒有登入") && strings.Contains(s, "打開 Codex"), s)

	fakeAppServer(t, "hang")
	t.Setenv("FAKE_CHILD_PID", t.TempDir()+"/pid")
	_, err = fetchCodexUsage()
	s = errText(err)
	qa(t, "Codex 逾時：說幾秒沒回應、何時再試", strings.Contains(s, fmt.Sprintf("%d 秒沒有回應", int(codexTimeout.Seconds()))) && strings.Contains(s, "5 分鐘後會再試"), s)
}
