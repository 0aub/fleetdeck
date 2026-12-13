package cli

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/0aub/fleetdeck/internal/actions"
	"github.com/0aub/fleetdeck/internal/daemon"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/hub"
	"github.com/0aub/fleetdeck/internal/syncer"
)

//go:embed dashboard.html
var dashboardHTML []byte

// boardData is what the dashboard page reads every few seconds.
type boardData struct {
	Machine  string        `json:"machine"`
	Version  string        `json:"version"`
	Hub      string        `json:"hub"`
	Daemon   bool          `json:"daemon"`
	Now      time.Time     `json:"now"`
	Fetched  time.Time     `json:"fetched"`
	Machines []hub.Machine `json:"machines"`
	Sessions []fleet.Entry `json:"sessions"`
	Requests []hub.Result  `json:"requests"`
}

func collectBoard() (boardData, error) {
	st, err := loadState()
	if err != nil {
		return boardData{}, err
	}
	d := boardData{Machine: st.cfg.Machine, Version: Version, Hub: st.cfg.Hub, Now: st.now, Sessions: st.entries}
	_, d.Daemon = daemon.Running()
	if st.cfg.Hub != "" {
		cache := syncer.LoadCache()
		d.Fetched = cache.Fetched
		d.Sessions = syncer.Merge(st.entries, st.cfg.Machine, cache)
		for _, r := range cache.Remotes {
			d.Machines = append(d.Machines, r.Machine)
		}
	}
	d.Requests = actions.RecentResults()
	if len(d.Requests) > 20 {
		d.Requests = d.Requests[len(d.Requests)-20:]
	}
	return d, nil
}

// cmdDashboard serves the board as a web page on this machine only.
func cmdDashboard(args []string) error {
	_, opts, err := flags(args, "no-open")
	if err != nil {
		return err
	}
	addr := "127.0.0.1:4747"
	if p := opts["port"]; p != "" {
		addr = "127.0.0.1:" + p
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("can't listen on %s (is a dashboard already running?): %v", addr, err)
	}
	token := newToken()
	url := "http://" + addr + "/#" + token
	fmt.Println("  dashboard: " + url)
	fmt.Println("  only this machine can open it · Ctrl+C to stop")
	if opts["no-open"] == "" {
		openBrowser(url)
	}
	return http.Serve(ln, dashboardHandler(addr, token))
}

// dashboardHandler serves the page and its API. The API needs the token
// from the page's address, and requests must name this address as their
// host, so other web pages open in the browser can't use it.
func dashboardHandler(addr, token string) http.Handler {
	var mu sync.Mutex // one action at a time
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src data:; style-src 'unsafe-inline'; script-src 'unsafe-inline'")
		w.Write(dashboardHTML)
	})
	mux.HandleFunc("/api/board", func(w http.ResponseWriter, r *http.Request) {
		d, err := collectBoard()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, d)
	})
	mux.HandleFunc("/api/act", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		var req struct{ Session, Action, Text string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		err := dashboardAct(req.Session, req.Action, req.Text)
		if err != nil {
			writeJSON(w, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, map[string]string{"ok": req.Action})
	})
	return guard(addr, token, mux)
}

func guard(addr, token string, next http.Handler) http.Handler {
	_, port, _ := net.SplitHostPort(addr)
	hosts := map[string]bool{"127.0.0.1:" + port: true, "localhost:" + port: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hosts[r.Host] {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/api/") &&
			subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Fleetdeck-Token")), []byte(token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func dashboardAct(session, action, text string) error {
	switch action {
	case "message":
		if strings.TrimSpace(text) == "" {
			return fmt.Errorf("the message is empty")
		}
		return sendTo(session, hub.ActMessage, text)
	case "nudge":
		return sendTo(session, hub.ActNudge, "")
	case "start":
		return cmdStart([]string{session})
	case "stop":
		return cmdStop([]string{session})
	case "restart":
		return cmdRestart([]string{session})
	}
	return fmt.Errorf("unknown action %q", action)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func newToken() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch {
	case runtime.GOOS == "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case runtime.GOOS == "darwin":
		cmd = exec.Command("open", url)
	default:
		if _, err := os.Stat("/proc/sys/fs/binfmt_misc/WSLInterop"); err == nil {
			cmd = exec.Command("cmd.exe", "/c", "start", "", strings.ReplaceAll(url, "&", "^&"))
			cmd.Dir = "/mnt/c"
		} else {
			cmd = exec.Command("xdg-open", url)
		}
	}
	cmd.Start()
}
