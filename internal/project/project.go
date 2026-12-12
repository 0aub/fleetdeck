// Package project works out which project a session belongs to, from the
// folder it was started in:
//
//  1. a ".fleetdeck" file in that folder or a parent, with "project: NAME",
//     always wins;
//  2. otherwise the git repository the folder is in (for a worktree, the
//     main repository);
//  3. otherwise the folder's own name, which covers sessions started in a
//     folder that holds several repositories.
//
// It also turns the files a session touched into the list of repositories
// it worked in.
package project

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// OverrideFile is the name of the file that pins a folder to a project.
const OverrideFile = ".fleetdeck"

// Resolver finds projects and caches what it learns about folders.
type Resolver struct {
	repoOf map[string]string // folder -> repository root ("" when none)
}

// NewResolver returns an empty resolver.
func NewResolver() *Resolver { return &Resolver{repoOf: map[string]string{}} }

// Of returns the project name for a session started in cwd.
func (r *Resolver) Of(cwd string) string {
	cwd = filepath.Clean(cwd)
	if name := overrideFor(cwd); name != "" {
		return name
	}
	if root := r.RepoRoot(cwd); root != "" {
		return filepath.Base(root)
	}
	return filepath.Base(cwd)
}

// Touches lists the repositories, other than the session's own project,
// that the touched files belong to.
func (r *Resolver) Touches(project string, files []string) []string {
	seen := map[string]bool{}
	for _, f := range files {
		root := r.RepoRoot(filepath.Dir(f))
		if root == "" {
			continue
		}
		name := filepath.Base(root)
		if name != project {
			seen[name] = true
		}
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// RepoRoot returns the root of the git repository holding dir, or "" when
// dir is not inside one. For a worktree it returns the main repository.
func (r *Resolver) RepoRoot(dir string) string {
	dir = filepath.Clean(dir)
	if v, ok := r.repoOf[dir]; ok {
		return v
	}
	root := findRepo(dir)
	r.repoOf[dir] = root
	return root
}

func findRepo(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		gitPath := filepath.Join(d, ".git")
		if st, err := os.Stat(gitPath); err == nil {
			if st.IsDir() {
				return d
			}
			if main := mainRepoOfWorktree(gitPath); main != "" {
				return main
			}
			return d
		}
		if parent := filepath.Dir(d); parent == d {
			return ""
		}
	}
}

// mainRepoOfWorktree reads a worktree's ".git" file ("gitdir: /repo/.git/worktrees/x")
// and returns /repo.
func mainRepoOfWorktree(gitFile string) string {
	b, err := os.ReadFile(gitFile)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(b))
	if !strings.HasPrefix(line, "gitdir:") {
		return ""
	}
	gitdir := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if !filepath.IsAbs(gitdir) {
		gitdir = filepath.Join(filepath.Dir(gitFile), gitdir)
	}
	gitdir = filepath.Clean(gitdir)
	sep := string(filepath.Separator) + ".git" + string(filepath.Separator) + "worktrees" + string(filepath.Separator)
	if i := strings.Index(gitdir, sep); i > 0 {
		return gitdir[:i]
	}
	return ""
}

// overrideFor looks for a .fleetdeck file in dir or its parents and returns
// its "project:" value.
func overrideFor(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if name := readOverride(filepath.Join(d, OverrideFile)); name != "" {
			return name
		}
		if parent := filepath.Dir(d); parent == d {
			return ""
		}
	}
}

func readOverride(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if ok && strings.TrimSpace(k) == "project" {
			return strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return ""
}
