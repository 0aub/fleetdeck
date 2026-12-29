package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/0aub/fleetdeck/internal/actions"
	"github.com/0aub/fleetdeck/internal/daemon"
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/hub"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/syncer"
	"github.com/0aub/fleetdeck/internal/ui"
)

// The interactive screen: what `fleetdeck` opens in a terminal. Arrow keys
// move between sessions, Enter opens one, and single keys act on it.

type tuiMode int

const (
	modeList tuiMode = iota
	modeDetail
	modeMessage
	modeRename
	modeActivity
)

type tuiRow struct {
	header string // a section title, or "" for a session row
	color  ui.RGB // section color
	kind   fleet.SectionKind
	entry  fleet.Entry
	child  bool // on the map: a session under the lead above it
}

type tui struct {
	st       *state
	entries  []fleet.Entry
	rows     []tuiRow
	results  []hub.Result
	daemonOn bool

	sel     string // selected session's machine/id, kept across refreshes
	top     int    // first row shown
	mode    tuiMode
	scroll  int // detail view scroll
	input   []rune
	status  string
	statusT time.Time
	busy    bool
	done    chan string

	showArchived bool
	sessionsPage bool     // the plain sessions list instead of the map
	gone         []string // machines that stopped reporting, with how long ago
}

func entryKey(e fleet.Entry) string { return e.Machine + "/" + e.ID }

// cmdTUI runs the interactive screen until q or Ctrl+C.
func cmdTUI() error {
	ensureDaemon()
	out := os.Stdout
	bytes, restoreKeys, ok := ui.Keys(os.Stdin)
	if !ok {
		return cmdStatus(nil)
	}
	defer restoreKeys()
	fmt.Fprint(out, "\x1b[?1049h\x1b[?25l")
	defer fmt.Fprint(out, "\x1b[?25h\x1b[?1049l")
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)

	t := &tui{done: make(chan string, 1)}
	keys := ui.KeyEvents(bytes)
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	t.load()
	for {
		t.draw(out)
		select {
		case <-sig:
			return nil
		case <-tick.C:
			t.load()
		case msg := <-t.done:
			t.busy = false
			t.setStatus(msg)
			t.load()
		case k, open := <-keys:
			if !open {
				return nil
			}
			if quit := t.key(k); quit {
				return nil
			}
		}
	}
}

func (t *tui) setStatus(s string) { t.status, t.statusT = s, time.Now() }

func (t *tui) load() {
	st, err := loadState()
	if err != nil {
		t.setStatus("✗ " + err.Error())
		return
	}
	t.st = st
	t.entries = st.entries
	cache := syncer.Cache{}
	if st.cfg.Hub != "" {
		cache = syncer.LoadCache()
		t.entries = syncer.Merge(st.entries, st.cfg.Machine, cache)
	}
	_, t.daemonOn = daemon.Running()

	t.gone = nil
	for _, r := range cache.Remotes {
		if r.Machine.Name != st.cfg.Machine && r.Machine.Offline(time.Now()) {
			t.gone = append(t.gone, r.Machine.Name+" "+ago(r.Machine.Updated, time.Now()))
		}
	}
	st.reg.MarkArchived(t.entries)
	t.rows = nil
	if !t.sessionsPage {
		t.rows = mapRows(t.entries, t.showArchived)
	}
	for _, sec := range fleet.Sections(t.entries, t.showArchived) {
		if !t.sessionsPage {
			break
		}
		color := ui.Hex(sec.Color)
		switch sec.Kind {
		case fleet.SectionWaiting:
			color = ui.Yellow
		case fleet.SectionClosed, fleet.SectionArchived:
			color = ui.OffGray
		}
		t.rows = append(t.rows, tuiRow{header: sec.Title, color: color, kind: sec.Kind})
		for _, e := range sec.Entries {
			t.rows = append(t.rows, tuiRow{entry: e, kind: sec.Kind})
		}
	}

	t.results = actions.RecentResults()
	for _, r := range cache.Remotes {
		if r.Machine.Name != st.cfg.Machine {
			t.results = append(t.results, r.Results...)
		}
	}
	sort.Slice(t.results, func(i, j int) bool { return t.results[i].At.After(t.results[j].At) })

	if _, ok := t.selected(); !ok {
		t.moveSel(1) // the selection left the board: pick the first session
	}
	saveScanCache()
}

