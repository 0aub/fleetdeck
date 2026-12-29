package cli

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/actions"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/connect"
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/hub"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/syncer"
	"github.com/0aub/fleetdeck/internal/ui"
)

// state is what most commands need: settings, managed sessions, the board.
type state struct {
	cfg     config.Config
	reg     *fleet.Registry
	entries []fleet.Entry
	now     time.Time
}

func loadState() (*state, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", config.Path(), err)
	}
	reg, err := fleet.LoadRegistry()
	if err != nil {
		return nil, fmt.Errorf("reading the managed sessions: %w", err)
	}
	now := time.Now()
	entries, newColors, err := fleet.Collect(&cfg, reg, now)
	if err != nil {
		return nil, err
	}
	if newColors {
		_ = cfg.Save() // keep project colors stable; a failure here is not fatal
	}
	return &state{cfg: cfg, reg: reg, entries: entries, now: now}, nil
}

func cmdStatus(args []string) error {
	_, opts, err := flags(args, "json", "local")
	if err != nil {
		return err
	}
	if opts["json"] != "" {
		st, err := loadState()
		if err != nil {
			return err
		}
		entries := st.entries
		if st.cfg.Hub != "" && opts["local"] == "" {
			entries = syncer.Merge(st.entries, st.cfg.Machine, syncer.LoadCache())
		}
		return printJSON(entries)
	}
	return statusView(os.Stdout, opts["local"] != "", ui.Width())
}

// statusView draws the board: this machine's sessions, plus every other
// machine's from the last sync unless local is set.
func statusView(w io.Writer, local bool, width int) error {
	st, err := loadState()
	if err != nil {
		return err
	}
	entries, fleetWide := st.entries, false
	var cache syncer.Cache
	if st.cfg.Hub != "" && !local {
		cache = syncer.LoadCache()
		entries, fleetWide = syncer.Merge(st.entries, st.cfg.Machine, cache), true
	}
	st.reg.MarkArchived(entries)
	shown := entries[:0:0]
	for _, e := range entries {
		if !e.Archived {
			shown = append(shown, e)
		}
	}
	entries = shown
	title := fmt.Sprintf("fleetdeck · %s · %d %s", st.cfg.Machine, len(entries), plural(len(entries), "session", "sessions"))
	if fleetWide {
		machines := len(cache.Remotes)
		if machines == 0 {
			machines = 1
		}
		title = fmt.Sprintf("fleetdeck · %d %s · %d %s", machines, plural(machines, "machine", "machines"), len(entries), plural(len(entries), "session", "sessions"))
	}
	renderBoard(w, entries, boardOptions{Title: title, Width: width, Now: st.now, ShowMachine: fleetWide})
	if fleetWide {
		switch {
		case cache.Fetched.IsZero():
			fmt.Fprintln(w, ui.Fg(ui.Faint, "  other machines appear within a minute, once the daemon syncs"))
		case st.now.Sub(cache.Fetched) > 10*time.Minute:
			fmt.Fprintln(w, ui.Fg(ui.Faint, "  other machines as of "+ago(cache.Fetched, st.now)+" · is the daemon running? fleetdeck doctor"))
		}
	}
	return nil
}

func cmdAdopt(args []string) error {
	pos, opts, err := flags(args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return usagef("usage: fleetdeck adopt SESSION [--name NAME] [--project PROJECT]")
	}
	st, err := loadState()
	if err != nil {
		return err
	}
	e, ok := fleet.Find(st.entries, pos[0])
	if !ok {
		return fmt.Errorf("no session %q on this machine (see `fleetdeck status`)", pos[0])
	}
	if e.Managed {
		return fmt.Errorf("%s is already managed", e.Name)
	}
	name := opts["name"]
	if name == "" {
		name = e.Name
	}
	for _, r := range syncer.LoadCache().Remotes {
		if r.Machine.Name == st.cfg.Machine {
			continue
		}
		for _, other := range r.Sessions {
			if other.Managed && other.Name == name {
				return fmt.Errorf("%q is already used on %s; names must be unique across machines (use --name)", name, r.Machine.Name)
			}
		}
	}
	eng := ""
	if e.Engine != "" && e.Engine != engines.EngineClaude {
		eng = e.Engine
	}
	m := fleet.Managed{Name: name, ID: e.ID, Cwd: e.Cwd, Project: opts["project"], Engine: eng, Started: engines.IsTurnBased(eng)}
	if err := st.reg.Add(m); err != nil {
		return err
	}
	if err := st.reg.Save(); err != nil {
		return err
	}
	fmt.Printf("  %s %s is now managed (project %s)\n", ui.Fg(ui.Green, "✓"), ui.Bold(name), orDefault(m.Project, e.Project))
	return nil
}

