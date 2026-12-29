package daemon

import (
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/launch"
)

// MaxRestarts is how many times a session is brought back within an hour.
// After that it stays down until someone starts it, so a session that
// crashes on start can't loop forever.
const MaxRestarts = 3

// Limiter counts restarts per session over the last hour.
type Limiter struct{ times map[string][]time.Time }

// Allow records a restart of id at now and reports whether it is within
// the limit.
func (l *Limiter) Allow(id string, now time.Time) bool {
	if l.times == nil {
		l.times = map[string][]time.Time{}
	}
	var recent []time.Time
	for _, t := range l.times[id] {
		if now.Sub(t) < time.Hour {
			recent = append(recent, t)
		}
	}
	if len(recent) >= MaxRestarts {
		l.times[id] = recent
		return false
	}
	l.times[id] = append(recent, now)
	return true
}

// Recovery brings back background sessions that stopped on their own.
//
// It only acts on sessions it has seen running since the daemon started,
// so it never opens a session you haven't started yourself (that is
// `fleetdeck up`'s job). Tab sessions recover inside their own tab, see
// `fleetdeck run-session`; a closed tab is treated as on purpose.
type Recovery struct {
	seen    map[string]bool
	limiter Limiter
	// running and restart are swapped in tests.
	running func(id string) bool
	restart func(cfg config.Config, s launch.Session, prompt string) error
	onPurp  func(id string) bool
}

// Check runs one recovery pass and returns what it did, one line per
// session.
func (r *Recovery) Check(cfg config.Config, reg *fleet.Registry, now time.Time) []string {
	var out []string
	// Resume draining any interrupted turn queues for unpaused turn-based workers.
	for _, m := range reg.Sessions {
		if engines.IsTurnBased(m.Engine) && !m.Paused && engines.HasPendingInbox(m.Name) && engines.ActiveTurnPID(m.Name) == 0 {
			if err := engines.EnsureTurnWorker(launch.Self(), m.Name); err == nil {
				out = append(out, m.Name+": resumed queued turn")
			}
		}
	}
	if cfg.Launch != config.LaunchBackground {
		return out
	}
	if r.seen == nil {
		r.seen = map[string]bool{}
	}
	running, start, onPurpose := r.running, r.restart, r.onPurp
	if running == nil {
		running = launch.Running
	}
	if start == nil {
		start = launch.Start
	}
	if onPurpose == nil {
		onPurpose = launch.WasStoppedOnPurpose
	}
	for _, m := range reg.Sessions {
		if engines.IsTurnBased(m.Engine) {
			continue
		}
		if running(m.ID) {
			r.seen[m.ID] = true
			continue
		}
		if !r.seen[m.ID] || m.Paused || onPurpose(m.ID) {
			continue
		}
		if !r.limiter.Allow(m.ID, now) {
			r.seen[m.ID] = false
			out = append(out, m.Name+": stopped again; restarted 3 times this hour, leaving it down")
			continue
		}
		s := launch.Session{Name: m.Name, ID: m.ID, Cwd: m.Cwd}
		if err := start(cfg, s, cfg.RestoreMessage); err != nil {
			r.seen[m.ID] = false
			out = append(out, m.Name+": restart failed: "+err.Error())
			continue
		}
		out = append(out, m.Name+": stopped on its own; restarted it")
	}
	return out
}
