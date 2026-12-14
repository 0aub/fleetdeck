package cli

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/ui"
)

// boardOptions controls how the board is drawn.
type boardOptions struct {
	Title       string // left part of the header line
	Width       int
	Now         time.Time
	ShowMachine bool
}

const (
	colName    = 24
	colMachine = 10
	colState   = 8
	colAge     = 5
)

// renderBoard draws the board: a header, the sessions waiting for you, then
// one block per project with a colored bar down its left side.
func renderBoard(w io.Writer, entries []fleet.Entry, o boardOptions) {
	width := o.Width
	if width < 60 {
		width = 60
	}
	right := "updated " + o.Now.UTC().Format("15:04 UTC")
	left := "  " + titleText(o.Title)
	fmt.Fprintln(w, left+strings.Repeat(" ", max(2, width-ui.VisibleWidth(left)-len(right)-2))+ui.Dim(right))
	fmt.Fprintln(w)

	if len(entries) == 0 {
		fmt.Fprintln(w, ui.Dim("  No Claude Code sessions in the last few days on this machine."))
		fmt.Fprintln(w, ui.Dim("  Start one with `claude`, and it shows up here."))
		return
	}

	var waiting []fleet.Entry
	for _, e := range entries {
		if e.State == fleet.Waiting {
			waiting = append(waiting, e)
		}
	}
	if len(waiting) > 0 {
		fmt.Fprintln(w, "  "+ui.Fg(ui.Yellow, ui.Bold("WAITING FOR YOU")))
		for _, e := range waiting {
			fmt.Fprintln(w, row(e, o, width))
		}
		fmt.Fprintln(w)
	}

	unmanaged := false
	for _, g := range fleet.Groups(entries) {
		var rows []string
		for _, e := range g.Entries {
			if e.State == fleet.Waiting {
				continue // already listed at the top
			}
			rows = append(rows, row(e, o, width))
			unmanaged = unmanaged || !e.Managed
		}
		if len(rows) == 0 {
			continue // every session of this project is waiting
		}
		bar := ui.Fg(ui.Hex(g.Color), ui.BarGlyph)
		fmt.Fprintln(w, "  "+bar+" "+ui.Fg(ui.Hex(g.Color), ui.Bold(g.Project)))
		for _, r := range rows {
			fmt.Fprintln(w, r)
		}
		fmt.Fprintln(w)
	}
	if unmanaged {
		fmt.Fprintln(w, ui.Fg(ui.Faint, "  gray names are seen but not managed · fleetdeck adopt NAME"))
	}
}

// row draws one session line.
func row(e fleet.Entry, o boardOptions, width int) string {
	bar := ui.Fg(ui.Hex(e.Color), ui.BarGlyph)
	name := ui.Truncate(e.Name, colName-1)
	if e.Managed {
		name = ui.Fg(ui.Text, name)
	} else {
		name = ui.Fg(ui.Muted, name)
	}
	var b strings.Builder
	b.WriteString("  " + bar + " " + ui.Pad(name, colName))
	used := 4 + colName
	if o.ShowMachine {
		b.WriteString(ui.Pad(ui.Dim(ui.Truncate(e.Machine, colMachine-1)), colMachine))
		used += colMachine
	}
	b.WriteString(ui.Pad(ui.Fg(e.State.Color(), string(e.State)), colState+2))
	b.WriteString(ui.Pad(ui.Dim(age(e.LastActivity, o.Now)), colAge+1))
	used += colState + 2 + colAge + 1

	detail := detailOf(e)
	if room := width - used - 1; room > 8 && detail != "" {
		b.WriteString(ui.Fg(ui.Muted, ui.Truncate(detail, room)))
	}
	return b.String()
}

// detailOf is the short text at the end of a row: a quoted question for a
// waiting session, otherwise the last reply's first line, plus the other
// repositories a multi-repo session worked in.
func detailOf(e fleet.Entry) string {
	if e.StatusOnly {
		return "(status only)"
	}
	text := firstLine(e.LastReply)
	if text == "" {
		text = e.Title
	}
	if e.State == fleet.Waiting && text != "" {
		text = `"` + lastSentence(e.LastReply) + `"`
	}
	if len(e.Touches) > 0 {
		t := "touches: " + strings.Join(e.Touches, ", ")
		if text == "" {
			return t
		}
		return text + " · " + t // the reply first: the column is often cut short
	}
	return text
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(strings.Trim(l, "#*-> ")); l != "" {
			return l
		}
	}
	return ""
}

// lastSentence returns the final sentence of a reply, which is usually the
// question being asked.
func lastSentence(s string) string {
	s = strings.TrimSpace(s)
	lines := strings.Split(s, "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	cut := strings.LastIndexAny(strings.TrimRight(last, "?؟"), ".!?؟")
	if cut >= 0 && cut < len(last)-1 {
		last = strings.TrimSpace(last[cut+1:])
	}
	return strings.Trim(last, "*_` ")
}

// age writes how long ago t was: now, 5m, 3h, 2d.
func age(t, now time.Time) string {
	if t.IsZero() {
		return "-"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

// ago writes "just now" or "5m ago".
func ago(t, now time.Time) string {
	if a := age(t, now); a != "now" {
		return a + " ago"
	}
	return "just now"
}

// titleText draws "fleetdeck" in the name's gradient and the rest in bold.
func titleText(t string) string {
	if rest, ok := strings.CutPrefix(t, "fleetdeck"); ok {
		return ui.Bold(ui.Gradient("fleetdeck", ui.AccentA, ui.AccentB)) + ui.Bold(rest)
	}
	return ui.Bold(t)
}
