package cli

import (
	"errors"
	"strings"
	"testing"
)

func TestPlainGitError(t *testing.T) {
	cases := map[string]string{
		"fatal: could not read Username for 'https://github.com': terminal prompts disabled": "isn't signed in",
		"remote: Repository not found.": "doesn't exist for the account",
	}
	for raw, want := range cases {
		got := plainGitError("me/hub", errors.New(raw)).Error()
		if !strings.Contains(got, want) || !strings.Contains(got, "me/hub") {
			t.Errorf("%q -> %q", raw, got)
		}
	}
}
