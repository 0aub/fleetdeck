package engines

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/0aub/fleetdeck/internal/claude"
	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/note"
)

// TurnTimeout bounds one headless worker turn. Coding turns can run test
// suites and multi-file edits, so this is generous.
const TurnTimeout = 30 * time.Minute

// TurnItem is one queued brief or message waiting for a turn-based session.
type TurnItem struct {
	From     string    `json:"from"`
	By       string    `json:"by,omitempty"`
	Text     string    `json:"text"`
	Wrapped  string    `json:"wrapped"`
	ReportTo string    `json:"report_to,omitempty"`
	At       time.Time `json:"at"`
}

// TurnOutcome stores the latest completed turn metadata for a managed session,
// so the board immediately reflects its reply and engine conversation ID.
type TurnOutcome struct {
	SessionID       string    `json:"session_id"`
	HasConversation bool      `json:"has_conversation"`
	LastReply       string    `json:"last_reply,omitempty"`
	LastError       string    `json:"last_error,omitempty"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// TurnSpec describes the session executing a turn.
type TurnSpec struct {
	Name    string
	ID      string
	Cwd     string
	Engine  string
	Sandbox string
	Parent  string
}

func inboxDir(name string) string    { return filepath.Join(config.Dir(), "inbox", name) }
func outcomeDir() string             { return filepath.Join(config.Dir(), "turns-last") }
func outcomePath(name string) string { return filepath.Join(outcomeDir(), name+".json") }
func turnLogPath() string            { return filepath.Join(config.Dir(), "turns.log") }

// LastOutcome reads the last recorded turn result for session name, if any.
func LastOutcome(name string) (TurnOutcome, bool) {
	b, err := os.ReadFile(outcomePath(name))
	if err != nil {
		return TurnOutcome{}, false
	}
	var out TurnOutcome
	if json.Unmarshal(b, &out) != nil {
		return TurnOutcome{}, false
	}
	return out, true
}

// SaveOutcome atomically records the latest turn result for session name.
func SaveOutcome(name string, out TurnOutcome) error {
	if err := os.MkdirAll(outcomeDir(), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(outcomePath(name), append(b, '\n'), 0o600)
}

// MoveSessionFiles renames turn state and inbox folders when a session is renamed.
func MoveSessionFiles(oldName, newName string) {
	if oldName == "" || newName == "" || oldName == newName {
		return
	}
	_ = os.Rename(outcomePath(oldName), outcomePath(newName))
	_ = os.Rename(inboxDir(oldName), inboxDir(newName))
	_ = os.Rename(TurnRunPath(oldName), TurnRunPath(newName))
}

// HasPendingInbox reports whether session name has queued briefs waiting.
func HasPendingInbox(name string) bool {
	files, _ := filepath.Glob(filepath.Join(inboxDir(name), "*.json"))
	return len(files) > 0
}

// CheckBinary ensures the CLI for a turn-based engine is installed before
// starting or queueing work for it.
func CheckBinary(cfg config.Config, engine string) error {
	eng := Effective(engine)
	switch eng {
	case EngineCodex:
		bin := CodexBin(cfg)
		if _, err := exec.LookPath(bin); err != nil {
			if st, serr := os.Stat(bin); serr != nil || st.IsDir() {
				return fmt.Errorf("codex is not installed or not on PATH (looked for %s); install OpenAI Codex CLI or set `fleetdeck config codex PATH`", bin)
			}
		}
	case EngineAgy:
		bin := AgyBin(cfg)
		if _, err := exec.LookPath(bin); err != nil {
			if st, serr := os.Stat(bin); serr != nil || st.IsDir() {
				return fmt.Errorf("agy is not installed or not on PATH (looked for %s); install Antigravity CLI or set `fleetdeck config agy PATH`", bin)
			}
		}
	}
	return nil
}

// EnqueueTurn puts a message in the session's inbox and ensures a detached
// `fleetdeck run-turn NAME` worker is draining it. When self is empty (in
// unit tests), the item is queued without spawning a background process.
func EnqueueTurn(self, name string, item TurnItem) error {
	dir := inboxDir(name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if item.At.IsZero() {
		item.At = time.Now().UTC()
	}
	file := filepath.Join(dir, fmt.Sprintf("%020d-%d.json", item.At.UnixNano(), os.Getpid()))
	b, err := json.MarshalIndent(item, "", "  ")
	if err != nil {
		return err
	}
	if err := config.WriteFileAtomic(file, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if self == "" {
		return nil
	}
	return EnsureTurnWorker(self, name)
}

// EnsureTurnWorker starts `self run-turn name` detached if not already active.
func EnsureTurnWorker(self, name string) error {
	if ActiveTurnPID(name) > 0 {
		return nil
	}
	if err := os.MkdirAll(config.Dir(), 0o755); err != nil {
		return err
	}
	logf, err := os.OpenFile(turnLogPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer logf.Close()
	cmd := exec.Command(self, "run-turn", name)
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

// StopTurn stops any active headless turn for session name and clears queued
// messages so it stays quiet until started or messaged again.
func StopTurn(name string) error {
	_ = os.RemoveAll(inboxDir(name))
	pid := ActiveTurnPID(name)
	_ = os.Remove(TurnRunPath(name))
	if pid <= 0 {
		return nil
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return nil
	}
	_ = terminateProcess(p)
	for i := 0; i < 20 && claude.ProcessAlive(pid); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}

// TurnReport describes one finished turn so the caller can update registry
// IDs and forward reports back to a parent lead.
type TurnReport struct {
	Item      TurnItem
	SessionID string
	Reply     string
	Err       error
}

// DrainTurns claims the session's turn lock and runs every queued item in
// chronological order, invoking onTurn after each one.
func DrainTurns(cfg config.Config, spec TurnSpec, onTurn func(TurnReport)) error {
	if pid := ActiveTurnPID(spec.Name); pid > 0 && pid != os.Getpid() {
		return nil // another worker is already draining this session
	}
	if err := os.MkdirAll(turnsDir(), 0o700); err != nil {
		return err
	}
	writeLock := func(id string) error {
		tr := TurnRunning{
			PID:       os.Getpid(),
			SessionID: id,
			Name:      spec.Name,
			Engine:    Effective(spec.Engine),
			Cwd:       spec.Cwd,
			StartedAt: time.Now().UTC(),
		}
		b, _ := json.Marshal(tr)
		return config.WriteFileAtomic(TurnRunPath(spec.Name), b, 0o600)
	}
	if err := writeLock(spec.ID); err != nil {
		return err
	}
	defer os.Remove(TurnRunPath(spec.Name))

	for {
		files, _ := filepath.Glob(filepath.Join(inboxDir(spec.Name), "*.json"))
		if len(files) == 0 {
			return nil
		}
		sort.Strings(files)
		next := files[0]
		b, err := os.ReadFile(next)
		_ = os.Remove(next)
		if err != nil {
			continue
		}
		var item TurnItem
		if json.Unmarshal(b, &item) != nil {
			continue
		}
		_ = writeLock(spec.ID)
		newID, reply, turnErr := ExecTurn(cfg, spec, item)
		if newID != "" && newID != spec.ID {
			spec.ID = newID
			_ = writeLock(spec.ID)
		}
		if onTurn != nil {
			onTurn(TurnReport{Item: item, SessionID: spec.ID, Reply: reply, Err: turnErr})
		}
	}
}

// ExecTurn runs a single headless turn of Codex or Antigravity and records
// its outcome.
func ExecTurn(cfg config.Config, spec TurnSpec, item TurnItem) (sessionID, reply string, err error) {
	note.Prepare(spec.Cwd)
	prompt := buildTurnPrompt(spec, item)
	ctx, cancel := context.WithTimeout(context.Background(), TurnTimeout)
	defer cancel()

	prev, hasPrev := LastOutcome(spec.Name)
	curID := spec.ID
	if hasPrev && prev.SessionID != "" {
		curID = prev.SessionID
	}

	switch Effective(spec.Engine) {
	case EngineCodex:
		hasConv := (hasPrev && prev.HasConversation) || FindCodexTranscript(config.CodexDir(), curID) != ""
		sessionID, reply, err = execCodexTurn(ctx, cfg, spec, curID, hasConv, prompt)
	case EngineAgy:
		hasConv := (hasPrev && prev.HasConversation) || FindAgyTranscript(config.AgyDir(), curID) != ""
		sessionID, reply, err = execAgyTurn(ctx, cfg, spec, curID, hasConv, prompt)
	default:
		return curID, "", fmt.Errorf("engine %q does not use headless turns", spec.Engine)
	}

	if sessionID == "" {
		sessionID = curID
	}
	now := time.Now().UTC()
	out := TurnOutcome{
		SessionID:       sessionID,
		HasConversation: hasPrev && prev.HasConversation || err == nil,
		LastReply:       reply,
		UpdatedAt:       now,
	}
	if out.LastReply == "" && hasPrev {
		out.LastReply = prev.LastReply
	}
	if err != nil {
		out.LastError = err.Error()
		if out.LastReply == "" {
			out.LastReply = "Turn error: " + err.Error()
		}
	}
	_ = SaveOutcome(spec.Name, out)
	return sessionID, reply, err
}

func buildTurnPrompt(spec TurnSpec, item TurnItem) string {
	body := strings.TrimSpace(item.Wrapped)
	if body == "" {
		body = strings.TrimSpace(item.Text)
	}
	if spec.Cwd == "" {
		return body
	}
	eng := Effective(spec.Engine)
	header := note.InstructionsFor(eng, note.Path(spec.Cwd, spec.Name), spec.Name) +
		" " + note.RoleInstructionsFor(eng, spec.Name, spec.Parent)
	return header + "\n\n" + body
}

func workDir(cwd string) string {
	if cwd != "" {
		if st, err := os.Stat(cwd); err == nil && st.IsDir() {
			return cwd
		}
	}
	home, _ := os.UserHomeDir()
	return home
}

func codexSandboxArgs(sandbox string) []string {
	switch EffectiveSandbox(sandbox) {
	case SandboxReadOnly:
		return []string{"--sandbox", "read-only"}
	case SandboxOff:
		return []string{"--dangerously-bypass-approvals-and-sandbox"}
	default:
		return []string{"--sandbox", "workspace-write"}
	}
}

func agySandboxArgs(sandbox string) []string {
	switch EffectiveSandbox(sandbox) {
	case SandboxReadOnly:
		return []string{"--mode", "plan", "--sandbox"}
	case SandboxOff:
		return []string{"--dangerously-skip-permissions"}
	default:
		return []string{"--mode", "auto", "--sandbox"}
	}
}

func execCodexTurn(ctx context.Context, cfg config.Config, spec TurnSpec, curID string, resume bool, prompt string) (string, string, error) {
	bin := CodexBin(cfg)
	run := func(args []string) (string, error) {
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = workDir(spec.Cwd)
		cmd.Stdin = strings.NewReader(prompt)
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		err := cmd.Run()
		return out.String(), err
	}

	var base []string
	base = append(base, "exec", "--json")
	withSandbox := append(append([]string{}, base...), codexSandboxArgs(spec.Sandbox)...)
	withSandbox = append(withSandbox, cfg.CodexArgs...)

	var raw string
	var err error
	if resume && curID != "" {
		args := append(append([]string{}, withSandbox...), "resume", curID, "-")
		raw, err = run(args)
		if err != nil && ctx.Err() == nil && (strings.Contains(raw, "--sandbox") || strings.Contains(raw, "unexpected argument")) {
			// Some Codex versions reject --sandbox on `exec resume` because resume inherits the session's policy.
			fallback := append(append([]string{}, base...), cfg.CodexArgs...)
			fallback = append(fallback, "resume", curID, "-")
			raw, err = run(fallback)
		}
	} else {
		args := append(append([]string{}, withSandbox...), "-")
		raw, err = run(args)
	}
	if ctx.Err() != nil {
		return curID, "", fmt.Errorf("codex turn timed out after %s", TurnTimeout)
	}

	threadID, reply, streamErr := parseCodexExecOutput(raw)
	if threadID == "" {
		threadID = curID
	}
	if streamErr != "" && err != nil {
		return threadID, reply, errors.New(streamErr)
	}
	if err != nil && reply == "" {
		msg := strings.TrimSpace(raw)
		if msg == "" {
			msg = err.Error()
		}
		return threadID, "", fmt.Errorf("codex exec: %s", clipOneLine(msg, 300))
	}
	return threadID, reply, nil
}

func parseCodexExecOutput(raw string) (threadID, reply, errMsg string) {
	var messages []string
	parsedJSON := false
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] != '{' {
			continue
		}
		var ev struct {
			Type     string `json:"type"`
			ThreadID string `json:"thread_id"`
			Message  string `json:"message"`
			Error    struct {
				Message string `json:"message"`
			} `json:"error"`
			Item struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"item"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		parsedJSON = true
		switch ev.Type {
		case "thread.started":
			if ev.ThreadID != "" {
				threadID = ev.ThreadID
			}
		case "item.completed":
			if (ev.Item.Type == "agent_message" || ev.Item.Type == "message") && strings.TrimSpace(ev.Item.Text) != "" {
				messages = append(messages, strings.TrimSpace(ev.Item.Text))
			}
		case "error", "turn.failed":
			if ev.Error.Message != "" {
				errMsg = ev.Error.Message
			} else if ev.Message != "" {
				errMsg = ev.Message
			}
		}
	}
	if len(messages) > 0 {
		reply = messages[len(messages)-1]
	} else if !parsedJSON {
		reply = strings.TrimSpace(raw)
	}
	return threadID, reply, errMsg
}

func execAgyTurn(ctx context.Context, cfg config.Config, spec TurnSpec, curID string, resume bool, prompt string) (string, string, error) {
	bin := AgyBin(cfg)
	var args []string
	if resume && curID != "" {
		args = append(args, "--conversation", curID)
	}
	args = append(args, agySandboxArgs(spec.Sandbox)...)
	args = append(args, cfg.AgyArgs...)
	args = append(args, "--output-format", "json", "-p", prompt)

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = workDir(spec.Cwd)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	raw := out.String()
	if ctx.Err() != nil {
		return curID, "", fmt.Errorf("agy turn timed out after %s", TurnTimeout)
	}

	convID, reply, agyErr := parseAgyPrintOutput(raw)
	if convID == "" {
		convID = curID
	}
	if agyErr != "" && err != nil {
		return convID, reply, errors.New(agyErr)
	}
	if err != nil && reply == "" {
		msg := strings.TrimSpace(raw)
		if msg == "" {
			msg = err.Error()
		}
		return convID, "", fmt.Errorf("agy -p: %s", clipOneLine(msg, 300))
	}
	return convID, reply, nil
}

func parseAgyPrintOutput(raw string) (convID, reply, errMsg string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", ""
	}
	type envelope struct {
		ConversationID string `json:"conversation_id"`
		SessionID      string `json:"session_id"`
		Status         string `json:"status"`
		Response       string `json:"response"`
		Result         string `json:"result"`
		Error          string `json:"error"`
	}
	// Single JSON envelope (or JSON preceded by CLI warnings on stderr).
	if idx := strings.LastIndex(trimmed, "\n{"); idx >= 0 {
		var env envelope
		if json.Unmarshal([]byte(trimmed[idx+1:]), &env) == nil && (env.Response != "" || env.Result != "" || env.ConversationID != "" || env.Status != "") {
			return firstNonEmpty(env.ConversationID, env.SessionID), strings.TrimSpace(firstNonEmpty(env.Response, env.Result)), env.Error
		}
	}
	var env envelope
	if json.Unmarshal([]byte(trimmed), &env) == nil && (env.Response != "" || env.Result != "" || env.ConversationID != "" || env.Status != "") {
		return firstNonEmpty(env.ConversationID, env.SessionID), strings.TrimSpace(firstNonEmpty(env.Response, env.Result)), env.Error
	}
	// Fallback for stream-json NDJSON lines.
	parsedJSON := false
	for _, line := range strings.Split(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] != '{' {
			continue
		}
		var ev envelope
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		parsedJSON = true
		if id := firstNonEmpty(ev.ConversationID, ev.SessionID); id != "" {
			convID = id
		}
		if r := strings.TrimSpace(firstNonEmpty(ev.Response, ev.Result)); r != "" {
			reply = r
		}
		if ev.Error != "" {
			errMsg = ev.Error
		}
	}
	if !parsedJSON {
		reply = trimmed
	}
	return convID, reply, errMsg
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func clipOneLine(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > maxLen {
		return string(r[:maxLen]) + "…"
	}
	return s
}
