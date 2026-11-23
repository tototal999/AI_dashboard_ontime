//go:build windows

package main

import (
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// hideWindow stops a console child (git, claude) from flashing a black window,
// since AgentStatus.exe is a GUI program without a console of its own.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

// killTree makes a timeout end the whole process tree. Killing codex.cmd alone
// leaves its node.exe running, and node.exe still holds the output pipe.
func killTree(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		k := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		hideWindow(k)
		return k.Run()
	}
	cmd.WaitDelay = 5 * time.Second
}
