package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Running tells which Claude Code sessions have a live process.
type Running struct {
	ByID  map[string]int   // session id -> process id
	ByCwd map[string][]int // folder -> processes started there without a known id
}

// IsRunning reports whether session s has a live process. A process known
// only by its folder counts for the newest session in that folder.
func (r Running) IsRunning(s Session, newestInCwd bool) bool {
	if _, ok := r.ByID[s.ID]; ok {
		return true
	}
	return newestInCwd && len(r.ByCwd[filepath.Clean(s.Cwd)]) > 0
}

// FindRunning looks for live Claude Code processes. It combines two
// sources: the small per-process files Claude Code keeps under
// ~/.claude/sessions (when present), and the operating system's process
// table (Linux and macOS).
func FindRunning(claudeDir string) Running {
	r := Running{ByID: map[string]int{}, ByCwd: map[string][]int{}}
	fromSessionFiles(claudeDir, r)
	fromProcessTable(r)
	return r
}

// fromSessionFiles reads ~/.claude/sessions/*.json. The format is not
// documented, so every field is optional and dead processes are ignored.
func fromSessionFiles(claudeDir string, r Running) {
	files, _ := filepath.Glob(filepath.Join(claudeDir, "sessions", "*.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		pid := intField(m, "pid", "processId")
		if pid <= 0 || !processAlive(pid) {
			continue
		}
		if id := strField(m, "sessionId", "session_id", "id"); id != "" {
			r.ByID[id] = pid
		} else if cwd := strField(m, "cwd", "workingDirectory"); cwd != "" {
			cwd = filepath.Clean(cwd)
			r.ByCwd[cwd] = append(r.ByCwd[cwd], pid)
		}
	}
}

func strField(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func intField(m map[string]any, keys ...string) int {
	for _, k := range keys {
		switch v := m[k].(type) {
		case float64:
			return int(v)
		case string:
			if n, err := strconv.Atoi(v); err == nil {
				return n
			}
		}
	}
	return 0
}

// parseClaudeArgs reads a command line and tells whether it is Claude Code
// and which session id it names, if any.
func parseClaudeArgs(args []string) (isClaude bool, id string) {
	if len(args) == 0 {
		return false, ""
	}
	start := -1
	for i, a := range args {
		base := strings.ToLower(filepath.Base(a))
		base = strings.TrimSuffix(base, ".exe")
		if base == "claude" || strings.HasSuffix(a, "/@anthropic-ai/claude-code/cli.js") ||
			(strings.Contains(a, "/.local/share/claude/versions/")) {
			start = i
			break
		}
		if i > 1 { // only the program or its interpreter can be claude
			break
		}
	}
	if start < 0 {
		return false, ""
	}
	rest := args[start+1:]
	for _, a := range rest {
		if a == "-p" || a == "--print" { // one-off runs are not sessions
			return false, ""
		}
	}
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case (a == "--resume" || a == "-r" || a == "--session-id") && i+1 < len(rest):
			if looksLikeID(rest[i+1]) {
				return true, rest[i+1]
			}
		case strings.HasPrefix(a, "--resume="), strings.HasPrefix(a, "--session-id="):
			if v := a[strings.IndexByte(a, '=')+1:]; looksLikeID(v) {
				return true, v
			}
		}
	}
	return true, ""
}

// looksLikeID reports whether s has the shape of a session id (a UUID).
func looksLikeID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !strings.ContainsRune("0123456789abcdefABCDEF", c) {
			return false
		}
	}
	return true
}
