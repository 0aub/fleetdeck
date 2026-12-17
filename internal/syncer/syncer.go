// Package syncer runs one sync round between this machine and the hub:
// publish this machine's sessions, read every other machine's, and rebuild
// the shared board. The daemon runs rounds in a loop; the app runs
// one.
package syncer

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/0aub/fleetdeck/internal/actions"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/hub"
	"github.com/0aub/fleetdeck/internal/ui"
)

// state remembers what was last published, so unchanged data is not pushed
// again until the heartbeat is due.
type state struct {
	StatusHash string    `json:"status_hash"`
	StatusAt   time.Time `json:"status_at"`
	BoardHash  string    `json:"board_hash"`
	BoardAt    time.Time `json:"board_at"`
	// NotesKey and NotesAt are what STATUS.md last said and when it was
	// committed.
	NotesKey string    `json:"notes_key"`
	NotesAt  time.Time `json:"notes_at"`
}

// Cache is what the last round read from the hub. `fleetdeck status` uses
// it to show other machines without waiting for the network.
type Cache struct {
	Fetched time.Time    `json:"fetched"`
	Remotes []hub.Remote `json:"remotes"`
}

// Report says what a round did.
type Report struct {
	PublishedStatus bool
	PublishedBoard  bool
	PublishedNotes  bool // STATUS.md was committed
	Machines        int
	Sessions        int
	Entries         []fleet.Entry // this machine's sessions
	Results         []hub.Result  // requests handled in this round
}

func statePath() string { return filepath.Join(config.Dir(), "sync-state.json") }

// CachePath is where the last round's hub data is kept.
func CachePath() string { return filepath.Join(config.Dir(), "remotes.json") }

// Options controls a round.
type Options struct {
	// Requests handles controller requests for this machine's sessions.
	Requests bool
	// Runner carries out requests; nil uses the real one.
	Runner actions.Runner
}

// Round runs one sync round.
func Round(cfg *config.Config, reg *fleet.Registry, version string, opts Options) (Report, error) {
	var rep Report
	if cfg.Hub == "" {
		return rep, errors.New("no hub set up yet (run `fleetdeck hub connect OWNER/REPO`)")
	}
	now := time.Now()
	h := hub.New(cfg.Hub, config.Dir())
	if err := h.Ensure(hub.Starter()); err != nil {
		return rep, err
	}

	// this machine's sessions
	entries, _, err := fleet.Collect(cfg, reg, now)
	if err != nil {
		return rep, err
	}

	// project colors: the hub's win, new ones are added to the hub, and no
	// two active projects on any machine share one
	merged, needsUpdate := hub.MergeColors(cfg.ProjectColors, hub.Colors(h.Dir))
	active := fleet.ActiveProjects(entries)
	for _, r := range LoadCache().Remotes {
		if r.Machine.Name != cfg.Machine {
			active = append(active, fleet.ActiveProjects(r.Sessions)...)
		}
	}
	if fleet.AssignColors(merged, active, cfg.PinnedColors()) {
		needsUpdate = true
	}
	if needsUpdate {
		if err := h.Commit("Update project colors", func(dir string) error {
			return hub.WriteColors(dir, merged)
		}); err != nil {
			return rep, err
		}
	}
	cfg.ProjectColors = merged
	_ = cfg.Save()
	for i := range entries {
		if c, ok := merged[entries[i].Project]; ok {
			entries[i].Color = c
		}
	}
	rep.Entries = entries

	if opts.Requests {
		run := opts.Runner
		if run == nil {
			run = actions.Live{Cfg: *cfg}
		}
		res, err := actions.Process(h, *cfg, reg, entries, run)
		rep.Results = res
		if err != nil {
			return rep, err
		}
		if len(res) > 0 { // states may have changed
			if fresh, _, err := fleet.Collect(cfg, reg, time.Now()); err == nil {
				entries = fresh
				rep.Entries = fresh
			}
		}
	}

	st := loadState()
	files, hash := hub.StatusFiles(*cfg, version, entries, actions.RecentResults(), now)
	if hash != st.StatusHash || now.Sub(st.StatusAt) >= hub.HeartbeatEvery {
		if err := h.Publish(hub.StatusBranch(cfg.Machine), files, "Status of "+cfg.Machine); err != nil {
			return rep, err
		}
		st.StatusHash, st.StatusAt, rep.PublishedStatus = hash, now, true
	}

	remotes, err := h.ReadRemotes(now)
	if err != nil {
		return rep, err
	}
	saveCache(Cache{Fetched: now, Remotes: remotes})
	rep.Machines = len(remotes)
	for _, r := range remotes {
		rep.Sessions += len(r.Sessions)
	}

	if md, key := hub.StatusMarkdown(remotes, now, cfg.Location()); NotesDue(st, key, now) {
		if err := h.Commit("Update "+hub.StatusPath, func(dir string) error {
			return os.WriteFile(filepath.Join(dir, hub.StatusPath), []byte(md), 0o644)
		}); err != nil {
			return rep, err
		}
		st.NotesKey, st.NotesAt, rep.PublishedNotes = key, now, true
	}

	board, bhash := hub.BuildBoard(remotes, merged, now)
	if bhash != st.BoardHash || now.Sub(st.BoardAt) >= hub.HeartbeatEvery {
		if err := h.Publish(hub.BoardBranch, board, "Board"); err != nil {
			return rep, err
		}
		st.BoardHash, st.BoardAt, rep.PublishedBoard = bhash, now, true
	}
	saveState(st)
	return rep, nil
}

// NotesDue reports whether STATUS.md should be committed: only when it
// has news, and never twice within hub.StatusEvery.
func NotesDue(st state, key string, now time.Time) bool {
	return key != st.NotesKey && now.Sub(st.NotesAt) >= hub.StatusEvery
}

// LoadCache reads the last round's hub data. A missing cache is empty.
func LoadCache() Cache {
	var c Cache
	if b, err := os.ReadFile(CachePath()); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c
}

func saveCache(c Cache) {
	if b, err := json.Marshal(c); err == nil {
		_ = config.WriteFileAtomic(CachePath(), b, 0o600)
	}
}

func loadState() state {
	var s state
	if b, err := os.ReadFile(statePath()); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	return s
}

func saveState(s state) {
	if b, err := json.Marshal(s); err == nil {
		_ = config.WriteFileAtomic(statePath(), b, 0o600)
	}
}

// Merge combines this machine's live sessions with the other machines'
// cached ones, for showing the whole fleet.
func Merge(local []fleet.Entry, machine string, c Cache) []fleet.Entry {
	out := append([]fleet.Entry{}, local...)
	for _, r := range c.Remotes {
		if r.Machine.Name == machine {
			continue
		}
		gone := r.Machine.Offline(time.Now()) // checked on every read, not only at sync time
		for _, e := range r.Sessions {
			if e.Color == "" {
				e.Color = ui.Muted.String()
			}
			if gone {
				e.State = fleet.Offline
			}
			out = append(out, e)
		}
	}
	return out
}
