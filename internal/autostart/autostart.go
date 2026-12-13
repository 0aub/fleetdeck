// Package autostart makes `fleetdeck up` run when you sign in, so your
// sessions and the daemon come back after a reboot or a WSL crash without
// typing anything.
//
//	Windows     a .cmd file in your Startup folder
//	WSL         the same .cmd, calling into your WSL distro
//	macOS       a LaunchAgent in ~/Library/LaunchAgents
//	Linux       a systemd user service
package autostart

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/0aub/fleetdeck/internal/launch"
)

// Plan is what turning autostart on writes and runs on one platform.
type Plan struct {
	Kind    string     // what it is, in words
	Path    string     // the file it writes
	Content string     // the file's text
	Enable  [][]string // commands run after writing (may be empty)
	Disable [][]string // commands run before removing
	Note    string     // something the user should know
}

// Env is what a plan depends on. Detect fills it for this machine.
type Env struct {
	GOOS       string
	WSL        bool
	Distro     string // WSL distro name
	Self       string // fleetdeck's path (inside WSL for WSL)
	Home       string
	StartupDir string // Windows Startup folder (Windows path on Windows, WSL path on WSL)
}

const label = "dev.fleetdeck.up"

// Detect fills Env for this machine.
func Detect() (Env, error) {
	home, _ := os.UserHomeDir()
	e := Env{GOOS: runtime.GOOS, WSL: runtime.GOOS == "linux" && launch.IsWSL(), Self: launch.Self(), Home: home}
	switch {
	case e.GOOS == "windows":
		app := os.Getenv("APPDATA")
		if app == "" {
			return e, errors.New("APPDATA is not set, so the Startup folder can't be found")
		}
		e.StartupDir = filepath.Join(app, "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
	case e.WSL:
		e.Distro = os.Getenv("WSL_DISTRO_NAME")
		if e.Distro == "" {
			e.Distro = "Ubuntu"
		}
		cmdExe := launch.FindWindowsExe("cmd.exe")
		if cmdExe == "" {
			return e, errors.New("can't reach Windows from WSL (cmd.exe not found)")
		}
		app, err := launch.RunWindows(cmdExe, "/c", "echo", "%APPDATA%")
		if err != nil || app == "" || strings.Contains(app, "%") {
			return e, errors.New("couldn't read the Windows APPDATA folder")
		}
		p, err := exec.Command("wslpath", "-u", app).Output()
		if err != nil {
			return e, fmt.Errorf("wslpath: %v", err)
		}
		e.StartupDir = filepath.Join(strings.TrimSpace(string(p)), "Microsoft", "Windows", "Start Menu", "Programs", "Startup")
	}
	return e, nil
}

// PlanFor builds the plan for env.
func PlanFor(e Env) Plan {
	switch {
	case e.GOOS == "windows":
		return Plan{
			Kind: "a file in your Windows Startup folder",
			Path: filepath.Join(e.StartupDir, "fleetdeck.cmd"),
			Content: crlf(`@echo off
rem fleetdeck: reopens your Claude Code sessions when you sign in to Windows.
rem Remove it with: fleetdeck autostart off
start "fleetdeck" /min "` + e.Self + `" up --quiet
`),
		}
	case e.WSL:
		inner := launch.ShellJoin([]string{e.Self, "up", "--quiet"})
		return Plan{
			Kind: "a file in your Windows Startup folder that starts WSL",
			Path: filepath.Join(e.StartupDir, "fleetdeck.cmd"),
			Content: crlf(`@echo off
rem fleetdeck: reopens your Claude Code sessions in WSL (` + e.Distro + `) when you sign in to Windows.
rem Remove it with: fleetdeck autostart off   (run inside WSL)
start "fleetdeck" /min wsl.exe -d ` + e.Distro + ` -- bash -lc "` + strings.ReplaceAll(inner, `"`, `\"`) + `"
`),
			Note: "WSL keeps running while your session tabs are open. After a WSL crash, sign out and in, or run `fleetdeck up`.",
		}
	case e.GOOS == "darwin":
		path := filepath.Join(e.Home, "Library", "LaunchAgents", label+".plist")
		return Plan{
			Kind: "a LaunchAgent",
			Path: path,
			Content: `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<!-- fleetdeck: reopens your Claude Code sessions when you log in. Remove with: fleetdeck autostart off -->
<plist version="1.0">
<dict>
	<key>Label</key><string>` + label + `</string>
	<key>ProgramArguments</key>
	<array>
		<string>` + xmlEscape(e.Self) + `</string>
		<string>up</string>
		<string>--quiet</string>
	</array>
	<key>RunAtLoad</key><true/>
	<key>StandardOutPath</key><string>/tmp/fleetdeck-autostart.log</string>
	<key>StandardErrorPath</key><string>/tmp/fleetdeck-autostart.log</string>
</dict>
</plist>
`,
			Enable:  [][]string{{"launchctl", "load", "-w", path}},
			Disable: [][]string{{"launchctl", "unload", "-w", path}},
			Note:    "The first time, macOS may ask to let fleetdeck control Terminal so it can open the session tabs.",
		}
	default:
		return Plan{
			Kind: "a systemd user service",
			Path: filepath.Join(e.Home, ".config", "systemd", "user", "fleetdeck.service"),
			Content: `# fleetdeck: reopens your Claude Code sessions when you log in.
# Remove with: fleetdeck autostart off
[Unit]
Description=fleetdeck: reopen Claude Code sessions and start the daemon
After=network-online.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=` + systemdQuote(e.Self) + ` up --quiet

[Install]
WantedBy=default.target
`,
			Enable:  [][]string{{"systemctl", "--user", "daemon-reload"}, {"systemctl", "--user", "enable", "fleetdeck.service"}},
			Disable: [][]string{{"systemctl", "--user", "disable", "fleetdeck.service"}},
			Note:    "Sessions open as tmux windows (attach with `tmux attach -t fleetdeck`). To start before you log in: loginctl enable-linger $USER",
		}
	}
}

// On writes the plan's file and runs its enable commands.
func On(p Plan) error {
	if err := os.MkdirAll(filepath.Dir(p.Path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(p.Path, []byte(p.Content), 0o644); err != nil {
		return err
	}
	if err := runAll(p.Enable); err != nil {
		os.Remove(p.Path) // keep `autostart status` honest
		return err
	}
	return nil
}

// Off runs the disable commands and removes the file. It reports whether
// autostart was on.
func Off(p Plan) (bool, error) {
	if _, err := os.Stat(p.Path); errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	runAll(p.Disable) // best effort: the file is what matters
	return true, os.Remove(p.Path)
}

// IsOn reports whether the plan's file exists.
func IsOn(p Plan) bool {
	_, err := os.Stat(p.Path)
	return err == nil
}

func runAll(cmds [][]string) error {
	for _, c := range cmds {
		if out, err := exec.Command(c[0], c[1:]...).CombinedOutput(); err != nil {
			return fmt.Errorf("%s: %v %s", strings.Join(c, " "), err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

func crlf(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func systemdQuote(s string) string {
	if !strings.ContainsAny(s, " \t\"'\\") {
		return s
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}
