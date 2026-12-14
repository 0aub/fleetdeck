package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/hub"
	"github.com/0aub/fleetdeck/internal/syncer"
)

func TestMCPScopesAndRemoteRequests(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	t.Setenv("FLEETDECK_HOME", filepath.Join(root, "fd"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "claude"))
	remote := filepath.Join(root, "hub.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", "--initial-branch=main", remote).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	cfg := config.Default()
	cfg.Machine, cfg.Hub = "desk", remote
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	h := hub.New(remote, config.Dir())
	if err := h.Ensure(hub.Starter()); err != nil {
		t.Fatal(err)
	}
	h.Commit("controllers", func(dir string) error {
		return hub.Controllers{Controllers: map[string]hub.Controller{"architect": {Scope: []string{"api*"}}}}.Save(dir)
	})
	now := time.Now().UTC()
	cache := syncer.Cache{Fetched: now, Remotes: []hub.Remote{{
		Machine: hub.Machine{Name: "laptop", Updated: now},
		Sessions: []fleet.Entry{
			{Name: "api-x", ID: "a", Managed: true, Machine: "laptop", Project: "api", State: fleet.Waiting, LastReply: "Ship it?", LastActivity: now},
			{Name: "web", ID: "w", Managed: true, Machine: "laptop", Project: "web", State: fleet.Idle, LastActivity: now},
		},
	}}}
	b, _ := json.Marshal(cache)
	os.WriteFile(syncer.CachePath(), b, 0o644)

	arch := &mcpTools{from: "architect", as: "architect"}
	board, err := arch.board(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(board, "api-x") || strings.Contains(board, "web") {
		t.Fatalf("architect should see api-x only:\n%s", board)
	}
	if _, err := arch.act(map[string]any{"session": "web"}, hub.ActNudge, ""); err == nil {
		t.Fatal("architect reached web")
	}
	out, err := arch.act(map[string]any{"session": "api-x"}, hub.ActMessage, "yes, ship it")
	if err != nil || !strings.Contains(out, "through the hub") {
		t.Fatalf("act: %q %v", out, err)
	}
	h.Pull()
	reqs, _ := hub.ListRequests(h.Dir)
	if len(reqs) != 1 || reqs[0].From != "architect" || reqs[0].Session != "api-x" || reqs[0].Text != "yes, ship it" {
		t.Fatalf("queued request: %+v", reqs)
	}

	if _, err := (&mcpTools{from: "ghost", as: "ghost"}).board(nil); err == nil {
		t.Fatal("unknown controller allowed")
	}
	me := &mcpTools{from: "fleetdeck@desk"}
	if board, _ := me.board(nil); !strings.Contains(board, "web") {
		t.Fatal("without --as every session is visible")
	}
}

func TestMCPSenderLabel(t *testing.T) {
	tl := &mcpTools{from: "fleetdeck@desk", client: func() string { return "claude-ai" }}
	if got := tl.by(map[string]any{"from": "animate architect"}); got != "animate architect" {
		t.Fatalf("got %q", got)
	}
	if got := tl.by(map[string]any{}); got != "Claude desktop" {
		t.Fatalf("got %q", got)
	}
	r := hub.Result{From: "reviewer", By: "web architect (Claude desktop)"}
	if r.Sender() != "web architect (Claude desktop) as reviewer" {
		t.Fatalf("sender %q", r.Sender())
	}
	if (hub.Result{From: "fleetdeck@desk", By: "Claude Code"}).Sender() != "Claude Code" {
		t.Fatal("own machine")
	}
	req := hub.RequestContentBy("duet", "phone assistant", hub.ActNudge, "")
	if !strings.Contains(req, "by: phone assistant\n") {
		t.Fatalf("request: %q", req)
	}
}

func TestAppName(t *testing.T) {
	for in, want := range map[string]string{"local-agent-mode-fleetdeck": "Claude desktop", "claude-ai": "Claude desktop", "claude-code": "Claude Code", "other": "other"} {
		if got := appName(in); got != want {
			t.Errorf("%s: %q", in, got)
		}
	}
}
