package launch

import (
	"fmt"
	"os/exec"
	"strings"
	"sync"

	"github.com/0aub/fleetdeck/internal/config"
)

// flags fleetdeck passes to every session; an older Claude Code lacks them.
var neededFlags = []string{"--name", "--remote-control", "--append-system-prompt"}

var checked sync.Map // claude path -> error (nil when fine)

// CheckClaude makes sure the installed Claude Code knows the options
// fleetdeck uses, so an old version fails once with a clear message instead
// of crashing in a new window again and again.
func CheckClaude(cfg config.Config) error {
	bin := ClaudeBin(cfg)
	if v, ok := checked.Load(bin); ok {
		err, _ := v.(error)
		return err
	}
	err := checkClaude(bin)
	checked.Store(bin, err)
	return err
}

func checkClaude(bin string) error {
	out, err := exec.Command(bin, "--help").CombinedOutput()
	if err != nil && len(out) == 0 {
		return fmt.Errorf("can't run Claude Code (%s): %v", bin, err)
	}
	help := string(out)
	var missing []string
	for _, f := range neededFlags {
		if !strings.Contains(help, f) {
			missing = append(missing, f)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	version := "unknown version"
	if v, err := exec.Command(bin, "--version").Output(); err == nil {
		version = strings.TrimSpace(string(v))
	}
	return fmt.Errorf("Claude Code at %s (%s) is too old for fleetdeck: it has no %s option. Update it with `claude update`, then run `fleetdeck start`",
		bin, version, strings.Join(missing, ", "))
}
