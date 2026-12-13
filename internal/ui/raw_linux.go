package ui

import (
	"os"
	"syscall"
	"unsafe"
)

func rawMode(f *os.File) (func(), bool) { return rawModeWith(f, syscall.TCGETS, syscall.TCSETS) }

func rawModeWith(f *os.File, get, set uintptr) (func(), bool) {
	var old syscall.Termios
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), get, uintptr(unsafe.Pointer(&old))); e != 0 {
		return nil, false
	}
	raw := old
	raw.Lflag &^= syscall.ICANON | syscall.ECHO // keep ISIG so Ctrl+C works
	raw.Cc[syscall.VMIN], raw.Cc[syscall.VTIME] = 1, 0
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), set, uintptr(unsafe.Pointer(&raw))); e != 0 {
		return nil, false
	}
	return func() { syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), set, uintptr(unsafe.Pointer(&old))) }, true
}