// selected returns the selected session.
func (t *tui) selected() (fleet.Entry, bool) {
	for _, r := range t.rows {
		if r.header == "" && entryKey(r.entry) == t.sel {
			return r.entry, true
		}
	}
	return fleet.Entry{}, false
}

func (t *tui) selIndex() int {
	for i, r := range t.rows {
		if r.header == "" && entryKey(r.entry) == t.sel {
			return i
		}
	}
	return -1
}

// moveSel moves the selection by d session rows (headers are skipped).
func (t *tui) moveSel(d int) {
	i := t.selIndex()
	if i < 0 {
		for _, r := range t.rows {
			if r.header == "" {
				t.sel = entryKey(r.entry)
				return
			}
		}
		return
	}
	step := 1
	if d < 0 {
		step, d = -1, -d
	}
	for ; d > 0; d-- {
		for j := i + step; j >= 0 && j < len(t.rows); j += step {
			if t.rows[j].header == "" {
				i = j
				break
			}
		}
	}
	t.sel = entryKey(t.rows[i].entry)
}

// key handles one key press and reports whether to quit.
func (t *tui) key(k ui.Key) bool {
	if k.Name == "ctrl-c" {
		return true
	}
	switch t.mode {
	case modeMessage, modeRename:
		switch k.Name {
		case "esc":
			t.mode, t.input = modeList, nil
		case "enter":
			text := strings.TrimSpace(string(t.input))
			action := map[tuiMode]string{modeMessage: hub.ActMessage, modeRename: hub.ActRename}[t.mode]
			t.mode, t.input = modeList, nil
			if text != "" {
				t.act(action, text)
			}
		case "backspace":
			if len(t.input) > 0 {
				t.input = t.input[:len(t.input)-1]
			}
		case "":
			t.input = append(t.input, k.Rune)
		}
		return false
	case modeActivity:
		switch {
		case k.Name == "tab":
			t.mode, t.scroll, t.sessionsPage = modeList, 0, false // round to the map
			t.load()
		case k.Name == "esc" || k.Rune == 'q':
			t.mode, t.scroll = modeList, 0
		case k.Name == "up":
			t.scroll = max(0, t.scroll-1)
		case k.Name == "down":
			t.scroll++
		case k.Name == "pgup":
			t.scroll = max(0, t.scroll-10)
		case k.Name == "pgdown":
			t.scroll += 10
		}
		return false
	case modeDetail:
		switch {
		case k.Name == "esc" || k.Name == "left" || k.Rune == 'q':
			t.mode, t.scroll = modeList, 0
			return false
		case k.Name == "up":
			t.scroll = max(0, t.scroll-1)
			return false
		case k.Name == "down":
			t.scroll++
			return false
		case k.Name == "pgup":
			t.scroll = max(0, t.scroll-10)
			return false
		case k.Name == "pgdown":
			t.scroll += 10
			return false
		}
	default:
		switch {
		case k.Rune == 'q' || k.Name == "esc":
			return true
		case k.Name == "up" || k.Rune == 'k':
			t.moveSel(-1)
			return false
		case k.Name == "down" || k.Rune == 'j':
			t.moveSel(1)
			return false
		case k.Name == "pgup":
			t.moveSel(-10)
			return false
		case k.Name == "pgdown":
			t.moveSel(10)
			return false
		case k.Name == "tab":
			if t.sessionsPage {
				t.mode, t.scroll = modeActivity, 0
			} else {
				t.sessionsPage = true
				t.load()
			}
			return false
		case k.Name == "enter" || k.Name == "right":
			if _, ok := t.selected(); ok {
				t.mode, t.scroll = modeDetail, 0
			}
			return false
		case k.Rune == 'y':
			if !t.busy {
				t.busy = true
				t.setStatus("syncing …")
				go func() { t.done <- quietSync() }()
			}
			return false
		}
	}
	// keys that act on the selected session, in the list and the detail view
	switch k.Rune {
	case 'm':
		if _, ok := t.selected(); ok {
			t.mode, t.input = modeMessage, nil
		}
	case 'e':
		if e, ok := t.selected(); ok {
			if !e.Managed {
				t.setStatus("✗ only managed sessions have a name you can change (a manages it)")
			} else {
				t.mode, t.input = modeRename, []rune(e.Name)
			}
		}
	case 'a':
		t.adopt()
	case 'x':
		t.archive()
	case 'h':
		t.showArchived = !t.showArchived
		if t.showArchived {
			t.setStatus("showing archived sessions (h hides them)")
		} else {
			t.setStatus("archived sessions hidden")
		}
		t.load()
	case 'n':
		t.act(hub.ActNudge, "")
	case 'r':
		t.act(hub.ActRestart, "")
	case 's':
		if e, ok := t.selected(); ok && e.State == fleet.Stopped {
			t.act("start", "")
		} else {
			t.act(hub.ActStop, "")
		}
	}
	return false
}

