package note

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	n := Parse([]byte("- **Doing:** wiring the   export\nstuck: nothing\n\nneeds from you: a yes on the 30 GB download\ndoing: ignored second value\nnotes: not a field\n"))
	if n.Doing != "wiring the export" || n.Stuck != "nothing" || n.Needs != "a yes on the 30 GB download" {
		t.Fatalf("%+v", n)
	}
}

func TestClip(t *testing.T) {
	long := strings.Repeat("word ", 60)
	c := Clip(long)
	if n := len([]rune(c)); n > MaxLine || !strings.HasSuffix(c, "…") {
		t.Fatalf("clip gave %d chars: %q", n, c)
	}
	if Clip("a\tb\x07\nc") != "a b c" {
		t.Fatalf("control characters kept: %q", Clip("a\tb\x07\nc"))
	}
}

func TestReadAndStale(t *testing.T) {
	dir := t.TempDir()
	p := Path(dir, "web review")
	if _, ok := Read(p); ok {
		t.Fatal("missing note read as present")
	}
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("doing: tests\nstuck: nothing\nneeds: nothing\n"), 0o644)
	n, ok := Read(p)
	if !ok || n.Doing != "tests" || n.Updated.IsZero() {
		t.Fatalf("%+v %v", n, ok)
	}
	n.MarkStale(n.Updated.Add(10 * time.Minute))
	if n.Stale {
		t.Fatal("stale after 10 minutes")
	}
	n.MarkStale(n.Updated.Add(StaleAfter + time.Minute))
	if !n.Stale {
		t.Fatal("not stale after working past StaleAfter")
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{"web-review": "web-review", "a/b c": "a-b-c", "خدمات تحويل": "خدمات-تحويل", "  ": "session"} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInstructionsNamePathNoDash(t *testing.T) {
	s := Instructions("/x/.fleetdeck/notes/a.md", "a")
	if !strings.Contains(s, "/x/.fleetdeck/notes/a.md") || !strings.Contains(s, `"a"`) || strings.Contains(s, "—") || strings.Contains(s, "\n") {
		t.Fatal(s)
	}
}

func TestPrepareExcludesOnce(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil {
		t.Skip("git init failed")
	}
	Prepare(dir)
	Prepare(dir)
	b, _ := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if strings.Count(string(b), ".fleetdeck/") != 1 {
		t.Fatalf("exclude:\n%s", b)
	}
	if st, err := os.Stat(filepath.Join(dir, ".fleetdeck", "notes")); err != nil || !st.IsDir() {
		t.Fatal("notes folder missing")
	}
	os.WriteFile(Path(dir, "s"), []byte("doing: x\n"), 0o644)
	out, _ := exec.Command("git", "-C", dir, "status", "--porcelain").Output()
	if len(out) != 0 {
		t.Fatalf("note shows in git status: %s", out)
	}
}

func TestRoleInstructions(t *testing.T) {
	child := RoleInstructions("worker", "lead-a")
	lead := RoleInstructions("lead-a", "")
	if !strings.Contains(child, `"lead-a"`) || !strings.Contains(child, "fleet_send") {
		t.Fatal(child)
	}
	if !strings.Contains(lead, `child of lead-a`) || strings.Contains(lead, "—") || strings.Contains(child+lead, "\n") {
		t.Fatal(lead)
	}
}
