//go:build !windows

package launch

import (
	"os"
	"syscall"
)

// terminate asks a process to exit cleanly.
func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
