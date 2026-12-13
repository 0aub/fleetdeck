package daemon

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/launch"
)

func TestLimiter(t *testing.T) {
	var l Limiter
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	for i := 0; i < MaxRestarts; i++ {
		if !l.Allow("a", now.Add(time.Duration(i)*time.Minute)) {
			t.Fatalf("restart %d refused", i+1)
		}
	}
	if l.Allow("a", now.Add(10*time.Minute)) {
		t.Fatal("fourth restart within the hour allowed")
	}
	if !l.Allow("b", now) {
		t.Fatal("limits must be per session")
	}
	if !l.Allow("a", now.Add(61*time.Minute)) {
		t.Fatal("an hour later the first restart has expired")
	}
}

func TestRecovery(t *testing.T) {
	cfg := config.Default()
	cfg.Launch = config.LaunchBackground
	reg := &fleet.Registry{}
	reg.Add(fleet.Managed{Name: "api", ID: "a"})
	reg.Add(fleet.Managed{Name: "web", ID: "w"})
	reg.Add(fleet.Managed{Name: "never", ID: "n"})
	reg.Add(fleet.Managed{Name: "held", ID: "p", Paused: true})

	alive := map[string]bool{"a": true, "w": true, "p": true}
	purposely := map[string]bool{}
	var started []string
	r := &Recovery{
		running: func(id string) bool { return alive[id] },
		onPurp:  func(id string) bool { return purposely[id] },
		restart: func(_ config.Config, s launch.Session, _ string) error {
			started = append(started, s.Name)
			alive[s.ID] = true
			return nil
		},
	}
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	if out := r.Check(cfg, reg, now); len(out) != 0 {
		t.Fatalf("nothing to do on the first pass, got %v", out)
	}
	// api crashes, web is stopped on purpose, held is paused and dies
	alive["a"], alive["w"], alive["p"] = false, false, false
	purposely["w"] = true
	reg.Sessions[3].Paused = true
	out := r.Check(cfg, reg, now.Add(time.Minute))
	if len(started) != 1 || started[0] != "api" || len(out) != 1 {
		t.Fatalf("want only api restarted, got %v (%v)", started, out)
	}
	// api keeps crashing: 3 restarts, then left down
	for i := 2; i <= 4; i++ {
		alive["a"] = false
		out = r.Check(cfg, reg, now.Add(time.Duration(i)*time.Minute))
	}
	if len(started) != MaxRestarts || !strings.Contains(out[0], "leaving it down") {
		t.Fatalf("want %d restarts then a stop, got %v (%v)", MaxRestarts, started, out)
	}

	cfg.Launch = config.LaunchTabs
	if out := r.Check(cfg, reg, now.Add(2*time.Hour)); out != nil {
		t.Fatal("tab sessions recover in their own tab, not from the daemon")
	}
}

func TestRunClaimsPidFile(t *testing.T) {
	t.Setenv("FLEETDECK_HOME", t.TempDir())
	Interval = 10 * time.Millisecond
	stop := make(chan struct{})
	rounds := 0
	done := make(chan error)
	go func() {
		done <- Run(func() error {
			rounds++
			if rounds == 3 {
				close(stop)
			}
			return nil
		}, stop)
	}()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if rounds < 3 {
		t.Fatalf("want 3 rounds, got %d", rounds)
	}
	if _, err := os.Stat(pidPath()); !os.IsNotExist(err) {
		t.Fatal("pid file left behind")
	}
	// a live pid in the file blocks a second daemon
	os.MkdirAll(config.Dir(), 0o755)
	parent := os.Getppid()
	os.WriteFile(pidPath(), []byte(strconv.Itoa(parent)), 0o644)
	if err := Run(func() error { return nil }, make(chan struct{})); err == nil {
		t.Fatal("second daemon allowed")
	}
}
