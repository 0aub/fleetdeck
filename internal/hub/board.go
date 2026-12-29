package hub

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/fleet"
)

// BoardBranch holds the combined view of all machines.
const BoardBranch = "board"

// BoardJSON is board.json: everything on the board, for controllers that
// prefer data to markdown.
type BoardJSON struct {
	Updated  time.Time     `json:"updated"`
	Machines []Machine     `json:"machines"`
	Sessions []fleet.Entry `json:"sessions"`
}

// BuildBoard builds the board branch's files from every machine's status.
// The hash ignores the update time, so an unchanged board can skip
// publishing.
func BuildBoard(remotes []Remote, colors map[string]string, now time.Time) (files map[string][]byte, hash string) {
	hashFiles := renderBoard(remotes, colors, time.Time{}, now)
	return renderBoard(remotes, colors, now, now), HashFiles(hashFiles)
}

// renderBoard writes the files; stamp is the time shown as "updated"
// (zero for hashing), now decides which machines are offline.
func renderBoard(remotes []Remote, colors map[string]string, stamp, now time.Time) map[string][]byte {
	var all []fleet.Entry
	var machines []Machine
	var results [][]Result
	for _, r := range remotes {
		machines = append(machines, r.Machine)
		all = append(all, r.Sessions...)
		results = append(results, r.Results)
	}
	sort.Slice(machines, func(i, j int) bool { return machines[i].Name < machines[j].Name })
	sort.SliceStable(all, func(i, j int) bool { return all[i].Name < all[j].Name })

	files := map[string][]byte{}
	bj, _ := json.MarshalIndent(BoardJSON{Updated: stamp.UTC(), Machines: machines, Sessions: all}, "", "  ")
	files["board.json"] = append(bj, '\n')

	projects := map[string]bool{}
	for _, e := range all {
		projects[e.Project] = true
	}
	for p := range projects {
		c := colors[p]
		if c == "" {
			c = "#9CA3AF"
		}
		files["colors/"+fileSlug(p)+".svg"] = []byte(colorBar(c))
	}
	files["board.md"] = []byte(boardMarkdown(all, machines, results, stamp, now))
	files["README.md"] = []byte("This branch is written by fleetdeck. See [board.md](board.md).\n")
	return files
}

