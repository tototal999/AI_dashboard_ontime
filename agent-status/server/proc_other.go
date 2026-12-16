//go:build !windows

package main

// codexRunning is always true outside Windows: the board lists Codex sessions as before.
func codexRunning() bool { return true }
