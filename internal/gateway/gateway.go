// Package gateway exposes fleetdeck over HTTP so any personal AI agent —
// Meta Muse, Hermes, OpenClaw, ChatGPT Actions, Antigravity, Codex, mobile
// shortcuts or custom webhooks — can see and steer sessions across all
// machines without touching Claude Duet's features.
//
// It serves both:
//   - a clean REST JSON API (/api/v1/*) with an OpenAPI 3.1 spec (/openapi.json)
//     for custom agent connectors (such as Meta Muse Custom Connectors);
//   - MCP Streamable HTTP (POST /mcp) for remote or local MCP clients.
package gateway

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/actions"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/engines"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/hub"
	"github.com/0aub/fleetdeck/internal/mcp"
	"github.com/0aub/fleetdeck/internal/syncer"
)

// DefaultListen is localhost-only, so nothing outside this computer can reach
// the gateway unless the user explicitly binds another address or tunnel.
const DefaultListen = "127.0.0.1:8420"

// TokenPath is where the gateway's Bearer token is kept (mode 0600).
func TokenPath() string { return filepath.Join(config.Dir(), "api-token") }

// EnsureToken loads the saved gateway Bearer token, or creates a random
// 256-bit one if none exists yet.
func EnsureToken() (string, error) {
	if b, err := os.ReadFile(TokenPath()); err == nil {
		if tok := strings.TrimSpace(string(b)); tok != "" {
			return tok, nil
		}
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	tok := "fd_" + hex.EncodeToString(raw[:])
	if err := os.MkdirAll(config.Dir(), 0o700); err != nil {
		return "", err
	}
	if err := config.WriteFileAtomic(TokenPath(), []byte(tok+"\n"), 0o600); err != nil {
		return "", err
	}
	return tok, nil
}

// Options configures a gateway server instance.
type Options struct {
	Token       string         // required Bearer token for /api/v1/* and /mcp
	As          string         // optional controller name from controllers.json
	Version     string         // fleetdeck version string
	PublicURL   string         // base URL advertised in /openapi.json
	MCP         *mcp.Server    // optional MCP server mounted at POST /mcp
	Runner      actions.Runner // nil uses actions.Live
	QueueRemote func(session, from, by, action, text string) error
}

// Handler returns an http.Handler serving the REST API, OpenAPI spec and
// Streamable HTTP MCP endpoint.
func Handler(opts Options) http.Handler {
	g := &server{opts: opts}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", g.handleHealth)
	mux.HandleFunc("/openapi.json", g.handleOpenAPI)
	mux.HandleFunc("/openapi-github.json", g.handleGitHubOpenAPI)
	mux.HandleFunc("/mcp", g.requireAuth(g.handleMCP))
	mux.HandleFunc("/api/v1/status", g.requireAuth(g.handleStatus))
	mux.HandleFunc("/api/v1/board", g.requireAuth(g.handleBoard))
	mux.HandleFunc("/api/v1/requests", g.requireAuth(g.handleRequests))
	mux.HandleFunc("/api/v1/sessions/", g.requireAuth(g.handleSessions))
	return mux
}

type server struct {
	opts Options
}

func (s *server) requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.opts.Token == "" {
			writeError(w, http.StatusInternalServerError, "gateway token is not configured")
			return
		}
		got := bearerFrom(r)
		if len(got) != len(s.opts.Token) || subtle.ConstantTimeCompare([]byte(got), []byte(s.opts.Token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="fleetdeck"`)
			writeError(w, http.StatusUnauthorized, "missing or invalid Bearer token")
			return
		}
		next(w, r)
	}
}

func bearerFrom(r *http.Request) string {
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); auth != "" {
		if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
			return strings.TrimSpace(auth[7:])
		}
	}
	return strings.TrimSpace(r.Header.Get("X-Fleetdeck-Token"))
}

func (s *server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"service": "fleetdeck",
		"version": s.opts.Version,
	})
}

func (s *server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	baseURL := s.opts.PublicURL
	if baseURL == "" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		host := r.Host
		if host == "" {
			host = DefaultListen
		}
		baseURL = scheme + "://" + host
	}
	spec := OpenAPISpec(baseURL, s.opts.Version)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(spec)
}

func (s *server) handleGitHubOpenAPI(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.Load()
	if err != nil || cfg.Hub == "" || !strings.Contains(cfg.Hub, "/") || strings.HasPrefix(cfg.Hub, "/") {
		writeError(w, http.StatusBadRequest, "connect a GitHub hub (OWNER/REPO) first to generate a GitHub OpenAPI spec")
		return
	}
	ctlName := s.opts.As
	if ctlName == "" {
		ctlName = r.URL.Query().Get("controller")
	}
	if ctlName == "" {
		ctlName = "muse"
	}
	spec := GitHubOpenAPISpec(cfg.Hub, ctlName)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(spec)
}

func (s *server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if s.opts.MCP == nil {
		writeError(w, http.StatusNotFound, "MCP endpoint is not enabled")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeError(w, http.StatusMethodNotAllowed, "POST JSON-RPC 2.0 requests to /mcp")
		return
	}
	if s.opts.MCP.Client == "" {
		if agent := strings.TrimSpace(r.Header.Get("X-Agent-Name")); agent != "" {
			s.opts.MCP.Client = agent
		} else if ua := strings.TrimSpace(r.UserAgent()); ua != "" {
			s.opts.MCP.Client = ua
		}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	resp, code := s.opts.MCP.HandleJSON(body)
	if code == http.StatusAccepted || len(resp) == 0 {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_, _ = w.Write(append(resp, '\n'))
}

type view struct {
	cfg   config.Config
	reg   *fleet.Registry
	local []fleet.Entry
	all   []fleet.Entry
	cache syncer.Cache
	ctl   hub.Controllers
	from  string
	now   time.Time
}

func (s *server) loadView() (*view, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	reg, err := fleet.LoadRegistry()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	local, newColors, err := fleet.Collect(&cfg, reg, now)
	if err != nil {
		return nil, err
	}
	if newColors {
		_ = cfg.Save()
	}

	v := &view{
		cfg:   cfg,
		reg:   reg,
		local: local,
		all:   local,
		from:  "fleetdeck@" + cfg.Machine,
		now:   now,
	}
	if cfg.Hub != "" {
		v.cache = syncer.LoadCache()
		v.all = syncer.Merge(local, cfg.Machine, v.cache)
		v.ctl, _ = hub.LoadControllers(hub.New(cfg.Hub, config.Dir()).Dir)
	}
	reg.MarkArchived(v.all)
	visible := make([]fleet.Entry, 0, len(v.all))
	for _, e := range v.all {
		if !e.Archived {
			visible = append(visible, e)
		}
	}
	v.all = visible

	if s.opts.As != "" {
		v.from = s.opts.As
		if cfg.Hub == "" {
			return nil, errors.New("--as controller scoping requires a connected hub")
		}
		if _, ok := v.ctl.Controllers[s.opts.As]; !ok {
			return nil, fmt.Errorf("controller %q is not registered in controllers.json", s.opts.As)
		}
		scoped := make([]fleet.Entry, 0, len(v.all))
		for _, e := range v.all {
			if v.ctl.Allows(s.opts.As, e) {
				scoped = append(scoped, e)
			}
		}
		v.all = scoped
	}
	return v, nil
}

// SessionDTO is the clean JSON representation of a session for personal agents.
type SessionDTO struct {
	Name         string    `json:"name"`
	ID           string    `json:"id"`
	Engine       string    `json:"engine"`
	Role         string    `json:"role,omitempty"`
	Parent       string    `json:"parent,omitempty"`
	Managed      bool      `json:"managed"`
	Machine      string    `json:"machine"`
	Project      string    `json:"project"`
	Repo         string    `json:"repo,omitempty"`
	State        string    `json:"state"`
	Sandbox      string    `json:"sandbox,omitempty"`
	Title        string    `json:"title,omitempty"`
	LastReply    string    `json:"last_reply,omitempty"`
	LastActivity time.Time `json:"last_activity"`
	Touches      []string  `json:"touches,omitempty"`
	Note         any       `json:"note,omitempty"`
}

func toDTO(e fleet.Entry, clipReply int) SessionDTO {
	reply := e.LastReply
	if e.StatusOnly {
		reply = ""
	} else if clipReply > 0 {
		if r := []rune(reply); len(r) > clipReply {
			reply = string(r[:clipReply]) + "…"
		}
	}
	dto := SessionDTO{
		Name:         e.Name,
		ID:           e.ID,
		Engine:       engines.Effective(e.Engine),
		Role:         e.Role(),
		Parent:       e.Parent,
		Managed:      e.Managed,
		Machine:      e.Machine,
		Project:      e.Project,
		Repo:         e.Repo,
		State:        e.State.Label(),
		Sandbox:      e.Sandbox,
		Title:        e.Title,
		LastReply:    reply,
		LastActivity: e.LastActivity,
		Touches:      e.Touches,
	}
	if e.Note != nil {
		dto.Note = e.Note
	}
	return dto
}

func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}
	v, err := s.loadView()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	byMachine := map[string][]fleet.Entry{}
	for _, e := range v.all {
		byMachine[e.Machine] = append(byMachine[e.Machine], e)
	}
	var remotes []hub.Remote
	for m, es := range byMachine {
		updated := v.now
		for _, rem := range v.cache.Remotes {
			if rem.Machine.Name == m && !rem.Machine.Updated.IsZero() {
				updated = rem.Machine.Updated
			}
		}
		remotes = append(remotes, hub.Remote{
			Machine:  hub.Machine{Name: m, Updated: updated, Sessions: len(es)},
			Sessions: es,
		})
	}
	sort.Slice(remotes, func(i, j int) bool { return remotes[i].Machine.Name < remotes[j].Machine.Name })
	md, _ := hub.StatusMarkdown(remotes, v.now, v.cfg.Location())
	if r.URL.Query().Get("format") == "markdown" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(md))
		return
	}

	var needsYou []map[string]string
	for _, e := range v.all {
		switch {
		case e.Note != nil && meaningfulNote(e.Note.Needs):
			needsYou = append(needsYou, map[string]string{
				"session": e.Name, "project": e.Project, "machine": e.Machine,
				"engine": engines.Effective(e.Engine), "reason": e.Note.Needs,
			})
		case e.State == fleet.Waiting:
			needsYou = append(needsYou, map[string]string{
				"session": e.Name, "project": e.Project, "machine": e.Machine,
				"engine": engines.Effective(e.Engine), "reason": firstLineOf(e.LastReply),
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"machine":        v.cfg.Machine,
		"updated":        v.now.UTC(),
		"sessions_count": len(v.all),
		"needs_you":      needsYou,
		"markdown":       md,
	})
}

func (s *server) handleBoard(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}
	v, err := s.loadView()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var waiting, sessions []SessionDTO
	machines := map[string]bool{}
	for _, e := range v.all {
		machines[e.Machine] = true
		dto := toDTO(e, 600)
		sessions = append(sessions, dto)
		if e.State == fleet.Waiting || (e.Note != nil && meaningfulNote(e.Note.Needs)) {
			waiting = append(waiting, dto)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"machine":        v.cfg.Machine,
		"machines_count": len(machines),
		"sessions_count": len(sessions),
		"waiting_count":  len(waiting),
		"updated":        v.now.UTC(),
		"waiting":        waiting,
		"sessions":       sessions,
	})
}

func (s *server) handleRequests(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "use GET")
		return
	}
	v, err := s.loadView()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	rs := actions.RecentResults()
	for _, rem := range v.cache.Remotes {
		if rem.Machine.Name != v.cfg.Machine {
			rs = append(rs, rem.Results...)
		}
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].At.After(rs[j].At) })
	if len(rs) > 25 {
		rs = rs[:25]
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": rs})
}

func (s *server) handleSessions(w http.ResponseWriter, r *http.Request) {
	tail := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/sessions/"), "/")
	if tail == "" {
		writeError(w, http.StatusNotFound, "missing session name")
		return
	}
	ref, actionName, hasAction := strings.Cut(tail, "/")
	v, err := s.loadView()
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !hasAction {
		if r.Method != http.MethodGet {
			writeError(w, http.StatusMethodNotAllowed, "use GET")
			return
		}
		e, ok := fleet.Find(v.all, ref)
		if !ok {
			writeError(w, http.StatusNotFound, fmt.Sprintf("no session %q in scope", ref))
			return
		}
		writeJSON(w, http.StatusOK, toDTO(e, 12000))
		return
	}

	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "use POST")
		return
	}
	var payload struct {
		Message string `json:"message"`
		From    string `json:"from"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&payload)
	}
	by := strings.TrimSpace(payload.From)
	if by == "" {
		by = strings.TrimSpace(r.Header.Get("X-Agent-Name"))
	}
	if by == "" {
		by = "personal agent"
	}

	var hubAct string
	switch actionName {
	case "send", "message":
		if strings.TrimSpace(payload.Message) == "" {
			writeError(w, http.StatusBadRequest, "message is required")
			return
		}
		hubAct = hub.ActMessage
	case "nudge":
		hubAct = hub.ActNudge
	case "restart":
		hubAct = hub.ActRestart
	case "stop":
		hubAct = hub.ActStop
	default:
		writeError(w, http.StatusNotFound, "unknown session action (use send, nudge, restart, or stop)")
		return
	}

	e, ok := fleet.Find(v.all, ref)
	if !ok {
		writeError(w, http.StatusNotFound, fmt.Sprintf("no session %q in scope", ref))
		return
	}

	if localEntry, isLocal := fleet.Find(v.local, e.ID); isLocal {
		run := s.opts.Runner
		if run == nil {
			run = actions.Live{Cfg: v.cfg}
		}
		res := actions.Do(v.from, by, hubAct, payload.Message, localEntry, v.ctl, v.cfg, v.reg, run)
		code := http.StatusOK
		if res.Result == hub.Refused {
			code = http.StatusForbidden
		} else if res.Result == hub.Failed {
			code = http.StatusBadGateway
		}
		writeJSON(w, code, map[string]any{
			"ok":      res.Result == hub.Delivered,
			"session": localEntry.Name,
			"machine": v.cfg.Machine,
			"action":  hubAct,
			"result":  res.Result,
			"detail":  res.Detail,
		})
		return
	}

	if e.State == fleet.Offline {
		writeError(w, http.StatusConflict, fmt.Sprintf("%s is on %s, which is disconnected", e.Name, e.Machine))
		return
	}
	if s.opts.QueueRemote == nil {
		writeError(w, http.StatusBadRequest, "remote machine requests require a connected hub")
		return
	}
	if err := s.opts.QueueRemote(e.Name, v.from, by, hubAct, payload.Message); err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"ok":      true,
		"session": e.Name,
		"machine": e.Machine,
		"action":  hubAct,
		"result":  "queued",
		"detail":  "queued on the hub; carried out on " + e.Machine + " within about a minute",
	})
}

func meaningfulNote(s string) bool {
	switch strings.ToLower(strings.TrimSpace(strings.TrimRight(s, "."))) {
	case "", "nothing", "none", "no", "-", "n/a":
		return false
	}
	return true
}

func firstLineOf(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			return t
		}
	}
	return ""
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]any{"ok": false, "error": msg})
}
