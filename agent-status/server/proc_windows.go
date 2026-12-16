//go:build windows

package main

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32                   = syscall.NewLazyDLL("user32.dll")
	enumWindows              = user32.NewProc("EnumWindows")
	isWindowVisible          = user32.NewProc("IsWindowVisible")
	getWindow                = user32.NewProc("GetWindow")
	getWindowTextLength      = user32.NewProc("GetWindowTextLengthW")
	getWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")

	windowsMu  sync.Mutex
	windowPIDs map[uint32]bool
	// One callback for the whole run: Windows allows only a limited number of them.
	collectWindow = syscall.NewCallback(func(h, _ uintptr) uintptr {
		const gwOwner = 4
		if v, _, _ := isWindowVisible.Call(h); v == 0 {
			return 1
		}
		if o, _, _ := getWindow.Call(h, gwOwner); o != 0 {
			return 1
		}
		if n, _, _ := getWindowTextLength.Call(h); n == 0 {
			return 1
		}
		var pid uint32
		getWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&pid)))
		windowPIDs[pid] = true
		return 1
	})
)

// codexRunning tells whether Codex is open, as codexOpenIn decides it.
// When the process list cannot be read it answers true, so the board still lists Codex sessions.
func codexRunning() bool {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return true
	}
	defer syscall.CloseHandle(snap)
	var procs []proc
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		procs = append(procs, proc{e.ProcessID, e.ParentProcessID, syscall.UTF16ToString(e.ExeFile[:])})
	}

	// Visible top-level windows with a title, the ones a taskbar shows.
	windowsMu.Lock()
	defer windowsMu.Unlock()
	windowPIDs = map[uint32]bool{}
	enumWindows.Call(collectWindow, 0)
	return codexOpenIn(procs, windowPIDs)
}
