package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/actions"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/note"
)

func TestMultiEngineWorkersAutoForwardToClaudeLead(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell script fake")
	}
	root := t.TempDir()
	fdHome := filepath.Join(root, "fd")
	claudeDir := filepath.Join(root, "claude-data")
	t.Setenv("FLEETDECK_HOME", fdHome)
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)

	repo := filepath.Join(root, "shop")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)

	// Fake Claude relay binary that records forwarded messages delivered to shop-lead.
	relayLog := filepath.Join(root, "lead-inbox.txt")
	claudeBin := filepath.Join(root, "claude")
	claudeScript := "#!/bin/sh\ncat >> " + relayLog + "\necho '' >> " + relayLog + "\necho SENT\n"
	if err := os.WriteFile(claudeBin, []byte(claudeScript), 0o755); err != nil {
		t.Fatal(err)
	}

	// Fake Codex and Antigravity binaries.
	codexID := "0199a213-81c0-7800-8aa1-bbab2a035a53"
	codexBin := filepath.Join(root, "codex")
	codexScript := "#!/bin/sh\ncat >/dev/null\n" +
		"printf 'doing: payment endpoint ready\\nstuck: nothing\\nneeds: nothing\\n' > " + filepath.Join(repo, ".fleetdeck", "notes", "shop-api.md") + "\n" +
		"echo '{\"type\":\"thread.started\",\"thread_id\":\"" + codexID + "\"}'\n" +
		"echo '{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"Implemented POST /checkout and unit tests pass.\"}}'\n"
	if err := os.WriteFile(codexBin, []byte(codexScript), 0o755); err != nil {
		t.Fatal(err)
	}

	agyID := "0c1819b8-d762-446f-92f8-cbbd176f19de"
	agyBin := filepath.Join(root, "agy")
	agyScript := "#!/bin/sh\n" +
		"printf 'doing: built checkout UI\\nstuck: nothing\\nneeds: confirm Apple Pay button placement\\n' > " + filepath.Join(repo, ".fleetdeck", "notes", "shop-ui.md") + "\n" +
		"echo '{\"conversation_id\":\"" + agyID + "\",\"status\":\"SUCCESS\",\"response\":\"Checkout form is ready. Should Apple Pay go above the card form?\"}'\n"
	if err := os.WriteFile(agyBin, []byte(agyScript), 0o755); err != nil {
		t.Fatal(err)
	}

	// Set up running Claude lead session (`shop-lead`) so delivery goes straight to it.
	leadID := "11111111-1111-1111-1111-111111111111"
	leadTranscript := filepath.Join(claudeDir, "projects", "p", leadID+".jsonl")
	os.MkdirAll(filepath.Dir(leadTranscript), 0o755)
	os.WriteFile(leadTranscript, []byte(`{"type":"user","cwd":"`+filepath.ToSlash(repo)+`","message":{"role":"user","content":"coordinate shop"}}`+"\n"), 0o644)
	os.MkdirAll(filepath.Join(claudeDir, "sessions"), 0o755)
	os.WriteFile(filepath.Join(claudeDir, "sessions", "lead.json"),
		[]byte(`{"pid":`+itoaTest(os.Getpid())+`,"sessionId":"`+leadID+`"}`), 0o644)

	cfg := config.Default()
	cfg.Machine = "desk"
	cfg.ClaudeBin = claudeBin
	cfg.CodexBin = codexBin
	cfg.AgyBin = agyBin
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	note.Prepare(repo)
	reg := &fleet.Registry{}
	_ = reg.Add(fleet.Managed{Name: "shop-lead", ID: leadID, Cwd: repo, Added: time.Now()})
	_ = reg.Add(fleet.Managed{Name: "shop-api", ID: "init-codex", Cwd: repo, Parent: "shop-lead", Engine: "codex", Sandbox: "safe", Started: true, Added: time.Now()})
	_ = reg.Add(fleet.Managed{Name: "shop-ui", ID: "init-agy", Cwd: repo, Parent: "shop-lead", Engine: "agy", Sandbox: "safe", Started: true, Added: time.Now()})
	if err := reg.Save(); err != nil {
		t.Fatal(err)
	}

	// Queue briefs for both workers and drain them through cmdRunTurn.
	_ = engines.EnqueueTurn("", "shop-api", engines.TurnItem{From: "fleetdeck@desk", By: "shop-lead", Text: "Build POST /checkout", Wrapped: "Build POST /checkout", ReportTo: "shop-lead"})
	if err := cmdRunTurn([]string{"shop-api"}); err != nil {
		t.Fatal(err)
	}
	_ = engines.EnqueueTurn("", "shop-ui", engines.TurnItem{From: "fleetdeck@desk", By: "shop-lead", Text: "Build checkout UI", Wrapped: "Build checkout UI", ReportTo: "shop-lead"})
	if err := cmdRunTurn([]string{"shop-ui"}); err != nil {
		t.Fatal(err)
	}

	// Verify conversation IDs were updated on disk.
	regAfter, err := fleet.LoadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := regAfter.ByName("shop-api"); !ok || m.ID != codexID {
		t.Fatalf("codex ID not updated: %+v", m)
	}
	if m, ok := regAfter.ByName("shop-ui"); !ok || m.ID != agyID {
		t.Fatalf("agy ID not updated: %+v", m)
	}

	// Verify both worker reports + status notes were forwarded to shop-lead.
	forwarded, _ := os.ReadFile(relayLog)
	gotLog := string(forwarded)
	for _, want := range []string{
		"Report from worker shop-api (Codex)",
		"Implemented POST /checkout and unit tests pass.",
		"doing: payment endpoint ready",
		"Report from worker shop-ui (Antigravity)",
		"Should Apple Pay go above the card form?",
		"needs: confirm Apple Pay button placement",
	} {
		if !strings.Contains(gotLog, want) {
			t.Errorf("lead inbox missing %q (results=%+v):\n%s", want, actions.RecentResults(), gotLog)
		}
	}

	// Verify board state: shop-api is Idle, shop-ui (ended with '?') is Waiting.
	st, err := loadState()
	if err != nil {
		t.Fatal(err)
	}
	apiEntry, ok := fleet.Find(st.entries, "shop-api")
	if !ok || apiEntry.Engine != "codex" || apiEntry.State != fleet.Idle {
		t.Fatalf("unexpected shop-api entry: %+v", apiEntry)
	}
	uiEntry, ok := fleet.Find(st.entries, "shop-ui")
	if !ok || uiEntry.Engine != "agy" || uiEntry.State != fleet.Waiting {
		t.Fatalf("unexpected shop-ui entry: %+v", uiEntry)
	}

	// Verify cmdNew creates an Antigravity read-only reviewer cleanly and cmdServe exports OpenAPI.
	if err := cmdNew([]string{"shop-audit", repo, "--engine", "agy", "--sandbox", "read-only", "--under", "shop-lead"}); err != nil {
		t.Fatalf("cmdNew agy reviewer: %v", err)
	}
	regFinal, _ := fleet.LoadRegistry()
	audit, ok := regFinal.ByName("shop-audit")
	if !ok || audit.Engine != "agy" || audit.Sandbox != "read-only" || audit.Parent != "shop-lead" || !audit.Started {
		t.Fatalf("unexpected shop-audit managed entry: %+v", audit)
	}
	cfg.Hub = "alice/fleet-hub"
	_ = cfg.Save()
	if err := cmdServe([]string{"--print-openapi"}); err != nil {
		t.Fatalf("cmdServe --print-openapi: %v", err)
	}
	if err := cmdServe([]string{"--openapi-github", "--as", "muse"}); err != nil {
		t.Fatalf("cmdServe --openapi-github: %v", err)
	}
}

func itoaTest(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
