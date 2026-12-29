package hub

import (
	"testing"

	"github.com/0aub/fleetdeck/internal/fleet"
)

func TestScopes(t *testing.T) {
	c := Controllers{Controllers: map[string]Controller{
		"duet":      {Scope: []string{"*"}},
		"architect": {Scope: []string{"web-*", "!web-pc-animate"}},
		"animate":   {Scope: []string{"project:web-animate"}},
	}}
	research := fleet.Entry{Name: "web-research", Project: "web"}
	animate := fleet.Entry{Name: "web-pc-animate", Project: "web-animate"}
	grc := fleet.Entry{Name: "grc-api", Project: "ops-grc"}
	cases := []struct {
		who  string
		e    fleet.Entry
		want bool
	}{
		{"duet", grc, true},
		{"architect", research, true},
		{"architect", animate, false},
		{"architect", grc, false},
		{"animate", animate, true},
		{"animate", research, false},
		{"stranger", research, false},
		{"fleetdeck@desk", grc, true},
	}
	for _, c2 := range cases {
		if got := c.Allows(c2.who, c2.e); got != c2.want {
			t.Errorf("%s -> %s: got %v want %v", c2.who, c2.e.Name, got, c2.want)
		}
	}
}

func TestControllerChecks(t *testing.T) {
	if CheckControllerName("duet") != nil || CheckControllerName("Duet Bot") == nil || CheckControllerName("fleetdeck-x") == nil {
		t.Error("controller name rules wrong")
	}
	if CheckScope("web-*") != nil || CheckScope("!project:x") != nil || CheckScope("engine:codex") != nil || CheckScope("!engine:agy") != nil || CheckScope("[") == nil || CheckScope("!") == nil {
		t.Error("scope rules wrong")
	}
	ec := Controllers{Controllers: map[string]Controller{"codex-only": {Scope: []string{"engine:codex"}}}}
	if !ec.Allows("codex-only", fleet.Entry{Name: "w1", Engine: "codex"}) || ec.Allows("codex-only", fleet.Entry{Name: "l1"}) {
		t.Error("engine scope matching failed")
	}
}
