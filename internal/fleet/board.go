package fleet

import (
	"github.com/0aub/fleetdeck/internal/note"
	"github.com/0aub/fleetdeck/internal/ui"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/claude"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/project"
)

// Entry is one session on the board.
type Entry struct {
	Name    string   `json:"name"`
	ID      string   `json:"id"`
	Managed bool     `json:"managed"`
	Machine string   `json:"machine"`
	Project string   `json:"project"`
	Color   string   `json:"color"`
	Touches []string `json:"touches,omitempty"`
	State   State    `json:"state"`
	Title   string   `json:"title,omitempty"`
	// Renamed means the user gave the session a name in Claude Code
	// (/rename), a strong hint they care about it.
	Renamed bool `json:"renamed,omitempty"`
	// Archived means hidden on this machine's board (never shared).
	Archived     bool      `json:"-"`
	LastReply    string    `json:"last_reply,omitempty"`
	LastActivity time.Time `json:"last_activity"`
	Cwd          string    `json:"cwd,omitempty"`
	StatusOnly   bool      `json:"status_only,omitempty"` // its machine shares states only, no text
	// Note is the session's own status note, nil when it hasn't written one.
	Note *note.Note `json:"note,omitempty"`
	// Parent is the lead a managed session works under; empty for a lead.
	Parent string `json:"parent,omitempty"`
	// Repo is the session's repository, like "owner/name", from its git
	// remote; empty when it has none.
	Repo string `json:"repo,omitempty"`
	// Engine is "" for Claude Code, or "codex" / "agy".
	Engine string `json:"engine,omitempty"`
	// Sandbox is the permission level for headless workers ("safe", "read-only", "off").
	Sandbox string `json:"sandbox,omitempty"`
}

// EngineName returns the canonical engine ("claude" when empty).
func (e Entry) EngineName() string {
	return engines.Effective(e.Engine)
}

// Role is "lead", "child of NAME", or "" for a session fleetdeck doesn't
// manage.
func (e Entry) Role() string {
	switch {
	case !e.Managed:
		return ""
	case e.Parent != "":
		return "child of " + e.Parent
	default:
		return "lead"
	}
}

// Group is one project's sessions.
type Group struct {
	Project string
	Color   string
	Entries []Entry
}

type taggedSession struct {
	claude.Session
	engine string
}