func cmdRemove(args []string) error {
	if len(args) != 1 {
		return usagef("usage: fleetdeck rm NAME")
	}
	reg, err := fleet.LoadRegistry()
	if err != nil {
		return err
	}
	m, err := reg.Remove(args[0])
	if err != nil {
		return err
	}
	if err := reg.Save(); err != nil {
		return err
	}
	resumeHint := "claude --resume " + m.ID
	switch m.EngineName() {
	case engines.EngineCodex:
		resumeHint = "codex resume " + m.ID
	case engines.EngineAgy:
		resumeHint = "agy --conversation " + m.ID
	}
	fmt.Printf("  %s %s is no longer managed. The conversation is kept (%s).\n", ui.Fg(ui.Green, "✓"), m.Name, resumeHint)
	return nil
}

// cmdNew makes a new managed session in a folder, as a lead or under one,
// and starts it.
func cmdNew(args []string) error {
	pos, opts, err := flags(args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return usagef("usage: fleetdeck new NAME FOLDER [--engine claude|codex|agy] [--sandbox safe|read-only|off] [--under LEAD] [--project NAME] [--prompt TEXT]\n" +
			"  Without --under, the new session is a lead. --engine picks claude (default), codex, or agy.")
	}
	eng, err := engines.Normalize(opts["engine"])
	if err != nil {
		return usagef("%s", err)
	}
	sandbox := ""
	if opts["sandbox"] != "" || engines.IsTurnBased(eng) {
		sandbox, err = engines.NormalizeSandbox(opts["sandbox"])
		if err != nil {
			return usagef("%s", err)
		}
	}
	// names are lowercase; take "Web-Lead" as "web-lead" instead of refusing it
	name, dir := strings.ToLower(pos[0]), expandHome(pos[1])
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return fmt.Errorf("no folder at %s", dir)
	}
	reg, err := fleet.LoadRegistry()
	if err != nil {
		return err
	}
	if _, ok := reg.ByName(name); ok {
		return fmt.Errorf("a managed session is already called %q", name)
	}
	lead := strings.ToLower(opts["under"])
	project := opts["project"]
	if lead != "" {
		lp, err := findLead(reg, lead)
		if err != nil {
			return err
		}
		if project == "" {
			project = lp
		}
	}
	id, err := newSessionID()
	if err != nil {
		return err
	}
	storedEng := ""
	if eng != engines.EngineClaude {
		storedEng = eng
	}
	managed := fleet.Managed{
		Name:    name,
		ID:      id,
		Cwd:     dir,
		Parent:  lead,
		Project: project,
		Engine:  storedEng,
		Sandbox: sandbox,
		Started: engines.IsTurnBased(eng),
		Added:   time.Now(),
	}
	if err := reg.Add(managed); err != nil {
		return err
	}
	if err := reg.Save(); err != nil {
		return err
	}
	role := "a lead"
	if lead != "" {
		role = "under " + lead
	}
	engLabel := ""
	if eng != engines.EngineClaude {
		engLabel = " (" + engines.Label(eng) + ", sandbox " + sandbox + ")"
	}
	fmt.Printf("  %s %s%s is a new managed session in %s, %s\n", ui.Fg(ui.Green, "✓"), ui.Bold(name), engLabel, ui.Dim(dir), role)

	st, err := loadState()
	if err != nil {
		return err
	}
	m, e, err := st.managedEntry(name)
	if err != nil {
		return err
	}
	if eng == engines.EngineClaude || lead != "" {
		ensureTeamTools(st.cfg)
	}
	if eng == engines.EngineAgy && lead == "" && !connect.AntigravityConnected() {
		_, _ = connect.Antigravity(connect.AntigravityConfigPath(), connect.LocalEntryFor(""))
	}
	if err := launch.Start(st.cfg, launchSession(m, e), opts["prompt"]); err != nil {
		return err
	}
	fmt.Printf("  %s started %s\n", ui.Fg(ui.Green, "✓"), ui.Bold(name))
	return nil
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// newSessionID makes a random (version 4) UUID for a new conversation.
func newSessionID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// findLead finds a lead by name on this machine, or on another machine
// through the hub, and returns its project.
func findLead(reg *fleet.Registry, name string) (string, error) {
	if l, ok := reg.ByName(name); ok {
		if l.Parent != "" {
			return "", fmt.Errorf("%s is itself a child of %s; pick a lead", l.Name, l.Parent)
		}
		return l.Project, nil // empty: Collect works it out from the lead's folder
	}
	for try := 0; try < 2; try++ {
		for _, r := range syncer.LoadCache().Remotes {
			for _, e := range r.Sessions {
				if e.Name == name && e.Managed {
					if e.Parent != "" {
						return "", fmt.Errorf("%s (on %s) is itself a child of %s; pick a lead", e.Name, r.Machine.Name, e.Parent)
					}
					return e.Project, nil
				}
			}
		}
		if try == 0 {
			quietSync() // not seen yet: fetch the other machines' sessions once
		}
	}
	return "", fmt.Errorf("no managed session is called %q on this machine or on any machine on your hub", name)
}

