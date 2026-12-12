package claude

import (
	"os"
	"path/filepath"
	"testing"
)

const uuid = "2dbb7346-3eca-4467-8ab5-018a9f746e04"

func TestParseClaudeArgs(t *testing.T) {
	cases := []struct {
		args   []string
		claude bool
		id     string
	}{
		{[]string{"claude", "--resume", uuid, "--name", "x"}, true, uuid},
		{[]string{"/home/u/.local/bin/claude", "-r", uuid}, true, uuid},
		{[]string{"/home/u/.local/share/claude/versions/2.1.346", "--session-id", uuid}, true, uuid},
		{[]string{"node", "/usr/lib/node_modules/@anthropic-ai/claude-code/cli.js", "--resume=" + uuid}, true, uuid},
		{[]string{"claude"}, true, ""},
		{[]string{"claude", "--resume", "my-session-name"}, true, ""},
		{[]string{"claude", "-p", "hello"}, false, ""},
		{[]string{"bash", "-c", "claude --resume " + uuid}, false, ""},
		{[]string{"vim", "claude.txt"}, false, ""},
	}
	for _, c := range cases {
		ok, id := parseClaudeArgs(c.args)
		if ok != c.claude || id != c.id {
			t.Errorf("%v: got (%v,%q) want (%v,%q)", c.args, ok, id, c.claude, c.id)
		}
	}
}

func TestSessionFilesIgnoreDeadProcesses(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "sessions"), 0o755)
	alive := `{"pid":` + itoa(os.Getpid()) + `,"sessionId":"` + uuid + `","cwd":"/x"}`
	dead := `{"pid":999999,"sessionId":"00000000-0000-0000-0000-000000000000"}`
	os.WriteFile(filepath.Join(dir, "sessions", "a.json"), []byte(alive), 0o644)
	os.WriteFile(filepath.Join(dir, "sessions", "b.json"), []byte(dead), 0o644)
	r := Running{ByID: map[string]int{}, ByCwd: map[string][]int{}}
	fromSessionFiles(dir, r)
	if _, ok := r.ByID[uuid]; !ok {
		t.Error("live process not found")
	}
	if len(r.ByID) != 1 {
		t.Errorf("dead process counted: %v", r.ByID)
	}
}

func itoa(n int) string {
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
