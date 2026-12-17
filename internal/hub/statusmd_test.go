package hub

import (
	"strings"
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/note"
)

func TestStatusMarkdown(t *testing.T) {
	london := time.FixedZone("AST", 3*3600)
	now := time.Date(2026, 12, 17, 18, 40, 0, 0, time.UTC)
	up := now.Add(-10 * time.Minute)
	remotes := []Remote{
		{Machine: Machine{Name: "desk", Updated: now}, Sessions: []fleet.Entry{
			{Name: "web-review", Managed: true, Machine: "desk", Project: "my-app", State: fleet.Idle,
				Note:      &note.Note{Doing: "reviewing the login page", Needs: "a yes to merge", Updated: up},
				LastReply: "Review done. The **login** page passes; two small fixes are pushed and more text follows here."},
			{Name: "web-api", Managed: true, Machine: "desk", Project: "my-app", State: fleet.Working,
				Note: &note.Note{Doing: "old lines", Updated: up.Add(-2 * time.Hour), Stale: true}},
			{Name: "scratch", Machine: "desk", Project: "my-app", State: fleet.Stopped},
			{Name: "notes-run", Machine: "desk", Project: "docs", State: fleet.Idle, StatusOnly: true, LastReply: "secret text"},
		}},
		{Machine: Machine{Name: "laptop", Updated: now.Add(-time.Hour)}, Sessions: []fleet.Entry{
			{Name: "billing", Managed: true, Machine: "laptop", Project: "billing", State: fleet.Idle},
		}},
	}
	md, key := StatusMarkdown(remotes, now, london)
	for _, want := range []string{
		"Times are UTC+3.",
		"Machines: desk, laptop.",
		"Disconnected: laptop (silent since 17 Dec 20:40 UTC+3).",
		"## my-app\n\n### web-api",
		"- updated: 17 Dec 21:30 UTC+3\n- doing: reviewing the login page\n- stuck: nothing\n- needs from you: a yes to merge",
		"- last reply: Review done.\n",
		"stale: it has worked since",
		"### billing\n- state: disconnected, on laptop\n- note: none yet",
		"- note: none (not started by fleetdeck)",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in:\n%s", want, md)
		}
	}
	if strings.Contains(md, "scratch") {
		t.Error("a closed unmanaged session without a note is listed")
	}
	if strings.Contains(md, "secret text") {
		t.Error("a status-only machine's reply text leaked")
	}
	if strings.Contains(md, "—") || strings.Contains(md, "|") {
		t.Error("em dash or table in STATUS.md")
	}

	// times, states and replies alone are not news
	remotes[0].Sessions[0].State = fleet.Working
	remotes[0].Sessions[0].LastReply = "Something else entirely."
	if _, k2 := StatusMarkdown(remotes, now.Add(time.Minute), london); k2 != key {
		t.Error("key changed without news")
	}
	// a note line is
	remotes[0].Sessions[0].Note.Needs = "nothing"
	if _, k3 := StatusMarkdown(remotes, now, london); k3 == key {
		t.Error("key unchanged after a note changed")
	}
}

func TestShortReply(t *testing.T) {
	if got := ShortReply("```go\ncode\n```"); strings.Contains(got, "`") {
		t.Errorf("backticks kept: %q", got)
	}
	long := strings.Repeat("word ", 50)
	if got := ShortReply(long); len([]rune(got)) > ReplyLen {
		t.Errorf("too long: %d", len([]rune(got)))
	}
	if got := ShortReply("هل أبدأ؟ ثم شيء آخر"); got != "هل أبدأ؟" {
		t.Errorf("arabic question: %q", got)
	}
}

func TestZoneLabel(t *testing.T) {
	now := time.Now()
	for loc, want := range map[*time.Location]string{time.UTC: "UTC", time.FixedZone("x", 19800): "UTC+5:30", time.FixedZone("y", -5*3600): "UTC-5"} {
		if got := zoneLabel(now, loc); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}
