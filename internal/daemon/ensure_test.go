package daemon

import (
	"testing"
)

func TestStopIsRemembered(t *testing.T) {
	t.Setenv("FLEETDECK_HOME", t.TempDir())
	if StoppedOnPurpose() {
		t.Fatal("fresh setup marked as stopped")
	}
	if _, err := Stop(); err != nil {
		t.Fatal(err)
	}
	if !StoppedOnPurpose() {
		t.Fatal("a deliberate stop was not remembered, so the app would start it again")
	}
	Ensure("/nonexistent/fleetdeck") // must not start anything
	if _, ok := Running(); ok {
		t.Fatal("Ensure started a daemon you stopped")
	}
}
