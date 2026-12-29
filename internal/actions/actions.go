// Package actions handles controller requests for this machine's sessions:
// it checks each request against the controller's scope, carries it out,
// and files it under done/ in the hub with the result.
package actions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/deliver"
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/hub"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/note"
)

// Runner carries out actions. Tests replace it.
type Runner interface {
	Deliver(t deliver.Target, text string) error
	Start(s launch.Session, prompt string) error
	Restart(s launch.Session, prompt string) error
	Stop(s launch.Session) error
}

// Live is the real Runner.
type Live struct{ Cfg config.Config }

func (l Live) Deliver(t deliver.Target, text string) error {
	if engines.IsTurnBased(t.Engine) {
		if err := engines.CheckBinary(l.Cfg, t.Engine); err != nil {
			return err
		}
		return engines.EnqueueTurn(launch.Self(), t.Name, engines.TurnItem{
			From:     t.From,
			By:       t.By,
			Text:     t.RawText,
			Wrapped:  text,
			ReportTo: t.Parent,
			At:       time.Now().UTC(),
		})
	}
	return deliver.Send(t, text, deliver.Options{ClaudeBin: launch.ClaudeBin(l.Cfg), Model: l.Cfg.RelayModel})
}
func (l Live) Start(s launch.Session, p string) error   { return launch.Start(l.Cfg, s, p) }
func (l Live) Restart(s launch.Session, p string) error { return launch.Restart(l.Cfg, s, p) }
func (l Live) Stop(s launch.Session) error              { return launch.Stop(l.Cfg, s) }

// Process handles every pending request addressed to a session on this
// machine and returns what happened. Requests for other machines' sessions
// are left for them.
func Process(h *hub.Hub, cfg config.Config, reg *fleet.Registry, entries []fleet.Entry, run Runner) ([]hub.Result, error) {
	reqs, err := hub.ListRequests(h.Dir)
	if err != nil || len(reqs) == 0 {
		return nil, err
	}
	ctl, ctlErr := hub.LoadControllers(h.Dir)
	local := map[string]fleet.Entry{}
	for _, e := range entries {
		local[e.Name] = e
	}

	type done struct {
		req hub.Request
		res hub.Result
	}
	var handled []done
	for _, r := range reqs {
		e, ok := local[r.Session]
		if !ok {
			continue // not on this machine
		}
		res := hub.Result{At: time.Now().UTC(), Machine: cfg.Machine, Session: r.Session, From: r.From, By: r.By, Action: r.Action, File: r.Path, Text: hub.Excerpt(r.Text)}
		switch {
		case ctlErr != nil:
			res.Result, res.Detail = hub.Refused, ctlErr.Error()
		default:
			res.Result, res.Detail = handle(r, e, ctl, cfg, reg, run)
		}
		handled = append(handled, done{r, res})
	}
	if len(handled) == 0 {
		return nil, nil
	}
	err = h.Commit(fmt.Sprintf("Handle %d request(s) on %s", len(handled), cfg.Machine), func(dir string) error {
		for _, d := range handled {
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(d.req.Path))); err != nil {
				continue // already filed
			}
			if err := hub.File(dir, cfg.Machine, d.req, d.res.Result, d.res.Detail, d.res.At); err != nil {
				return err
			}
		}
		return nil
	})
	results := make([]hub.Result, len(handled))
	for i, d := range handled {
		results[i] = d.res
	}
	appendLog(results)
	return results, err
}

