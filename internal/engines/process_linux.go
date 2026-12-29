//go:build linux

package engines

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/0aub/fleetdeck/internal/claude"
)

func fromEngineProcessTable(engine string, r claude.Running) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return
	}
	self := os.Getpid()
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == self {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("/proc", e.Name(), "cmdline"))
		if err != nil || len(raw) == 0 {
			continue
		}
		args := strings.Split(strings.TrimRight(string(raw), "\x00"), "\x00")
		ok, id := matchEngineArgs(engine, args)
		if !ok {
			continue
		}
		if id != "" {
			if _, seen := r.ByID[id]; !seen {
				r.ByID[id] = pid
			}
			continue
		}
		if cwd, err := os.Readlink(filepath.Join("/proc", e.Name(), "cwd")); err == nil {
			cwd = filepath.Clean(cwd)
			r.ByCwd[cwd] = append(r.ByCwd[cwd], pid)
		}
	}
}
