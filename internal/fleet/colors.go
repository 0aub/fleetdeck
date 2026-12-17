package fleet

import (
	"fmt"
	"math"
	"sort"

	"github.com/0aub/fleetdeck/internal/ui"
)

// Palette is the set of project colors, handed out in this order. They are
// picked to stay readable on dark gray and to differ from the state colors.
var Palette = []string{
	"#3B82F6", // blue
	"#F59E0B", // amber
	"#A855F7", // purple
	"#14B8A6", // teal
	"#EC4899", // pink
	"#84CC16", // lime
	"#F97316", // orange
	"#06B6D4", // cyan
	"#E11D48", // rose
	"#8B5CF6", // violet
	"#0EA5E9", // sky
	"#D946EF", // fuchsia
	"#10B981", // emerald
	"#6366F1", // indigo
	"#FB7185", // coral
	"#EAB308", // yellow
}

// NamedColors lets users pick a color by name with "fleetdeck config color".
var NamedColors = map[string]string{
	"blue": "#3B82F6", "amber": "#F59E0B", "purple": "#A855F7", "teal": "#14B8A6",
	"pink": "#EC4899", "lime": "#84CC16", "orange": "#F97316", "cyan": "#06B6D4",
	"rose": "#E11D48", "violet": "#8B5CF6", "green": "#22C55E", "yellow": "#EAB308",
	"red": "#EF4444", "gray": "#9CA3AF",
}

// ColorFor returns the project's color, handing out the next unused palette
// color the first time a project is seen. It reports whether it assigned a
// new one, so the caller can save it.
func ColorFor(colors map[string]string, project string) (ui.RGB, bool) {
	if c, ok := colors[project]; ok {
		return ui.Hex(c), false
	}
	used := map[string]bool{}
	for _, c := range colors {
		used[c] = true
	}
	pick := Palette[len(colors)%len(Palette)]
	for _, c := range Palette {
		if !used[c] {
			pick = c
			break
		}
	}
	colors[project] = pick
	return ui.Hex(pick), true
}

// AssignColors gives every active project its own color. A project keeps the
// color it has unless an active project that comes first already holds it;
// projects you colored yourself (pinned) come first, then the rest by name.
// The others get the first palette color no active project uses, and past
// the palette, an evenly spaced hue. Inactive projects keep their colors but
// never block an active one. It reports whether colors changed.
func AssignColors(colors map[string]string, active []string, pinned map[string]bool) bool {
	seen := map[string]bool{}
	var order []string
	for _, p := range active {
		if p != "" && !seen[p] {
			seen[p] = true
			order = append(order, p)
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		if pinned[order[i]] != pinned[order[j]] {
			return pinned[order[i]]
		}
		return order[i] < order[j]
	})
	used := map[string]bool{}
	var need []string
	for _, p := range order {
		if c, ok := colors[p]; ok && !used[c] {
			used[c] = true
			continue
		}
		need = append(need, p)
	}
	changed := false
	extra := 0
	for _, p := range need {
		pick := ""
		for _, c := range Palette {
			if !used[c] {
				pick = c
				break
			}
		}
		for pick == "" || used[pick] {
			pick = spacedHue(extra)
			extra++
		}
		used[pick] = true
		if colors[p] != pick {
			colors[p] = pick
			changed = true
		}
	}
	return changed
}

// spacedHue is the n-th color past the palette: hues a golden angle apart,
// bright enough for dark gray.
func spacedHue(n int) string {
	h := math.Mod(float64(n)*137.508+20, 360)
	s, l := 0.7, 0.6
	c := (1 - math.Abs(2*l-1)) * s
	x := c * (1 - math.Abs(math.Mod(h/60, 2)-1))
	m := l - c/2
	var r, g, b float64
	switch {
	case h < 60:
		r, g = c, x
	case h < 120:
		r, g = x, c
	case h < 180:
		g, b = c, x
	case h < 240:
		g, b = x, c
	case h < 300:
		r, b = x, c
	default:
		r, b = c, x
	}
	to := func(v float64) uint8 { return uint8(math.Round((v + m) * 255)) }
	return fmt.Sprintf("#%02X%02X%02X", to(r), to(g), to(b))
}
