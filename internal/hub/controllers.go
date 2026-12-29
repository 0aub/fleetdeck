package hub

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/fleet"
)

// Controller is a Claude chat allowed to send requests through the hub.
type Controller struct {
	// Scope lists the sessions it may reach, checked in order:
	//   "*"               every session
	//   "web-*"         sessions whose name matches the pattern
	//   "project:web"   every session of a project
	//   "!web-legacy"   excludes, overriding earlier matches
	Scope []string  `json:"scope"`
	Added time.Time `json:"added"`
}

// Controllers is controllers.json on the hub's main branch.
type Controllers struct {
	Controllers map[string]Controller `json:"controllers"`
}

// LoadControllers reads controllers.json from a hub clone.
func LoadControllers(dir string) (Controllers, error) {
	c := Controllers{Controllers: map[string]Controller{}}
	b, err := os.ReadFile(filepath.Join(dir, "controllers.json"))
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, fmt.Errorf("controllers.json is not valid JSON: %w", err)
	}
	if c.Controllers == nil {
		c.Controllers = map[string]Controller{}
	}
	return c, nil
}

// Save writes controllers.json into a hub clone.
func (c Controllers) Save(dir string) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "controllers.json"), append(b, '\n'), 0o644)
}

// Names lists the controllers alphabetically.
func (c Controllers) Names() []string {
	out := make([]string, 0, len(c.Controllers))
	for n := range c.Controllers {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

var controllerName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,39}$`)

// CheckControllerName reports why a controller name can't be used.
func CheckControllerName(name string) error {
	if !controllerName.MatchString(name) {
		return fmt.Errorf("controller names use lowercase letters, digits, '-', '_' or '.' (got %q)", name)
	}
	if strings.HasPrefix(name, "fleetdeck") {
		return fmt.Errorf("names starting with \"fleetdeck\" are reserved")
	}
	return nil
}

// CheckScope reports why a scope pattern is invalid.
func CheckScope(p string) error {
	q := strings.TrimPrefix(p, "!")
	q = strings.TrimPrefix(q, "project:")
	q = strings.TrimPrefix(q, "engine:")
	if q == "" {
		return fmt.Errorf("empty scope pattern %q", p)
	}
	if _, err := path.Match(q, "x"); err != nil {
		return fmt.Errorf("bad scope pattern %q", p)
	}
	return nil
}

// Allows reports whether controller name may reach session e. Requests made
// by fleetdeck itself on one of your machines ("fleetdeck@<machine>") are
// always allowed.
func (c Controllers) Allows(name string, e fleet.Entry) bool {
	if strings.HasPrefix(name, "fleetdeck@") {
		return true
	}
	ctl, ok := c.Controllers[name]
	if !ok {
		return false
	}
	return scopeAllows(ctl.Scope, e)
}

func scopeAllows(scope []string, e fleet.Entry) bool {
	allowed := false
	for _, p := range scope {
		neg := strings.HasPrefix(p, "!")
		p = strings.TrimPrefix(p, "!")
		if matchScope(p, e) {
			allowed = !neg
		}
	}
	return allowed
}

func matchScope(p string, e fleet.Entry) bool {
	if proj, ok := strings.CutPrefix(p, "project:"); ok {
		m, _ := path.Match(proj, e.Project)
		return m
	}
	if eng, ok := strings.CutPrefix(p, "engine:"); ok {
		m, _ := path.Match(eng, e.EngineName())
		return m
	}
	m, _ := path.Match(p, e.Name)
	return m
}
