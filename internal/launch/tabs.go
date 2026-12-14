package launch

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/0aub/fleetdeck/internal/config"
)

// Self is the path of the running fleetdeck program.
func Self() string {
	p, err := os.Executable()
	if err != nil {
		return "fleetdeck"
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// openTab opens a terminal tab (or window) running `fleetdeck run-session NAME`.
func openTab(cfg config.Config, s Session) error {
	return OpenTab(cfg, s.Name, s.Color, []string{Self(), "run-session", s.Name})
}

// OpenTab opens a terminal tab titled title that runs command. It picks the
// terminal by platform: Windows Terminal (native Windows and WSL), Terminal
// on macOS, tmux on Linux.
func OpenTab(cfg config.Config, title, color string, command []string) error {
	switch {
	case runtime.GOOS == "windows":
		return windowsTab(cfg, title, color, command)
	case runtime.GOOS == "linux" && IsWSL():
		return wslTab(cfg, title, color, command)
	case runtime.GOOS == "darwin":
		return macTab(command)
	default:
		return tmuxTab(title, command)
	}
}

func windowsTab(cfg config.Config, title, color string, command []string) error {
	if wt, err := exec.LookPath("wt.exe"); err == nil {
		args := append([]string{"-w", cfg.TerminalWindow, "new-tab", "--title", title, "--suppressApplicationTitle"}, tabColor(color)...)
		if err := exec.Command(wt, append(args, command...)...).Run(); err == nil {
			return nil
		}
	}
	// classic console window; "start" takes the first quoted argument as the title
	args := append([]string{"/c", "start", "fleetdeck " + title}, command...)
	return exec.Command("cmd.exe", args...).Run()
}

func wslTab(cfg config.Config, title, color string, command []string) error {
	distro := os.Getenv("WSL_DISTRO_NAME")
	if distro == "" {
		distro = "Ubuntu"
	}
	// bash -lic loads the user's PATH, so claude is found inside the tab
	inner := []string{"wsl.exe", "-d", distro, "--", "bash", "-lic", shellJoin(command)}
	if wt := findWindowsExe("wt.exe"); wt != "" {
		args := append([]string{"-w", cfg.TerminalWindow, "new-tab", "--title", title, "--suppressApplicationTitle"}, tabColor(color)...)
		if err := runFromWindowsDir(wt, append(args, inner...)...); err == nil {
			return nil
		}
	}
	cmdExe := findWindowsExe("cmd.exe")
	if cmdExe == "" {
		return fmt.Errorf("can't reach Windows from WSL (no wt.exe or cmd.exe found); check /etc/wsl.conf")
	}
	// the title has a space so it is passed quoted, which "start" needs
	return runFromWindowsDir(cmdExe, append([]string{"/c", "start", "fleetdeck " + title}, inner...)...)
}

func macTab(command []string) error {
	script := fmt.Sprintf(`tell application "Terminal"
	do script %q
	activate
end tell`, shellJoin(command))
	return exec.Command("osascript", "-e", script).Run()
}

func tmuxTab(title string, command []string) error {
	if _, err := exec.LookPath("tmux"); err != nil {
		return fmt.Errorf("no terminal to open tabs in: install tmux, or run `fleetdeck config launch background`")
	}
	line := shellJoin(command)
	if exec.Command("tmux", "has-session", "-t", "fleetdeck").Run() == nil {
		return exec.Command("tmux", "new-window", "-d", "-t", "fleetdeck", "-n", title, line).Run()
	}
	return exec.Command("tmux", "new-session", "-d", "-s", "fleetdeck", "-n", title, line).Run()
}

func tabColor(c string) []string {
	if c == "" {
		return nil
	}
	return []string{"--tabColor", c}
}

// runFromWindowsDir runs a Windows program from WSL. It starts in a
// Windows folder (so Windows doesn't warn about a UNC path) and gets no
// terminal input: Windows programs started from WSL otherwise read the
// caller's input.
func runFromWindowsDir(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	if st, err := os.Stat("/mnt/c"); err == nil && st.IsDir() {
		cmd.Dir = "/mnt/c"
	}
	cmd.Stdin = nil
	return cmd.Run()
}

// findWindowsExe finds a Windows program from WSL: on PATH, or in the
// usual Windows folders (some WSL setups keep Windows off the PATH).
func findWindowsExe(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	// Windows drives are mounted as /mnt/<letter>. Look files up by path
	// rather than by globbing: the drive is case-insensitive, globs are not.
	drives, _ := os.ReadDir("/mnt")
	for _, d := range drives {
		if len(d.Name()) != 1 {
			continue
		}
		root := "/mnt/" + d.Name()
		if p := root + "/Windows/System32/" + name; isFile(p) {
			return p
		}
		users, _ := os.ReadDir(root + "/Users")
		for _, u := range users {
			if p := root + "/Users/" + u.Name() + "/AppData/Local/Microsoft/WindowsApps/" + name; isFile(p) {
				return p
			}
		}
	}
	return ""
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// IsWSL reports whether this Linux runs inside Windows.
func IsWSL() bool {
	if os.Getenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}

// shellJoin quotes a command for a POSIX shell.
func shellJoin(args []string) string {
	q := make([]string, len(args))
	for i, a := range args {
		if a != "" && strings.IndexFunc(a, func(r rune) bool {
			return !(r == '-' || r == '_' || r == '.' || r == '/' || r == ':' || r == '=' ||
				(r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9'))
		}) < 0 {
			q[i] = a
			continue
		}
		q[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(q, " ")
}

// FindWindowsExe finds a Windows program from WSL; "" when there is none.
func FindWindowsExe(name string) string { return findWindowsExe(name) }

// ShellJoin quotes a command for a POSIX shell.
func ShellJoin(args []string) string { return shellJoin(args) }

// RunWindows runs a Windows program from WSL and returns its output.
func RunWindows(exe string, args ...string) (string, error) {
	cmd := exec.Command(exe, args...)
	if st, err := os.Stat("/mnt/c"); err == nil && st.IsDir() {
		cmd.Dir = "/mnt/c"
	}
	out, err := cmd.Output()
	return strings.TrimSpace(strings.ReplaceAll(string(out), "\r", "")), err
}
