package engines

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/0aub/fleetdeck/internal/claude"
)

var uuidSuffixRe = regexp.MustCompile(`([0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})\.jsonl$`)

type codexLine struct {
	Timestamp string          `json:"timestamp"`
	Type      string          `json:"type"`
	Payload   json.RawMessage `json:"payload"`
}

type codexMeta struct {
	ID         string `json:"id"`
	Cwd        string `json:"cwd"`
	Source     string `json:"source"`
	Originator string `json:"originator"`
}

type codexItem struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	CallID    string          `json:"call_id"`
	Name      string          `json:"name"`
	Arguments string          `json:"arguments"`
	Message   string          `json:"message"`
	Content   json.RawMessage `json:"content"`
}

type codexParsed struct {
	s         claude.Session
	openTools map[string]bool
	touched   map[string]bool
	offset    int64
	mark      string
}

var (
	codexMu    sync.Mutex
	codexCache = map[string]*codexParsed{}
)

const parseMarkLen = 64

func readFileMark(f *os.File, offset int64) string {
	n := min(int64(parseMarkLen), offset)
	if n <= 0 {
		return ""
	}
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, offset-n); err != nil {
		return ""
	}
	return string(buf)
}

func codexIDFromFilename(path string) string {
	base := filepath.Base(path)
	if m := uuidSuffixRe.FindStringSubmatch(base); len(m) == 2 {
		return strings.ToLower(m[1])
	}
	return strings.TrimSuffix(base, ".jsonl")
}

// ReadCodexSession parses a Codex CLI rollout-*.jsonl conversation file.
func ReadCodexSession(path string) (claude.Session, error) {
	fallbackID := codexIDFromFilename(path)
	f, err := os.Open(path)
	if err != nil {
		return claude.Session{ID: fallbackID, Path: path}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return claude.Session{}, err
	}

	codexMu.Lock()
	p := codexCache[path]
	codexMu.Unlock()
	if p != nil && p.offset > 0 && (st.Size() < p.offset || readFileMark(f, p.offset) != p.mark) {
		p = nil
	}
	if p == nil {
		p = &codexParsed{
			s:         claude.Session{ID: fallbackID, Path: path},
			openTools: map[string]bool{},
			touched:   map[string]bool{},
		}
	}
	if st.Size() > p.offset {
		if _, err := f.Seek(p.offset, io.SeekStart); err != nil {
			return p.s, err
		}
		r := bufio.NewReaderSize(f, 1<<20)
		for {
			raw, err := r.ReadBytes('\n')
			if err == io.EOF {
				break
			}
			if err != nil {
				return p.s, err
			}
			p.offset += int64(len(raw))
			var l codexLine
			if json.Unmarshal(raw, &l) == nil {
				applyCodexLine(&p.s, l, p.openTools, p.touched)
			}
		}
		p.mark = readFileMark(f, p.offset)
		codexMu.Lock()
		codexCache[path] = p
		codexMu.Unlock()
	}

	s := p.s
	s.LastActivity = st.ModTime()
	if s.Title == "" {
		s.Title = oneLineText(s.FirstPrompt)
	}
	s.PendingTool = len(p.openTools) > 0
	s.Touched = make([]string, 0, len(p.touched))
	for t := range p.touched {
		s.Touched = append(s.Touched, t)
	}
	sort.Strings(s.Touched)
	return s, nil
}

func applyCodexLine(s *claude.Session, l codexLine, openTools, touched map[string]bool) {
	if len(l.Payload) == 0 {
		return
	}
	switch l.Type {
	case "session_meta", "turn_context":
		var meta codexMeta
		if json.Unmarshal(l.Payload, &meta) != nil {
			return
		}
		if l.Type == "session_meta" && meta.ID != "" {
			s.ID = meta.ID
		}
		if s.Cwd == "" && meta.Cwd != "" {
			s.Cwd = meta.Cwd
		}
		if s.Entrypoint == "" && meta.Source != "" {
			s.Entrypoint = meta.Source
		}
	case "response_item":
		var it codexItem
		if json.Unmarshal(l.Payload, &it) != nil {
			return
		}
		switch it.Type {
		case "message":
			text := strings.TrimSpace(codexContentText(it.Content))
			if text == "" {
				return
			}
			switch it.Role {
			case "user":
				cleaned := cleanPromptForTitle(text)
				if cleaned == "" {
					return
				}
				if s.FirstPrompt == "" {
					s.FirstPrompt = cleaned
				}
				s.LastUser = cleaned
			case "assistant":
				s.LastReply = text
				if ts, err := time.Parse(time.RFC3339Nano, l.Timestamp); err == nil {
					s.LastReplyAt = ts
				}
			}
		case "function_call", "custom_tool_call":
			if it.CallID != "" {
				openTools[it.CallID] = true
			}
			for _, p := range extractJSONPaths(it.Arguments) {
				if filepath.IsAbs(p) || strings.HasPrefix(p, "/") {
					touched[filepath.Clean(p)] = true
				}
			}
		case "function_call_output", "custom_tool_call_output":
			if it.CallID != "" {
				delete(openTools, it.CallID)
			}
		}
	case "event_msg":
		var it codexItem
		if json.Unmarshal(l.Payload, &it) != nil {
			return
		}
		switch it.Type {
		case "user_message":
			if t := cleanPromptForTitle(it.Message); t != "" {
				if s.FirstPrompt == "" {
					s.FirstPrompt = t
				}
				s.LastUser = t
			}
		case "agent_message":
			if t := strings.TrimSpace(it.Message); t != "" {
				s.LastReply = t
				if ts, err := time.Parse(time.RFC3339Nano, l.Timestamp); err == nil {
					s.LastReplyAt = ts
				}
			}
		case "task_complete":
			for k := range openTools {
				delete(openTools, k)
			}
		}
	}
}

