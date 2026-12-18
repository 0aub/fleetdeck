package launch

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/0aub/fleetdeck/internal/config"
)

func fakeClaude(t *testing.T, help string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as a stand-in for claude")
	}
	p := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 1.0.0; else echo '" + help + "'; fi\n"
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCheckClaudeOld(t *testing.T) {
	err := checkClaude(fakeClaude(t, "--resume --session-id"))
	if err == nil || !strings.Contains(err.Error(), "--name") || !strings.Contains(err.Error(), "claude update") || !strings.Contains(err.Error(), "1.0.0") {
		t.Fatalf("want a clear too-old message, got %v", err)
	}
}

func TestCheckClaudeCurrent(t *testing.T) {
	if err := checkClaude(fakeClaude(t, "--name --remote-control --append-system-prompt")); err != nil {
		t.Fatal(err)
	}
}

func TestClaudeBinSkipsAMissingSavedPath(t *testing.T) {
	cfg := config.Config{ClaudeBin: filepath.Join(t.TempDir(), "gone", "claude")}
	if got := ClaudeBin(cfg); got == cfg.ClaudeBin {
		t.Fatalf("kept a claude path that no longer exists: %s", got)
	}
}
