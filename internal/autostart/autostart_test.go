package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPlans(t *testing.T) {
	cases := []struct {
		env  Env
		path string
		want []string
	}{
		{Env{GOOS: "windows", Self: `C:\Tools\fleetdeck.exe`, StartupDir: `C:\Startup`},
			"fleetdeck.cmd", []string{`"C:\Tools\fleetdeck.exe" up --quiet`, "\r\n"}},
		{Env{GOOS: "linux", WSL: true, Distro: "Ubuntu", Self: "/home/aub/.local/bin/fleetdeck", StartupDir: "/mnt/d/Startup"},
			"fleetdeck.cmd", []string{`wsl.exe -d Ubuntu -- bash -lc "/home/aub/.local/bin/fleetdeck up --quiet"`}},
		{Env{GOOS: "darwin", Self: "/opt/fd & co/fleetdeck", Home: "/Users/a"},
			"dev.fleetdeck.up.plist", []string{"<string>/opt/fd &amp; co/fleetdeck</string>", "RunAtLoad"}},
		{Env{GOOS: "linux", Self: "/home/a/my bin/fleetdeck", Home: "/home/a"},
			"fleetdeck.service", []string{`ExecStart="/home/a/my bin/fleetdeck" up --quiet`, "WantedBy=default.target"}},
	}
	for _, c := range cases {
		p := PlanFor(c.env)
		if filepath.Base(p.Path) != c.path && !strings.HasSuffix(p.Path, c.path) {
			t.Errorf("%s: path %s, want %s", c.env.GOOS, p.Path, c.path)
		}
		for _, w := range c.want {
			if !strings.Contains(p.Content, w) {
				t.Errorf("%s wsl=%v: content lacks %q:\n%s", c.env.GOOS, c.env.WSL, w, p.Content)
			}
		}
	}
}

func TestOnOff(t *testing.T) {
	dir := t.TempDir()
	p := Plan{Path: filepath.Join(dir, "a", "fleetdeck.cmd"), Content: "x"}
	if IsOn(p) {
		t.Fatal("on before On")
	}
	if err := On(p); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p.Path); string(b) != "x" || !IsOn(p) {
		t.Fatal("file not written")
	}
	was, err := Off(p)
	if err != nil || !was || IsOn(p) {
		t.Fatalf("Off: was=%v err=%v", was, err)
	}
	if was, _ := Off(p); was {
		t.Fatal("second Off says it was on")
	}
}
