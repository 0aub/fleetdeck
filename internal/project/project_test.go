package project

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func mkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestProjectRules(t *testing.T) {
	root := t.TempDir()
	eco := filepath.Join(root, "eco")
	app := filepath.Join(eco, "app")
	lib := filepath.Join(eco, "lib")
	mkdir(t, filepath.Join(app, ".git"))
	mkdir(t, filepath.Join(app, "src"))
	mkdir(t, filepath.Join(lib, ".git"))

	// a worktree of app, elsewhere
	wt := filepath.Join(root, "wt", "feature")
	mkdir(t, wt)
	os.WriteFile(filepath.Join(wt, ".git"), []byte("gitdir: "+filepath.Join(app, ".git", "worktrees", "feature")+"\n"), 0o644)

	r := NewResolver()
	if got := r.Of(filepath.Join(app, "src")); got != "app" {
		t.Errorf("inside repo: got %q", got)
	}
	if got := r.Of(eco); got != "eco" {
		t.Errorf("folder above repos: got %q", got)
	}
	if got := r.Of(wt); got != "app" {
		t.Errorf("worktree: got %q", got)
	}

	os.WriteFile(filepath.Join(eco, OverrideFile), []byte("# label\nproject: my-app\n"), 0o644)
	r = NewResolver()
	if got := r.Of(filepath.Join(app, "src")); got != "my-app" {
		t.Errorf("override from parent: got %q", got)
	}

	touched := []string{filepath.Join(app, "src", "a.go"), filepath.Join(lib, "b.go"), "/nowhere/c.txt"}
	if got := r.Touches("eco", touched); !reflect.DeepEqual(got, []string{"app", "lib"}) {
		t.Errorf("touches: got %v", got)
	}
}
