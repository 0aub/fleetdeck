//go:build windows

package claude

import (
	"syscall"
	"unsafe"
)

// fromProcessTable is empty on Windows: reading other processes' command
// lines needs extra privileges there, so fleetdeck relies on the
// ~/.claude/sessions files and on the processes it started itself.
func fromProcessTable(r Running) {}

const processQueryLimitedInformation = 0x1000
const stillActive = 259

var (
	kernel32               = syscall.NewLazyDLL("kernel32.dll")
	procGetExitCodeProcess = kernel32.NewProc("GetExitCodeProcess")
)

// ProcessAlive reports whether a process with this pid is running.
func ProcessAlive(pid int) bool {
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var code uint32
	if r, _, _ := procGetExitCodeProcess.Call(uintptr(h), uintptr(unsafe.Pointer(&code))); r == 0 {
		return false
	}
	return code == stillActive
}
