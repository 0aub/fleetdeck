// Package claude reads Claude Code's local data: the conversation files it
// keeps under ~/.claude/projects, and the processes that are running. It
// never writes there.
package claude

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Session is what fleetdeck learns about one Claude Code conversation from
// its file.
type Session struct {
	ID           string    // the conversation id (the file name without .jsonl)
	Path         string    // the conversation file
	Cwd          string    // the folder the session was started in
	Title        string    // its name: /rename or --name, else Claude's title, else the first prompt
	CustomTitle  string    // only the name the user gave it, if any
	FirstPrompt  string    // the first thing the user typed
	Entrypoint   string    // how Claude Code was started ("cli", "sdk-cli" for claude -p, ...)
	LastUser     string    // the last message the user (or another session) sent
	LastReply    string    // the last text Claude wrote
	LastReplyAt  time.Time // when Claude wrote it
	LastActivity time.Time // when the file last changed
	PendingTool  bool      // Claude's last step is a tool call with no result yet
	Touched      []string  // files the session read or edited (absolute paths)
}

// line is the subset of a conversation file line fleetdeck reads.
type line struct {
	Type        string          `json:"type"`
	Cwd         string          `json:"cwd"`
	Timestamp   string          `json:"timestamp"`
	CustomTitle string          `json:"customTitle"`
	AITitle     string          `json:"aiTitle"`
	Summary     string          `json:"summary"`
	IsSidechain bool            `json:"isSidechain"`
	Entrypoint  string          `json:"entrypoint"`
	Message     json.RawMessage `json:"message"`
}

type message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	ID        string          `json:"id"`
	ToolUseID string          `json:"tool_use_id"`
	Input     json.RawMessage `json:"input"`
}

// parsed is what has been read of one conversation file so far, so the
// next read only parses the lines added since.
type parsed struct {
	s                Session
	aiTitle, summary string
	openTools        map[string]bool
	touched          map[string]bool
	offset           int64  // bytes parsed, always at the end of a line
	mark             string // the bytes just before offset, to notice a rewritten file
}

const markLen = 64

// readMark returns up to markLen bytes before offset.
func readMark(f *os.File, offset int64) string {
	n := min(int64(markLen), offset)
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, offset-n); err != nil {
		return ""
	}
	return string(buf)
}

var (
	cacheMu    sync.Mutex
	cache      = map[string]*parsed{}
	cacheDirty bool
)

// ReadSession parses one conversation file. Within one run of fleetdeck it
// remembers how far it read, and later calls only parse the new lines, so
// watching large conversations stays fast.
func ReadSession(path string) (Session, error) {
	f, err := os.Open(path)
	if err != nil {
		return Session{ID: strings.TrimSuffix(filepath.Base(path), ".jsonl"), Path: path}, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return Session{}, err
	}

	cacheMu.Lock()
	p := cache[path]
	cacheMu.Unlock()
	if p != nil && p.offset > 0 && (st.Size() < p.offset || readMark(f, p.offset) != p.mark) {
		p = nil // the file was rewritten, not appended to
	}
	if p == nil {
		// new, or the file was rewritten: start over
		p = &parsed{
			s:         Session{ID: strings.TrimSuffix(filepath.Base(path), ".jsonl"), Path: path},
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
				break // a line still being written: read it next time
			}
			if err != nil {
				return p.s, err
			}
			p.offset += int64(len(raw))
			var l line
			if json.Unmarshal(raw, &l) == nil && !l.IsSidechain {
				p.s.apply(l, &p.aiTitle, &p.summary, p.openTools, p.touched)
			}
		}
		p.mark = readMark(f, p.offset)
		cacheMu.Lock()
		cache[path] = p
		cacheDirty = true
		cacheMu.Unlock()
	}

	s := p.s
	s.LastActivity = st.ModTime()
	switch {
	case s.CustomTitle != "":
		s.Title = s.CustomTitle
	case p.aiTitle != "":
		s.Title = p.aiTitle
	case p.summary != "":
		s.Title = p.summary
	default:
		s.Title = oneLine(s.FirstPrompt)
	}
	s.PendingTool = len(p.openTools) > 0
	s.Touched = make([]string, 0, len(p.touched))
	for t := range p.touched {
		s.Touched = append(s.Touched, t)
	}
	sort.Strings(s.Touched)
	return s, nil
}

func (s *Session) apply(l line, aiTitle, summary *string, openTools, touched map[string]bool) {
	if s.Cwd == "" && l.Cwd != "" {
		s.Cwd = l.Cwd
	}
	if s.Entrypoint == "" && l.Entrypoint != "" {
		s.Entrypoint = l.Entrypoint
	}
	if l.CustomTitle != "" {
		s.CustomTitle = l.CustomTitle
	}
	if l.AITitle != "" {
		*aiTitle = l.AITitle
	}
	if l.Summary != "" {
		*summary = l.Summary
	}
	if len(l.Message) == 0 {
		return
	}
	var m message
	if json.Unmarshal(l.Message, &m) != nil {
		return
	}
	text, blocks := contentOf(m.Content)
	switch l.Type {
	case "user":
		for _, b := range blocks {
			if b.Type == "tool_result" {
				delete(openTools, b.ToolUseID)
			}
		}
		if t := strings.TrimSpace(text); t != "" && !strings.HasPrefix(t, "<") {
			if s.FirstPrompt == "" {
				s.FirstPrompt = t
			}
			s.LastUser = t
		}
	case "assistant":
		for _, b := range blocks {
			if b.Type == "tool_use" {
				openTools[b.ID] = true
				for _, p := range toolPaths(b.Input) {
					// "/..." counts too: a WSL or remote path seen from another OS
					if filepath.IsAbs(p) || strings.HasPrefix(p, "/") {
						touched[filepath.Clean(p)] = true
					}
				}
			}
		}
		if t := strings.TrimSpace(text); t != "" {
			s.LastReply = t
			if ts, err := time.Parse(time.RFC3339Nano, l.Timestamp); err == nil {
				s.LastReplyAt = ts
			}
		}
	}
}

