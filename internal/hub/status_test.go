package hub

import (
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/fleet"
)

func sample() []fleet.Entry {
	return []fleet.Entry{{
		Name: "api", ID: "1", Machine: "a", Project: "app", State: fleet.Working,
		Title: "Fix login", LastReply: "Done, tests pass.", Cwd: "/home/u/app", Touches: []string{"lib"},
	}}
}

func TestStatusOnlySharesNoText(t *testing.T) {
	got := ForSharing(sample(), config.ShareStatus)[0]
	if got.Title != "" || got.LastReply != "" || got.Cwd != "" || got.Touches != nil {
		t.Fatalf("status-only leaked text: %+v", got)
	}
	if !got.StatusOnly {
		t.Fatal("status-only entries must be marked")
	}
	if got.Name != "api" || got.Project != "app" || got.State != fleet.Working {
		t.Fatalf("status-only lost the basics: %+v", got)
	}
	full := ForSharing(sample(), config.ShareFull)[0]
	if full.LastReply == "" || full.Cwd != "" {
		t.Fatalf("full mode should keep replies but never paths: %+v", full)
	}
}

func TestStatusHashIgnoresTime(t *testing.T) {
	cfg := config.Default()
	cfg.Machine = "a"
	_, h1 := StatusFiles(cfg, "v1", sample(), nil, time.Now())
	_, h2 := StatusFiles(cfg, "v1", sample(), nil, time.Now().Add(time.Hour))
	if h1 != h2 {
		t.Fatal("hash changed with only the time")
	}
	changed := sample()
	changed[0].State = fleet.Idle
	if _, h3 := StatusFiles(cfg, "v1", changed, nil, time.Now()); h3 == h1 {
		t.Fatal("hash did not change with the state")
	}
}

func TestReadRemotesMarksOffline(t *testing.T) {
	remote := newBareHub(t)
	h := New(remote, t.TempDir())
	if err := h.Ensure(map[string][]byte{"README.md": []byte("x")}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, m := range []struct {
		name string
		at   time.Time
	}{{"fresh", now}, {"stale", now.Add(-time.Hour)}} {
		cfg := config.Default()
		cfg.Machine = m.name
		files, _ := StatusFiles(cfg, "v1", sample(), nil, m.at)
		if err := h.Publish(StatusBranch(m.name), files, "s"); err != nil {
			t.Fatal(err)
		}
	}
	remotes, err := h.ReadRemotes(now)
	if err != nil || len(remotes) != 2 {
		t.Fatalf("want 2 machines, got %d %v", len(remotes), err)
	}
	for _, r := range remotes {
		want := fleet.Working
		if r.Machine.Name == "stale" {
			want = fleet.Offline
		}
		if r.Sessions[0].State != want {
			t.Errorf("%s: state %s, want %s", r.Machine.Name, r.Sessions[0].State, want)
		}
	}
}
