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

func TestParsePicks(t *testing.T) {
	cases := map[string][]int{"1 3": {0, 2}, "2,1,2": {1, 0}, "all": {0, 1, 2}, "none": nil}
	for in, want := range cases {
		got, err := parsePicks(in, 3)
		if err != nil || len(got) != len(want) {
			t.Fatalf("%q: %v %v", in, got, err)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%q: %v", in, got)
			}
		}
	}
	for _, bad := range []string{"4", "0", "x", "1.5"} {
		if _, err := parsePicks(bad, 3); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestGitHubOwner(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/0aub/fleetdeck.git": "0aub", "git@github.com:0aub/x.git": "0aub",
		"https://gitlab.com/a/b": "", "": "",
	} {
		if got := githubOwner(url); got != want {
			t.Errorf("%q: %q", url, got)
		}
	}
	if !genericHostname("DESKTOP-4F2K9") || genericHostname("desk") {
		t.Error("genericHostname")
	}
}
