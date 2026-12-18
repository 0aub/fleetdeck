package launch

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	"github.com/0aub/fleetdeck/internal/config"
)

// flags fleetdeck passes to every session; an older Claude Code lacks them.
var neededFlags = []string{"--name", "--remote-control", "--append-system-prompt"}

var checked sync.Map // claude path and its file's size and time -> error (nil when fine)

// CheckClaude makes sure the installed Claude Code knows the options
// fleetdeck uses, so an old version fails once with a clear message instead
// of crashing in a new window again and again.
func CheckClaude(cfg config.Config) error {
	bin := ClaudeBin(cfg)
	// key on the file too, so a long-running daemon notices an update
	key := bin
	if p, err := exec.LookPath(bin); err == nil {
		if st, err := os.Stat(p); err == nil {
			key = fmt.Sprintf("%s|%d|%d", p, st.Size(), st.ModTime().UnixNano())
		}
	}
	if v, ok := checked.Load(key); ok {
		err, _ := v.(error)
		return err
	}
	err := checkClaude(bin)
	checked.Store(key, err)
	return err
}

// InstallHint is how to get a current Claude Code on this system.
func InstallHint() string {
	if runtime.GOOS == "windows" {
		return "run `claude update`; if that fails, install the standalone version in PowerShell: irm https://claude.ai/install.ps1 | iex"
	}
	return "run `claude update`; if that fails (an npm install often can't update itself), install the standalone version: curl -fsSL https://claude.ai/install.sh | bash"
}

func checkClaude(bin string) error {
	out, err := exec.Command(bin, "--help").CombinedOutput()
	if err != nil && len(out) == 0 {
		return fmt.Errorf("can't run Claude Code (%s): %v. To install it, %s", bin, err, strings.TrimPrefix(InstallHint(), "run `claude update`; if that fails, "))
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
		version = strings.TrimSuffix(strings.TrimSpace(string(v)), " (Claude Code)")
	}
	return fmt.Errorf("Claude Code at %s (version %s) is too old for fleetdeck: it has no %s option. To update it, %s",
		bin, version, strings.Join(missing, ", "), InstallHint())
}
