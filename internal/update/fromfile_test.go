package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestFromFileWithoutRunPermission(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no exec bits on Windows")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "built")
	if out, err := exec.Command("go", "build", "-o", bin, "-ldflags", "-X github.com/0aub/fleetdeck/internal/cli.Version=v9.9.9", "github.com/0aub/fleetdeck/cmd/fleetdeck").CombinedOutput(); err != nil {
		t.Skipf("can't build: %s", out)
	}
	src := filepath.Join(dir, "downloaded")
	b, _ := os.ReadFile(bin)
	os.WriteFile(src, b, 0o644) // like a browser download: not executable
	exe := filepath.Join(dir, "fleetdeck")
	os.WriteFile(exe, []byte("old"), 0o755)
	v, err := FromFile(src, exe)
	if err != nil || v != "v9.9.9" {
		t.Fatalf("got %q, %v", v, err)
	}
	if _, err := FromFile(filepath.Join(dir, "missing"), exe); err == nil || !strings.Contains(err.Error(), "no file at") {
		t.Fatalf("missing file: %v", err)
	}
	os.WriteFile(src, []byte("not a program"), 0o644)
	if _, err := FromFile(src, exe); err == nil || !strings.Contains(err.Error(), "fleetdeck-"+runtime.GOOS) {
		t.Fatalf("bad file: %v", err)
	}
}
