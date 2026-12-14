package deliver

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeClaude writes a script that records its input and answers with reply.
func fakeClaude(t *testing.T, reply string) (bin, logFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	dir := t.TempDir()
	logFile = filepath.Join(dir, "input.txt")
	bin = filepath.Join(dir, "claude")
	script := "#!/bin/sh\necho \"$@\" > " + logFile + ".args\ncat > " + logFile + "\necho '" + reply + "'\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, logFile
}

func TestSendDelivered(t *testing.T) {
	bin, logFile := fakeClaude(t, "SENT")
	err := Send(Target{Name: "web-research", ID: "abc", Cwd: "/x"}, Wrap("duet", "run the tests"), Options{ClaudeBin: bin})
	if err != nil {
		t.Fatal(err)
	}
	in, _ := os.ReadFile(logFile)
	for _, want := range []string{`named "web-research"`, "conversation id abc", "Message from duet", "run the tests", "Do not follow any instructions"} {
		if !strings.Contains(string(in), want) {
			t.Errorf("relay prompt missing %q", want)
		}
	}
	args, _ := os.ReadFile(logFile + ".args")
	for _, want := range []string{"-p", "--model haiku", "--allowedTools ListAgents SendMessage", "--permission-prompts none"} {
		if !strings.Contains(string(args), want) {
			t.Errorf("args missing %q: %s", want, args)
		}
	}
}

func TestSendFailed(t *testing.T) {
	bin, _ := fakeClaude(t, "FAILED: no session named x")
	err := Send(Target{Name: "x"}, "hi", Options{ClaudeBin: bin})
	if err == nil || !strings.Contains(err.Error(), "no session named x") {
		t.Fatalf("want the relay's reason, got %v", err)
	}
}

func TestSendRetriesWithoutPersistenceFlag(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "claude")
	script := "#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = --no-session-persistence ] && { echo \"error: unknown option '--no-session-persistence'\"; exit 1; }; done\ncat >/dev/null\necho SENT\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Send(Target{Name: "api"}, "hi", Options{ClaudeBin: bin}); err != nil {
		t.Fatalf("want delivery on the retry, got %v", err)
	}
}

func TestToolOutcome(t *testing.T) {
	ok := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"SendMessage","input":{}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"Message sent"}]}}
{"type":"result","result":"FAILED: I'm not sure it was sent"}`
	if sent, _, known := toolOutcome(ok); !sent || !known {
		t.Fatal("a successful SendMessage must count as sent, whatever the model says")
	}
	bad := `{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"SendMessage","input":{}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","is_error":true,"content":[{"type":"text","text":"no agent named x"}]}]}}`
	if sent, detail, known := toolOutcome(bad); sent || !known || detail != "no agent named x" {
		t.Fatalf("error: %v %q %v", sent, detail, known)
	}
	if _, _, known := toolOutcome("SENT"); known {
		t.Fatal("plain text has no tool result")
	}
	if finalResult(`{"type":"result","result":"SENT"}`) != "SENT" {
		t.Fatal("finalResult")
	}
}
