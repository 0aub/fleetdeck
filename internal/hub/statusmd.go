package hub

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/0aub/fleetdeck/internal/fleet"
)

// StatusPath is the file, on the hub's main branch, where whoever
// coordinates the sessions reads every session's note.
const StatusPath = "STATUS.md"

// StatusEvery is the least time between two commits of StatusPath.
const StatusEvery = 5 * time.Minute

// ReplyLen caps the one sentence of a session's last reply shown next to
// its note.
const ReplyLen = 100

// StatusMarkdown writes STATUS.md from every machine's sessions, with times
// in loc. key changes only when there is news: a note's lines, a note going
// stale, a session or machine coming or going. Times, states and replies
// alone don't change it, so they never cause a commit by themselves.
func StatusMarkdown(remotes []Remote, now time.Time, loc *time.Location) (md, key string) {
	type item struct {
		e       fleet.Entry
		offline bool
	}
	byProject := map[string][]item{}
	var pending []item
	var machines []string
	var gone []string
	var k strings.Builder
	for _, r := range remotes {
		off := r.Machine.Offline(now)
		machines = append(machines, r.Machine.Name)
		if off {
			gone = append(gone, fmt.Sprintf("%s (silent since %s)", r.Machine.Name, stamp(r.Machine.Updated, loc)))
			fmt.Fprintf(&k, "machine-off %s\n", r.Machine.Name)
		}
		for _, e := range r.Sessions {
			if !(e.Managed || e.Note != nil || e.State == fleet.Working || e.State == fleet.Waiting || e.State == fleet.Idle) {
				continue
			}
			pending = append(pending, item{e, off})
		}
	}
	// a child is listed in its lead's project, wherever its folder is
	leadProject := map[string]string{}
	for _, it := range pending {
		if it.e.Managed && it.e.Parent == "" {
			leadProject[it.e.Name] = it.e.Project
		}
	}
	for _, it := range pending {
		p := it.e.Project
		if lp, ok := leadProject[it.e.Parent]; ok && it.e.Parent != "" {
			p = lp
		}
		byProject[p] = append(byProject[p], it)
	}
	sort.Strings(machines)
	sort.Strings(gone)
	fmt.Fprintf(&k, "machines %s\n", strings.Join(machines, " "))

	var b strings.Builder
	b.WriteString("# Session status\n\n")
	b.WriteString("Written by fleetdeck when a note changes or a session starts or stops waiting on you, at most every 5 minutes.\n")
	fmt.Fprintf(&b, "Times are %s. A session's state is as of that write.\n\n", zoneLabel(now, loc))
	if len(machines) > 0 {
		fmt.Fprintf(&b, "Machines: %s.\n", strings.Join(machines, ", "))
	}
	if len(gone) > 0 {
		fmt.Fprintf(&b, "Disconnected: %s.\n", strings.Join(gone, ", "))
	}

	projects := make([]string, 0, len(byProject))
	for p := range byProject {
		projects = append(projects, p)
	}
	sort.Strings(projects)
	if len(projects) == 0 {
		b.WriteString("\nNo sessions yet.\n")
	}
	many := len(machines) > 1
	for _, p := range projects {
		items := byProject[p]
		sort.SliceStable(items, func(i, j int) bool { return less(items[i].e, items[j].e) })
		fmt.Fprintf(&b, "\n## %s\n", p)
		for _, it := range items {
			e := it.e
			fmt.Fprintf(&b, "\n### %s\n", e.Name)
			role := e.Role()
			if role == "" {
				role = "not managed by fleetdeck"
			}
			fmt.Fprintf(&b, "- role: %s\n", role)
			if e.Engine != "" && e.Engine != "claude" {
				fmt.Fprintf(&b, "- engine: %s\n", e.Engine)
			}
			if e.Repo != "" {
				fmt.Fprintf(&b, "- repo: %s\n", e.Repo)
			}
			if many {
				fmt.Fprintf(&b, "- machine: %s\n", e.Machine)
			}
			waiting := false
			switch {
			case it.offline:
				fmt.Fprintf(&b, "- state: %s\n", fleet.Offline.Label())
			case e.State == fleet.Waiting:
				waiting = true
				fmt.Fprintf(&b, "- state: waiting since %s\n", stamp(e.LastActivity, loc))
			default:
				fmt.Fprintf(&b, "- state: %s\n", e.State.Label())
			}
			fmt.Fprintf(&k, "session %s/%s/%s %q %q off=%v waiting=%v", e.Machine, p, e.Name, role, e.Repo, it.offline, waiting)
			if n := e.Note; n != nil {
				fmt.Fprintf(&b, "- updated: %s\n", stamp(n.Updated, loc))
				if n.Stale {
					fmt.Fprintf(&b, "- stale: yes, last own update %s, worked since\n", stamp(n.Updated, loc))
				}
				fmt.Fprintf(&b, "- doing: %s\n", orNothing(n.Doing))
				fmt.Fprintf(&b, "- stuck: %s\n", orNothing(n.Stuck))
				fmt.Fprintf(&b, "- needs from you: %s\n", orNothing(n.Needs))
				fmt.Fprintf(&k, " %q %q %q stale=%v", n.Doing, n.Stuck, n.Needs, n.Stale)
			} else if e.Managed {
				b.WriteString("- note: none yet\n")
			} else {
				b.WriteString("- note: none\n")
			}
			if !e.StatusOnly {
				if r := ShortReply(e.LastReply); r != "" {
					fmt.Fprintf(&b, "- last reply: %s\n", r)
				}
			}
			k.WriteString("\n")
		}
	}
	return b.String(), k.String()
}

