package fleet

import "github.com/0aub/fleetdeck/internal/ui"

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
