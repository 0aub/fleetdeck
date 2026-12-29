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

var agyPathArgRe = regexp.MustCompile(`(?:["'](?:Path|file_path|path)["']\s*:\s*["']+)((?:/|[A-Za-z]:[\\/])[^"'\n\r]+)`)

type agyLine struct {
	StepIndex       int           `json:"step_index"`
	Source          string        `json:"source"`
	Type            string        `json:"type"`
	Status          string        `json:"status"`
	CreatedAt       string        `json:"created_at"`
	Content         string        `json:"content"`
	Response        string        `json:"response"`
	ToolCalls       []agyToolCall `json:"tool_calls"`
	TruncatedFields []string      `json:"truncated_fields"`
}

type agyToolCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type agyParsed struct {
	s              claude.Session
	pendingTools   int
	lastReplyStep  int
	replyTruncated bool
	isSubagent     bool
	touched        map[string]bool
	offset         int64
	mark           string
}

var (
	agyMu    sync.Mutex
	agyCache = map[string]*agyParsed{}
)

func agyIDFromPath(path string) string {
	// .../brain/<id>/.system_generated/logs/transcript.jsonl
	logsDir := filepath.Dir(path)
	sysDir := filepath.Dir(logsDir)
	if filepath.Base(logsDir) == "logs" && filepath.Base(sysDir) == ".system_generated" {
		return filepath.Base(filepath.Dir(sysDir))
	}
	return strings.TrimSuffix(filepath.Base(path), ".jsonl")
}

// ReadAgySession parses an Antigravity CLI transcript.jsonl file.
func ReadAgySession(path string) (claude.Session, error) {
	id := agyIDFromPath(path)
	f, err := os.Open(path)
	if err != nil {
		return claude.Session{ID: id, Path: path}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return claude.Session{}, err
	}

	agyMu.Lock()
	p := agyCache[path]
	agyMu.Unlock()
	if p != nil && p.offset > 0 && (st.Size() < p.offset || readFileMark(f, p.offset) != p.mark) {
		p = nil
	}
	if p == nil {
		p = &agyParsed{
			s:             claude.Session{ID: id, Path: path},
			lastReplyStep: -1,
			touched:       map[string]bool{},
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
			var l agyLine
			if json.Unmarshal(raw, &l) == nil {
				applyAgyLine(p, l)
			}
		}
		if p.replyTruncated && p.lastReplyStep >= 0 {
			if full := readAgyFullStep(filepath.Join(filepath.Dir(path), "transcript_full.jsonl"), p.lastReplyStep); full != "" {
				p.s.LastReply = full
				p.replyTruncated = false
			}
		}
		p.mark = readFileMark(f, p.offset)
		agyMu.Lock()
		agyCache[path] = p
		agyMu.Unlock()
	}

	s := p.s
	s.LastActivity = st.ModTime()
	if s.Title == "" {
		s.Title = oneLineText(s.FirstPrompt)
	}
	s.PendingTool = p.pendingTools > 0
	s.Touched = make([]string, 0, len(p.touched))
	for t := range p.touched {
		s.Touched = append(s.Touched, t)
	}
	sort.Strings(s.Touched)
	if s.Cwd == "" {
		s.Cwd = inferAgyCwd(s.Touched)
	}
	return s, nil
}

func applyAgyLine(p *agyParsed, l agyLine) {
	switch l.Type {
	case "USER_INPUT":
		if strings.Contains(l.Content, "<SUBAGENT_TASK>") {
			p.isSubagent = true
		}
		if dir := extractAgyWorkspaceFromText(l.Content); dir != "" && p.s.Cwd == "" {
			p.s.Cwd = dir
		}
		text := extractAgyUserRequest(l.Content)
		text = cleanPromptForTitle(text)
		if text != "" {
			if p.s.FirstPrompt == "" {
				p.s.FirstPrompt = text
			}
			p.s.LastUser = text
		}
	case "PLANNER_RESPONSE":
		p.pendingTools = len(l.ToolCalls)
		for _, tc := range l.ToolCalls {
			for _, fp := range extractAgyToolPaths(tc.Args) {
				if filepath.IsAbs(fp) || strings.HasPrefix(fp, "/") {
					p.touched[filepath.Clean(fp)] = true
				}
			}
		}
		reply := strings.TrimSpace(l.Content)
		if reply == "" {
			reply = strings.TrimSpace(l.Response)
		}
		if reply != "" {
			p.s.LastReply = reply
			p.lastReplyStep = l.StepIndex
			p.replyTruncated = hasField(l.TruncatedFields, "content") || hasField(l.TruncatedFields, "response")
			if ts, err := time.Parse(time.RFC3339Nano, l.CreatedAt); err == nil {
				p.s.LastReplyAt = ts
			}
		}
	case "GENERIC":
		if p.pendingTools > 0 {
			p.pendingTools--
		}
	}
}

func hasField(list []string, target string) bool {
	for _, f := range list {
		if f == target {
			return true
		}
	}
	return false
}

