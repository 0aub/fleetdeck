package hub

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Hub is this machine's connection to the hub repository.
type Hub struct {
	Repo string // "owner/repo" on GitHub, or a full git URL or local path
	Dir  string // local clone of the main branch
}

// New returns a hub for repo, keeping its local clone under dataDir.
func New(repo, dataDir string) *Hub {
	return &Hub{Repo: repo, Dir: filepath.Join(dataDir, "hub")}
}

// URL is the address git uses for the hub.
func (h *Hub) URL() string {
	r := h.Repo
	switch {
	case strings.Contains(r, "://"), strings.HasPrefix(r, "git@"), filepath.IsAbs(r):
		return r
	default:
		return "https://github.com/" + strings.TrimSuffix(r, ".git") + ".git"
	}
}

// Ensure makes sure the local clone exists and is on main. An empty hub
// repository is set up with the starting files.
func (h *Hub) Ensure(starter map[string][]byte) error {
	if _, err := os.Stat(filepath.Join(h.Dir, ".git")); err != nil {
		if err := os.MkdirAll(filepath.Dir(h.Dir), 0o700); err != nil {
			return err
		}
		if _, err := run(filepath.Dir(h.Dir), "clone", "--quiet", h.URL(), filepath.Base(h.Dir)); err != nil {
			return fmt.Errorf("can't reach the hub %s: %w", h.Repo, err)
		}
	}
	if _, err := run(h.Dir, "fetch", "--quiet", "origin"); err != nil {
		return err
	}
	if _, err := run(h.Dir, "rev-parse", "--verify", "--quiet", "origin/main"); err == nil {
		_, err := run(h.Dir, "checkout", "--quiet", "-B", "main", "origin/main")
		return err
	}
	// empty repository: create main with the starting files
	if _, err := run(h.Dir, "checkout", "--quiet", "--orphan", "main"); err != nil {
		return err
	}
	for name, data := range starter {
		if err := writeFile(filepath.Join(h.Dir, name), data); err != nil {
			return err
		}
	}
	if _, err := run(h.Dir, "add", "-A"); err != nil {
		return err
	}
	if _, err := run(h.Dir, "commit", "--quiet", "-m", "Set up the fleetdeck hub"); err != nil {
		return err
	}
	_, err := run(h.Dir, "push", "--quiet", "-u", "origin", "main")
	return err
}

// Pull brings the local main up to date with the hub. fleetdeck's own
// changes are always pushed right away, so the local copy can be reset.
func (h *Hub) Pull() error {
	if _, err := run(h.Dir, "fetch", "--quiet", "origin", "main"); err != nil {
		return err
	}
	_, err := run(h.Dir, "reset", "--quiet", "--hard", "origin/main")
	return err
}

// Commit commits the given changes on main and pushes them, retrying a few
// times when another machine or a controller pushed in between.
func (h *Hub) Commit(message string, change func(dir string) error) error {
	var last error
	for attempt := 0; attempt < 4; attempt++ {
		if err := h.Pull(); err != nil {
			return err
		}
		if err := change(h.Dir); err != nil {
			return err
		}
		if _, err := run(h.Dir, "add", "-A"); err != nil {
			return err
		}
		if _, err := run(h.Dir, "diff", "--cached", "--quiet"); err == nil {
			return nil // nothing changed
		}
		if _, err := run(h.Dir, "commit", "--quiet", "-m", message); err != nil {
			return err
		}
		if _, err := run(h.Dir, "push", "--quiet", "origin", "main"); err == nil {
			return nil
		} else {
			last = err
		}
	}
	return fmt.Errorf("couldn't push to the hub after several tries: %w", last)
}

// Publish replaces branch with exactly these files, as a single commit with
// no history. It skips the push when the content hash matches lastHash and
// force is false, and returns the new hash.
func (h *Hub) Publish(branch string, files map[string][]byte, message, lastHash string, force bool) (string, error) {
	sum := HashFiles(files)
	if sum == lastHash && !force {
		return sum, nil
	}
	tmp, err := os.MkdirTemp("", "fleetdeck-publish-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	for name, data := range files {
		if err := writeFile(filepath.Join(tmp, name), data); err != nil {
			return "", err
		}
	}
	steps := [][]string{
		{"init", "--quiet"},
		{"checkout", "--quiet", "--orphan", branch},
		{"add", "-A"},
		{"commit", "--quiet", "-m", message},
		{"push", "--quiet", "--force", h.URL(), "HEAD:refs/heads/" + branch},
	}
	for _, s := range steps {
		if _, err := run(tmp, s...); err != nil {
			return "", err
		}
	}
	return sum, nil
}

// Branches lists the hub's branches that start with prefix.
func (h *Hub) Branches(prefix string) ([]string, error) {
	out, err := run(h.Dir, "ls-remote", "--heads", "origin", prefix+"*")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, line := range strings.Split(out, "\n") {
		if _, ref, ok := strings.Cut(line, "\t"); ok {
			names = append(names, strings.TrimPrefix(ref, "refs/heads/"))
		}
	}
	sort.Strings(names)
	return names, nil
}

// FetchPrefix downloads every branch starting with prefix, so ReadFile can
// read them.
func (h *Hub) FetchPrefix(prefix string) error {
	_, err := run(h.Dir, "fetch", "--quiet", "--prune", "origin",
		"+refs/heads/"+prefix+"*:refs/remotes/origin/"+prefix+"*")
	return err
}

// ReadFile reads a file from a fetched branch.
func (h *Hub) ReadFile(branch, path string) ([]byte, error) {
	out, err := run(h.Dir, "show", "origin/"+branch+":"+path)
	if err != nil {
		var ge *gitError
		if errors.As(err, &ge) {
			return nil, os.ErrNotExist
		}
		return nil, err
	}
	return []byte(out), nil
}

// HashFiles is a stable hash of a set of files.
func HashFiles(files map[string][]byte) string {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		h.Write([]byte(n))
		h.Write([]byte{0})
		h.Write(files[n])
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}
