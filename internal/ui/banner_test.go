package ui

import "testing"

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
	if got := len(BannerLines(60, -1)); got != len(smallArt) {
		t.Fatalf("narrow terminal: want %d lines, got %d", len(smallArt), got)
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
