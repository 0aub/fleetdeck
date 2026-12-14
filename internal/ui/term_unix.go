//go:build !windows

package ui

import (
	"os"
	"strconv"
	"syscall"
	"unsafe"
)

// enableVirtualTerminal is a no-op outside Windows: terminals there already
// understand ANSI codes.
func enableVirtualTerminal() bool { return true }

type winsize struct{ Row, Col, X, Y uint16 }

// Width returns the terminal width in columns, or 100 when unknown.
func Width() int {
	var ws winsize
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(), uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws)))
	if errno == 0 && ws.Col > 0 {
		return int(ws.Col)
	}
	if n, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && n > 0 {
		return n
	}
	return 100
}

// Height returns the terminal height in rows, or 30 when unknown.
func Height() int {
	var ws winsize
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(), uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws)))
	if errno == 0 && ws.Row > 0 {
		return int(ws.Row)
	}
	if n, err := strconv.Atoi(os.Getenv("LINES")); err == nil && n > 0 {
		return n
	}
	return 30
}
