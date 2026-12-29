package engines

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/0aub/fleetdeck/internal/claude"
	"github.com/0aub/fleetdeck/internal/config"
)

// TurnRunning records an active headless turn run by `fleetdeck run-turn`.
type TurnRunning struct {
	PID       int       `json:"pid"`
	SessionID string    `json:"session_id"`
	Name      string    `json:"name"`
	Engine    string    `json:"engine"`
	Cwd       string    `json:"cwd,omitempty"`
	StartedAt time.Time `json:"started_at"`
}

func turnsDir() string { return filepath.Join(config.Dir(), "turns") }

// TurnRunPath is where an active headless turn records its PID.
func TurnRunPath(name string) string {
	return filepath.Join(turnsDir(), name+".json")
}

// FindRunning finds live processes for the given engine ("codex" or "agy"):
// both headless turns started by fleetdeck and interactive terminal sessions.
func FindRunning(engine string) claude.Running {
	r := claude.Running{ByID: map[string]int{}, ByCwd: map[string][]int{}}
	fromTurnFiles(engine, r)
	fromEngineProcessTable(engine, r)
	return r
}

func fromTurnFiles(engine string, r claude.Running) {
	files, _ := filepath.Glob(filepath.Join(turnsDir(), "*.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var tr TurnRunning
		if json.Unmarshal(b, &tr) != nil || Effective(tr.Engine) != Effective(engine) {
			continue
		}
		if tr.PID <= 0 || !claude.ProcessAlive(tr.PID) {
			continue
		}
		if tr.SessionID != "" {
			r.ByID[tr.SessionID] = tr.PID
		}
		if tr.Cwd != "" {
			cwd := filepath.Clean(tr.Cwd)
			r.ByCwd[cwd] = append(r.ByCwd[cwd], tr.PID)
		}
	}
}

// ActiveTurnPID returns the live `fleetdeck run-turn` PID for session name, or 0.
func ActiveTurnPID(name string) int {
	b, err := os.ReadFile(TurnRunPath(name))
	if err != nil {
		return 0
	}
	var tr TurnRunning
	if json.Unmarshal(b, &tr) != nil || tr.PID <= 0 || !claude.ProcessAlive(tr.PID) {
		return 0
	}
	return tr.PID
}

func matchEngineArgs(engine string, args []string) (bool, string) {
	switch Effective(engine) {
	case EngineCodex:
		return ParseCodexArgs(args)
	case EngineAgy:
		return ParseAgyArgs(args)
	default:
		return false, ""
	}
}
