package cli

import (
	"testing"

	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/note"
)

func TestMapRows(t *testing.T) {
	rows := mapRows([]fleet.Entry{
		{Name: "web", Managed: true, Parent: "lead", Project: "app", Color: "#3B82F6"},
		{Name: "lead", Managed: true, Project: "app", Color: "#3B82F6"},
		{Name: "api", Managed: true, Parent: "lead", Project: "app", Machine: "laptop"},
		{Name: "loose", State: fleet.Idle, Project: "misc"},
		{Name: "old", State: fleet.Stopped, Project: "misc"},
		{Name: "hidden", Managed: true, Archived: true, Project: "app"},
	}, false)
	var got []string
	for _, r := range rows {
		if r.header != "" {
			got = append(got, "#"+r.header)
		} else if r.child {
			got = append(got, "-"+r.entry.Name)
		} else {
			got = append(got, r.entry.Name)
		}
	}
	want := []string{"#app", "lead", "-api", "-web", "#NOT IN THE MAP", "loose"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestMapDetail(t *testing.T) {
	e := fleet.Entry{Note: &note.Note{Doing: "tests", Stuck: "nothing", Needs: "a yes on the merge"}}
	if d, needs := mapDetail(e); d != "needs you: a yes on the merge" || !needs {
		t.Fatalf("%q %v", d, needs)
	}
	e.Note.Needs, e.Note.Stale = "Nothing.", true
	if d, needs := mapDetail(e); d != "tests (stale)" || needs {
		t.Fatalf("%q %v", d, needs)
	}
}
