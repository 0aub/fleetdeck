package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/actions"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/gateway"
	"github.com/0aub/fleetdeck/internal/hub"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/mcp"
	"github.com/0aub/fleetdeck/internal/syncer"
	"github.com/0aub/fleetdeck/internal/ui"
)

// cmdMCP runs fleetdeck as an MCP server on stdin and stdout, so a Claude
// app can call it as tools. Nothing else may be printed to stdout here.
//
// Without --as it acts as you (fleetdeck@<machine>) and can reach every
// session. With --as NAME it acts as that controller and only reaches the
// sessions in its scope.
func cmdMCP(args []string) error {
	_, opts, err := flags(args)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ensureDaemon()
	as := opts["as"]
	from := "fleetdeck@" + cfg.Machine
	if as != "" {
		if cfg.Hub == "" {
			return fmt.Errorf("--as needs a hub, where controller scopes live (fleetdeck hub connect)")
		}
		from = as
	}
	srv := mcpServer(from, as)
	srv.Client = os.Getenv("FLEETDECK_MCP_CLIENT") // set when it moved itself onto a new version
	srv.AfterEach = followUpdates(func() string { return srv.Client })
	return srv.Serve(os.Stdin, os.Stdout)
}

// followUpdates returns a check, run between requests, that moves the MCP
// server onto a new fleetdeck when the program file is replaced (by
// fleetdeck update), so the Claude app doesn't need restarting.
func followUpdates(client func() string) func() {
	self := launch.Self()
	start, err := os.Stat(self)
	if err != nil {
		return nil
	}
	return func() {
		saveScanCache()
		now, err := os.Stat(self)
		if err != nil || (now.ModTime().Equal(start.ModTime()) && now.Size() == start.Size()) {
			return
		}
		env := append(os.Environ(), "FLEETDECK_MCP_CLIENT="+client())
		reexec(self, env)
	}
}

