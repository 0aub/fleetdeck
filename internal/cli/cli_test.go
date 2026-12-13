package cli

import "testing"

func TestIsOwnerRepo(t *testing.T) {
	for s, want := range map[string]bool{
		"owner/fleet-hub": true, "a/b": true,
		"/tmp/hub.git": false, "a/b/c": false, "git@github.com:a/b": false, "noslash": false, "./x/y": false,
	} {
		if isOwnerRepo(s) != want {
			t.Errorf("isOwnerRepo(%q) = %v", s, !want)
		}
	}
}
