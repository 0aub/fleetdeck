package fleet

import (
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/claude"
)

func TestInfer(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return now.Add(-d) }
	cases := []struct {
		name    string
		s       claude.Session
		running bool
		want    State
	}{
		{"not running", claude.Session{LastActivity: ago(time.Second)}, false, Stopped},
		{"just active", claude.Session{LastActivity: ago(30 * time.Second)}, true, Working},
		{"quiet", claude.Session{LastActivity: ago(10 * time.Minute), LastReply: "Done."}, true, Idle},
		{"asks", claude.Session{LastActivity: ago(2 * time.Minute), LastReply: "May I download it?"}, true, Waiting},
		{"asks arabic", claude.Session{LastActivity: ago(2 * time.Minute), LastReply: "هل أكمل؟"}, true, Waiting},
		{"asks but just now", claude.Session{LastActivity: ago(10 * time.Second), LastReply: "Ok?"}, true, Working},
		{"tool long", claude.Session{LastActivity: ago(6 * time.Minute), PendingTool: true}, true, Waiting},
		{"tool short", claude.Session{LastActivity: ago(time.Minute), PendingTool: true}, true, Working},
	}
	for _, c := range cases {
		if got := Infer(c.s, c.running, now); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

func TestColorForIsStable(t *testing.T) {
	colors := map[string]string{}
	a, newA := ColorFor(colors, "my-app")
	b, _ := ColorFor(colors, "grc")
	a2, newA2 := ColorFor(colors, "my-app")
	if !newA || newA2 {
		t.Fatal("first sight should assign, second should not")
	}
	if a != a2 || a == b {
		t.Fatalf("colors not stable or not distinct: %v %v %v", a, a2, b)
	}
}
