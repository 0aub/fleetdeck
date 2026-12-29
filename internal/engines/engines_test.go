package engines

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
)

type configForTest = config.Config

func configDefault() config.Config { return config.Default() }

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}

func TestNormalizeAndSandbox(t *testing.T) {
	for in, want := range map[string]string{
		"": "claude", "claude": "claude", "codex": "codex", "agy": "agy", "Antigravity": "agy",
	} {
		got, err := Normalize(in)
		if err != nil || got != want {
			t.Fatalf("Normalize(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := Normalize("unknown"); err == nil {
		t.Fatal("expected error for unknown engine")
	}
	for in, want := range map[string]string{
		"": "safe", "safe": "safe", "workspace-write": "safe", "read-only": "read-only", "off": "off",
	} {
		got, err := NormalizeSandbox(in)
		if err != nil || got != want {
			t.Fatalf("NormalizeSandbox(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestReadAndDiscoverCodexSession(t *testing.T) {
	codexDir := t.TempDir()
	id := "0199a213-81c0-7800-8aa1-bbab2a035a53"
	rollout := filepath.Join(codexDir, "sessions", "2026", "12", "29", "rollout-2026-12-29T10-00-00-"+id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(rollout), 0o755); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "shop")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	body := `{"timestamp":"2026-12-29T10:00:00Z","type":"session_meta","payload":{"id":"` + id + `","cwd":"` + filepath.ToSlash(repo) + `","source":"exec"}}
{"timestamp":"2026-12-29T10:00:01Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Build the payment endpoint"}]}}
{"timestamp":"2026-12-29T10:00:02Z","type":"response_item","payload":{"type":"function_call","call_id":"c1","name":"write_file","arguments":"{\"path\":\"` + filepath.ToSlash(filepath.Join(repo, "pay.go")) + `\"}"}}
{"timestamp":"2026-12-29T10:00:03Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"ok"}}
{"timestamp":"2026-12-29T10:00:05Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Payment endpoint built and tested. Should I wire Stripe webhooks next?"}]}}
`
	if err := os.WriteFile(rollout, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	s, err := ReadCodexSession(rollout)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != id || s.FirstPrompt != "Build the payment endpoint" || s.PendingTool {
		t.Fatalf("unexpected codex session: %+v", s)
	}
	if s.LastReply != "Payment endpoint built and tested. Should I wire Stripe webhooks next?" {
		t.Fatalf("unexpected reply: %q", s.LastReply)
	}
	if len(s.Touched) != 1 {
		t.Fatalf("want 1 touched file, got %v", s.Touched)
	}

	found, err := DiscoverCodex(codexDir, time.Now().Add(-time.Hour))
	if err != nil || len(found) != 1 || found[0].ID != id {
		t.Fatalf("DiscoverCodex: %+v %v", found, err)
	}
	if got := FindCodexTranscript(codexDir, id); got != rollout {
		t.Fatalf("FindCodexTranscript = %q, want %q", got, rollout)
	}
}

func TestReadAndDiscoverAgySession(t *testing.T) {
	agyDir := t.TempDir()
	repo := filepath.Join(t.TempDir(), "my-ui")
	os.MkdirAll(filepath.Join(repo, ".git"), 0o755)
	targetFile := filepath.Join(repo, "src", "app.tsx")
	os.MkdirAll(filepath.Dir(targetFile), 0o755)

	id := "0c1819b8-d762-446f-92f8-cbbd176f19de"
	logsDir := filepath.Join(agyDir, "brain", id, ".system_generated", "logs")
	os.MkdirAll(logsDir, 0o755)

	compact := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-29T10:41:19Z","content":"<USER_REQUEST>\nRefactor the checkout UI\n</USER_REQUEST>\n<ADDITIONAL_METADATA>now</ADDITIONAL_METADATA>"}
{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T10:41:25Z","tool_calls":[{"name":"read_file","args":"{'Path': '` + filepath.ToSlash(targetFile) + `'}"}]}
{"step_index":2,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-29T10:41:26Z","content":"file contents"}
{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T10:42:00Z","content":"Refactored trunc...","truncated_fields":["content"]}
`
	full := `{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-29T10:42:00Z","content":"Refactored the checkout UI completely and verified all styles."}
`
	transcript := filepath.Join(logsDir, "transcript.jsonl")
	os.WriteFile(transcript, []byte(compact), 0o644)
	os.WriteFile(filepath.Join(logsDir, "transcript_full.jsonl"), []byte(full), 0o644)

	s, err := ReadAgySession(transcript)
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != id || s.FirstPrompt != "Refactor the checkout UI" || s.Cwd != repo {
		t.Fatalf("unexpected agy session: %+v", s)
	}
	if s.LastReply != "Refactored the checkout UI completely and verified all styles." {
		t.Fatalf("full reply not resolved from transcript_full.jsonl: %q", s.LastReply)
	}
	if s.PendingTool {
		t.Fatal("tool finished at step 2, PendingTool should be false")
	}

	found, err := DiscoverAgy(agyDir, time.Now().Add(-time.Hour))
	if err != nil || len(found) != 1 || found[0].ID != id {
		t.Fatalf("DiscoverAgy: %+v %v", found, err)
	}
}

func TestParseEngineArgs(t *testing.T) {
	id := "0199a213-81c0-7800-8aa1-bbab2a035a53"
	if ok, got := ParseCodexArgs([]string{"codex", "exec", "--json", "resume", id, "-"}); !ok || got != id {
		t.Fatalf("codex exec resume: %v %q", ok, got)
	}
	if ok, _ := ParseCodexArgs([]string{"codex", "mcp", "list"}); ok {
		t.Fatal("codex mcp should not count as a session")
	}
	if ok, got := ParseAgyArgs([]string{"/home/u/.local/bin/agy", "--conversation", id, "-p", "hi"}); !ok || got != id {
		t.Fatalf("agy --conversation: %v %q", ok, got)
	}
	if ok, _ := ParseAgyArgs([]string{"agy", "server", "run"}); ok {
		t.Fatal("agy server should not count as a session")
	}
}

func TestExecCodexAndAgyTurnsAndResume(t *testing.T) {
	if filepath.Separator == '\\' {
		t.Skip("POSIX shell script fake")
	}
	root := t.TempDir()
	t.Setenv("FLEETDECK_HOME", filepath.Join(root, "fd"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "claude"))

	work := filepath.Join(root, "shop")
	os.MkdirAll(work, 0o755)

	// Fake codex CLI that emits thread.started + agent_message and logs its args.
	codexArgsLog := filepath.Join(root, "codex.args")
	codexBin := filepath.Join(root, "codex")
	realCodexID := "0199a213-81c0-7800-8aa1-bbab2a035a53"
	codexScript := "#!/bin/sh\necho \"$*\" >> " + codexArgsLog + "\ncat >/dev/null\n" +
		"echo '{\"type\":\"thread.started\",\"thread_id\":\"" + realCodexID + "\"}'\n" +
		"echo '{\"type\":\"item.completed\",\"item\":{\"type\":\"agent_message\",\"text\":\"Codex finished the endpoint.\"}}'\n"
	if err := os.WriteFile(codexBin, []byte(codexScript), 0o755); err != nil {
		t.Fatal(err)
	}

	// Fake agy CLI that emits JSON envelope with conversation_id + response.
	agyArgsLog := filepath.Join(root, "agy.args")
	agyBin := filepath.Join(root, "agy")
	realAgyID := "0c1819b8-d762-446f-92f8-cbbd176f19de"
	agyScript := "#!/bin/sh\necho \"$*\" >> " + agyArgsLog + "\n" +
		"echo '{\"conversation_id\":\"" + realAgyID + "\",\"status\":\"SUCCESS\",\"response\":\"Antigravity finished the UI. Ship it?\"}'\n"
	if err := os.WriteFile(agyBin, []byte(agyScript), 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := defaultTestConfig(codexBin, agyBin)

	// Turn 1 + Turn 2 on Codex: turn 1 learns thread_id, turn 2 passes `resume <thread_id>`.
	specCodex := TurnSpec{Name: "shop-api", ID: "placeholder-1", Cwd: work, Engine: EngineCodex, Sandbox: SandboxSafe, Parent: "shop-lead"}
	_ = EnqueueTurn("", "shop-api", TurnItem{From: "shop-lead", Wrapped: "Build /pay", ReportTo: "shop-lead"})
	_ = EnqueueTurn("", "shop-api", TurnItem{From: "shop-lead", Wrapped: "Add validation", ReportTo: "shop-lead"})
	var codexReports []TurnReport
	if err := DrainTurns(cfg, specCodex, func(r TurnReport) { codexReports = append(codexReports, r) }); err != nil {
		t.Fatal(err)
	}
	if len(codexReports) != 2 || codexReports[0].SessionID != realCodexID || codexReports[1].Reply != "Codex finished the endpoint." {
		t.Fatalf("codex reports: %+v", codexReports)
	}
	loggedCodex, _ := os.ReadFile(codexArgsLog)
	if !containsAll(string(loggedCodex), "--sandbox workspace-write", "resume "+realCodexID) {
		t.Fatalf("expected sandbox + resume in codex invocations:\n%s", loggedCodex)
	}

	// Turn 1 + Turn 2 on Antigravity: turn 1 learns conversation_id, turn 2 passes `--conversation <id>`.
	specAgy := TurnSpec{Name: "shop-ui", ID: "placeholder-2", Cwd: work, Engine: EngineAgy, Sandbox: SandboxReadOnly, Parent: "shop-lead"}
	_ = EnqueueTurn("", "shop-ui", TurnItem{From: "shop-lead", Wrapped: "Audit styles", ReportTo: "shop-lead"})
	_ = EnqueueTurn("", "shop-ui", TurnItem{From: "shop-lead", Wrapped: "Check mobile", ReportTo: "shop-lead"})
	var agyReports []TurnReport
	if err := DrainTurns(cfg, specAgy, func(r TurnReport) { agyReports = append(agyReports, r) }); err != nil {
		t.Fatal(err)
	}
	if len(agyReports) != 2 || agyReports[0].SessionID != realAgyID || agyReports[1].Reply != "Antigravity finished the UI. Ship it?" {
		t.Fatalf("agy reports: %+v", agyReports)
	}
	loggedAgy, _ := os.ReadFile(agyArgsLog)
	if !containsAll(string(loggedAgy), "--mode plan --sandbox", "--conversation "+realAgyID) {
		t.Fatalf("expected read-only plan sandbox + --conversation in agy invocations:\n%s", loggedAgy)
	}
}

func defaultTestConfig(codexBin, agyBin string) (cfg configForTest) {
	c := configDefault()
	c.CodexBin = codexBin
	c.AgyBin = agyBin
	return c
}
