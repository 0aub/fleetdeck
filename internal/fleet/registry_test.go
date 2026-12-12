package fleet

import "testing"

func TestRegistry(t *testing.T) {
	t.Setenv("FLEETDECK_HOME", t.TempDir())
	r, err := LoadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Add(Managed{Name: "api", ID: "id-1", Cwd: "/x"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(Managed{Name: "api", ID: "id-2"}); err == nil {
		t.Error("duplicate name accepted")
	}
	if err := r.Add(Managed{Name: "other", ID: "id-1"}); err == nil {
		t.Error("same session adopted twice")
	}
	if err := r.Add(Managed{Name: "Bad Name", ID: "id-3"}); err == nil {
		t.Error("invalid name accepted")
	}
	if err := r.Save(); err != nil {
		t.Fatal(err)
	}
	r2, _ := LoadRegistry()
	if _, ok := r2.ByName("api"); !ok {
		t.Fatal("saved session not loaded")
	}
	if _, err := r2.Remove("api"); err != nil {
		t.Fatal(err)
	}
	if len(r2.Sessions) != 0 {
		t.Fatal("remove failed")
	}
}

func TestSuggestName(t *testing.T) {
	r := &Registry{}
	if got := r.SuggestName("Fix the login bug!", "app"); got != "fix-the-login-bug" {
		t.Errorf("got %q", got)
	}
	r.Add(Managed{Name: "app", ID: "1"})
	if got := r.SuggestName("", "app"); got != "app-2" {
		t.Errorf("got %q", got)
	}
}