func codexContentText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var out []string
	for _, p := range parts {
		if p.Text != "" {
			out = append(out, p.Text)
		}
	}
	return strings.Join(out, "\n")
}

// cleanPromptForTitle skips Codex/fleetdeck system wrappers so titles show
// the actual human or lead message.
func cleanPromptForTitle(s string) string {
	t := strings.TrimSpace(s)
	if t == "" {
		return ""
	}
	for _, sys := range []string{"<environment_context>", "<permissions", "<INSTRUCTIONS>", "# AGENTS.md"} {
		if strings.HasPrefix(t, sys) {
			return ""
		}
	}
	// If fleetdeck prepended note/role instructions before "---", extract the actual brief.
	if idx := strings.Index(t, "\nMessage from "); idx >= 0 {
		t = strings.TrimSpace(t[idx+1:])
	}
	if strings.HasPrefix(t, "Message from ") {
		if _, after, ok := strings.Cut(t, "\n\n"); ok {
			if body, _, ok2 := strings.Cut(after, "\n\n---\n"); ok2 {
				return strings.TrimSpace(body)
			}
			return strings.TrimSpace(after)
		}
	}
	if strings.HasPrefix(t, "fleetdeck status note:") {
		if _, after, ok := strings.Cut(t, "\n\n"); ok {
			return cleanPromptForTitle(after)
		}
	}
	return t
}

func extractJSONPaths(raw string) []string {
	if raw == "" {
		return nil
	}
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	var out []string
	for _, k := range []string{"file_path", "path", "workdir", "cwd"} {
		if v, ok := m[k].(string); ok && v != "" {
			out = append(out, v)
		}
	}
	return out
}

func oneLineText(s string) string { return strings.Join(strings.Fields(s), " ") }

// DiscoverCodex finds Codex sessions changed since the given time, newest first.
func DiscoverCodex(codexDir string, since time.Time) ([]claude.Session, error) {
	sessionsRoot := filepath.Join(codexDir, "sessions")
	if _, err := os.Stat(sessionsRoot); err != nil {
		return nil, nil
	}
	byID := map[string]claude.Session{}
	_ = filepath.WalkDir(sessionsRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.ModTime().Before(since) {
			return nil
		}
		s, err := ReadCodexSession(path)
		if err != nil || s.Cwd == "" {
			return nil
		}
		if prev, ok := byID[s.ID]; !ok || s.LastActivity.After(prev.LastActivity) {
			byID[s.ID] = s
		}
		return nil
	})
	out := make([]claude.Session, 0, len(byID))
	for _, s := range byID {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastActivity.After(out[j].LastActivity) })
	return out, nil
}

// FindCodexTranscript locates a Codex rollout file by conversation id.
func FindCodexTranscript(codexDir, id string) string {
	if id == "" {
		return ""
	}
	sessionsRoot := filepath.Join(codexDir, "sessions")
	if _, err := os.Stat(sessionsRoot); err != nil {
		return ""
	}
	var best string
	var bestAt time.Time
	needle := strings.ToLower(id)
	_ = filepath.WalkDir(sessionsRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if strings.Contains(strings.ToLower(d.Name()), needle) {
			if info, err := d.Info(); err == nil && info.ModTime().After(bestAt) {
				best, bestAt = path, info.ModTime()
			}
		}
		return nil
	})
	if best != "" {
		return best
	}
	// Fallback: check session_meta inside recent files when filename lacks the UUID.
	_ = filepath.WalkDir(sessionsRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		if s, err := ReadCodexSession(path); err == nil && s.ID == id {
			if s.LastActivity.After(bestAt) {
				best, bestAt = path, s.LastActivity
			}
		}
		return nil
	})
	return best
}

// ParseCodexArgs inspects a process command line and reports whether it is a
// Codex session process and which session ID it targets, if any.
func ParseCodexArgs(args []string) (isCodex bool, id string) {
	if len(args) == 0 {
		return false, ""
	}
	start := -1
	for i, a := range args {
		base := strings.ToLower(filepath.Base(a))
		base = strings.TrimSuffix(base, ".exe")
		if base == "codex" || strings.HasSuffix(a, "/@openai/codex/bin/codex.js") {
			start = i
			break
		}
		if i > 1 {
			break
		}
	}
	if start < 0 {
		return false, ""
	}
	rest := args[start+1:]
	for _, a := range rest {
		switch a {
		case "mcp", "login", "logout", "completion", "help", "--help", "-h", "--version", "-V":
			return false, ""
		}
	}
	for i := 0; i < len(rest); i++ {
		if rest[i] == "resume" {
			for j := i + 1; j < len(rest); j++ {
				cand := rest[j]
				if cand == "-" || strings.HasPrefix(cand, "-") {
					continue
				}
				if looksLikeSessionID(cand) {
					return true, cand
				}
				break
			}
		}
	}
	return true, ""
}

func looksLikeSessionID(s string) bool {
	if strings.HasPrefix(s, "session_") && len(s) > 12 {
		return true
	}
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