func handle(r hub.Request, e fleet.Entry, ctl hub.Controllers, cfg config.Config, reg *fleet.Registry, run Runner) (string, string) {
	if why := r.Validate(); why != "" {
		return hub.Refused, why
	}
	if !ctl.Allows(r.From, e) {
		if _, known := ctl.Controllers[r.From]; !known {
			return hub.Refused, fmt.Sprintf("unknown controller %q (add it with `fleetdeck controller add`)", r.From)
		}
		return hub.Refused, fmt.Sprintf("%s may not reach %s", r.From, e.Name)
	}
	m, managed := reg.ByID(e.ID)
	eng := e.EngineName()
	sandbox, parent := e.Sandbox, e.Parent
	if managed {
		eng = m.EngineName()
		sandbox, parent = m.Sandbox, m.Parent
	}
	sess := launch.Session{Name: e.Name, ID: e.ID, Cwd: e.Cwd, Color: e.Color, Parent: parent, Engine: eng, Sandbox: sandbox}

	switch r.Action {
	case hub.ActMessage, hub.ActNudge:
		text := r.Text
		if r.Action == hub.ActNudge || text == "" {
			text = hub.NudgeText
		}
		wrapped := deliver.Wrap(r.Who(), text)
		if engines.IsTurnBased(eng) {
			if !managed {
				return hub.Refused, fmt.Sprintf("adopt %s first so fleetdeck can run %s turns on it (fleetdeck adopt %s)", e.Name, engines.Label(eng), e.Name)
			}
			busy := engines.ActiveTurnPID(m.Name) > 0
			if m.Paused || !m.Started {
				m.Paused = false
				m.Started = true
				_ = reg.Save()
			}
			target := deliver.Target{
				Name: m.Name, ID: m.ID, Cwd: m.Cwd,
				Engine: eng, Sandbox: m.Sandbox, Parent: m.Parent,
				From: r.From, By: r.By, RawText: text,
			}
			if err := run.Deliver(target, wrapped); err != nil {
				return hub.Failed, err.Error()
			}
			if busy {
				return hub.Delivered, "queued for next turn"
			}
			return hub.Delivered, "turn started"
		}
		if e.State == fleet.Stopped {
			if managed && !m.Paused {
				if err := run.Start(sess, wrapped); err != nil {
					return hub.Failed, "session was stopped and could not be started: " + err.Error()
				}
				return hub.Delivered, "started the stopped session with this message"
			}
			return hub.Failed, "the session is not running"
		}
		name := e.Name
		if !managed && e.Title != "" {
			name = e.Title
		}
		if err := run.Deliver(deliver.Target{Name: name, ID: e.ID, Cwd: e.Cwd, From: r.From, By: r.By, RawText: text}, wrapped); err != nil {
			return hub.Failed, err.Error()
		}
		return hub.Delivered, ""
	case hub.ActRestart:
		if !managed {
			return hub.Refused, "only managed sessions can be restarted (adopt it first)"
		}
		if err := run.Restart(sess, cfg.RestoreMessage); err != nil {
			return hub.Failed, err.Error()
		}
		if m.Paused || (engines.IsTurnBased(eng) && !m.Started) {
			m.Paused = false
			if engines.IsTurnBased(eng) {
				m.Started = true
			}
			_ = reg.Save()
		}
		return hub.Delivered, "restarted"
	case hub.ActStop:
		if e.State == fleet.Stopped {
			return hub.Delivered, "it was already stopped"
		}
		if err := run.Stop(sess); err != nil {
			return hub.Failed, err.Error()
		}
		if managed {
			m.Paused = true
			_ = reg.Save()
		}
		return hub.Delivered, "stopped"
	case hub.ActRename:
		if !managed {
			return hub.Refused, "only managed sessions can be renamed (adopt it with a name: fleetdeck adopt SESSION --name NAME)"
		}
		return Rename(reg, m.Name, r.Text, e.State != fleet.Stopped)
	}
	return hub.Refused, "unknown action"
}

// Rename renames a managed session on this machine: its entry, its
// children's lead, and its note file. A running Claude session keeps the
// name Claude shows until it restarts.
func Rename(reg *fleet.Registry, old, name string, running bool) (string, string) {
	name = strings.ToLower(strings.TrimSpace(name))
	m, err := reg.Rename(old, name)
	if err != nil {
		return hub.Refused, err.Error()
	}
	if err := reg.Save(); err != nil {
		return hub.Failed, err.Error()
	}
	note.Move(m.Cwd, old, name)
	engines.MoveSessionFiles(old, name)
	if running && !engines.IsTurnBased(m.Engine) {
		return hub.Delivered, "renamed " + old + " to " + name + "; Claude shows the new name after its next restart"
	}
	return hub.Delivered, "renamed " + old + " to " + name
}

// FormatWorkerReport formats a completed headless worker turn's reply and
// status note into a concise message for its parent lead.
func FormatWorkerReport(workerName, engine, reply string, turnErr error, n *note.Note) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Report from worker %s (%s):\n\n", workerName, engines.Label(engine))
	switch {
	case turnErr != nil && strings.TrimSpace(reply) == "":
		fmt.Fprintf(&b, "Turn failed: %v", turnErr)
	case turnErr != nil:
		fmt.Fprintf(&b, "%s\n\n(turn ended with error: %v)", clipReport(reply, 4000), turnErr)
	case strings.TrimSpace(reply) == "":
		b.WriteString("(finished turn with no text reply)")
	default:
		b.WriteString(clipReport(reply, 4000))
	}
	if n != nil {
		fmt.Fprintf(&b, "\n\nStatus note (%s):\ndoing: %s\nstuck: %s\nneeds: %s",
			workerName, orNone(n.Doing), orNone(n.Stuck), orNone(n.Needs))
	}
	return b.String()
}

func clipReport(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxRunes {
		return string(r[:maxRunes]) + "\n[clipped]"
	}
	return s
}

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "nothing"
	}
	return s
}

// Do carries out one action right away for a session on this machine, with
// the same checks as a request through the hub, and logs the result. The
// MCP server uses it for sessions that run here.
func Do(from, by, action, text string, e fleet.Entry, ctl hub.Controllers, cfg config.Config, reg *fleet.Registry, run Runner) hub.Result {
	r := hub.Request{Session: e.Name, From: from, By: by, Action: action, Text: text}
	res := hub.Result{At: time.Now().UTC(), Machine: cfg.Machine, Session: e.Name, From: from, By: by, Action: action, Text: hub.Excerpt(text)}
	res.Result, res.Detail = handle(r, e, ctl, cfg, reg, run)
	appendLog([]hub.Result{res})
	return res
}

// LogPath keeps this machine's recent results.
func LogPath() string { return filepath.Join(config.Dir(), "results.json") }

// RecentResults returns this machine's last results, newest last.
func RecentResults() []hub.Result {
	var out []hub.Result
	if b, err := os.ReadFile(LogPath()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func appendLog(add []hub.Result) {
	all := append(RecentResults(), add...)
	if len(all) > 100 {
		all = all[len(all)-100:]
	}
	if b, err := json.MarshalIndent(all, "", "  "); err == nil {
		_ = config.WriteFileAtomic(LogPath(), b, 0o600)
	}
}
