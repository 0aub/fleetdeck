// Package note keeps each session's status note: three short lines the
// session writes about itself (doing, stuck, needs), so whoever coordinates
// the sessions reads them instead of transcripts.
//
// The session writes the file; fleetdeck only reads it, clips it and
// publishes it. The file lives in the session's own folder under
// .fleetdeck/notes/, which fleetdeck keeps out of git.
package note

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"
)

// StaleAfter is how long a session may keep working after its last note
// before the note counts as stale.
const StaleAfter = 2 * time.Hour

// MaxLine is the longest a note line may be, in characters.
const MaxLine = 160

// Note is one session's status note.
type Note struct {
	Doing   string    `json:"doing,omitempty"`
	Stuck   string    `json:"stuck,omitempty"`
	Needs   string    `json:"needs,omitempty"`
	Updated time.Time `json:"updated"`
	// Stale means the session has worked for a while since it last wrote
	// the note, so the lines may no longer be true.
	Stale bool `json:"stale,omitempty"`
}

// Path is where the session named name keeps its note.
func Path(cwd, name string) string {
	return filepath.Join(cwd, ".fleetdeck", "notes", Slug(name)+".md")
}

// Slug makes a file name from a session name: letters and digits in any
// script, with anything else turned into "-".
func Slug(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		s = "session"
	}
	return s
}

// Instructions is what fleetdeck adds to a managed session's system prompt
// so it keeps its note. One paragraph, so it reads the same in any launcher.
func Instructions(path, name string) string {
	return fmt.Sprintf("fleetdeck status note: you are the Claude Code session named %q. "+
		"Keep a short status note for the person who coordinates your work, in the file %s (create its folder if it's missing). "+
		"It has exactly three lines: \"doing: \" what you are doing now; \"stuck: \" what blocks you, or nothing; "+
		"\"needs: \" what you need from the person, or nothing. "+
		"One short sentence each, in plain words. Never put file contents, code, data, secrets or private names in it. "+
		"Rewrite it whenever one of the three changes, and always when you finish a task, stop to wait, or get blocked. "+
		"The folder stays out of git; never commit it.", name, path)
}

// RoleInstructions tell a session how it fits with the others: a child
// reports to its lead; a session without a lead leads any children it has.
// Both work through the fleetdeck tools (fleet_board, fleet_send).
func RoleInstructions(name, parent string) string {
	if parent != "" {
		return fmt.Sprintf("Your role: you work under the lead session %q. Take your briefs from it. "+
			"When you finish a task, get blocked, or need a decision, tell your lead first with fleet_send (to %q), "+
			"and keep your status note current.", parent, parent)
	}
	return fmt.Sprintf("Your role: you are a lead. Sessions that fleet_board lists as \"child of %s\" work under you. "+
		"Brief them clearly with fleet_send, review what they report, and keep the project's design and quality consistent. "+
		"Decide small things yourself and record each decision where the project keeps them. "+
		"Bring the person only what needs them: spending money, steps that can't be undone, legal or security risk, "+
		"or a change to what users see, sign or pay.", name)
}

// Read reads a note. ok is false when there is no note yet.
func Read(path string) (n Note, ok bool) {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() || st.Size() > 64<<10 {
		return Note{}, false
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return Note{}, false
	}
	n = Parse(b)
	n.Updated = st.ModTime()
	return n, n.Doing != "" || n.Stuck != "" || n.Needs != ""
}

// Parse reads the three lines from a note's text. It forgives list marks,
// bold and letter case, and keeps the first value of each field.
func Parse(b []byte) Note {
	var n Note
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 4096), 64<<10)
	for sc.Scan() {
		line := strings.TrimLeft(strings.TrimSpace(sc.Text()), "-*#> ")
		line = strings.ReplaceAll(line, "**", "")
		key, val, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		val = Clip(val)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "doing":
			if n.Doing == "" {
				n.Doing = val
			}
		case "stuck":
			if n.Stuck == "" {
				n.Stuck = val
			}
		case "needs", "needs from me", "needs from you":
			if n.Needs == "" {
				n.Needs = val
			}
		}
	}
	return n
}

// Clip makes one tidy line of at most MaxLine characters, cut at a word.
func Clip(s string) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	r := []rune(s)
	if len(r) <= MaxLine {
		return s
	}
	cut := string(r[:MaxLine-1])
	if i := strings.LastIndexByte(cut, ' '); i > MaxLine/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.") + "…"
}

// MarkStale sets Stale when the session has been active for StaleAfter
// past the note's last update.
func (n *Note) MarkStale(lastActivity time.Time) {
	n.Stale = lastActivity.After(n.Updated.Add(StaleAfter))
}

// Prepare makes the notes folder and keeps .fleetdeck/ out of git for the
// repo at cwd, without touching any tracked file (.git/info/exclude is
// local). Errors are ignored: a missing note only shows as "no note yet".
func Prepare(cwd string) {
	if cwd == "" {
		return
	}
	_ = os.MkdirAll(filepath.Join(cwd, ".fleetdeck", "notes"), 0o755)
	out, err := exec.Command("git", "-C", cwd, "rev-parse", "--git-path", "info/exclude").Output()
	if err != nil {
		return // not a git repo
	}
	p := strings.TrimSpace(string(out))
	if !filepath.IsAbs(p) {
		p = filepath.Join(cwd, p)
	}
	b, _ := os.ReadFile(p)
	for _, l := range strings.Split(string(b), "\n") {
		if t := strings.TrimSpace(l); t == ".fleetdeck/" || t == ".fleetdeck" || t == "/.fleetdeck/" {
			return
		}
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	prefix := ""
	if len(b) > 0 && !bytes.HasSuffix(b, []byte("\n")) {
		prefix = "\n"
	}
	_, _ = f.WriteString(prefix + "# fleetdeck status notes stay on this machine\n.fleetdeck/\n")
}

// Move renames a session's note file with the session, when there is one.
func Move(cwd, old, name string) {
	from, to := Path(cwd, old), Path(cwd, name)
	if from == to {
		return
	}
	if _, err := os.Stat(to); err == nil {
		return // never overwrite a note
	}
	_ = os.Rename(from, to)
}
