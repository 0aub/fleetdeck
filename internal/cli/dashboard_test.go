package cli

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashboardGuard(t *testing.T) {
	t.Setenv("FLEETDECK_HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	h := dashboardHandler("127.0.0.1:4747", "secret")
	do := func(method, path, host, tok string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(`{"session":"x","action":"nope"}`))
		r.Host = host
		if tok != "" {
			r.Header.Set("X-Fleetdeck-Token", tok)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do("GET", "/", "127.0.0.1:4747", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "fleetdeck") {
		t.Fatalf("page: %d", w.Code)
	}
	if w := do("GET", "/", "evil.example:4747", ""); w.Code != 403 {
		t.Fatalf("foreign host allowed: %d", w.Code)
	}
	if w := do("GET", "/api/board", "127.0.0.1:4747", ""); w.Code != 403 {
		t.Fatalf("API without token allowed: %d", w.Code)
	}
	if w := do("GET", "/api/board", "localhost:4747", "wrong"); w.Code != 403 {
		t.Fatalf("API with a wrong token allowed: %d", w.Code)
	}
	if w := do("GET", "/api/board", "127.0.0.1:4747", "secret"); w.Code != 200 || !strings.Contains(w.Body.String(), `"sessions"`) {
		t.Fatalf("board: %d %s", w.Code, w.Body)
	}
	if w := do("GET", "/api/act", "127.0.0.1:4747", "secret"); w.Code != 405 {
		t.Fatalf("GET act: %d", w.Code)
	}
	if w := do("POST", "/api/act", "127.0.0.1:4747", "secret"); !strings.Contains(w.Body.String(), "unknown action") {
		t.Fatalf("act: %s", w.Body)
	}
}
