//go:build windows

package main

import (
	"context"
	"fmt"
	"os/exec"
	"testing"
)

const createNoWindow = 0x08000000

func TestChildProcessesHideWindow(t *testing.T) {
	ctx := context.Background()
	for name, cmd := range map[string]*exec.Cmd{"git": gitCmd(ctx, "."), "claude": claudeUsageCmd(ctx)} {
		hidden := cmd.SysProcAttr != nil && cmd.SysProcAttr.HideWindow && cmd.SysProcAttr.CreationFlags&createNoWindow != 0
		status := "PASS"
		if !hidden {
			status = "FAIL"
			t.Fail()
		}
		fmt.Printf("QA_RESULT|STATUS:%s|EXPECTED:%s 不開視窗|ACTUAL:hidden=%v\n", status, name, hidden)
	}
}
