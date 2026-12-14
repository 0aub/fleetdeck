package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/ui"
)

func TestRenderBoardPlain(t *testing.T) {
	ui.Enabled = false
	now := time.Date(2026, 12, 12, 16, 42, 0, 0, time.UTC)
	entries := []fleet.Entry{
		{Name: "web-research", Managed: true, Machine: "desk", Project: "web", Color: "#3B82F6",
			State: fleet.Waiting, LastActivity: now.Add(-2 * time.Minute),
			LastReply: "The download is ready. May I download the RIFE model (23 MB)?"},
		{Name: "web-first-run", Managed: true, Machine: "desk", Project: "web", Color: "#3B82F6",
			State: fleet.Working, LastActivity: now, LastReply: "Walking install step 9."},
		{Name: "eco-root", Managed: false, Machine: "desk", Project: "eco", Color: "#A855F7",
			State: fleet.Idle, LastActivity: now.Add(-3 * time.Hour), Touches: []string{"web", "web-control"}},
	}
	var buf bytes.Buffer
	renderBoard(&buf, entries, boardOptions{Title: "fleetdeck · desk", Width: 120, Now: now, ShowMachine: true})
	out := buf.String()
	for _, want := range []string{
		"WAITING FOR YOU",
		`"May I download the RIFE model (23 MB)?"`,
		"▌ web-first-run",
		"working",
		"touches: web, web-control",
		"gray names are seen but not managed",
		"updated 16:42 UTC",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("board is missing %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "web-research") != 1 {
		t.Errorf("waiting session should appear once:\n%s", out)
	}
}

func TestAge(t *testing.T) {
	now := time.Now()
	for d, want := range map[time.Duration]string{10 * time.Second: "now", 5 * time.Minute: "5m", 3 * time.Hour: "3h", 72 * time.Hour: "3d"} {
		if got := age(now.Add(-d), now); got != want {
			t.Errorf("%v: got %s want %s", d, got, want)
		}
	}
}

func TestRenderBoardSkipsAllWaitingProject(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	entries := []fleet.Entry{
		{Name: "notes-paper", Project: "notes", State: fleet.Waiting, Managed: true, LastActivity: now},
		{Name: "api", Project: "site", State: fleet.Idle, Managed: true, LastActivity: now},
	}
	var b strings.Builder
	renderBoard(&b, entries, boardOptions{Title: "t", Width: 100, Now: now})
	out := b.String()
	if strings.Count(out, "notes") != 1 {
		t.Fatalf("notes should appear once, under waiting:\n%s", out)
	}
}