func mcpServer(from, as string) *mcp.Server {
	session := map[string]string{"session": "the session's name (from fleet_board)"}
	sender := "your role in a few words, e.g. \"lead architect\" or \"release manager\"; shown to the session and the user"
	withSender := func(m map[string]string) map[string]string {
		out := map[string]string{"from?": sender}
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	t := &mcpTools{from: from, as: as}
	srv := &mcp.Server{
		Name:    "fleetdeck",
		Version: Version,
		Instructions: "fleetdeck shows the user's coding sessions (Claude Code, OpenAI Codex, and Google Antigravity) on all their machines and lets you steer them. " +
			"Start with fleet_board. Sessions marked waiting are asking the user something: tell the user, or answer if you know what the user wants. " +
			"Codex and Antigravity workers run headless turns when messaged and report their reply and status note back to their lead automatically. " +
			"Messages you send reach the session marked as coming from you, never as the user's approval. " +
			"In every action, set from to your role in a few words (for example \"lead architect\" or \"Meta Muse\"), so the session and the user know who asked. " +
			"Actions on another machine are carried out on that machine's next sync, within about a minute; check them with fleet_requests.",
		Tools: []mcp.Tool{
			{Name: "fleet_board", Description: "Every session you can reach: machine, project, state (working, waiting, idle, closed, disconnected) and the start of its latest reply. Waiting sessions come first.",
				InputSchema: mcp.Schema(nil), Run: t.board},
			{Name: "fleet_session", Description: "One session in full: its title, state, project, machine and whole latest reply.",
				InputSchema: mcp.Schema(session), Run: t.session},
			{Name: "fleet_send", Description: "Send a message to a session. A stopped managed session is started with it.",
				InputSchema: mcp.Schema(withSender(map[string]string{"session": session["session"], "message": "what to tell the session"})),
				Run:         func(a map[string]any) (string, error) { return t.act(a, hub.ActMessage, mcp.Str(a, "message")) }},
			{Name: "fleet_nudge", Description: "Tell a session to read its newest messages and carry on with its task.",
				InputSchema: mcp.Schema(withSender(session)), Run: func(a map[string]any) (string, error) { return t.act(a, hub.ActNudge, "") }},
			{Name: "fleet_restart", Description: "Restart a managed session (it resumes the same conversation).",
				InputSchema: mcp.Schema(withSender(session)), Run: func(a map[string]any) (string, error) { return t.act(a, hub.ActRestart, "") }},
			{Name: "fleet_stop", Description: "Stop a session. A managed one is paused, so it stays down until it is started or messaged.",
				InputSchema: mcp.Schema(withSender(session)), Run: func(a map[string]any) (string, error) { return t.act(a, hub.ActStop, "") }},
			{Name: "fleet_requests", Description: "The latest actions taken on sessions, by anyone, and whether they worked.",
				InputSchema: mcp.Schema(nil), Run: t.requests},
		},
	}
	t.client = func() string { return srv.Client }
	return srv
}

type mcpTools struct {
	from, as string
	client   func() string
}

// by describes who is calling: the role the chat gave, and the app.
func (t *mcpTools) by(a map[string]any) string {
	role := strings.TrimSpace(mcp.Str(a, "from"))
	if r := []rune(role); len(r) > 60 {
		role = string(r[:60])
	}
	if role != "" {
		return role // the role the chat gave says it all
	}
	if t.client != nil {
		return appName(t.client())
	}
	return ""
}

// appName turns an MCP client's name into the app a person knows.
func appName(client string) string {
	c := strings.ToLower(client)
	switch {
	case c == "":
		return ""
	case c == "claude-ai", strings.HasPrefix(c, "local-agent-mode"), strings.Contains(c, "desktop"):
		return "Claude desktop"
	case strings.Contains(c, "claude-code"):
		return "Claude Code"
	case c == "agy", strings.Contains(c, "antigravity"):
		return "Antigravity"
	case strings.Contains(c, "codex"):
		return "Codex"
	case strings.Contains(c, "muse"):
		return "Meta Muse"
	case strings.Contains(c, "hermes"):
		return "Hermes"
	}
	return client
}

// view is everything the tools need, read fresh on each call.
type mcpView struct {
	st      *state
	ctl     hub.Controllers
	all     []fleet.Entry
	cache   syncer.Cache
	scoped  bool
	machine string
}

func (t *mcpTools) load() (*mcpView, error) {
	st, err := loadState()
	if err != nil {
		return nil, err
	}
	v := &mcpView{st: st, all: st.entries, machine: st.cfg.Machine}
	if st.cfg.Hub != "" {
		v.cache = syncer.LoadCache()
		v.all = syncer.Merge(st.entries, st.cfg.Machine, v.cache)
		v.ctl, _ = hub.LoadControllers(hub.New(st.cfg.Hub, config.Dir()).Dir)
	}
	v.st.reg.MarkArchived(v.all)
	visible := v.all[:0:0]
	for _, e := range v.all {
		if !e.Archived {
			visible = append(visible, e)
		}
	}
	v.all = visible
	if t.as != "" {
		v.scoped = true
		if _, ok := v.ctl.Controllers[t.as]; !ok {
			return nil, fmt.Errorf("%q is not a controller on this hub (add it with `fleetdeck controller add %s`)", t.as, t.as)
		}
		var mine []fleet.Entry
		for _, e := range v.all {
			if v.ctl.Allows(t.as, e) {
				mine = append(mine, e)
			}
		}
		v.all = mine
	}
	return v, nil
}

func (t *mcpTools) board(map[string]any) (string, error) {
	v, err := t.load()
	if err != nil {
		return "", err
	}
	return boardText(v.all, v.st.now, v.cache.Fetched, v.st.cfg.Hub != ""), nil
}

// boardText is the board written for a model to read.
func boardText(all []fleet.Entry, now, fetched time.Time, fleetWide bool) string {
	var b strings.Builder
	machines := map[string]bool{}
	for _, e := range all {
		machines[e.Machine] = true
	}
	fmt.Fprintf(&b, "fleetdeck board · %d %s · %d %s · %s\n", len(machines), plural(len(machines), "machine", "machines"),
		len(all), plural(len(all), "session", "sessions"), now.UTC().Format("2006-01-02 15:04 UTC"))
	if fleetWide && !fetched.IsZero() {
		fmt.Fprintf(&b, "(other machines as of %s)\n", fetched.UTC().Format("15:04 UTC"))
	}
	if len(all) == 0 {
		b.WriteString("\nNo sessions you can reach.\n")
		return b.String()
	}
	line := func(e fleet.Entry) {
		latest := firstLine(e.LastReply)
		if e.StatusOnly {
			latest = "(this machine shares states only)"
		}
		if r := []rune(latest); len(r) > 200 {
			latest = string(r[:199]) + "…"
		}
		managed := ""
		if !e.Managed {
			managed = ", not managed"
		}
		role := ""
		if r := e.Role(); r != "" {
			role = ", " + r
		}
		eng := ""
		if b := engines.Badge(e.Engine); b != "" {
			eng = ", " + b
		}
		fmt.Fprintf(&b, "- %s (%s%s%s, %s %s%s): %s\n", e.Name, e.Machine, eng, role, e.State.Label(), ago(e.LastActivity, now), managed, latest)
	}
	var waiting []fleet.Entry
	for _, e := range all {
		if e.State == fleet.Waiting {
			waiting = append(waiting, e)
		}
	}
	if len(waiting) > 0 {
		b.WriteString("\nWAITING FOR THE USER\n")
		for _, e := range waiting {
			line(e)
		}
	}
	for _, g := range fleet.Groups(all) {
		var rest []fleet.Entry
		for _, e := range g.Entries {
			if e.State != fleet.Waiting {
				rest = append(rest, e)
			}
		}
		if len(rest) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\nPROJECT %s\n", g.Project)
		for _, e := range rest {
			line(e)
		}
	}
	return b.String()
}

func (t *mcpTools) session(a map[string]any) (string, error) {
	v, err := t.load()
	if err != nil {
		return "", err
	}
	e, ok := fleet.Find(v.all, mcp.Str(a, "session"))
	if !ok {
		return "", fmt.Errorf("no session %q that you can reach (see fleet_board)", mcp.Str(a, "session"))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\nmachine: %s\nproject: %s\nengine: %s\nstate: %s (last activity %s)\nmanaged: %v\n",
		e.Name, e.Machine, e.Project, engines.Effective(e.Engine), e.State.Label(), ago(e.LastActivity, v.st.now), e.Managed)
	if r := e.Role(); r != "" {
		fmt.Fprintf(&b, "role: %s\n", r)
	}
	if e.Note != nil {
		fmt.Fprintf(&b, "doing: %s\nstuck: %s\nneeds: %s\n", e.Note.Doing, e.Note.Stuck, e.Note.Needs)
	}
	if len(e.Touches) > 0 {
		fmt.Fprintf(&b, "also touches: %s\n", strings.Join(e.Touches, ", "))
	}
	switch {
	case e.StatusOnly:
		b.WriteString("\nIts machine shares states only, so there is no text to show.\n")
	default:
		if e.Title != "" {
			fmt.Fprintf(&b, "title: %s\n", e.Title)
		}
		reply := e.LastReply
		if r := []rune(reply); len(r) > 6000 {
			reply = string(r[:6000]) + "\n[cut at 6000 characters]"
		}
		if reply != "" {
			fmt.Fprintf(&b, "\nlatest reply:\n%s\n", reply)
		}
	}
	return b.String(), nil
}

func (t *mcpTools) act(a map[string]any, action, text string) (string, error) {
	v, err := t.load()
	if err != nil {
		return "", err
	}
	name := mcp.Str(a, "session")
	if action == hub.ActMessage && strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("the message is empty")
	}
	if e, ok := fleet.Find(v.st.entries, name); ok {
		if v.scoped && !v.ctl.Allows(t.from, e) {
			return "", fmt.Errorf("%s may not reach %s", t.from, e.Name)
		}
		res := actions.Do(t.from, t.by(a), action, text, e, v.ctl, v.st.cfg, v.st.reg, actions.Live{Cfg: v.st.cfg})
		if res.Result != hub.Delivered {
			return "", fmt.Errorf("%s: %s", res.Result, res.Detail)
		}
		done := map[string]string{hub.ActMessage: "message delivered to ", hub.ActNudge: "nudged ", hub.ActRestart: "restarted ", hub.ActStop: "stopped "}[action] + e.Name
		if res.Detail != "" && res.Detail != "restarted" && res.Detail != "stopped" {
			done += " (" + res.Detail + ")"
		}
		return done, nil
	}
	e, ok := fleet.Find(v.all, name)
	if !ok {
		return "", fmt.Errorf("no session %q that you can reach (see fleet_board)", name)
	}
	if e.State == fleet.Offline {
		return "", fmt.Errorf("%s is on %s, which is disconnected; the request would wait until it comes back", e.Name, e.Machine)
	}
	if err := queueRequestBy(e.Name, t.from, t.by(a), action, text); err != nil {
		return "", err
	}
	return fmt.Sprintf("sent to %s on %s through the hub; it is carried out within about a minute (see fleet_requests)", e.Name, e.Machine), nil
}

