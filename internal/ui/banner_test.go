package ui

import (
	"strings"
	"testing"
)

func TestBannerLinesPlain(t *testing.T) {
	Enabled = false
	lines := BannerLines(120, -1)
	if len(lines) != 6 {
		t.Fatalf("want 6 lines, got %d", len(lines))
	}
	if lines[0] != bannerArt[0] {
		t.Fatalf("plain banner changed the art:\n%q\n%q", lines[0], bannerArt[0])
	}
}

func TestBannerNarrowUsesSmallArt(t *testing.T) {
	Enabled = false
	lines := BannerLines(60, -1)
	if len(lines) != 3 || len(smallArt) != 3 {
		t.Fatalf("narrow terminal: want 3 lines, got %d", len(lines))
	}
	for _, l := range lines {
		if n := len([]rune(l)); n > 45 {
			t.Fatalf("narrow banner is %d columns, want at most 45", n)
		}
	}
}

func TestBannerRevealHidesColumns(t *testing.T) {
	Enabled = false
	for _, l := range BannerLines(120, 0) {
		if l != "" {
			t.Fatalf("visible=0 should draw nothing, got %q", l)
		}
	}
}

func TestVisibleWidthSkipsEscapes(t *testing.T) {
	Enabled = true
	s := Fg(Green, "working")
	if VisibleWidth(s) != 7 {
		t.Fatalf("want 7, got %d", VisibleWidth(s))
	}
	Enabled = false
}

func TestFullBannerFitsItsThreshold(t *testing.T) {
	Enabled = false
	for _, l := range BannerLines(fullBannerCols, -1) {
		if n := len([]rune(l)); n > fullBannerCols {
			t.Fatalf("full banner line is %d columns, terminal is %d", n, fullBannerCols)
		}
	}
	if len(BannerLines(fullBannerCols, -1)) != 6 {
		t.Fatal("73 columns should get the full banner")
	}
	if n := len([]rune(taglineLine(fullBannerCols, "v0.1.0-test2"))); n > fullBannerCols {
		t.Fatalf("tagline is %d columns", n)
	}
}

func TestTruncateKeepsColors(t *testing.T) {
	Enabled = true
	defer func() { Enabled = false }()
	s := Fg(Green, "working") + " " + Fg(Red, "stopped")
	if Truncate(s, 20) != s {
		t.Fatal("short text changed")
	}
	got := Truncate(s, 10)
	if VisibleWidth(got) != 10 || !strings.HasSuffix(got, "…\x1b[0m") {
		t.Fatalf("got %q (width %d)", got, VisibleWidth(got))
	}
	if Truncate(strings.Repeat("─", 5), 5) != strings.Repeat("─", 5) {
		t.Fatal("exact width cut")
	}
}
