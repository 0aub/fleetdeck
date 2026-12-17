package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/fleet"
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
	m := fleet.Managed{Name: name, ID: e.ID, Cwd: e.Cwd, Project: opts["project"]}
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
	fmt.Printf("  %s %s is no longer managed. The conversation is kept (claude --resume %s).\n", ui.Fg(ui.Green, "✓"), m.Name, m.ID)
	return nil
}

// cmdParent sets which lead a session works under, or makes it a lead.
func cmdParent(args []string) error {
	if len(args) != 2 {
		return usagef("usage: fleetdeck parent NAME LEAD   (or: fleetdeck parent NAME none, to make NAME a lead)")
	}
	reg, err := fleet.LoadRegistry()
	if err != nil {
		return err
	}
	m, ok := reg.ByName(args[0])
	if !ok {
		return fmt.Errorf("no managed session is called %q (adopt it first)", args[0])
	}
	lead := args[1]
	if lead == "none" || lead == "-" {
		lead = ""
	} else {
		l, ok := reg.ByName(lead)
		switch {
		case !ok:
			return fmt.Errorf("no managed session is called %q", lead)
		case l.Name == m.Name:
			return fmt.Errorf("a session can't be its own lead")
		case l.Parent != "":
			return fmt.Errorf("%s is itself a child of %s; pick a lead", l.Name, l.Parent)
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
	if lead == "" {
		fmt.Printf("  %s %s is a lead\n", ui.Fg(ui.Green, "✓"), m.Name)
	} else {
		fmt.Printf("  %s %s works under %s\n", ui.Fg(ui.Green, "✓"), m.Name, lead)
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
