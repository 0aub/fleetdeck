package hub

import (
	"os"
	"path/filepath"
	"testing"
)

// newBareHub makes an empty bare repository to act as the hub.
func newBareHub(t *testing.T) string {
	t.Helper()
	if !HaveGit() {
		t.Skip("git not installed")
	}
	dir := filepath.Join(t.TempDir(), "hub.git")
	if _, err := run(t.TempDir(), "init", "--quiet", "--bare", "--initial-branch=main", dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestEnsurePublishRead(t *testing.T) {
	remote := newBareHub(t)
	h := New(remote, t.TempDir())
	if err := h.Ensure(map[string][]byte{"README.md": []byte("hub\n")}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(h.Dir, "README.md")); err != nil {
		t.Fatal("starter file not in the clone")
	}

	files := map[string][]byte{"machine.json": []byte(`{"machine":"a"}`)}
	hash, err := h.Publish("status/a", files, "status a", "", false)
	if err != nil {
		t.Fatal(err)
	}
	same, err := h.Publish("status/a", files, "status a", hash, false)
	if err != nil || same != hash {
		t.Fatalf("unchanged publish should be skipped: %v %v", same, err)
	}
	if _, err := h.Publish("status/b", map[string][]byte{"machine.json": []byte(`{"machine":"b"}`)}, "status b", "", false); err != nil {
		t.Fatal(err)
	}

	branches, err := h.Branches("status/")
	if err != nil || len(branches) != 2 {
		t.Fatalf("want 2 status branches, got %v %v", branches, err)
	}
	if err := h.FetchPrefix("status/"); err != nil {
		t.Fatal(err)
	}
	b, err := h.ReadFile("status/b", "machine.json")
	if err != nil || string(b) != `{"machine":"b"}` {
		t.Fatalf("read back: %q %v", b, err)
	}
	if _, err := h.ReadFile("status/b", "missing.json"); !os.IsNotExist(err) {
		t.Fatalf("missing file should be ErrNotExist, got %v", err)
	}
}

func TestCommitRetriesOverOtherPushes(t *testing.T) {
	remote := newBareHub(t)
	a := New(remote, t.TempDir())
	b := New(remote, t.TempDir())
	if err := a.Ensure(map[string][]byte{"README.md": []byte("x\n")}); err != nil {
		t.Fatal(err)
	}
	if err := b.Ensure(nil); err != nil {
		t.Fatal(err)
	}
	if err := a.Commit("a", func(d string) error { return os.WriteFile(filepath.Join(d, "a.txt"), []byte("a"), 0o644) }); err != nil {
		t.Fatal(err)
	}
	// b's clone is now behind; Commit must pull first and still succeed
	if err := b.Commit("b", func(d string) error { return os.WriteFile(filepath.Join(d, "b.txt"), []byte("b"), 0o644) }); err != nil {
		t.Fatal(err)
	}
	if err := a.Pull(); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(a.Dir, f)); err != nil {
			t.Fatalf("%s missing after both commits", f)
		}
	}
}
