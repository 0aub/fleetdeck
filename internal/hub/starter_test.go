package hub

import "testing"

func TestMergeColorsHubWins(t *testing.T) {
	local := map[string]string{"my-app": "#111111", "grc": "#222222"}
	hubColors := map[string]string{"my-app": "#3B82F6", "other": "#333333"}
	merged, update := MergeColors(local, hubColors)
	if merged["my-app"] != "#3B82F6" {
		t.Error("the hub's color should win")
	}
	if merged["grc"] != "#222222" || merged["other"] != "#333333" {
		t.Errorf("merge lost a project: %v", merged)
	}
	if !update {
		t.Error("grc is new to the hub, so the hub needs an update")
	}
	if _, update := MergeColors(map[string]string{"my-app": "#000000"}, hubColors); update {
		t.Error("nothing new for the hub")
	}
}