// ShortReply is the first sentence of a reply, at most ReplyLen characters,
// without markdown. It is all of a reply that STATUS.md shows.
func ShortReply(s string) string {
	s = firstLine(s)
	s = strings.NewReplacer("`", "", "**", "", "__", "").Replace(s)
	if i := strings.IndexFunc(s, func(r rune) bool { return r == '.' || r == '!' || r == '?' || r == '؟' }); i > 0 {
		_, size := utf8.DecodeRuneInString(s[i:])
		s = s[:i+size]
	}
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= ReplyLen {
		return s
	}
	cut := string(r[:ReplyLen-1])
	if i := strings.LastIndexFunc(cut, unicode.IsSpace); i > ReplyLen/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:") + "…"
}

// less orders a project's sessions: each lead followed by its children,
// then sessions fleetdeck doesn't manage, each group by name.
func less(a, b fleet.Entry) bool {
	ga, gb := group(a), group(b)
	if ga != gb {
		return ga < gb
	}
	ca, cb := a.Parent != "", b.Parent != ""
	if ca != cb {
		return !ca
	}
	return a.Name < b.Name
}

// group is the name a session sorts under: its lead's, its own if it is a
// lead, and after every lead if it isn't managed.
func group(e fleet.Entry) string {
	switch {
	case !e.Managed:
		return "\uffff" + e.Name
	case e.Parent != "":
		return e.Parent
	default:
		return e.Name
	}
}

func orNothing(s string) string {
	if strings.TrimSpace(s) == "" {
		return "nothing"
	}
	return s
}

// stamp writes a time as "17 Dec 21:40 UTC+3".
func stamp(t time.Time, loc *time.Location) string {
	t = t.In(loc)
	return t.Format("2 Jan 15:04") + " " + zoneLabel(t, loc)
}

// zoneLabel writes the zone's offset at t: "UTC", "UTC+3", "UTC+5:30".
func zoneLabel(t time.Time, loc *time.Location) string {
	_, off := t.In(loc).Zone()
	if off == 0 {
		return "UTC"
	}
	sign := "+"
	if off < 0 {
		sign, off = "-", -off
	}
	h, m := off/3600, off%3600/60
	if m == 0 {
		return fmt.Sprintf("UTC%s%d", sign, h)
	}
	return fmt.Sprintf("UTC%s%d:%02d", sign, h, m)
}
