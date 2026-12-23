package cli

import (
	"os/exec"
	"testing"
)

func TestRepoExistsWithoutGh(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	if testing.Short() {
		t.Skip("needs the network")
	}
	t.Setenv("PATH", pathWithoutGh(t))
	if !repoExists("0aub/fleetdeck") {
		t.Skip("github.com not reachable from here")
	}
	if repoExists("0aub/this-repo-does-not-exist-fleetdeck") {
		t.Fatal("a missing repo was reported as existing")
	}
}

func pathWithoutGh(t *testing.T) string {
	git, _ := exec.LookPath("git")
	dir := t.TempDir()
	if err := exec.Command("ln", "-s", git, dir+"/git").Run(); err != nil {
		t.Skip("can't build a PATH without gh")
	}
	return dir
}