// contentOf returns the joined text and the blocks of a message's content,
// which is either a plain string or a list of blocks.
func contentOf(raw json.RawMessage) (string, []block) {
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str, nil
	}
	var blocks []block
	if json.Unmarshal(raw, &blocks) != nil {
		return "", nil
	}
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n"), blocks
}

// toolPaths pulls file paths out of a tool call's input.
func toolPaths(raw json.RawMessage) []string {
	var in map[string]any
	if json.Unmarshal(raw, &in) != nil {
		return nil
	}
	var out []string
	for _, k := range []string{"file_path", "path", "notebook_path"} {
		if v, ok := in[k].(string); ok && v != "" {
			out = append(out, v)
		}
	}
	return out
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Discover finds the conversations changed since the given time, newest
// first. Subagent conversations are skipped.
func Discover(claudeDir string, since time.Time) ([]Session, error) {
	files, err := filepath.Glob(filepath.Join(claudeDir, "projects", "*", "*.jsonl"))
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, f := range files {
		if strings.HasPrefix(filepath.Base(f), "agent-") {
			continue
		}
		st, err := os.Stat(f)
		if err != nil || st.ModTime().Before(since) {
			continue
		}
		s, err := ReadSession(f)
		if err != nil || s.Cwd == "" || s.OneShot() {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastActivity.After(out[j].LastActivity) })
	return out, nil
}

// relayPrompts start the one-shot runs that deliver messages (fleetdeck's
// and the my-app bridge's). They are tools, not sessions to show.
var relayPrompts = []string{"You are a message relay"}

// OneShot reports whether this conversation was a non-interactive run
// (claude -p, the SDK, or a message relay) rather than a session someone
// works in.
func (s Session) OneShot() bool {
	if strings.HasPrefix(s.Entrypoint, "sdk") {
		return true
	}
	for _, p := range relayPrompts {
		if strings.HasPrefix(s.FirstPrompt, p) {
			return true
		}
	}
	return false
}

// Hidden is a conversation file that discovery left out, and why.
type Hidden struct {
	Path, Reason string
	At           time.Time
	FirstPrompt  string
}

// Explain lists conversation files Discover leaves out, newest first.
func Explain(claudeDir string, since time.Time) []Hidden {
	files, _ := filepath.Glob(filepath.Join(claudeDir, "projects", "*", "*.jsonl"))
	var out []Hidden
	for _, f := range files {
		h := Hidden{Path: f}
		st, err := os.Stat(f)
		if err != nil {
			continue
		}
		h.At = st.ModTime()
		switch {
		case strings.HasPrefix(filepath.Base(f), "agent-"):
			h.Reason = "subagent"
		case h.At.Before(since):
			h.Reason = "quiet since " + h.At.Format("Jan 2 15:04")
		default:
			s, err := ReadSession(f)
			h.FirstPrompt = s.FirstPrompt
			switch {
			case err != nil:
				h.Reason = "unreadable: " + err.Error()
			case s.Cwd == "":
				h.Reason = "no folder recorded"
			case s.OneShot():
				h.Reason = "one-shot run (claude -p or a relay)"
			default:
				continue
			}
		}
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out
}

// savedParse is one file's parsed state as kept on disk between runs.
type savedParse struct {
	Offset    int64           `json:"offset"`
	Mark      string          `json:"mark"`
	Session   Session         `json:"session"`
	AITitle   string          `json:"ai_title,omitempty"`
	Summary   string          `json:"summary,omitempty"`
	OpenTools map[string]bool `json:"open_tools,omitempty"`
	Touched   map[string]bool `json:"touched,omitempty"`
}

// LoadCache reads what earlier runs of fleetdeck already parsed, so a new
// run only parses lines added since. A missing or damaged file is ignored.
func LoadCache(path string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var saved map[string]savedParse
	if json.Unmarshal(b, &saved) != nil {
		return
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	for file, v := range saved {
		if _, have := cache[file]; have {
			continue
		}
		p := &parsed{s: v.Session, aiTitle: v.AITitle, summary: v.Summary, openTools: v.OpenTools, touched: v.Touched, offset: v.Offset, mark: v.Mark}
		if p.openTools == nil {
			p.openTools = map[string]bool{}
		}
		if p.touched == nil {
			p.touched = map[string]bool{}
		}
		cache[file] = p
	}
}

// SaveCache writes the parsed state for the next run, when anything new
// was parsed. Files that no longer exist are dropped.
func SaveCache(path string, write func(string, []byte) error) error {
	cacheMu.Lock()
	if !cacheDirty {
		cacheMu.Unlock()
		return nil
	}
	saved := map[string]savedParse{}
	for file, p := range cache {
		if _, err := os.Stat(file); err != nil {
			continue
		}
		saved[file] = savedParse{Offset: p.offset, Mark: p.mark, Session: p.s, AITitle: p.aiTitle, Summary: p.summary, OpenTools: p.openTools, Touched: p.touched}
	}
	cacheDirty = false
	cacheMu.Unlock()
	b, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	return write(path, b)
}
