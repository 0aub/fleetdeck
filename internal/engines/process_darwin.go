//go:build darwin

package engines

import (
	"os/exec"
	"strconv"
	"strings"

	"github.com/0aub/fleetdeck/internal/claude"
)

func fromEngineProcessTable(engine string, r claude.Running) {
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
		if ok, id := matchEngineArgs(engine, f[1:]); ok && id != "" {
			if _, seen := r.ByID[id]; !seen {
				r.ByID[id] = pid
			}
		}
	}
}