func boardMarkdown(all []fleet.Entry, machines []Machine, remotesResults [][]Result, stamp, now time.Time) string {
	var b strings.Builder
	waiting, managed := 0, 0
	for _, e := range all {
		if e.State == fleet.Waiting {
			waiting++
		}
		if e.Managed {
			managed++
		}
	}
	b.WriteString("# fleetdeck board\n\n")
	when := "-"
	if !stamp.IsZero() {
		when = stamp.UTC().Format("2006-01-02 15:04 UTC")
	}
	fmt.Fprintf(&b, "Updated %s · %d %s · %d managed %s", when,
		len(machines), plural(len(machines), "machine", "machines"), managed, plural(managed, "session", "sessions"))
	if waiting > 0 {
		fmt.Fprintf(&b, " · **%d waiting for you**", waiting)
	}
	b.WriteString("\n\n")

	if waiting > 0 {
		b.WriteString("## Waiting for you\n\n| Session | Project | Machine | Since | Question |\n|---|---|---|---|---|\n")
		for _, e := range all {
			if e.State == fleet.Waiting {
				fmt.Fprintf(&b, "| **%s** | %s | %s | %s | %s |\n", cell(e.Name), cell(e.Project), cell(e.Machine),
					clock(e.LastActivity), cell(lastSentence(e.LastReply)))
			}
		}
		b.WriteString("\n")
	}

	groups := fleet.Groups(all)
	var unmanaged []fleet.Entry
	for _, g := range groups {
		var rows []fleet.Entry
		for _, e := range g.Entries {
			if e.Managed {
				rows = append(rows, e)
			} else {
				unmanaged = append(unmanaged, e)
			}
		}
		if len(rows) == 0 {
			continue
		}
		fmt.Fprintf(&b, "## <img src=\"colors/%s.svg\" width=\"6\" height=\"20\" alt=\"\"> %s\n\n", fileSlug(g.Project), cell(g.Project))
		b.WriteString("| Session | Machine | State | Last activity | Latest |\n|---|---|---|---|---|\n")
		for _, e := range rows {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", sessionCell(e), cell(e.Machine), stateCell(e.State),
				clock(e.LastActivity), cell(latest(e)))
		}
		b.WriteString("\n")
	}

	if len(unmanaged) > 0 {
		fmt.Fprintf(&b, "<details><summary>%d other recent %s (not managed)</summary>\n\n", len(unmanaged), plural(len(unmanaged), "session", "sessions"))
		b.WriteString("| Session | Project | Machine | State | Last activity |\n|---|---|---|---|---|\n")
		for _, e := range unmanaged {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", cell(e.Name), cell(e.Project), cell(e.Machine), e.State.Label(), clock(e.LastActivity))
		}
		b.WriteString("\n</details>\n\n")
	}

	var results []Result
	for _, r := range remotesResults {
		results = append(results, r...)
	}
	if len(results) > 0 {
		sort.SliceStable(results, func(i, j int) bool { return results[i].At.After(results[j].At) })
		if len(results) > 10 {
			results = results[:10]
		}
		b.WriteString("## Recent requests\n\n| Time | Session | From | Action | Result |\n|---|---|---|---|---|\n")
		for _, r := range results {
			res := r.Result
			if r.Detail != "" {
				res += ": " + r.Detail
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", clock(r.At), cell(r.Session), cell(r.Sender()), r.Action, cell(clip(res, 160)))
		}
		b.WriteString("\n")
	}

	b.WriteString("## Machines\n\n| Machine | OS | Sharing | Sessions | Last report |\n|---|---|---|---|---|\n")
	for _, m := range machines {
		report := clock(m.Updated)
		if m.Offline(now) {
			report += " (disconnected)"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %s |\n", cell(m.Name), m.OS, m.Sharing, m.Sessions, report)
	}
	b.WriteString("\nWritten by [fleetdeck](https://github.com/0aub/fleetdeck). Times are UTC.\n")
	return b.String()
}

func stateCell(s fleet.State) string {
	if s == fleet.Waiting {
		return "**waiting**"
	}
	return s.Label()
}

func sessionCell(e fleet.Entry) string {
	if e.Engine != "" && e.Engine != "claude" {
		return cell(e.Name) + " `" + cell(e.Engine) + "`"
	}
	return cell(e.Name)
}

func latest(e fleet.Entry) string {
	if e.StatusOnly {
		return "_(status only)_"
	}
	t := firstLine(e.LastReply)
	if t == "" {
		t = e.Title
	}
	if len(e.Touches) > 0 {
		pre := "touches " + strings.Join(e.Touches, ", ")
		if t == "" {
			return pre
		}
		t = pre + " · " + t
	}
	return clip(t, 140)
}

func clock(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.UTC().Format("Jan 2 15:04")
}

func firstLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(strings.Trim(l, "#*-> ")); l != "" {
			return l
		}
	}
	return ""
}

func lastSentence(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if cut := strings.LastIndexAny(strings.TrimRight(last, "?؟"), ".!?؟"); cut >= 0 && cut < len(last)-1 {
		last = strings.TrimSpace(last[cut+1:])
	}
	return clip(strings.Trim(last, "*_` "), 200)
}

// cell makes text safe inside a markdown table cell.
func cell(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "<", "&lt;")
	return strings.TrimSpace(s)
}

var nonSlug = regexp.MustCompile(`[^a-z0-9._-]+`)

func fileSlug(s string) string {
	s = nonSlug.ReplaceAllString(strings.ToLower(s), "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "project"
	}
	return s
}

// colorBar is the small vertical bar shown next to a project's name.
func colorBar(hex string) string {
	return fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="6" height="20" viewBox="0 0 6 20"><rect width="6" height="20" rx="1.5" fill="%s"/></svg>`+"\n", hex)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
