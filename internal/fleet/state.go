// Package fleet turns raw Claude Code data into the board: sessions with a
// project, a state and a color.
package fleet

import (
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/claude"
	"github.com/0aub/fleetdeck/internal/ui"
)

// State is what a session is doing, as shown on the board.
type State string

const (
	Working State = "working" // active in the last 2 minutes
	Waiting State = "waiting" // its last reply asks something, or a tool call waits for approval
	Idle    State = "idle"    // running, quiet, not asking anything
	Stopped State = "stopped" // no process
	Offline State = "offline" // its machine has not reported in
)

// Timing thresholds for the states.
const (
	WorkingWindow   = 2 * time.Minute
	QuestionQuiet   = 1 * time.Minute
	PermissionQuiet = 5 * time.Minute
)

// Infer works out a session's state.
//
// The rules, in order:
//   - no live process: stopped;
//   - the last reply ends with a question and nothing happened for a minute,
//     or a tool call has had no result for 5 minutes (most likely a
//     permission prompt): waiting;
//   - something happened in the last 2 minutes: working;
//   - otherwise: idle.
func Infer(s claude.Session, running bool, now time.Time) State {
	if !running {
		return Stopped
	}
	quiet := now.Sub(s.LastActivity)
	if quiet >= QuestionQuiet && asksQuestion(s.LastReply) && !s.PendingTool {
		return Waiting
	}
	if s.PendingTool && quiet >= PermissionQuiet {
		return Waiting
	}
	if quiet < WorkingWindow {
		return Working
	}
	return Idle
}

// InferTurn works out the state of a turn-based worker (Codex or
// Antigravity). Between turns there is no live OS process, so an active
// unpaused worker shows as waiting when its last reply asks a question,
// and idle otherwise.
func InferTurn(lastReply string, running, active bool) State {
	if running {
		return Working
	}
	if !active {
		return Stopped
	}
	if asksQuestion(lastReply) {
		return Waiting
	}
	return Idle
}

// asksQuestion reports whether a reply ends by asking something.
func asksQuestion(reply string) bool {
	r := strings.TrimSpace(reply)
	r = strings.TrimRight(r, "*_`) ")
	return strings.HasSuffix(r, "?") || strings.HasSuffix(r, "؟")
}

// Color is the color a state is written in.
func (s State) Color() ui.RGB {
	switch s {
	case Working:
		return ui.Green
	case Waiting:
		return ui.Yellow
	case Stopped:
		return ui.OffGray // closed is normal, not an error
	case Offline:
		return ui.Red // its machine stopped reporting: worth noticing
	default:
		return ui.Muted
	}
}

// Rank orders states for the board: waiting first, offline last.
func (s State) Rank() int {
	switch s {
	case Waiting:
		return 0
	case Working:
		return 1
	case Idle:
		return 2
	case Stopped:
		return 3
	default:
		return 4
	}
}

// Label is the word shown for a state. A session with no process is shown
// as "closed": it can be reopened, nothing is lost.
func (s State) Label() string {
	switch s {
	case Stopped:
		return "closed"
	case Offline:
		return "disconnected"
	}
	return string(s)
}