func (t *mcpTools) requests(map[string]any) (string, error) {
	v, err := t.load()
	if err != nil {
		return "", err
	}
	rs := actions.RecentResults()
	for _, r := range v.cache.Remotes {
		if r.Machine.Name != v.machine {
			rs = append(rs, r.Results...)
		}
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].At.After(rs[j].At) })
	if len(rs) > 15 {
		rs = rs[:15]
	}
	if len(rs) == 0 {
		return "No requests yet.", nil
	}
	var b strings.Builder
	for _, r := range rs {
		fmt.Fprintf(&b, "- %s: %s → %s (%s) %s on %s", ago(r.At, v.st.now), r.Sender(), r.Session, r.Action, r.Result, r.Machine)
		if r.Detail != "" {
			b.WriteString(": " + r.Detail)
		}
		if r.Text != "" {
			b.WriteString("\n  message: " + strings.Join(strings.Fields(r.Text), " "))
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

// mcpConfig prints how to add the MCP server to the Claude desktop app and
// to Claude Code on this machine.
func mcpConfig(as string) error {
	command, cargs := launch.Self(), []string{"mcp"}
	if as != "" {
		cargs = append(cargs, "--as", as)
	}
	desktopNote := ""
	if launch.IsWSL() {
		// the desktop app runs on Windows and reaches fleetdeck through wsl.exe
		distro := os.Getenv("WSL_DISTRO_NAME")
		if distro == "" {
			distro = "Ubuntu"
		}
		cargs = append([]string{"-d", distro, "--", command}, cargs...)
		command = "wsl.exe"
		desktopNote = "The desktop app runs on Windows; this entry reaches fleetdeck inside WSL."
	}
	entry := map[string]any{"mcpServers": map[string]any{"fleetdeck": map[string]any{"command": command, "args": cargs}}}
	b, _ := json.MarshalIndent(entry, "  ", "  ")
	fmt.Println(ui.Bold("  Claude desktop app"))
	fmt.Println(ui.Dim("  Settings > Developer > Edit Config, then merge this into claude_desktop_config.json and restart the app:"))
	fmt.Println("  " + string(b))
	if desktopNote != "" {
		fmt.Println(ui.Dim("  " + desktopNote))
	}
	fmt.Println(ui.Dim("  Or let fleetdeck do it: fleetdeck connect desktop"))
	fmt.Println()
	fmt.Println(ui.Bold("  Claude Code"))
	cc := "claude mcp add --scope user fleetdeck -- " + launch.ShellJoin(append([]string{launch.Self()}, cargsFor(as)...))
	fmt.Println("  " + cc)
	fmt.Println()
	fmt.Println(ui.Bold("  Antigravity CLI (agy)"))
	agyCmd := "agy mcp add fleetdeck -- " + launch.ShellJoin(append([]string{launch.Self()}, cargsFor(as)...))
	fmt.Println("  " + agyCmd)
	fmt.Println(ui.Dim("  Or let fleetdeck do it: fleetdeck connect agy"))
	fmt.Println()
	fmt.Println(ui.Bold("  Codex CLI"))
	fmt.Println("  fleetdeck connect codex")
	fmt.Println()
	fmt.Println(ui.Bold("  Meta Muse & Personal Agents (HTTP OpenAPI / Streamable HTTP MCP)"))
	serveCmd := "fleetdeck serve"
	if as != "" {
		serveCmd += " --as " + as
	}
	fmt.Println("  " + serveCmd + ui.Dim("   # REST + /openapi.json + POST /mcp on "+gateway.DefaultListen))
	fmt.Println("  " + ui.Dim("Zero-server cloud GitHub connector spec: fleetdeck serve --openapi-github"))
	fmt.Println()
	if as == "" {
		fmt.Println(ui.Dim("  Without --as, the chat acts as you and can reach every session. To limit it, add a controller"))
		fmt.Println(ui.Dim("  (fleetdeck controller add NAME SCOPE) and run: fleetdeck connect --print --as NAME"))
	}
	return nil
}

func cargsFor(as string) []string {
	if as == "" {
		return []string{"mcp"}
	}
	return []string{"mcp", "--as", as}
}