// act runs an action on the selected session in the background.
func (t *tui) act(action, text string) {
	e, ok := t.selected()
	if !ok {
		return
	}
	if t.busy {
		t.setStatus("still working on the last action …")
		return
	}
	t.busy = true
	verb := map[string]string{hub.ActMessage: "sending to", hub.ActNudge: "nudging", hub.ActRestart: "restarting", hub.ActStop: "stopping", "start": "starting", hub.ActRename: "renaming"}[action]
	t.setStatus(verb + " " + e.Name + " …")
	st := t.st
	go func() {
		msg, err := tuiAct(st, e, action, text)
		if err != nil {
			t.done <- "✗ " + e.Name + ": " + err.Error()
			return
		}
		t.done <- "✓ " + msg
	}()
}

// tuiAct does an action without printing, for the interactive screen.
func tuiAct(st *state, e fleet.Entry, action, text string) (string, error) {
	me := "fleetdeck@" + st.cfg.Machine
	by := "you, in fleetdeck"
	if action == hub.ActRename {
		text = strings.ToLower(text)
		if text == e.Name {
			return "kept the name " + e.Name, nil
		}
		if err := fleet.CheckName(text); err != nil {
			return "", err
		}
		if err := nameUsedElsewhere(e.Machine, text); err != nil {
			return "", err
		}
	}
	if e.Machine != st.cfg.Machine {
		if action == "start" {
			return "", errors.New("start it on its own machine, or send it a message")
		}
		if e.State == fleet.Offline {
			return "", fmt.Errorf("%s is disconnected", e.Machine)
		}
		if err := queueRequestBy(e.Name, me, by, action, text); err != nil {
			return "", err
		}
		return "sent to " + e.Name + " on " + e.Machine + " through the hub; it arrives within a minute", nil
	}
	if action == "start" {
		m, ok := st.reg.ByID(e.ID)
		if !ok {
			return "", errors.New("only managed sessions can be started (fleetdeck adopt)")
		}
		if err := launch.Start(st.cfg, launchSession(m, e), ""); err != nil && !errors.Is(err, launch.ErrRunning) {
			return "", err
		}
		m.Paused = false
		if engines.IsTurnBased(m.Engine) {
			m.Started = true
		}
		return "started " + e.Name, st.reg.Save()
	}
	res := actions.Do(me, by, action, text, e, hub.Controllers{}, st.cfg, st.reg, actions.Live{Cfg: st.cfg})
	if res.Result != hub.Delivered {
		return "", errors.New(res.Detail)
	}
	if action == hub.ActRename {
		return res.Detail, nil
	}
	done := map[string]string{hub.ActMessage: "delivered to ", hub.ActNudge: "nudged ", hub.ActRestart: "restarted ", hub.ActStop: "stopped "}[action] + e.Name
	return done, nil
}

// --- drawing ---

