package fleet

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
)

func writeSession(t *testing.T, claudeDir, id, cwd, prompt string) {
	t.Helper()
	p := filepath.Join(claudeDir, "projects", "p", id+".jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	c, _ := json.Marshal(cwd)
	body := `{"type":"user","cwd":` + string(c) + `,"message":{"role":"user","content":"` + prompt + `"}}` + "\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCollectAndGroups(t *testing.T) {
	home := t.TempDir()
	claudeDir := filepath.Join(home, "claude")
	t.Setenv("FLEETDECK_HOME", filepath.Join(home, "fd"))
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)

	repo := filepath.Join(home, "code", "app")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	writeSession(t, claudeDir, "11111111-1111-1111-1111-111111111111", repo, "fix login")
	writeSession(t, claudeDir, "22222222-2222-2222-2222-222222222222", filepath.Join(home, "notes"), "write notes")

	cfg := config.Default()
	reg := &Registry{}
	reg.Add(Managed{Name: "app-main", ID: "11111111-1111-1111-1111-111111111111", Cwd: repo})

	entries, changed, err := Collect(&cfg, reg, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || !changed {
		t.Fatalf("want 2 entries and new colors, got %d, %v", len(entries), changed)
	}
	e, ok := Find(entries, "app-main")
	if !ok || !e.Managed || e.Project != "app" || e.State != Stopped {
		t.Fatalf("managed entry wrong: %+v", e)
	}
	if _, ok := Find(entries, "222222"); !ok {
		t.Fatal("id prefix lookup failed")
	}
	groups := Groups(entries)
	if len(groups) != 2 || groups[0].Project != "app" || groups[1].Project != "notes" {
		t.Fatalf("groups wrong: %+v", groups)
	}
}

func TestCollectKeepsQuietRunningSessions(t *testing.T) {
	home := t.TempDir()
	claudeDir := filepath.Join(home, "claude")
	t.Setenv("FLEETDECK_HOME", filepath.Join(home, "fd"))
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	id := "33333333-3333-3333-3333-333333333333"
	writeSession(t, claudeDir, id, filepath.Join(home, "thesis"), "run the experiments")
	old := time.Now().Add(-40 * 24 * time.Hour)
	os.Chtimes(filepath.Join(claudeDir, "projects", "p", id+".jsonl"), old, old)

	cfg := config.Default()
	entries, _, _ := Collect(&cfg, &Registry{}, time.Now())
	if len(entries) != 0 {
		t.Fatal("a quiet stopped session should stay hidden")
	}
	os.MkdirAll(filepath.Join(claudeDir, "sessions"), 0o755)
	b, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "sessionId": id})
	os.WriteFile(filepath.Join(claudeDir, "sessions", "1.json"), b, 0o644)
	entries, _, _ = Collect(&cfg, &Registry{}, time.Now())
	if len(entries) != 1 || entries[0].State == Stopped {
		t.Fatalf("a running session must show however quiet: %+v", entries)
	}
}

func TestNewestTranscriptIn(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "projects", "-home-aub-boo-ms-thesis-exps")
	os.MkdirAll(p, 0o755)
	os.WriteFile(filepath.Join(p, "a.jsonl"), nil, 0o644)
	later := time.Now().Add(time.Minute)
	os.WriteFile(filepath.Join(p, "b.jsonl"), nil, 0o644)
	os.Chtimes(filepath.Join(p, "b.jsonl"), later, later)
	if got := newestTranscriptIn(dir, "/home/aub/boo/ms-thesis-exps"); filepath.Base(got) != "b.jsonl" {
		t.Fatalf("got %q", got)
	}
}

func TestSections(t *testing.T) {
	now := time.Now()
	entries := []Entry{
		{Name: "a", ID: "1", Project: "web", State: Working, Managed: true},
		{Name: "b", ID: "2", Project: "web", State: Stopped, Managed: true},             // managed: stays in its project
		{Name: "c", ID: "3", Project: "docs", State: Stopped, LastActivity: now},        // closed, newest
		{Name: "d", ID: "4", Project: "web", State: Stopped, LastActivity: now.Add(-1)}, // closed
		{Name: "e", ID: "5", Project: "web", State: Waiting},
		{Name: "f", ID: "6", Project: "web", State: Stopped, Archived: true},
	}
	secs := Sections(entries, false)
	var got []string
	for _, s := range secs {
		names := ""
		for _, e := range s.Entries {
			names += e.Name
		}
		got = append(got, s.Title+":"+names)
	}
	want := "WAITING FOR YOU:e web:ab CLOSED:cd"
	if strings.Join(got, " ") != want {
		t.Fatalf("got %q, want %q", strings.Join(got, " "), want)
	}
	if secs := Sections(entries, true); secs[len(secs)-1].Title != "ARCHIVED" || secs[len(secs)-1].Entries[0].Name != "f" {
		t.Fatal("archived section missing")
	}
	r := &Registry{}
	r.SetArchived("3", true)
	r.SetArchived("3", true)
	if len(r.Archived) != 1 || !r.IsArchived("3") {
		t.Fatal("archive twice")
	}
	r.SetArchived("3", false)
	if r.IsArchived("3") {
		t.Fatal("unarchive")
	}
}

func TestRepoName(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/acme/my-app.git":             "acme/my-app",
		"git@github.com:acme/my-app.git":                 "acme/my-app",
		"https://user:tok@github.com/acme/my-app":        "acme/my-app",
		"ssh://git@gitlab.example.com:2222/team/app.git": "gitlab.example.com/team/app",
		"": "",
	} {
		if got := RepoName(in); got != want {
			t.Errorf("RepoName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAssignColorsUnique(t *testing.T) {
	colors := map[string]string{"a": Palette[0], "b": Palette[0], "old": Palette[1], "c": Palette[2]}
	if !AssignColors(colors, []string{"b", "a", "c", "a"}, nil) {
		t.Fatal("a duplicate was not fixed")
	}
	if colors["a"] != Palette[0] || colors["b"] == Palette[0] || colors["c"] != Palette[2] {
		t.Fatalf("a keeps its color, b moves, c stays: %v", colors)
	}
	if colors["b"] != Palette[1] {
		t.Fatalf("an inactive project blocked a color: %v", colors)
	}
	if AssignColors(colors, []string{"a", "b", "c"}, nil) {
		t.Fatal("a second pass changed colors")
	}
	// a pinned project keeps its color over one that sorts first
	colors = map[string]string{"a": "#111111", "z": "#111111"}
	AssignColors(colors, []string{"a", "z"}, map[string]bool{"z": true})
	if colors["z"] != "#111111" || colors["a"] == "#111111" {
		t.Fatalf("pinned lost: %v", colors)
	}
	// more projects than the palette still get distinct colors
	colors = map[string]string{}
	var many []string
	for i := 0; i < len(Palette)+8; i++ {
		many = append(many, fmt.Sprintf("p%02d", i))
	}
	AssignColors(colors, many, nil)
	seen := map[string]bool{}
	for _, p := range many {
		if seen[colors[p]] {
			t.Fatalf("repeated color %s", colors[p])
		}
		seen[colors[p]] = true
	}
}
