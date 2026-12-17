package syncer

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/fleet"
)

// machine sets up one fake machine: its own fleetdeck folder, Claude Code
// folder and one session.
func machine(t *testing.T, root, name, hubPath, prompt string) config.Config {
	t.Helper()
	dir := filepath.Join(root, name)
	t.Setenv("FLEETDECK_HOME", filepath.Join(dir, "fd"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(dir, "claude"))
	repo := filepath.Join(dir, "code", "app")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	p := filepath.Join(dir, "claude", "projects", "p", "11111111-1111-1111-1111-11111111111"+name[:1]+".jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	cwd := strings.ReplaceAll(repo, `\`, `\\`)
	os.WriteFile(p, []byte(`{"type":"user","cwd":"`+cwd+`","message":{"role":"user","content":"`+prompt+`"}}`+"\n"), 0o644)
	cfg := config.Default()
	cfg.Machine, cfg.Hub = name, hubPath
	return cfg
}

func TestTwoMachinesShareOneBoard(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	hubPath := filepath.Join(root, "hub.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", "--initial-branch=main", hubPath).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}

	for _, m := range []string{"alpha", "beta"} {
		cfg := machine(t, root, m, hubPath, "work on "+m)
		reg := &fleet.Registry{Sessions: []fleet.Managed{{Name: "work-on-" + m, ID: "11111111-1111-1111-1111-11111111111" + m[:1],
			Cwd: filepath.Join(root, m, "code", "app")}}}
		rep, err := Round(&cfg, reg, "test", Options{})
		if err != nil {
			t.Fatalf("%s: %v", m, err)
		}
		if !rep.PublishedStatus || !rep.PublishedBoard || !rep.PublishedNotes {
			t.Fatalf("%s: first round should publish: %+v", m, rep)
		}
		// a second round with nothing new publishes nothing
		rep2, err := Round(&cfg, reg, "test", Options{})
		if err != nil {
			t.Fatal(err)
		}
		if rep2.PublishedStatus || rep2.PublishedBoard || rep2.PublishedNotes {
			t.Fatalf("%s: unchanged round should not publish: %+v", m, rep2)
		}
	}

	// beta's cache now holds both machines
	c := LoadCache()
	if len(c.Remotes) != 2 {
		t.Fatalf("want 2 machines in the cache, got %d", len(c.Remotes))
	}
	all := Merge(nil, "beta", c)
	if len(all) != 1 || all[0].Machine != "alpha" {
		t.Fatalf("merge should add alpha's session: %+v", all)
	}

	// STATUS.md on main covers both machines
	out, err := exec.Command("git", "--git-dir", hubPath, "show", "main:STATUS.md").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Machines: alpha, beta.") {
		t.Fatalf("STATUS.md on main: %v\n%s", err, out)
	}

	// both machines agree on the project's color through the hub
	cfg, _ := config.Load()
	if cfg.ProjectColors["app"] == "" {
		t.Fatal("project color not shared")
	}
}

func TestNotesDue(t *testing.T) {
	now := time.Now()
	if !NotesDue(state{}, "k", now) {
		t.Fatal("first note not due")
	}
	if NotesDue(state{NotesKey: "k", NotesAt: now.Add(-time.Hour)}, "k", now) {
		t.Fatal("no news but due")
	}
	if NotesDue(state{NotesKey: "a", NotesAt: now.Add(-time.Minute)}, "b", now) {
		t.Fatal("due again within StatusEvery")
	}
	if !NotesDue(state{NotesKey: "a", NotesAt: now.Add(-6 * time.Minute)}, "b", now) {
		t.Fatal("news after StatusEvery not due")
	}
}