// Collect builds this machine's board: every session active in the last
// RecentDays plus every managed session, with project, color and state.
// It reports whether new project colors were handed out, so the caller can
// save the config.
func Collect(cfg *config.Config, reg *Registry, now time.Time) ([]Entry, bool, error) {
	claudeDir := config.ClaudeDir()
	codexDir := config.CodexDir()
	agyDir := config.AgyDir()
	since := now.Add(-time.Duration(cfg.RecentDays) * 24 * time.Hour)

	claudeSessions, err := claude.Discover(claudeDir, since)
	if err != nil {
		return nil, false, err
	}
	var sessions []taggedSession
	seen := map[string]bool{}
	for _, s := range claudeSessions {
		sessions = append(sessions, taggedSession{Session: s, engine: engines.EngineClaude})
		seen[s.ID] = true
	}
	if codexSessions, err := engines.DiscoverCodex(codexDir, since); err == nil {
		for _, s := range codexSessions {
			if !seen[s.ID] {
				sessions = append(sessions, taggedSession{Session: s, engine: engines.EngineCodex})
				seen[s.ID] = true
			}
		}
	}
	if agySessions, err := engines.DiscoverAgy(agyDir, since); err == nil {
		for _, s := range agySessions {
			if !seen[s.ID] {
				sessions = append(sessions, taggedSession{Session: s, engine: engines.EngineAgy})
				seen[s.ID] = true
			}
		}
	}

	// managed sessions stay on the board however old they are
	for i := range reg.Sessions {
		m := &reg.Sessions[i]
		eng := m.EngineName()
		// If a turn-based worker completed its first turn and learned its real engine conversation ID, sync it.
		if engines.IsTurnBased(eng) {
			if out, ok := engines.LastOutcome(m.Name); ok && out.SessionID != "" && out.SessionID != m.ID {
				if _, taken := reg.ByID(out.SessionID); !taken {
					m.ID = out.SessionID
					_ = reg.Save()
				}
			}
		}
		if seen[m.ID] {
			continue
		}
		if s, ok := readManagedTranscript(eng, claudeDir, codexDir, agyDir, m.ID); ok {
			if s.Cwd == "" {
				s.Cwd = m.Cwd
			}
			sessions = append(sessions, taggedSession{Session: s, engine: eng})
			seen[s.ID] = true
			continue
		}
		synth := claude.Session{ID: m.ID, Cwd: m.Cwd, Title: m.Name}
		if engines.IsTurnBased(eng) && !m.Added.IsZero() {
			synth.LastActivity = m.Added
		}
		sessions = append(sessions, taggedSession{Session: synth, engine: eng})
		seen[m.ID] = true
	}

	// Merge latest headless turn outcomes onto turn-based managed sessions.
	for i := range sessions {
		m, ok := reg.ByID(sessions[i].ID)
		if !ok || !engines.IsTurnBased(m.EngineName()) {
			continue
		}
		sessions[i].engine = m.EngineName()
		if sessions[i].Cwd == "" {
			sessions[i].Cwd = m.Cwd
		}
		if out, ok := engines.LastOutcome(m.Name); ok {
			if out.LastReply != "" && (sessions[i].LastReply == "" || !out.UpdatedAt.Before(sessions[i].LastActivity)) {
				sessions[i].LastReply = out.LastReply
			}
			if out.UpdatedAt.After(sessions[i].LastActivity) {
				sessions[i].LastActivity = out.UpdatedAt
			}
		}
	}

	// a running session stays on the board however long it has been quiet
	runningClaude := claude.FindRunning(claudeDir)
	runningCodex := engines.FindRunning(engines.EngineCodex)
	runningAgy := engines.FindRunning(engines.EngineAgy)

	addRunning := func(path string) {
		if path == "" {
			return
		}
		s, err := claude.ReadSession(path)
		if err != nil || seen[s.ID] || s.Cwd == "" || s.OneShot() {
			return
		}
		sessions = append(sessions, taggedSession{Session: s, engine: engines.EngineClaude})
		seen[s.ID] = true
	}
	for id := range runningClaude.ByID {
		if !seen[id] {
			addRunning(findTranscript(claudeDir, id))
		}
	}
	for cwd := range runningClaude.ByCwd {
		addRunning(newestTranscriptIn(claudeDir, cwd))
	}
	for id := range runningCodex.ByID {
		if !seen[id] {
			if p := engines.FindCodexTranscript(codexDir, id); p != "" {
				if s, err := engines.ReadCodexSession(p); err == nil && s.Cwd != "" {
					sessions = append(sessions, taggedSession{Session: s, engine: engines.EngineCodex})
					seen[s.ID] = true
				}
			}
		}
	}
	for id := range runningAgy.ByID {
		if !seen[id] {
			if p := engines.FindAgyTranscript(agyDir, id); p != "" {
				if s, err := engines.ReadAgySession(p); err == nil && s.Cwd != "" {
					sessions = append(sessions, taggedSession{Session: s, engine: engines.EngineAgy})
					seen[s.ID] = true
				}
			}
		}
	}

	rawSessions := make([]claude.Session, len(sessions))
	for i, ts := range sessions {
		rawSessions[i] = ts.Session
	}
	newest := newestPerCwd(rawSessions)
	res := project.NewResolver()
	names := nameTaker{reg: reg, used: map[string]bool{}}
	for _, m := range reg.Sessions {
		names.used[m.Name] = true
	}

	var out []Entry
	changed := false
	repos := repoCache{}
	// a child belongs to its lead's project unless you set one for it
	leadProject := map[string]string{}
	for _, m := range reg.Sessions {
		if m.Parent == "" {
			p := m.Project
			if p == "" {
				p = res.Of(m.Cwd)
			}
			leadProject[m.Name] = p
		}
	}
	for _, ts := range sessions {
		s := ts.Session
		eng := engines.Effective(ts.engine)
		e := Entry{
			ID: s.ID, Machine: cfg.Machine, Title: s.Title, Cwd: s.Cwd, Renamed: s.CustomTitle != "",
			LastActivity: s.LastActivity, LastReply: s.LastReply,
		}
		if eng != engines.EngineClaude {
			e.Engine = eng
		}
		m, managed := reg.ByID(s.ID)
		if managed {
			e.Name, e.Managed = m.Name, true
			e.Project = m.Project
			e.Parent = m.Parent
			e.Sandbox = m.Sandbox
			if m.EngineName() != engines.EngineClaude {
				e.Engine = m.EngineName()
				eng = m.EngineName()
			}
			if e.Project == "" && m.Parent != "" {
				e.Project = leadProject[m.Parent]
			}
		} else {
			e.Name = names.take(s)
		}
		if e.Project == "" {
			e.Project = res.Of(s.Cwd)
		}
		e.Touches = res.Touches(e.Project, s.Touched)

		newestHere := newest[filepath.Clean(s.Cwd)] == s.ID
		recentPending := s.PendingTool && now.Sub(s.LastActivity) < WorkingWindow
		switch eng {
		case engines.EngineCodex:
			isRun := runningCodex.IsRunning(s, newestHere) || (managed && engines.ActiveTurnPID(m.Name) > 0) || recentPending
			if managed {
				active := !m.Paused && (m.Started || isRun || s.LastReply != "")
				e.State = InferTurn(s.LastReply, isRun, active)
			} else {
				e.State = Infer(s, isRun, now)
			}
		case engines.EngineAgy:
			isRun := runningAgy.IsRunning(s, newestHere) || (managed && engines.ActiveTurnPID(m.Name) > 0) || recentPending
			if managed {
				active := !m.Paused && (m.Started || isRun || s.LastReply != "")
				e.State = InferTurn(s.LastReply, isRun, active)
			} else {
				e.State = Infer(s, isRun, now)
			}
		default:
			e.State = Infer(s, runningClaude.IsRunning(s, newestHere), now)
		}

		if s.Cwd != "" {
			e.Repo = repos.of(s.Cwd)
			if n, ok := readNote(s.Cwd, e.Name, prevName(reg, s.ID)); ok {
				n.MarkStale(e.LastActivity)
				e.Note = &n
			}
		}
		out = append(out, e)
	}
	changed = AssignColors(cfg.ProjectColors, ActiveProjects(out), cfg.PinnedColors())
	for i := range out {
		if c, ok := cfg.ProjectColors[out[i].Project]; ok {
			out[i].Color = c
		} else {
			out[i].Color = ui.Muted.String()
		}
	}
	return out, changed, nil
}

