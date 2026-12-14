package ui

import (
	"os"
	"syscall"
	"unsafe"
)

const (
	enableEchoInput        = 0x0004
	enableLineInput        = 0x0002
	enableVirtualTermInput = 0x0200 // arrow keys arrive as escape sequences
)

func rawMode(f *os.File) (func(), bool) {
	h := syscall.Handle(f.Fd())
	var old uint32
	if r, _, _ := procGetConsoleMode.Call(uintptr(h), uintptr(unsafe.Pointer(&old))); r == 0 {
		return nil, false
	}
	mode := old&^(enableEchoInput|enableLineInput) | enableVirtualTermInput
	if r, _, _ := procSetConsoleMode.Call(uintptr(h), uintptr(mode)); r == 0 {
		return nil, false
	}
	return func() { procSetConsoleMode.Call(uintptr(h), uintptr(old)) }, true
}