func extractAgyUserRequest(content string) string {
	s := strings.TrimSpace(content)
	if start := strings.Index(s, "<USER_REQUEST>"); start >= 0 {
		body := s[start+len("<USER_REQUEST>"):]
		if end := strings.Index(body, "</USER_REQUEST>"); end >= 0 {
			return strings.TrimSpace(body[:end])
		}
		// Truncated USER_REQUEST line: strip any trailing metadata block if present.
		if meta := strings.Index(body, "<ADDITIONAL_METADATA>"); meta >= 0 {
			body = body[:meta]
		}
		return strings.TrimSpace(body)
	}
	if strings.HasPrefix(s, "<") {
		return ""
	}
	return s
}

func extractAgyWorkspaceFromText(content string) string {
	const key = "Command Working Directory:"
	if i := strings.Index(content, key); i >= 0 {
		rest := content[i+len(key):]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			rest = rest[:nl]
		}
		return strings.TrimSpace(rest)
	}
	return ""
}

func extractAgyToolPaths(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var str string
	s := string(raw)
	if json.Unmarshal(raw, &str) == nil {
		s = str
	}
	// Try standard JSON object first.
	var obj map[string]any
	if json.Unmarshal([]byte(s), &obj) == nil {
		var out []string
		for _, k := range []string{"Path", "path", "file_path", "Cwd", "cwd"} {
			if v, ok := obj[k].(string); ok && v != "" {
				out = append(out, strings.Trim(v, `"'`))
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	// Antigravity compact transcripts serialize args as Python-like dicts.
	matches := agyPathArgRe.FindAllStringSubmatch(s, -1)
	var out []string
	for _, m := range matches {
		if len(m) == 2 {
			p := strings.Trim(m[1], `"' `)
			if p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func readAgyFullStep(fullPath string, stepIndex int) string {
	f, err := os.Open(fullPath)
	if err != nil {
		return ""
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		raw, err := r.ReadBytes('\n')
		if len(raw) > 0 {
			var l agyLine
			if json.Unmarshal(raw, &l) == nil && l.StepIndex == stepIndex {
				if t := strings.TrimSpace(l.Content); t != "" {
					return t
				}
				return strings.TrimSpace(l.Response)
			}
		}
		if err != nil {
			break
		}
	}
	return ""
}

// inferAgyCwd finds the project workspace folder from files the conversation
// worked on, skipping ~/.gemini internal files.
func inferAgyCwd(touched []string) string {
	for _, p := range touched {
		slash := filepath.ToSlash(p)
		if strings.Contains(slash, "/.gemini/") {
			continue
		}
		if root := nearestGitRoot(p); root != "" {
			return root
		}
	}
	for _, p := range touched {
		slash := filepath.ToSlash(p)
		if strings.Contains(slash, "/.gemini/") || strings.HasPrefix(slash, "/tmp/") {
			continue
		}
		dir := filepath.Dir(p)
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			return dir
		}
	}
	return ""
}

func nearestGitRoot(p string) string {
	cur := p
	if st, err := os.Stat(cur); err != nil || !st.IsDir() {
		cur = filepath.Dir(cur)
	}
	for i := 0; i < 16 && cur != "" && cur != "/" && cur != "."; i++ {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		next := filepath.Dir(cur)
		if next == cur {
			break
		}
		cur = next
	}
	return ""
}

// DiscoverAgy finds Antigravity CLI conversations active since the given time.
func DiscoverAgy(agyDir string, since time.Time) ([]claude.Session, error) {
	pattern := filepath.Join(agyDir, "brain", "*", ".system_generated", "logs", "transcript.jsonl")
	files, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	var out []claude.Session
	for _, f := range files {
		st, err := os.Stat(f)
		if err != nil || st.ModTime().Before(since) {
			continue
		}
		s, err := ReadAgySession(f)
		if err != nil {
			continue
		}
		agyMu.Lock()
		sub := agyCache[f] != nil && agyCache[f].isSubagent
		agyMu.Unlock()
		if sub || s.Cwd == "" {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastActivity.After(out[j].LastActivity) })
	return out, nil
}

// FindAgyTranscript returns the transcript.jsonl path for conversation id, or "".
func FindAgyTranscript(agyDir, id string) string {
	if id == "" {
		return ""
	}
	p := filepath.Join(agyDir, "brain", id, ".system_generated", "logs", "transcript.jsonl")
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p
	}
	return ""
}

// ParseAgyArgs inspects a process command line and reports whether it is an
// Antigravity CLI session and which conversation ID it names, if any.
func ParseAgyArgs(args []string) (isAgy bool, id string) {
	if len(args) == 0 {
		return false, ""
	}
	start := -1
	for i, a := range args {
		base := strings.ToLower(filepath.Base(a))
		base = strings.TrimSuffix(base, ".exe")
		if base == "agy" {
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
		case "mcp", "server", "conversations", "login", "logout", "models", "plugin", "plugins",
			"update", "usage", "changelog", "install", "help", "mic-serve", "--help", "-h", "--version":
			return false, ""
		}
	}
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		switch {
		case (a == "--conversation" || a == "--resume" || a == "-r") && i+1 < len(rest):
			if looksLikeSessionID(rest[i+1]) {
				return true, rest[i+1]
			}
		case strings.HasPrefix(a, "--conversation="), strings.HasPrefix(a, "--resume="):
			if v := a[strings.IndexByte(a, '=')+1:]; looksLikeSessionID(v) {
				return true, v
			}
		}
	}
	return true, ""
}
