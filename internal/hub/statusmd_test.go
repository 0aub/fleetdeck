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
	now := time.Date(2026, 12, 17, 16, 43, 0, 0, time.UTC) // 19:43 in London
	remotes := []Remote{
		{Machine: Machine{Name: "desk", Updated: now}, Sessions: []fleet.Entry{
			{Name: "web-api", Managed: true, Parent: "web-review", Machine: "desk", Project: "my-app", Repo: "acme/my-app", State: fleet.Working,
				LastActivity: now, Note: &note.Note{Doing: "old lines", Updated: now.Add(-3 * time.Hour), Stale: true}},
			{Name: "web-review", Managed: true, Machine: "desk", Project: "my-app", Repo: "acme/my-app", State: fleet.Waiting,
				LastActivity: now.Add(-23 * time.Minute),
				Note:         &note.Note{Doing: "reviewing the login page", Needs: "a yes to merge PR #12", Updated: now.Add(-11 * time.Minute)},
				LastReply:    "Review done. The **login** page passes; two small fixes are pushed and more text follows here."},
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
		"Disconnected: laptop (silent since 17 Dec 18:43 UTC+3).",
		"## my-app\n\n### web-review\n- role: lead\n- repo: acme/my-app\n- machine: desk\n- state: waiting since 17 Dec 19:20 UTC+3\n- updated: 17 Dec 19:32 UTC+3\n- doing: reviewing the login page\n- stuck: nothing\n- needs from you: a yes to merge PR #12\n- last reply: Review done.\n",
		"### web-api\n- role: child of web-review\n",
		"- stale: yes, last own update 17 Dec 16:43 UTC+3, worked since\n",
		"### billing\n- role: lead\n- machine: laptop\n- state: disconnected\n- note: none yet",
		"### notes-run\n- role: not managed by fleetdeck\n- machine: desk\n- state: idle\n- note: none\n",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in:\n%s", want, md)
		}
	}
	if strings.Contains(md, "scratch") || strings.Contains(md, "secret text") {
		t.Error("closed unmanaged session listed, or status-only reply leaked")
	}
	if strings.Contains(md, "—") || strings.Contains(md, "|") {
		t.Error("em dash or table in STATUS.md")
	}

	// times, working/idle flips and replies alone are not news
	remotes[1].Sessions[0].State = fleet.Working
	remotes[0].Sessions[1].LastReply = "Something else entirely."
	if _, k2 := StatusMarkdown(remotes, now.Add(time.Minute), london); k2 != key {
		t.Error("key changed without news")
	}
	// starting or stopping to wait on you is
	remotes[0].Sessions[1].State = fleet.Idle
	if _, k3 := StatusMarkdown(remotes, now, london); k3 == key {
		t.Error("key unchanged after waiting ended")
	}
	remotes[0].Sessions[1].State = fleet.Waiting
	remotes[0].Sessions[1].Note.Needs = "nothing"
	if _, k4 := StatusMarkdown(remotes, now, london); k4 == key {
		t.Error("key unchanged after a note changed")
	}

	// one machine: no machine lines
	one, _ := StatusMarkdown(remotes[:1], now, london)
	if strings.Contains(one, "- machine:") {
		t.Error("machine line with a single machine")
	}
}

func TestChildListedUnderLeadsProject(t *testing.T) {
	now := time.Now()
	md, _ := StatusMarkdown([]Remote{{Machine: Machine{Name: "m", Updated: now}, Sessions: []fleet.Entry{
		{Name: "ide-lead", Managed: true, Machine: "m", Project: "ide", State: fleet.Idle},
		{Name: "api-worker", Managed: true, Parent: "ide-lead", Machine: "m", Project: "api", State: fleet.Idle},
	}}}, now, time.UTC)
	if !strings.Contains(md, "## ide\n\n### ide-lead\n") || !strings.Contains(md, "### api-worker\n- role: child of ide-lead") || strings.Contains(md, "\n## api\n") {
		t.Fatalf("child not under its lead's project:\n%s", md)
	}
}

func TestStampUsesRealClock(t *testing.T) {
	london, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Skip("no zone data")
	}
	now := time.Now()
	want := now.In(london).Format("15:04") + " UTC+3"
	if got := stamp(now, london); !strings.HasSuffix(got, want) {
		t.Fatalf("stamp(now) = %q, want it to end in %q", got, want)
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