// cmdParent sets which lead a session works under, or makes it a lead.
// nameUsedElsewhere reports a managed session on another machine that
// already has name; names are unique across machines.
func nameUsedElsewhere(machine, name string) error {
	for _, r := range syncer.LoadCache().Remotes {
		if r.Machine.Name == machine {
			continue
		}
		for _, other := range r.Sessions {
			if other.Managed && other.Name == name {
				return fmt.Errorf("%q is already used on %s; names must be unique across machines", name, r.Machine.Name)
			}
		}
	}
	return nil
}

// cmdRename renames a managed session on this machine or, through the hub,
// on another one.
func cmdRename(args []string) error {
	if len(args) != 2 {
		return usagef("usage: fleetdeck rename NAME NEW-NAME")
	}
	old, name := strings.ToLower(args[0]), strings.ToLower(args[1])
	if err := fleet.CheckName(name); err != nil {
		return err
	}
	st, err := loadState()
	if err != nil {
		return err
	}
	if err := nameUsedElsewhere(st.cfg.Machine, name); err != nil {
		return err
	}
	if m, ok := st.reg.ByName(old); ok {
		e, _ := fleet.Find(st.entries, m.ID)
		result, detail := actions.Rename(st.reg, old, name, launch.RunningSession(launchSession(m, e)))
		if result != hub.Delivered {
			return errors.New(detail)
		}
		fmt.Printf("  %s %s\n", ui.Fg(ui.Green, "✓"), detail)
		return nil
	}
	for _, r := range syncer.LoadCache().Remotes {
		if r.Machine.Name == st.cfg.Machine {
			continue
		}
		for _, e := range r.Sessions {
			if e.Managed && e.Name == old {
				if err := queueRequestBy(old, "fleetdeck@"+st.cfg.Machine, "you, in fleetdeck", hub.ActRename, name); err != nil {
					return err
				}
				fmt.Printf("  %s sent to %s through the hub; it's renamed within a minute\n", ui.Fg(ui.Green, "✓"), r.Machine.Name)
				return nil
			}
		}
	}
	if e, ok := fleet.Find(st.entries, old); ok && !e.Managed {
		return fmt.Errorf("%s isn't managed, so its name comes from its title. Give it a name with: fleetdeck adopt %s --name %s", e.Name, e.Name, name)
	}
	return fmt.Errorf("no managed session is called %q on any machine", old)
}

