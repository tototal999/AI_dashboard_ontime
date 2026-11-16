//go:build windows

package main

import (
	"os/exec"
	"syscall"
)

// hideWindow stops a console child (git, claude) from flashing a black window,
// since AgentStatus.exe is a GUI program without a console of its own.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}
