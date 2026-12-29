package fleet

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/engines"
)

// Managed is a session you adopted: fleetdeck gives it a name, keeps it
// running and lets controllers reach it by that name.
type Managed struct {
	Name    string    `json:"name"`
	ID      string    `json:"id"`
	Cwd     string    `json:"cwd"`
	Project string    `json:"project,omitempty"` // set only when you override the project
	Added   time.Time `json:"added"`
	// Paused means you stopped it on purpose: `up` and crash recovery leave
	// it alone until you start it again.
	Paused bool `json:"paused,omitempty"`
	// Parent is the lead session this one works under; empty means it is a
	// lead itself.
	Parent string `json:"parent,omitempty"`
	// PrevName is the name before the last rename. A session that was
	// running then keeps its old note file until it restarts, so the board
	// reads whichever of the two is newer.
	PrevName string `json:"prev_name,omitempty"`
	// Engine is "claude" (default when empty), "codex", or "agy".
	Engine string `json:"engine,omitempty"`
	// Sandbox sets the permission level for headless workers ("safe", "read-only", "off").
	Sandbox string `json:"sandbox,omitempty"`
	// Started marks a turn-based worker (codex or agy) as ready for briefs.
	Started bool `json:"started,omitempty"`
}

// EngineName returns the canonical engine name ("claude" when empty).
func (m Managed) EngineName() string {
	return engines.Effective(m.Engine)
}

// Registry is the list of managed sessions on this machine, stored as
// sessions.json next to the config.
type Registry struct {
	Sessions []Managed `json:"sessions"`
	// Archived lists session ids hidden from the board on this machine.
	Archived []string `json:"archived,omitempty"`
}

// IsArchived reports whether the session is hidden from the board.
func (r *Registry) IsArchived(id string) bool {
	for _, a := range r.Archived {
		if a == id {
			return true
		}
	}
	return false
}

// SetArchived hides a session from the board, or shows it again.
func (r *Registry) SetArchived(id string, on bool) {
	out := r.Archived[:0]
	for _, a := range r.Archived {
		if a != id {
			out = append(out, a)
		}
	}
	if on {
		out = append(out, id)
	}
	r.Archived = out
}

// MarkArchived sets Archived on the entries this machine has hidden.
func (r *Registry) MarkArchived(entries []Entry) {
	for i := range entries {
		entries[i].Archived = r.IsArchived(entries[i].ID)
	}
}

func registryPath() string { return filepath.Join(config.Dir(), "sessions.json") }

// LoadRegistry reads the managed sessions. A missing file is an empty list.
func LoadRegistry() (*Registry, error) {
	r := &Registry{}
	b, err := os.ReadFile(registryPath())
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	return r, json.Unmarshal(b, r)
}

// Save writes the managed sessions, sorted by name.
func (r *Registry) Save() error {
	sort.Slice(r.Sessions, func(i, j int) bool { return r.Sessions[i].Name < r.Sessions[j].Name })
	if err := os.MkdirAll(config.Dir(), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(registryPath(), append(b, '\n'), 0o600)
}

// ByName finds a managed session by name.
func (r *Registry) ByName(name string) (*Managed, bool) {
	for i := range r.Sessions {
		if r.Sessions[i].Name == name {
			return &r.Sessions[i], true
		}
	}
	return nil, false
}

// ByID finds a managed session by conversation id.
func (r *Registry) ByID(id string) (*Managed, bool) {
	for i := range r.Sessions {
		if r.Sessions[i].ID == id {
			return &r.Sessions[i], true
		}
	}
	return nil, false
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,47}$`)

// CheckName reports why a name can't be used, or nil.
func CheckName(name string) error {
	if !validName.MatchString(name) {
		return fmt.Errorf("names use lowercase letters, digits, '-', '_' or '.', and start with a letter or digit (got %q)", name)
	}
	return nil
}

// Add adopts a session under a name.
func (r *Registry) Add(m Managed) error {
	if err := CheckName(m.Name); err != nil {
		return err
	}
	if _, ok := r.ByName(m.Name); ok {
		return fmt.Errorf("the name %q is already used", m.Name)
	}
	if other, ok := r.ByID(m.ID); ok {
		return fmt.Errorf("this session is already managed as %q", other.Name)
	}
	if m.Added.IsZero() {
		m.Added = time.Now().UTC()
	}
	r.Sessions = append(r.Sessions, m)
	return nil
}

// Rename gives a managed session a new name and points its children at it.
// The conversation and everything else stay the same.
func (r *Registry) Rename(old, name string) (*Managed, error) {
	m, ok := r.ByName(old)
	if !ok {
		return nil, fmt.Errorf("no managed session named %q on this machine", old)
	}
	if name == old {
		return m, nil
	}
	if err := CheckName(name); err != nil {
		return nil, err
	}
	if _, taken := r.ByName(name); taken {
		return nil, fmt.Errorf("the name %q is already used", name)
	}
	m.PrevName, m.Name = old, name
	for i := range r.Sessions {
		if r.Sessions[i].Parent == old {
			r.Sessions[i].Parent = name
		}
	}
	return m, nil
}

// Remove stops managing a session. The conversation itself is untouched.
func (r *Registry) Remove(name string) (Managed, error) {
	for i, m := range r.Sessions {
		if m.Name == name {
			r.Sessions = append(r.Sessions[:i], r.Sessions[i+1:]...)
			return m, nil
		}
	}
	return Managed{}, fmt.Errorf("no managed session named %q", name)
}

// SuggestName makes a name from a session's title or folder, unique in the
// registry: "fix the login bug" -> "fix-the-login-bug".
func (r *Registry) SuggestName(title, project string) string {
	base := slug(title)
	if base == "" {
		base = slug(project)
	}
	if base == "" {
		base = "session"
	}
	name := base
	for i := 2; ; i++ {
		if _, taken := r.ByName(name); !taken {
			return name
		}
		name = fmt.Sprintf("%s-%d", base, i)
	}
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, c := range strings.ToLower(s) {
		ok := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		switch {
		case ok:
			b.WriteRune(c)
			dash = false
		case b.Len() > 0 && !dash:
			b.WriteByte('-')
			dash = true
		}
		if b.Len() >= 32 {
			break
		}
	}
	return strings.Trim(b.String(), "-")
}
