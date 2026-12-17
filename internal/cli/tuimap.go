package cli

import (
	"sort"
	"strings"

	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/ui"
)

// mapRows builds the map page: each project with its lead and the children
// under it, on every machine, then running sessions that aren't in the map.
func mapRows(entries []fleet.Entry, showArchived bool) []tuiRow {
	byProject := map[string][]fleet.Entry{}
	var outside []fleet.Entry
	for _, e := range entries {
		if e.Archived && !showArchived {
			continue
		}
		switch {
		case e.Managed:
			byProject[e.Project] = append(byProject[e.Project], e)
		case e.State == fleet.Working || e.State == fleet.Waiting || e.State == fleet.Idle:
			outside = append(outside, e)
		}
	}
	projects := make([]string, 0, len(byProject))
	for p := range byProject {
		projects = append(projects, p)
	}
	sort.Strings(projects)

	var rows []tuiRow
	for _, p := range projects {
		es := byProject[p]
		sort.SliceStable(es, func(i, j int) bool { return es[i].Name < es[j].Name })
		names := map[string]bool{}
		for _, e := range es {
			names[e.Name] = true
		}
		var ordered []tuiRow
		for _, lead := range es {
			if lead.Parent != "" {
				continue
			}
			ordered = append(ordered, tuiRow{entry: lead, kind: fleet.SectionProject})
			for _, c := range es {
				if c.Parent == lead.Name {
					ordered = append(ordered, tuiRow{entry: c, kind: fleet.SectionProject, child: true})
				}
			}
		}
		for _, c := range es { // children whose lead isn't in this project
			if c.Parent != "" && !names[c.Parent] {
				ordered = append(ordered, tuiRow{entry: c, kind: fleet.SectionProject, child: true})
			}
		}
		color := ui.Hex(ordered[0].entry.Color)
		rows = append(rows, tuiRow{header: p, color: color, kind: fleet.SectionProject})
		rows = append(rows, ordered...)
	}
	if len(outside) > 0 {
		sort.SliceStable(outside, func(i, j int) bool { return outside[i].Name < outside[j].Name })
		rows = append(rows, tuiRow{header: "NOT IN THE MAP", color: ui.OffGray, kind: fleet.SectionClosed})
		for _, e := range outside {
			rows = append(rows, tuiRow{entry: e, kind: fleet.SectionClosed})
		}
	}
	return rows
}

// mapDetail is a map row's text: what the session needs from you first,
// then what blocks it, then what it is doing, from its own note.
func mapDetail(e fleet.Entry) (string, bool) {
	n := e.Note
	if n == nil {
		return detailOf(e), false
	}
	stale := ""
	if n.Stale {
		stale = " (stale)"
	}
	switch {
	case meaningful(n.Needs):
		return "needs you: " + n.Needs + stale, true
	case meaningful(n.Stuck):
		return "stuck: " + n.Stuck + stale, false
	case meaningful(n.Doing):
		return n.Doing + stale, false
	}
	return detailOf(e), false
}

func meaningful(s string) bool {
	switch strings.ToLower(strings.TrimSpace(strings.TrimRight(s, "."))) {
	case "", "nothing", "none", "no", "-", "n/a":
		return false
	}
	return true
}
