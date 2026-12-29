package cli

import (
	"fmt"
	"strings"

	"github.com/0aub/fleetdeck/internal/actions"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/hub"
	"github.com/0aub/fleetdeck/internal/note"
)

// cmdRunTurn drains queued briefs for a headless Codex or Antigravity
// session, updates its conversation ID when newly created, and forwards each
// reply back to its parent lead.
func cmdRunTurn(args []string) error {
	if len(args) != 1 {
		return usagef("usage: fleetdeck run-turn NAME")
	}
	name := strings.ToLower(strings.TrimSpace(args[0]))
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	reg, err := fleet.LoadRegistry()
	if err != nil {
		return err
	}
	m, ok := reg.ByName(name)
	if !ok {
		return fmt.Errorf("no managed session named %q", name)
	}
	spec := engines.TurnSpec{
		Name:    m.Name,
		ID:      m.ID,
		Cwd:     m.Cwd,
		Engine:  m.EngineName(),
		Sandbox: m.Sandbox,
		Parent:  m.Parent,
	}
	return engines.DrainTurns(cfg, spec, func(rep engines.TurnReport) {
		onWorkerTurnComplete(cfg, name, rep)
	})
}

func onWorkerTurnComplete(cfg config.Config, workerName string, rep engines.TurnReport) {
	reg, err := fleet.LoadRegistry()
	if err != nil {
		return
	}
	m, ok := reg.ByName(workerName)
	if !ok {
		return
	}
	if rep.SessionID != "" && rep.SessionID != m.ID {
		if _, taken := reg.ByID(rep.SessionID); !taken {
			m.ID = rep.SessionID
			_ = reg.Save()
		}
	}

	leadName := strings.TrimSpace(rep.Item.ReportTo)
	if leadName == "" {
		leadName = strings.TrimSpace(m.Parent)
	}
	if leadName == "" || leadName == m.Name {
		return
	}

	var notePtr *note.Note
	if m.Cwd != "" {
		if n, ok := note.Read(note.Path(m.Cwd, m.Name)); ok {
			notePtr = &n
		}
	}
	report := actions.FormatWorkerReport(m.Name, m.EngineName(), rep.Reply, rep.Err, notePtr)
	senderBy := fmt.Sprintf("%s (%s worker)", m.Name, m.EngineName())

	st, err := loadState()
	if err == nil {
		if parentEntry, local := fleet.Find(st.entries, leadName); local {
			_ = actions.Do("fleetdeck@"+st.cfg.Machine, senderBy, hub.ActMessage, report,
				parentEntry, hub.Controllers{}, st.cfg, st.reg, actions.Live{Cfg: st.cfg})
			return
		}
	}
	if cfg.Hub != "" {
		_ = queueRequestBy(leadName, "fleetdeck@"+cfg.Machine, senderBy, hub.ActMessage, report)
	}
}
