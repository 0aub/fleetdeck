package ui

import (
	"fmt"
	"io"
	"strings"
)

// bannerArt is the fleetdeck name in the "ANSI Shadow" figlet font.
var bannerArt = []string{
	`███████╗██╗     ███████╗███████╗████████╗██████╗ ███████╗ ██████╗██╗  ██╗`,
	`██╔════╝██║     ██╔════╝██╔════╝╚══██╔══╝██╔══██╗██╔════╝██╔════╝██║ ██╔╝`,
	`█████╗  ██║     █████╗  █████╗     ██║   ██║  ██║█████╗  ██║     █████╔╝ `,
	`██╔══╝  ██║     ██╔══╝  ██╔══╝     ██║   ██║  ██║██╔══╝  ██║     ██╔═██╗ `,
	`██║     ███████╗███████╗███████╗   ██║   ██████╔╝███████╗╚██████╗██║  ██╗`,
	`╚═╝     ╚══════╝╚══════╝╚══════╝   ╚═╝   ╚═════╝ ╚══════╝ ╚═════╝╚═╝  ╚═╝`,
}

// smallArt is the same name for terminals narrower than the full banner: block letters
// drawn from a 5-pixel-high bitmap with half blocks, 45 columns wide.
var smallArt = halfBlocks([]string{
	"####.#....####.####.#####.###..####..###.#..#",
	"#....#....#....#......#...#..#.#....#....#.#.",
	"###..#....###..###....#...#..#.###..#....##..",
	"#....#....#....#......#...#..#.#....#....#.#.",
	"#....####.####.####...#...###..####..###.#..#",
})

// halfBlocks turns a bitmap ('#' on) into text rows two pixels high.
func halfBlocks(rows []string) []string {
	var out []string
	for y := 0; y < len(rows); y += 2 {
		var sb strings.Builder
		for x := range rows[y] {
			top := rows[y][x] == '#'
			bottom := y+1 < len(rows) && rows[y+1][x] == '#'
			switch {
			case top && bottom:
				sb.WriteRune('█')
			case top:
				sb.WriteRune('▀')
			case bottom:
				sb.WriteRune('▄')
			default:
				sb.WriteRune(' ')
			}
		}
		out = append(out, sb.String())
	}
	return out
}

// fullBannerCols is the narrowest terminal that fits the full banner.
const fullBannerCols = 73

// Tagline is the one-line description under the banner.
const Tagline = "let any Claude chat see and steer your Claude Code sessions"

// BannerLines returns the banner that fits width, colored with the name
// gradient. Every column has one color, so the gradient runs left to right.
// visible limits how many columns are drawn (for the reveal animation);
// pass -1 for all of them.
func BannerLines(width, visible int) []string {
	art := bannerArt
	if width < fullBannerCols {
		art = smallArt
	}
	cols := 0
	for _, l := range art {
		if n := len([]rune(l)); n > cols {
			cols = n
		}
	}
	if visible < 0 || visible > cols {
		visible = cols
	}
	out := make([]string, len(art))
	for i, line := range art {
		runes := []rune(line)
		var sb strings.Builder
		for x := 0; x < cols; x++ {
			r := ' '
			if x < len(runes) {
				r = runes[x]
			}
			if x >= visible || r == ' ' {
				sb.WriteRune(' ')
				continue
			}
			c := Lerp(AccentA, AccentB, float64(x)/float64(cols-1))
			if Enabled {
				fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm%c", c.R, c.G, c.B, r)
			} else {
				sb.WriteRune(r)
			}
		}
		if Enabled {
			sb.WriteString("\x1b[39m")
		}
		out[i] = strings.TrimRight(sb.String(), " ")
	}
	return out
}

// BannerWidth is the number of columns the banner takes at this width.
func BannerWidth(width int) int {
	if width < fullBannerCols {
		return len([]rune(smallArt[0]))
	}
	return len([]rune(bannerArt[0]))
}

// PrintBanner writes the banner and the tagline with the version on the
// right, without animation.
func PrintBanner(w io.Writer, version string) {
	width := Width()
	for _, l := range BannerLines(width, -1) {
		fmt.Fprintln(w, l)
	}
	fmt.Fprintln(w, taglineLine(width, version))
}

func taglineLine(width int, version string) string {
	bw := BannerWidth(width)
	left := "  " + Tagline
	if width < fullBannerCols {
		left = "see and steer your Claude Code sessions"
	}
	if len([]rune(left))+2+len(version) > width {
		left = "  see and steer your Claude Code sessions"
	}
	gap := bw - len([]rune(left)) - len(version)
	if gap < 2 {
		gap = 2
	}
	return Dim(left) + strings.Repeat(" ", gap) + Fg(Faint, version)
}
