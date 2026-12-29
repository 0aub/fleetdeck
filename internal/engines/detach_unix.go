//go:build !windows

package engines

import (
	"os"
	"os/exec"
	"syscall"
)

func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func terminateProcess(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
