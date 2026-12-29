package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/deliver"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/launch"
	"github.com/0aub/fleetdeck/internal/mcp"
	"github.com/0aub/fleetdeck/internal/note"
)

type fakeRun struct {
	delivered []string
	restarted []string
	stopped   []string
}

func (f *fakeRun) Deliver(t deliver.Target, text string) error {
	f.delivered = append(f.delivered, t.Name+"|"+t.Engine+"|"+text)
	return nil
}
func (f *fakeRun) Start(s launch.Session, p string) error { return nil }
func (f *fakeRun) Restart(s launch.Session, p string) error {
	f.restarted = append(f.restarted, s.Name)
	return nil
}
func (f *fakeRun) Stop(s launch.Session) error { f.stopped = append(f.stopped, s.Name); return nil }

func TestGatewayRESTAndStreamableMCP(t *testing.T) {
	root := t.TempDir()
	t.Setenv("FLEETDECK_HOME", filepath.Join(root, "fd"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "claude"))

	repo := filepath.Join(root, "shop")
	os.MkdirAll(repo, 0o755)
	note.EnsureInitial(repo, "shop-codex", "implementing checkout handler")

	cfg := config.Default()
	cfg.Machine = "desk"
	cfg.Hub = "alice/fleet-hub"
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	reg := &fleet.Registry{}
	if err := reg.Add(fleet.Managed{
		Name:    "shop-codex",
		ID:      "0199a213-81c0-7800-8aa1-bbab2a035a53",
		Cwd:     repo,
		Engine:  "codex",
		Sandbox: "safe",
		Started: true,
	}); err != nil {
		t.Fatal(err)
	}
	if err := reg.Save(); err != nil {
		t.Fatal(err)
	}

	tok, err := EnsureToken()
	if err != nil || !strings.HasPrefix(tok, "fd_") {
		t.Fatalf("EnsureToken: %q %v", tok, err)
	}

	mcpSrv := &mcp.Server{
		Name: "fleetdeck", Version: "v-test",
		Tools: []mcp.Tool{{
			Name: "fleet_ping", Description: "ping", InputSchema: mcp.Schema(nil),
			Run: func(map[string]any) (string, error) { return "pong", nil },
		}},
	}
	runner := &fakeRun{}
	h := Handler(Options{
		Token:   tok,
		Version: "v-test",
		MCP:     mcpSrv,
		Runner:  runner,
	})

	// 1. OpenAPI specs are publicly readable for connector setup.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"operationId": "sendSessionMessage"`) {
		t.Fatalf("openapi.json failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi-github.json", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "alice/fleet-hub") {
		t.Fatalf("openapi-github.json failed: %d %s", rec.Code, rec.Body.String())
	}

	// 2. Protected endpoints reject unauthenticated calls.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/board", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("want 401 without token, got %d", rec.Code)
	}

	// 3. Authenticated board lists our Codex worker with its note and engine.
	req := httptest.NewRequest(http.MethodGet, "/api/v1/board", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"engine": "codex"`) {
		t.Fatalf("board: %d %s", rec.Code, rec.Body.String())
	}

	// 4. Send a brief from Meta Muse via REST POST /api/v1/sessions/shop-codex/send.
	body := bytes.NewBufferString(`{"message":"Add unit tests for checkout","from":"Meta Muse"}`)
	req = httptest.NewRequest(http.MethodPost, "/api/v1/sessions/shop-codex/send", body)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(runner.delivered) != 1 {
		t.Fatalf("send failed: %d %s (delivered=%v)", rec.Code, rec.Body.String(), runner.delivered)
	}
	if !strings.Contains(runner.delivered[0], "shop-codex|codex|Message from Meta Muse") {
		t.Fatalf("unexpected delivery payload: %s", runner.delivered[0])
	}

	// 5. Streamable HTTP MCP POST /mcp works with Bearer auth.
	mcpReq := httptest.NewRequest(http.MethodPost, "/mcp",
		bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"fleet_ping"}}`))
	mcpReq.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, mcpReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("HTTP MCP failed: %d %s", rec.Code, rec.Body.String())
	}
	var rpcResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &rpcResp); err != nil || rpcResp["result"] == nil {
		t.Fatalf("invalid MCP JSON-RPC response: %v %s", err, rec.Body.String())
	}
}
