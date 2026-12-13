//go:build !windows

package daemon

import (
	"os"
	"os/exec"
	"syscall"
)

// detach starts the daemon in its own session, so closing the terminal
// doesn't end it.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func terminate(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