func readManagedTranscript(eng, claudeDir, codexDir, agyDir, id string) (claude.Session, bool) {
	switch eng {
	case engines.EngineCodex:
		if p := engines.FindCodexTranscript(codexDir, id); p != "" {
			if s, err := engines.ReadCodexSession(p); err == nil {
				return s, true
			}
		}
	case engines.EngineAgy:
		if p := engines.FindAgyTranscript(agyDir, id); p != "" {
			if s, err := engines.ReadAgySession(p); err == nil {
				return s, true
			}
		}
	default:
		if p := findTranscript(claudeDir, id); p != "" {
			if s, err := claude.ReadSession(p); err == nil {
				return s, true
			}
		}
	}
	return claude.Session{}, false
}

// ActiveProjects are the projects that need a color of their own: those
// with a managed session or one that is running.
func ActiveProjects(entries []Entry) []string {
	var out []string
	for _, e := range entries {
		if e.Managed || e.State == Working || e.State == Waiting || e.State == Idle {
			out = append(out, e.Project)
		}
	}
	return out
}

// findTranscript finds a conversation file by id in any project folder.
func findTranscript(claudeDir, id string) string {
	m, _ := filepath.Glob(filepath.Join(claudeDir, "projects", "*", id+".jsonl"))
	if len(m) > 0 {
		if _, err := os.Stat(m[0]); err == nil {
			return m[0]
		}
	}
	return ""
}

