package hub

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Actions a controller can request.
const (
	ActMessage = "message"
	ActNudge   = "nudge"
	ActRestart = "restart"
	ActStop    = "stop"
	ActRename  = "rename"
)

// NudgeText is what a nudge delivers.
const NudgeText = "Read your newest messages and carry on with your current task."

// Request is one file under requests/<session>/ on the hub's main branch.
type Request struct {
	Path    string // relative to the hub clone, with forward slashes
	Session string
	From    string
	By      string // optional: who the sender says it is
	Action  string
	Text    string
}

// Result is what happened to one request, as shown on the board.
type Result struct {
	At      time.Time `json:"at"`
	Machine string    `json:"machine"`
	Session string    `json:"session"`
	From    string    `json:"from"`
	By      string    `json:"by,omitempty"` // who the sender said it is, e.g. "animate architect (Claude desktop)"
	Action  string    `json:"action"`
	Result  string    `json:"result"`
	Detail  string    `json:"detail,omitempty"`
	File    string    `json:"file,omitempty"`
	Text    string    `json:"text,omitempty"` // the message, cut to 500 characters
}

// Results of handling a request.
const (
	Delivered = "delivered"
	Refused   = "refused"
	Failed    = "failed"
)

// ListRequests reads every request in a hub clone, oldest file name first.
func ListRequests(dir string) ([]Request, error) {
	files, err := filepath.Glob(filepath.Join(dir, "requests", "*", "*.md"))
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []Request
	for _, f := range files {
		r, err := readRequest(f)
		if err != nil {
			continue
		}
		rel, _ := filepath.Rel(dir, f)
		r.Path = filepath.ToSlash(rel)
		r.Session = filepath.Base(filepath.Dir(f))
		out = append(out, r)
	}
	return out, nil
}

// readRequest parses "key: value" lines up to a "---" line; the rest is the
// message text. A file without "---" is all header.
func readRequest(path string) (Request, error) {
	f, err := os.Open(path)
	if err != nil {
		return Request{}, err
	}
	defer f.Close()
	var r Request
	var body []string
	inBody := false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		if inBody {
			body = append(body, line)
			continue
		}
		if strings.TrimSpace(line) == "---" {
			inBody = true
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "from":
			r.From = strings.TrimSpace(v)
		case "by":
			r.By = strings.TrimSpace(v)
		case "action":
			r.Action = strings.ToLower(strings.TrimSpace(v))
		}
	}
	r.Text = strings.TrimSpace(strings.Join(body, "\n"))
	if r.Action == "" && r.Text != "" {
		r.Action = ActMessage
	}
	return r, sc.Err()
}

// Validate reports why a request can't be handled, or "".
func (r Request) Validate() string {
	switch {
	case r.From == "":
		return "no \"from:\" line"
	case r.Action != ActMessage && r.Action != ActNudge && r.Action != ActRestart && r.Action != ActStop && r.Action != ActRename:
		return fmt.Sprintf("unknown action %q (message, nudge, restart, stop, rename)", r.Action)
	case r.Action == ActMessage && r.Text == "":
		return "a message needs text after the \"---\" line"
	case r.Action == ActRename && strings.TrimSpace(r.Text) == "":
		return "a rename needs the new name after the \"---\" line"
	}
	return ""
}

// File moves a handled request to done/<machine>/<session>/ and adds the
// result as its last line. It runs inside Hub.Commit.
func File(dir, machine string, r Request, result, detail string, at time.Time) error {
	src := filepath.Join(dir, filepath.FromSlash(r.Path))
	b, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	line := "result: " + result
	if detail != "" {
		line += ": " + detail
	}
	line += " (" + machine + ", " + at.UTC().Format("2006-01-02 15:04 UTC") + ")"
	content := strings.TrimRight(string(b), "\n") + "\n\n" + line + "\n"
	dst := filepath.Join(dir, "done", machine, r.Session, filepath.Base(src))
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(dst, []byte(content), 0o644); err != nil {
		return err
	}
	return os.Remove(src)
}

// NewRequestPath is where a new request for session goes, by time.
func NewRequestPath(session, action string, at time.Time) string {
	return "requests/" + session + "/" + at.UTC().Format("20060102-150405") + "-" + action + ".md"
}

// RequestContent writes a request file's content.
func RequestContent(from, action, text string) string {
	s := "from: " + from + "\naction: " + action + "\n"
	if text != "" {
		s += "---\n" + text + "\n"
	}
	return s
}

// Sender is the name to show for a result: who sent it, and the controller
// it acted as.
func (r Result) Sender() string { return who(r.By, r.From) }

// Who is the name to show for a request's sender.
func (r Request) Who() string { return who(r.By, r.From) }

func who(by, from string) string {
	switch {
	case by == "":
		return from
	case strings.HasPrefix(from, "fleetdeck@"), strings.Contains(strings.ToLower(by), strings.ToLower(from)):
		return by // "phone assistant" sent as controller "assistant" reads fine alone
	default:
		return by + " as " + from
	}
}

// RequestContentBy is RequestContent with the sender's own description.
func RequestContentBy(from, by, action, text string) string {
	s := "from: " + from + "\n"
	if by = strings.TrimSpace(strings.ReplaceAll(by, "\n", " ")); by != "" {
		s += "by: " + by + "\n"
	}
	s += "action: " + action + "\n"
	if text != "" {
		s += "---\n" + text + "\n"
	}
	return s
}

// Excerpt cuts a message for keeping with its result.
func Excerpt(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 500 {
		return string(r[:499]) + "…"
	}
	return s
}
