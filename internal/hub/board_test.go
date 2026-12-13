package hub

import (
	"strings"
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/fleet"
)

func TestBuildBoard(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	remotes := []Remote{
		{Machine: Machine{Name: "desk", OS: "wsl", Sharing: "full", Updated: now, Sessions: 2}, Sessions: []fleet.Entry{
			{Name: "research", Managed: true, Machine: "desk", Project: "my-app", State: fleet.Waiting,
				LastActivity: now.Add(-3 * time.Minute), LastReply: "Ready. May I download the RIFE model (23 MB)?"},
			{Name: "notes", Managed: false, Machine: "desk", Project: "misc", State: fleet.Idle, LastActivity: now},
		}},
		{Machine: Machine{Name: "laptop", OS: "darwin", Sharing: "status", Updated: now.Add(-2 * time.Hour)}, Sessions: []fleet.Entry{
			{Name: "pipe|name", Managed: true, Machine: "laptop", Project: "my-app", State: fleet.Offline, LastActivity: now.Add(-3 * time.Hour)},
		}},
	}
	files, h1 := BuildBoard(remotes, map[string]string{"my-app": "#3B82F6"}, now)
	md := string(files["board.md"])
	for _, want := range []string{
		"**1 waiting for you**",
		"## Waiting for you",
		"May I download the RIFE model (23 MB)?",
		`<img src="colors/my-app.svg"`,
		`pipe\|name`,
		"1 other recent session (not managed)",
		"(offline)",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("board.md missing %q\n%s", want, md)
		}
	}
	if !strings.Contains(string(files["colors/my-app.svg"]), `fill="#3B82F6"`) {
		t.Error("color bar has the wrong color")
	}
	if _, ok := files["board.json"]; !ok {
		t.Error("board.json missing")
	}
	_, h2 := BuildBoard(remotes, map[string]string{"my-app": "#3B82F6"}, now.Add(time.Minute))
	if h1 != h2 {
		t.Error("board hash changed with only the time")
	}
}