func (t *tui) draw(out io.Writer) {
	w, h := ui.Width(), ui.Height()
	lines := t.header(w)
	footer := t.footer(w)
	body := max(3, h-len(lines)-len(footer))

	switch t.mode {
	case modeDetail:
		lines = append(lines, t.detail(w, body)...)
	case modeActivity:
		lines = append(lines, t.activityView(w, body)...)
	default:
		// sessions first, using only the lines they need; activity fills
		// the rest of the screen under them
		minActivity := 6
		if len(t.results) == 0 {
			minActivity = 4 // its title and "no requests yet" only
		}
		list := t.list(w, max(3, body-minActivity))
		lines = append(lines, list...)
		if room := body - len(list); room >= 4 {
			lines = append(lines, t.activity(w, room-3)...)
		}
	}
	for len(lines) < h-len(footer) {
		lines = append(lines, "")
	}
	lines = append(lines[:min(len(lines), h-len(footer))], footer...)
	drawFull(out, lines)
}

// header is the top of the screen: the name in block letters, and this
// machine's state beside it (or under it on a narrow screen).
func (t *tui) header(w int) []string {
	machines := map[string]bool{}
	waiting, shown := 0, 0
	for _, e := range t.entries {
		machines[e.Machine] = true
		if e.Archived {
			continue
		}
		shown++
		if e.State == fleet.Waiting {
			waiting++
		}
	}
	nm := max(1, len(machines))
	first := fmt.Sprintf("%d %s · %d %s", nm, plural(nm, "machine", "machines"), shown, plural(shown, "session", "sessions"))
	if waiting > 0 {
		first += " · " + ui.Fg(ui.Yellow, fmt.Sprintf("%d waiting for you", waiting))
	}
	if n := fleet.CountArchived(t.entries); n > 0 && !t.showArchived {
		first += ui.Dim(fmt.Sprintf(" · %d archived", n))
	}
	hubLine := ui.Dim("no hub · this machine only")
	machine := ""
	if t.st != nil {
		machine = t.st.cfg.Machine
		if t.st.cfg.Hub != "" {
			hubLine = ui.Dim("hub " + t.st.cfg.Hub)
		}
	}
	d := ui.Fg(ui.OffGray, "daemon off")
	if t.daemonOn {
		d = ui.Fg(ui.Green, "daemon on")
	}
	if len(t.gone) > 0 {
		d += ui.Dim(" · ") + ui.Fg(fleet.Offline.Color(), "disconnected: "+strings.Join(t.gone, ", "))
	}
	info := []string{
		ui.Bold(machine) + ui.Dim(" · ") + first,
		hubLine + ui.Dim(" · ") + d,
		ui.Dim(Version + " · " + time.Now().Format("15:04:05")),
	}
	art := ui.BannerLines(40, -1) // the compact block letters
	var out []string
	if w >= 50+ui.VisibleWidth(info[0]) {
		for i, a := range art {
			out = append(out, ui.Truncate(" "+ui.Pad(a, 47)+info[i], w-1))
		}
	} else {
		for _, a := range art {
			out = append(out, " "+a)
		}
		for _, l := range info {
			out = append(out, ui.Truncate(" "+l, w-1))
		}
	}
	return append(out, ui.Fg(ui.Faint, strings.Repeat("─", w-1)))
}

