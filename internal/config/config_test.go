package config

import "testing"

func TestLoadSaveRoundTrip(t *testing.T) {
	t.Setenv("FLEETDECK_HOME", t.TempDir())
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Sharing != ShareFull || c.RecentDays != DefaultRecentDays || c.Machine == "" {
		t.Fatalf("bad defaults: %+v", c)
	}
	c.Hub = "you/fleet-hub"
	c.Sharing = ShareStatus
	c.ProjectColors["web"] = "#3B82F6"
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Hub != "you/fleet-hub" || got.Sharing != ShareStatus || got.ProjectColors["web"] != "#3B82F6" {
		t.Fatalf("round trip lost data: %+v", got)
	}
}

func TestUnknownSharingFallsBackToFull(t *testing.T) {
	t.Setenv("FLEETDECK_HOME", t.TempDir())
	c := Default()
	c.Sharing = "everything"
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	got, _ := Load()
	if got.Sharing != ShareFull {
		t.Fatalf("want full, got %q", got.Sharing)
	}
}
