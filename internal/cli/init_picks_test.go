package cli

import "testing"

func TestParsePicksTakesTheHintAsTyped(t *testing.T) {
	for _, in := range []string{"[1 2]", "1 2", "1,2", " [1, 2] "} {
		got, err := parsePicks(in, 3)
		if err != nil || len(got) != 2 || got[0] != 0 || got[1] != 1 {
			t.Errorf("parsePicks(%q) = %v, %v", in, got, err)
		}
	}
}