func (t *tui) list(w, height int) []string {
	if len(t.rows) == 0 {
		if !t.sessionsPage {
			return []string{"", ui.Dim("   No sessions on the map yet. Make a lead with `fleetdeck new`, or press tab for all sessions.")}
		}
		return []string{"", ui.Dim("   No sessions in the last few days. Start Claude Code anywhere and it shows up here.")}
	}
	sel := t.selIndex()
	if len(t.rows) > height {
		height-- // keep the last line for the "↓ N more" hint, never over a row
	}
	if sel < t.top {
		t.top = sel
	}
	if sel >= t.top+height {
		t.top = sel - height + 1
	}
	if t.top > 0 && t.top < len(t.rows) && t.rows[t.top].header == "" && t.rows[t.top-1].header != "" && sel-t.top+1 < height {
		t.top-- // show the section title above the first visible session
	}
	multi := false
	for _, e := range t.entries {
		if e.Machine != t.st.cfg.Machine {
			multi = true
		}
	}
	var out []string
	last := t.top - 1
	for i := t.top; i < len(t.rows) && len(out) < height; i++ {
		last = i
		r := t.rows[i]
		if r.header != "" {
			if len(out) > 0 {
				if len(out) >= height-2 {
					break // no room for the title and a session under it
				}
				out = append(out, "")
			}
			out = append(out, "  "+ui.Fg(r.color, ui.BarGlyph+" "+ui.Bold(r.header)))
			continue
		}
		e := r.entry
		pointer := "  "
		if i == sel {
			pointer = ui.Fg(ui.AccentA, "▸ ")
		}
		label := e.Name
		if r.child {
			label = "└ " + e.Name
		}
		name := ui.Pad(ui.Truncate(label, 24), 24)
		if !e.Managed {
			name = ui.Dim(name)
		} else if i == sel {
			name = ui.Bold(name)
		}
		cols := pointer + ui.Fg(ui.Hex(e.Color), ui.BarGlyph) + " " + name + " "
		if multi {
			cols += ui.Dim(ui.Pad(ui.Truncate(e.Machine, 10), 10)) + " "
		}
		cols += ui.Fg(stateRGB(e.State), ui.Pad(e.State.Label(), 12)) + " " + ui.Dim(ui.Pad(age(e.LastActivity, time.Now()), 4)) + "  "
		rest := w - 1 - ui.VisibleWidth(cols)
		detail, needsYou := detailOf(e), false
		if !t.sessionsPage {
			detail, needsYou = mapDetail(e)
		}
		if b := engines.Badge(e.Engine); b != "" {
			if detail != "" {
				detail = "[" + b + "] " + detail
			} else {
				detail = "[" + b + "]"
			}
		}
		if r.kind == fleet.SectionClosed || r.kind == fleet.SectionArchived {
			detail = e.Project + " · " + detail // these sections mix projects
		}
		switch {
		case needsYou:
			detail = ui.Fg(ui.Yellow, detail)
		case i == sel:
			detail = ui.Fg(ui.Text, detail)
		default:
			detail = ui.Dim(detail)
		}
		out = append(out, cols+ui.Truncate(detail, max(0, rest)))
	}
	if hidden := countSessions(t.rows[min(len(t.rows), last+1):]); hidden > 0 && len(out) > 0 {
		out = append(out, ui.Dim(fmt.Sprintf("  ↓ %d more %s", hidden, plural(hidden, "session", "sessions"))))
	}
	return out
}

func countSessions(rows []tuiRow) int {
	n := 0
	for _, r := range rows {
		if r.header == "" {
			n++
		}
	}
	return n
}

func stateRGB(s fleet.State) ui.RGB { return s.Color() }

func (t *tui) detail(w, height int) []string {
	e, ok := t.selected()
	if !ok {
		return nil
	}
	var all []string
	add := func(s string) { all = append(all, s) }
	add("  " + ui.Fg(ui.Hex(e.Color), ui.BarGlyph) + " " + ui.Bold(e.Name) + "  " + ui.Fg(stateRGB(e.State), e.State.Label()) +
		ui.Dim(" · "+ago(e.LastActivity, time.Now())))
	meta := []string{"project " + e.Project, e.Machine}
	if e.Engine != "" && e.Engine != engines.EngineClaude {
		meta = append(meta, engines.Label(e.Engine))
		if e.Sandbox != "" {
			meta = append(meta, "sandbox "+e.Sandbox)
		}
	}
	if e.Managed {
		meta = append(meta, "managed")
	} else {
		meta = append(meta, "not managed")
	}
	if len(e.Touches) > 0 {
		meta = append(meta, "also touches "+strings.Join(e.Touches, ", "))
	}
	add("    " + ui.Dim(strings.Join(meta, " · ")))
	if e.Title != "" && e.Title != e.Name {
		add("    " + e.Title)
	}
	add("")
	switch {
	case e.StatusOnly:
		add(ui.Dim("    Its machine shares states only."))
	case e.LastReply == "":
		add(ui.Dim("    No reply yet."))
	default:
		for _, l := range strings.Split(e.LastReply, "\n") {
			for _, wl := range wrapKeep(l, w-6) {
				add("    " + wl)
			}
		}
	}
	if t.scroll > max(0, len(all)-height) {
		t.scroll = max(0, len(all)-height)
	}
	end := min(len(all), t.scroll+height)
	return all[t.scroll:end]
}

