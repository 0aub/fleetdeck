package fleet

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/note"
)

func TestRenameMovesChildren(t *testing.T) {
	r := &Registry{}
	for _, m := range []Managed{{Name: "app-lead", ID: "1"}, {Name: "web", ID: "2", Parent: "app-lead"}, {Name: "other", ID: "3"}} {
		if err := r.Add(m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := r.Rename("app-lead", "other"); err == nil {
		t.Fatal("renamed onto a name that is taken")
	}
	if _, err := r.Rename("app-lead", "Bad Name"); err == nil {
		t.Fatal("accepted an invalid name")
	}
	m, err := r.Rename("app-lead", "site-lead")
	if err != nil {
		t.Fatal(err)
	}
	if m.Name != "site-lead" || m.PrevName != "app-lead" {
		t.Fatalf("got %+v", m)
	}
	if w, _ := r.ByName("web"); w.Parent != "site-lead" {
		t.Fatalf("child still points at %q", w.Parent)
	}
}

func TestReadNoteKeepsTheNewest(t *testing.T) {
	dir := t.TempDir()
	write := func(name, doing string, at time.Time) {
		p := note.Path(dir, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("doing: "+doing+"\nstuck: nothing\nneeds: nothing\n"), 0o644)
		os.Chtimes(p, at, at)
	}
	now := time.Now()
	write("new-name", "moved note", now.Add(-time.Hour))
	write("old-name", "still running under the old name", now)
	n, ok := readNote(dir, "new-name", "old-name")
	if !ok || n.Doing != "still running under the old name" {
		t.Fatalf("got %+v", n)
	}
	write("new-name", "after restart", now.Add(time.Minute))
	if n, _ := readNote(dir, "new-name", "old-name"); n.Doing != "after restart" {
		t.Fatalf("got %+v", n)
	}
}
