package hub

import (
	"encoding/json"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/fleet"
)

// OfflineAfter is how long a machine may stay silent before its sessions
// show as offline. Machines report at least every HeartbeatEvery.
const (
	HeartbeatEvery = 5 * time.Minute
	OfflineAfter   = 15 * time.Minute
)

// Machine is what a machine publishes about itself in machine.json.
type Machine struct {
	Name     string    `json:"machine"`
	OS       string    `json:"os"`
	Arch     string    `json:"arch"`
	Version  string    `json:"fleetdeck_version"`
	Sharing  string    `json:"sharing"`
	Updated  time.Time `json:"updated"`
	Sessions int       `json:"sessions"`
}

// Offline reports whether the machine has been silent too long.
func (m Machine) Offline(now time.Time) bool { return now.Sub(m.Updated) > OfflineAfter }

// StatusBranch is the branch a machine publishes to.
func StatusBranch(machine string) string { return "status/" + machine }

// ForSharing removes what a machine must not publish. In status-only mode
// no conversation text and no local paths leave the machine: only names,
// projects, states and times.
func ForSharing(entries []fleet.Entry, sharing string) []fleet.Entry {
	out := make([]fleet.Entry, len(entries))
	for i, e := range entries {
		e.Cwd = "" // local paths stay local in every mode
		if sharing == config.ShareStatus {
			e.Title, e.LastReply, e.Touches = "", "", nil
			e.StatusOnly = true
		} else {
			e.LastReply = clip(e.LastReply, 1500)
		}
		out[i] = e
	}
	return out
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// StatusFiles builds the files of a machine's status branch. The hash leaves
// out the time of the update, so an unchanged machine can skip publishing.
func StatusFiles(cfg config.Config, version string, entries []fleet.Entry, results []Result, now time.Time) (files map[string][]byte, hash string) {
	shared := ForSharing(entries, cfg.Sharing)
	sort.Slice(shared, func(i, j int) bool { return shared[i].Name < shared[j].Name })
	m := Machine{
		Name: cfg.Machine, OS: osName(), Arch: runtime.GOARCH, Version: version,
		Sharing: cfg.Sharing, Sessions: len(shared),
	}
	sessions, _ := json.MarshalIndent(shared, "", "  ")
	stable, _ := json.Marshal(m) // without the time
	m.Updated = now.UTC()
	machine, _ := json.MarshalIndent(m, "", "  ")
	if len(results) > 20 {
		results = results[len(results)-20:]
	}
	if results == nil {
		results = []Result{}
	}
	res, _ := json.MarshalIndent(results, "", "  ")
	files = map[string][]byte{"machine.json": append(machine, '\n'), "sessions.json": append(sessions, '\n'), "results.json": append(res, '\n')}
	return files, HashFiles(map[string][]byte{"m": stable, "s": sessions, "r": res})
}

// osName says "wsl" for Linux running inside Windows.
func osName() string {
	if runtime.GOOS == "linux" && isWSL() {
		return "wsl"
	}
	return runtime.GOOS
}

// Remote is one machine as read from the hub.
type Remote struct {
	Machine  Machine
	Sessions []fleet.Entry
	Results  []Result
}

// ReadRemotes fetches every machine's status branch and reads it. Sessions
// of machines that stopped reporting are marked offline.
func (h *Hub) ReadRemotes(now time.Time) ([]Remote, error) {
	if err := h.FetchPrefix("status/"); err != nil {
		return nil, err
	}
	branches, err := h.localStatusBranches()
	if err != nil {
		return nil, err
	}
	var out []Remote
	for _, b := range branches {
		var r Remote
		mb, err := h.ReadFile(b, "machine.json")
		if err != nil || json.Unmarshal(mb, &r.Machine) != nil {
			continue
		}
		if sb, err := h.ReadFile(b, "sessions.json"); err == nil {
			_ = json.Unmarshal(sb, &r.Sessions)
		}
		if rb, err := h.ReadFile(b, "results.json"); err == nil {
			_ = json.Unmarshal(rb, &r.Results)
		}
		if r.Machine.Offline(now) {
			for i := range r.Sessions {
				r.Sessions[i].State = fleet.Offline
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// localStatusBranches lists the fetched status branches.
func (h *Hub) localStatusBranches() ([]string, error) {
	out, err := run(h.Dir, "for-each-ref", "--format=%(refname:strip=3)", "refs/remotes/origin/status/")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if l != "" {
			names = append(names, l)
		}
	}
	sort.Strings(names)
	return names, nil
}