// wrapKeep wraps a line to width, keeping empty lines.
func wrapKeep(s string, width int) []string {
	if strings.TrimSpace(s) == "" {
		return []string{""}
	}
	indent := s[:len(s)-len(strings.TrimLeft(s, " "))]
	var out []string
	for _, l := range wrap(s, max(10, width-len(indent))) {
		out = append(out, indent+l)
	}
	return out
}

// activity is the panel under the sessions: the newest requests, at most
// maxLines lines.
func (t *tui) activity(w, maxLines int) []string {
	out := []string{"", ui.Fg(ui.Faint, strings.Repeat("─", w-1)), "  " + ui.Dim("ACTIVITY") + ui.Fg(ui.Faint, "  "+t.activityHint())}
	if len(t.results) == 0 {
		return append(out, ui.Dim("  no requests yet: messages, nudges and restarts show here as they happen"))
	}
	used := 0
	for _, r := range t.results {
		lines := activityLines(r, t.st.cfg.Machine, w, 2)
		if used+len(lines) > maxLines {
			break
		}
		out = append(out, lines...)
		used += len(lines)
	}
	return out
}

// activityLines draws one request: a heading line with time, sender,
// session and action, then the message and any error wrapped under it,
// aligned with the sender. textLines limits the message (0 = all of it).
func activityLines(r hub.Result, here string, w, textLines int) []string {
	const indent = 9 // "  ✓ 12m  "
	pad := strings.Repeat(" ", indent)
	width := max(20, w-1-indent)
	mark := ui.Fg(ui.Green, "✓")
	if r.Result != hub.Delivered {
		mark = ui.Fg(ui.Red, "✗")
	}
	head := r.Sender() + " → " + r.Session + " · " + r.Action
	if r.Machine != "" && r.Machine != here {
		head += " on " + r.Machine
	}
	var out []string
	for i, l := range wrap(head, width) {
		if i == 0 {
			out = append(out, "  "+mark+" "+ui.Dim(ui.Pad(age(r.At, time.Now()), 4))+" "+l)
		} else {
			out = append(out, pad+l)
		}
	}
	if r.Text != "" {
		text := strings.Join(strings.Fields(r.Text), " ")
		lines := wrap(text, width)
		if textLines > 0 && len(lines) > textLines {
			lines = lines[:textLines]
			last := []rune(lines[textLines-1])
			if len(last) > width-1 {
				last = last[:width-1]
			}
			lines[textLines-1] = string(last) + "…"
		}
		for _, l := range lines {
			out = append(out, pad+ui.Dim(l))
		}
	}
	if r.Result != hub.Delivered && r.Detail != "" {
		for _, l := range wrap(r.Detail, width) {
			out = append(out, pad+ui.Fg(ui.Red, l))
		}
	}
	return out
}

// activityView is the whole list of requests, every message in full.
func (t *tui) activityView(w, height int) []string {
	if len(t.results) == 0 {
		return []string{"", ui.Dim("   No requests yet.")}
	}
	var all []string
	for _, r := range t.results {
		all = append(all, activityLines(r, t.st.cfg.Machine, w, 0)...)
		all = append(all, "")
	}
	if t.scroll > max(0, len(all)-height) {
		t.scroll = max(0, len(all)-height)
	}
	return all[t.scroll:min(len(all), t.scroll+height)]
}