func newestPerCwd(ss []claude.Session) map[string]string {
	best := map[string]claude.Session{}
	for _, s := range ss {
		k := filepath.Clean(s.Cwd)
		if b, ok := best[k]; !ok || s.LastActivity.After(b.LastActivity) {
			best[k] = s
		}
	}
	out := map[string]string{}
	for k, s := range best {
		out[k] = s.ID
	}
	return out
}

// nameTaker gives unmanaged sessions short, unique display names made from
// their titles. They are only for reading the board; adopting a session
// gives it a permanent name.
type nameTaker struct {
	reg  *Registry
	used map[string]bool
}

func (n nameTaker) take(s claude.Session) string {
	base := slug(s.Title)
	if len(base) > 24 {
		base = strings.TrimRight(base[:24], "-")
	}
	if base == "" {
		base = s.ID[:8]
	}
	name := base
	if n.used[name] {
		name = base + "-" + s.ID[:4]
	}
	n.used[name] = true
	return name
}

// Groups sorts the board into projects (alphabetical), and each project's
// sessions by state (waiting first) and then by most recent activity.
func Groups(entries []Entry) []Group {
	by := map[string]*Group{}
	var order []string
	for _, e := range entries {
		g, ok := by[e.Project]
		if !ok {
			g = &Group{Project: e.Project, Color: e.Color}
			by[e.Project] = g
			order = append(order, e.Project)
		}
		g.Entries = append(g.Entries, e)
	}
	sort.Strings(order)
	out := make([]Group, 0, len(order))
	for _, p := range order {
		g := by[p]
		sort.SliceStable(g.Entries, func(i, j int) bool {
			a, b := g.Entries[i], g.Entries[j]
			if a.State.Rank() != b.State.Rank() {
				return a.State.Rank() < b.State.Rank()
			}
			return a.LastActivity.After(b.LastActivity)
		})
		out = append(out, *g)
	}
	return out
}

// Find looks a session up by name, by full id, or by an id prefix of at
// least 6 characters.
func Find(entries []Entry, ref string) (Entry, bool) {
	for _, e := range entries {
		if e.Name == ref || e.ID == ref {
			return e, true
		}
	}
	if len(ref) >= 6 {
		var hit []Entry
		for _, e := range entries {
			if strings.HasPrefix(e.ID, ref) {
				hit = append(hit, e)
			}
		}
		if len(hit) == 1 {
			return hit[0], true
		}
	}
	return Entry{}, false
}

// newestTranscriptIn returns the newest conversation file Claude Code keeps
// for a folder. Claude Code names the folder's directory after its path,
// with every character other than a letter or digit turned into "-".
func newestTranscriptIn(claudeDir, cwd string) string {
	enc := []rune(filepath.ToSlash(filepath.Clean(cwd)))
	for i, r := range enc {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			enc[i] = '-'
		}
	}
	files, _ := filepath.Glob(filepath.Join(claudeDir, "projects", string(enc), "*.jsonl"))
	newest, newestAt := "", time.Time{}
	for _, f := range files {
		if strings.HasPrefix(filepath.Base(f), "agent-") {
			continue
		}
		if st, err := os.Stat(f); err == nil && st.ModTime().After(newestAt) {
			newest, newestAt = f, st.ModTime()
		}
	}
	return newest
}

// SectionKind says what a board section holds.
type SectionKind int

