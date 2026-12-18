// Package daemon keeps fleetdeck working in the background: it syncs with
// the hub every minute (publishing this machine, handling controller
// requests, rebuilding the board) and brings back background sessions that
// died on their own.
//
// One daemon runs per machine. Its pid lives in daemon.pid in the
// fleetdeck folder and its output goes to daemon.log.
package daemon

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/claude"
	"github.com/0aub/fleetdeck/internal/config"
)

// Interval is the time between rounds.
var Interval = time.Minute

func pidPath() string { return filepath.Join(config.Dir(), "daemon.pid") }

// stoppedPath marks a daemon you stopped yourself, so nothing starts it
// again behind your back until you start it.
func stoppedPath() string { return filepath.Join(config.Dir(), "daemon.stopped") }

// StoppedOnPurpose reports whether you stopped the daemon with `daemon stop`.
func StoppedOnPurpose() bool {
	_, err := os.Stat(stoppedPath())
	return err == nil
}

// LogPath is where the daemon writes what it does.
func LogPath() string { return filepath.Join(config.Dir(), "daemon.log") }

// Running returns the daemon's pid when it is running.
func Running() (int, bool) {
	b, err := os.ReadFile(pidPath())
	if err != nil {
		return 0, false
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid <= 0 || pid == os.Getpid() {
		return pid, pid == os.Getpid() && pid > 0
	}
	return pid, claude.ProcessAlive(pid)
}

// Start launches `self daemon` detached from this terminal, unless one is
// already running. It returns the daemon's pid.
func Start(self string) (int, error) {
	os.Remove(stoppedPath())
	if pid, ok := Running(); ok {
		return pid, nil
	}
	if err := os.MkdirAll(config.Dir(), 0o755); err != nil {
		return 0, err
	}
	logf, err := os.OpenFile(LogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return 0, err
	}
	defer logf.Close()
	cmd := exec.Command(self, "daemon", "--foreground")
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid := cmd.Process.Pid
	cmd.Process.Release()
	// wait briefly for it to claim the pid file, so a second `up` right
	// after doesn't start another
	for i := 0; i < 20; i++ {
		if p, ok := Running(); ok && p == pid {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	return pid, nil
}

// Stop ends the running daemon.
func Stop() (bool, error) {
	if err := os.MkdirAll(config.Dir(), 0o755); err == nil {
		os.WriteFile(stoppedPath(), nil, 0o644)
	}
	pid, ok := Running()
	if !ok {
		return false, nil
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false, err
	}
	if err := terminate(p); err != nil {
		return false, err
	}
	for i := 0; i < 40 && claude.ProcessAlive(pid); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	os.Remove(pidPath())
	return true, nil
}

// Run claims the pid file and calls round every Interval until stop is
// closed. A failed round is logged and the next one runs on time.
func Run(round func() error, stop <-chan struct{}) error {
	if pid, ok := Running(); ok && pid != os.Getpid() {
		return fmt.Errorf("a daemon is already running (pid %d)", pid)
	}
	if err := config.WriteFileAtomic(pidPath(), []byte(strconv.Itoa(os.Getpid())+"\n"), 0o644); err != nil {
		return err
	}
	defer func() {
		if pid, _ := Running(); pid == os.Getpid() {
			os.Remove(pidPath())
		}
	}()
	logf("daemon started (pid %d, every %s)", os.Getpid(), Interval)
	t := time.NewTicker(Interval)
	defer t.Stop()
	for {
		if err := round(); err != nil {
			logf("round failed: %v", err)
		}
		select {
		case <-stop:
			logf("daemon stopped")
			return nil
		case <-t.C:
		}
	}
}

func logf(format string, a ...any) {
	fmt.Printf("%s  %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, a...))
}

// Logf writes a timestamped line to the daemon's output.
func Logf(format string, a ...any) { logf(format, a...) }

// Ensure starts the daemon when it should be running and isn't: after a
// reboot, a WSL shutdown or a crash. It leaves it off if you stopped it.
// Without a running daemon this machine stops reporting and the other
// machines look disconnected here.
func Ensure(self string) {
	if StoppedOnPurpose() {
		return
	}
	if _, ok := Running(); ok {
		return
	}
	if _, err := Start(self); err == nil {
		logf("started by fleetdeck because it wasn't running")
	}
}