func (t *tui) footer(w int) []string {
	rule := ui.Fg(ui.Faint, strings.Repeat("─", w-1))
	if t.mode == modeMessage || t.mode == modeRename {
		e, _ := t.selected()
		prompt := " message to " + ui.Bold(e.Name) + ": "
		hint := " enter send · esc cancel"
		if t.mode == modeRename {
			prompt = " new name for " + ui.Bold(e.Name) + ": "
			hint = " lowercase letters, digits, - _ . · enter rename · esc cancel"
		}
		text := string(t.input)
		room := w - 2 - ui.VisibleWidth(prompt)
		if n := utf8.RuneCountInString(text); n > room && room > 0 {
			text = "…" + string([]rune(text)[n-room+1:])
		}
		return []string{rule, prompt + text + ui.Fg(ui.AccentA, "▏"), ui.Dim(hint)}
	}
	status := ""
	if t.status != "" && (t.busy || time.Since(t.statusT) < 8*time.Second) {
		status = " " + t.status
		switch {
		case strings.HasPrefix(t.status, "✓"):
			status = " " + ui.Fg(ui.Green, t.status)
		case strings.HasPrefix(t.status, "✗"):
			status = " " + ui.Fg(ui.Red, t.status)
		}
	}
	var keys string
	switch t.mode {
	case modeDetail:
		keys = " ↑↓ scroll · m message · n nudge · r restart · s stop/start · e rename · esc back"
	case modeActivity:
		keys = " activity · tab map · esc back · ↑↓ scroll"
	default:
		keys = " " + t.pageName() + " · ↑↓ move · enter open · m message · n nudge · r restart · s stop/start · e rename · a manage · x archive · h archived · q quit"
	}
	if ui.VisibleWidth(keys) > w-1 {
		short := map[tuiMode]string{
			modeList:   " " + t.pageName() + " · ↑↓ move · enter open · m msg · n nudge · r restart · s stop · e rename · a manage · q quit",
			modeDetail: " ↑↓ scroll · m msg · n nudge · r restart · s stop · e rename · esc back",
		}[t.mode]
		if short != "" {
			keys = short
		}
	}
	return []string{rule, ui.Truncate(status, w-1), ui.Dim(ui.Truncate(keys, w-1))}
}

// pageName is the page shown and what tab goes to next.
func (t *tui) pageName() string {
	if t.sessionsPage {
		return "sessions · tab activity"
	}
	return "map · tab sessions"
}

func (t *tui) activityHint() string {
	if t.sessionsPage {
		return "tab: all of it"
	}
	return "tab twice: all of it"
}

// drawFull repaints the whole screen.
func drawFull(w io.Writer, lines []string) {
	var b strings.Builder
	b.WriteString("\x1b[H")
	for i, l := range lines {
		b.WriteString(l)
		b.WriteString("\x1b[K")
		if i < len(lines)-1 {
			b.WriteString("\r\n")
		}
	}
	b.WriteString("\x1b[J")
	io.WriteString(w, b.String())
}

// adopt manages the selected session under its suggested name.
func (t *tui) adopt() {
	e, ok := t.selected()
	switch {
	case !ok:
		return
	case e.Managed:
		t.setStatus(e.Name + " is already managed")
		return
	case e.Machine != t.st.cfg.Machine:
		t.setStatus("✗ adopt it on " + e.Machine)
		return
	}
	name := t.st.reg.SuggestName(e.Title, e.Project)
	eng := ""
	if e.Engine != "" && e.Engine != engines.EngineClaude {
		eng = e.Engine
	}
	if err := t.st.reg.Add(fleet.Managed{Name: name, ID: e.ID, Cwd: e.Cwd, Engine: eng, Started: engines.IsTurnBased(eng)}); err != nil {
		t.setStatus("✗ " + err.Error())
		return
	}
	if err := t.st.reg.Save(); err != nil {
		t.setStatus("✗ " + err.Error())
		return
	}
	t.sel = entryKey(fleet.Entry{Machine: e.Machine, ID: e.ID})
	t.setStatus("✓ " + name + " is managed now: it reopens after a crash")
	t.load()
}

// archive hides the selected session from the board, or shows an archived
// one again. A managed session stops being managed when archived.
func (t *tui) archive() {
	e, ok := t.selected()
	if !ok {
		return
	}
	if e.Archived {
		t.st.reg.SetArchived(e.ID, false)
		if err := t.st.reg.Save(); err != nil {
			t.setStatus("✗ " + err.Error())
			return
		}
		t.setStatus("✓ " + e.Name + " is back on the board")
		t.load()
		return
	}
	if e.State != fleet.Stopped && e.State != fleet.Offline {
		t.setStatus("✗ " + e.Name + " is running: stop it first (s), then archive it")
		return
	}
	note := ""
	if e.Managed && e.Machine == t.st.cfg.Machine {
		t.st.reg.Remove(e.Name)
		note = "; no longer managed"
	}
	t.st.reg.SetArchived(e.ID, true)
	if err := t.st.reg.Save(); err != nil {
		t.setStatus("✗ " + err.Error())
		return
	}
	t.moveSel(1)
	t.setStatus("✓ archived " + e.Name + note + " (h shows archived sessions)")
	t.load()
}
