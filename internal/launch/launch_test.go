package launch

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/0aub/fleetdeck/internal/config"
)

func TestSessionArgs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "claude"))
	cfg := config.Default()
	cfg.ClaudeArgs = []string{"--permission-mode", "auto"}
	s := Session{Name: "api", ID: "11111111-1111-1111-1111-111111111111"}

	got := SessionArgs(cfg, s, "")
	want := []string{"--session-id", s.ID, "--name", "api", "--remote-control", "api", "--permission-mode", "auto"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("new session:\n got %v\nwant %v", got, want)
	}

	p := filepath.Join(home, "claude", "projects", "x", s.ID+".jsonl")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("{}\n"), 0o644)
	got = SessionArgs(cfg, s, "carry on")
	want = []string{"--resume", s.ID, "--name", "api", "--remote-control", "api", "--permission-mode", "auto", "carry on"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("existing session:\n got %v\nwant %v", got, want)
	}
}

func TestPromptAndClosingMarkers(t *testing.T) {
	t.Setenv("FLEETDECK_HOME", t.TempDir())
	if err := writePrompt("id1", "hello"); err != nil {
		t.Fatal(err)
	}
	if TakePrompt("id1") != "hello" || TakePrompt("id1") != "" {
		t.Fatal("a prompt must be taken exactly once")
	}
	markClosing("id1")
	if !WasStoppedOnPurpose("id1") || !TakeClosing("id1") || TakeClosing("id1") {
		t.Fatal("closing marker must be taken exactly once")
	}
}

func TestShellJoin(t *testing.T) {
	got := shellJoin([]string{"/usr/bin/fleetdeck", "run-session", "it's here", ""})
	want := `/usr/bin/fleetdeck run-session 'it'\''s here' ''`
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestSessionArgsCarryNoteInstructions(t *testing.T) {
	args := SessionArgs(config.Config{}, Session{Name: "web-review", ID: "0000", Cwd: "/w/app"}, "")
	joined := strings.Join(args, "\x00")
	if !strings.Contains(joined, "--append-system-prompt\x00") || !strings.Contains(joined, filepath.Join("/w/app", ".fleetdeck", "notes", "web-review.md")) {
		t.Fatalf("no note instructions: %q", args)
	}
	if args := SessionArgs(config.Config{}, Session{Name: "x", ID: "0000"}, ""); strings.Contains(strings.Join(args, " "), "--append-system-prompt") {
		t.Fatal("instructions without a folder")
	}
}