const (
	SectionWaiting SectionKind = iota
	SectionProject
	SectionClosed
	SectionArchived
)

// Section is one block of the board.
type Section struct {
	Kind    SectionKind
	Title   string
	Color   string // the project color for SectionProject
	Entries []Entry
}

// Sections orders the board: sessions waiting for you, then one block per
// project (open sessions and the sessions you manage), then closed
// sessions you don't manage, newest first. Archived sessions come last, and
// only when showArchived is set.
func Sections(entries []Entry, showArchived bool) []Section {
	var waiting, closed, archived, rest []Entry
	for _, e := range entries {
		switch {
		case e.Archived:
			archived = append(archived, e)
		case e.State == Waiting:
			waiting = append(waiting, e)
		case e.State == Stopped && !e.Managed:
			closed = append(closed, e)
		default:
			rest = append(rest, e)
		}
	}
	var out []Section
	if len(waiting) > 0 {
		out = append(out, Section{Kind: SectionWaiting, Title: "WAITING FOR YOU", Entries: waiting})
	}
	for _, g := range Groups(rest) {
		out = append(out, Section{Kind: SectionProject, Title: g.Project, Color: g.Color, Entries: g.Entries})
	}
	newest := func(list []Entry) {
		sort.SliceStable(list, func(i, j int) bool { return list[i].LastActivity.After(list[j].LastActivity) })
	}
	if len(closed) > 0 {
		newest(closed)
		out = append(out, Section{Kind: SectionClosed, Title: "CLOSED", Entries: closed})
	}
	if showArchived && len(archived) > 0 {
		newest(archived)
		out = append(out, Section{Kind: SectionArchived, Title: "ARCHIVED", Entries: archived})
	}
	return out
}

// CountArchived counts the hidden entries.
func CountArchived(entries []Entry) int {
	n := 0
	for _, e := range entries {
		if e.Archived {
			n++
		}
	}
	return n
}

// repoCache finds each folder's repository once per Collect.
type repoCache map[string]string

func (c repoCache) of(cwd string) string {
	if r, ok := c[cwd]; ok {
		return r
	}
	r := ""
	if out, err := exec.Command("git", "-C", cwd, "config", "--get", "remote.origin.url").Output(); err == nil {
		r = RepoName(strings.TrimSpace(string(out)))
	}
	c[cwd] = r
	return r
}

// RepoName turns a git remote URL into "owner/name" for GitHub, or
// "host/path" for any other host. Credentials in the URL are dropped.
func RepoName(url string) string {
	u := strings.TrimSuffix(strings.TrimSpace(url), "/")
	u = strings.TrimSuffix(u, ".git")
	if u == "" {
		return ""
	}
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
		if at := strings.LastIndex(u, "@"); at >= 0 && at < strings.Index(u+"/", "/") {
			u = u[at+1:]
		}
	} else if at := strings.Index(u, "@"); at >= 0 && strings.Contains(u, ":") {
		u = strings.Replace(u[at+1:], ":", "/", 1) // git@host:owner/name
	}
	host, path, ok := strings.Cut(u, "/")
	if !ok {
		return u
	}
	host, _, _ = strings.Cut(host, ":") // drop a port
	if host == "github.com" || host == "www.github.com" {
		return path
	}
	return host + "/" + path
}

func prevName(reg *Registry, id string) string {
	if m, ok := reg.ByID(id); ok {
		return m.PrevName
	}
	return ""
}

// readNote reads a session's note, and after a rename the note under its old
// name too, keeping whichever was written last.
func readNote(cwd, name, prev string) (note.Note, bool) {
	n, ok := note.Read(note.Path(cwd, name))
	if prev == "" || note.Slug(prev) == note.Slug(name) {
		return n, ok
	}
	if o, ook := note.Read(note.Path(cwd, prev)); ook && (!ok || o.Updated.After(n.Updated)) {
		return o, true
	}
	return n, ok
}
