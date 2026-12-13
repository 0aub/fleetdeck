package update

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		tag, cur string
		want     bool
	}{
		{"v0.2.0", "v0.1.9", true},
		{"v0.1.0", "v0.1.0", false},
		{"v0.1.0", "v0.2.0", false},
		{"v1.0.0", "dev", true},
		{"v1.0.0-rc.1", "v0.9.0", true},
		{"garbage", "v0.1.0", false},
	}
	for _, c := range cases {
		if got := Newer(c.tag, c.cur); got != c.want {
			t.Errorf("Newer(%s, %s) = %v", c.tag, c.cur, got)
		}
	}
}

func TestTo(t *testing.T) {
	t.Setenv("PATH", "") // no gh fallback
	asset := Asset(runtime.GOOS, runtime.GOARCH)
	body := []byte("new fleetdeck")
	sum := sha256.Sum256(body)
	sums := hex.EncodeToString(sum[:]) + "  " + asset + "\n"
	tamper := false
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + Repo + "/releases/latest":
			json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v9.0.0",
				"assets": []map[string]string{
					{"name": asset, "browser_download_url": srv.URL + "/dl/" + asset},
					{"name": "checksums.txt", "browser_download_url": srv.URL + "/dl/checksums.txt"},
				},
			})
		case "/dl/" + asset:
			if tamper {
				w.Write([]byte("evil"))
				return
			}
			w.Write(body)
		case "/dl/checksums.txt":
			w.Write([]byte(sums))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	API = srv.URL

	exe := filepath.Join(t.TempDir(), "fleetdeck")
	os.WriteFile(exe, []byte("old"), 0o755)

	tamper = true
	if _, err := To(exe, "v1.0.0"); err == nil {
		t.Fatal("tampered download accepted")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Fatal("program replaced after a failed check")
	}
	tamper = false
	if _, err := To(exe, "v9.0.0"); !errors.Is(err, ErrUpToDate) {
		t.Fatalf("want up to date, got %v", err)
	}
	tag, err := To(exe, "v1.0.0")
	if err != nil || tag != "v9.0.0" {
		t.Fatalf("To: %s %v", tag, err)
	}
	if b, _ := os.ReadFile(exe); string(b) != string(body) {
		t.Fatal("program not replaced")
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(exe), ".fleetdeck-update-*"))
	if len(left) != 0 {
		t.Fatal("temporary folder left behind")
	}
}