func cmdParent(args []string) error {
	if len(args) != 2 {
		return usagef("usage: fleetdeck parent NAME LEAD   (or: fleetdeck parent NAME none, to make NAME a lead)")
	}
	reg, err := fleet.LoadRegistry()
	if err != nil {
		return err
	}
	m, ok := reg.ByName(strings.ToLower(args[0]))
	if !ok {
		return fmt.Errorf("no managed session is called %q (adopt it first)", args[0])
	}
	lead := strings.ToLower(args[1])
	if lead == "none" || lead == "-" {
		lead = ""
	} else {
		if lead == m.Name {
			return fmt.Errorf("a session can't be its own lead")
		}
		lp, err := findLead(reg, lead)
		if err != nil {
			return err
		}
		if _, local := reg.ByName(lead); !local && m.Project == "" {
			m.Project = lp // a lead on another machine: take its project now
		}
		for _, o := range reg.Sessions {
			if o.Parent == m.Name {
				return fmt.Errorf("%s leads %s, so it can't become a child; move %s first", m.Name, o.Name, o.Name)
			}
		}
	}
	m.Parent = lead
	if err := reg.Save(); err != nil {
		return err
	}
	if cfg, err := config.Load(); err == nil && lead != "" {
		ensureTeamTools(cfg)
	}
	if lead == "" {
		fmt.Printf("  %s %s is a lead\n", ui.Fg(ui.Green, "✓"), m.Name)
	} else {
		fmt.Printf("  %s %s works under %s\n", ui.Fg(ui.Green, "✓"), m.Name, lead)
	}
	if launch.Running(m.ID) && !engines.IsTurnBased(m.Engine) {
		fmt.Println(ui.Dim("  it learns its new role when it restarts: fleetdeck restart " + m.Name))
	}
	return nil
}

func cmdColor(args []string) error {
	if len(args) != 2 {
		return usagef("usage: fleetdeck config color PROJECT COLOR   (e.g. blue, or #3B82F6)")
	}
	hex, ok := fleet.NamedColors[strings.ToLower(args[1])]
	if !ok {
		hex = strings.ToUpper(args[1])
		if !strings.HasPrefix(hex, "#") {
			hex = "#" + hex
		}
		if ui.Hex(hex).String() != hex {
			return usagef("%q is not a color name or #RRGGBB", args[1])
		}
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cfg.ProjectColors[args[0]] = hex
	if !cfg.PinnedColors()[args[0]] {
		cfg.Pinned = append(cfg.Pinned, args[0])
	}
	if err := cfg.Save(); err != nil {
		return err
	}
	c := ui.Hex(hex)
	fmt.Printf("  %s %s\n", ui.Fg(c, ui.BarGlyph), ui.Fg(c, args[0])+ui.Dim(" is now "+hex))
	return nil
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func orDefault(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

// ensureTeamTools makes sure sessions have fleetdeck's tools, which a lead
// and its workers use to message each other. Adding them is what making a
// lead or a worker asks for, so it's done without a question.
func ensureTeamTools(cfg config.Config) {
	if connect.ClaudeCodeConnected() {
		return
	}
	if err := connect.ClaudeCode(launch.ClaudeBin(cfg), ""); err != nil {
		fmt.Println(ui.Fg(ui.Yellow, "  leads and workers message each other through fleetdeck, but adding it to Claude Code failed: "+err.Error()))
		fmt.Println(ui.Dim("  try: fleetdeck connect claude-code"))
		return
	}
	fmt.Printf("  %s added fleetdeck to Claude Code, so leads and workers can message each other\n", ui.Fg(ui.Green, "✓"))
}
