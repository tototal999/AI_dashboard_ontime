//go:build !windows

package main

import (
	"os/exec"
	"time"
)

func hideWindow(cmd *exec.Cmd) {}

func killTree(cmd *exec.Cmd) { cmd.WaitDelay = 5 * time.Second }
