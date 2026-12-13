//go:build darwin

package claude

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// fromProcessTable asks ps for Claude Code processes. macOS has no easy way
// to read another process's folder, so processes without a session id are
// left to the ~/.claude/sessions files.
func fromProcessTable(r Running) {
	out, err := exec.Command("ps", "-axww", "-o", "pid=,args=").Output()
	if err != nil {
		return
	}
	for _, ln := range strings.Split(string(out), "\n") {
		f := strings.Fields(ln)
		if len(f) < 2 {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		if ok, id := parseClaudeArgs(f[1:]); ok && id != "" {
			if _, seen := r.ByID[id]; !seen {
				r.ByID[id] = pid
			}
		}
	}
}

// ProcessAlive reports whether a process with this pid is running.
func ProcessAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }
