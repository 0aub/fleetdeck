package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const fixture = `{"type":"user","cwd":"/home/u/code/app","timestamp":"2026-12-12T10:00:00Z","message":{"role":"user","content":"fix the login bug"}}
{"type":"assistant","timestamp":"2026-12-12T10:00:05Z","message":{"role":"assistant","content":[{"type":"text","text":"Looking at it."},{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"/home/u/code/app/login.go"}}]}}
{"type":"user","timestamp":"2026-12-12T10:00:06Z","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"..."}]}}
{"type":"assistant","isSidechain":true,"timestamp":"2026-12-12T10:00:07Z","message":{"role":"assistant","content":[{"type":"text","text":"subagent text"}]}}
{"type":"assistant","timestamp":"2026-12-12T10:01:00Z","message":{"role":"assistant","content":[{"type":"text","text":"Fixed. Should I also add a test?"},{"type":"tool_use","id":"t2","name":"Edit","input":{"file_path":"/home/u/code/lib/auth.go"}}]}}
{"type":"summary","summary":"Login bug fix"}
{"type":"custom-title","customTitle":"app-login"}
`

func writeFixture(t *testing.T, dir, project, id, body string) string {
	t.Helper()
	p := filepath.Join(dir, "projects", project, id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadSession(t *testing.T) {
	dir := t.TempDir()
	p := writeFixture(t, dir, "-home-u-code-app", "abc", fixture)
	s, err := ReadSession(p)
	if err != nil {
		t.Fatal(err)
	}
	checks := map[string][2]string{
		"id":    {s.ID, "abc"},
		"cwd":   {s.Cwd, "/home/u/code/app"},
		"title": {s.Title, "app-login"},
		"first": {s.FirstPrompt, "fix the login bug"},
		"reply": {s.LastReply, "Fixed. Should I also add a test?"},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s: got %q want %q", name, c[0], c[1])
		}
	}
	if !s.PendingTool {
		t.Error("t2 has no result yet, PendingTool should be true")
	}
	if len(s.Touched) != 2 {
		t.Errorf("want 2 touched files, got %v", s.Touched)
	}
	if s.LastReplyAt.IsZero() {
		t.Error("LastReplyAt not set")
	}
}

func TestDiscoverSkipsOldAndAgents(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "p", "new", fixture)
	old := writeFixture(t, dir, "p", "old", fixture)
	writeFixture(t, dir, "p", "agent-x", fixture)
	past := time.Now().Add(-10 * 24 * time.Hour)
	os.Chtimes(old, past, past)
	got, err := Discover(dir, time.Now().Add(-3*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "new" {
		t.Fatalf("want only 'new', got %+v", got)
	}
}

func TestDiscoverSkipsOneShotRuns(t *testing.T) {
	dir := t.TempDir()
	writeFixture(t, dir, "p", "real", fixture)
	writeFixture(t, dir, "p", "relay", `{"type":"user","cwd":"/home/u","message":{"role":"user","content":"You are a message relay and nothing else. Use the SendMessage tool"}}`+"\n")
	writeFixture(t, dir, "p", "print", `{"type":"user","cwd":"/home/u","entrypoint":"sdk-cli","message":{"role":"user","content":"summarize this"}}`+"\n")
	got, err := Discover(dir, time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "real" {
		t.Fatalf("want only the real session, got %d: %+v", len(got), got)
	}
}

func TestReadSessionIncremental(t *testing.T) {
	dir := t.TempDir()
	lines := strings.SplitAfter(fixture, "\n")
	path := filepath.Join(dir, "s.jsonl")
	os.WriteFile(path, []byte(lines[0]+lines[1]), 0o644)
	first, err := ReadSession(path)
	if err != nil || first.FirstPrompt != "fix the login bug" || !first.PendingTool {
		t.Fatalf("first read: %+v %v", first, err)
	}
	// the rest arrives, the last line in two halves
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	rest := strings.Join(lines[2:], "")
	f.WriteString(rest[:len(rest)-10])
	f.Close()
	ReadSession(path)
	f, _ = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(rest[len(rest)-10:])
	f.Close()
	got, _ := ReadSession(path)

	cacheMu.Lock()
	delete(cache, path)
	cacheMu.Unlock()
	want, _ := ReadSession(path)
	if got.Title != want.Title || got.LastReply != want.LastReply || got.PendingTool != want.PendingTool ||
		strings.Join(got.Touched, ",") != strings.Join(want.Touched, ",") || got.Title != "app-login" {
		t.Fatalf("incremental read differs:\n got %+v\nwant %+v", got, want)
	}
	// a rewritten (shorter) file is read again from the start
	os.WriteFile(path, []byte(lines[0]), 0o644)
	if s, _ := ReadSession(path); s.LastReply != "" || s.Title != "fix the login bug" {
		t.Fatalf("rewrite not noticed: %+v", s)
	}
}

func TestCacheSurvivesRuns(t *testing.T) {
	dir := t.TempDir()
	lines := strings.SplitAfter(fixture, "\n")
	path := filepath.Join(dir, "s.jsonl")
	os.WriteFile(path, []byte(strings.Join(lines[:3], "")), 0o644)
	ReadSession(path)
	store := filepath.Join(dir, "cache.json")
	if err := SaveCache(store, func(p string, b []byte) error { return os.WriteFile(p, b, 0o644) }); err != nil {
		t.Fatal(err)
	}
	// a new run: empty memory, cache from disk, then the rest of the file
	cacheMu.Lock()
	cache = map[string]*parsed{}
	cacheMu.Unlock()
	LoadCache(store)
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	f.WriteString(strings.Join(lines[3:], ""))
	f.Close()
	got, _ := ReadSession(path)

	cacheMu.Lock()
	cache = map[string]*parsed{}
	cacheMu.Unlock()
	want, _ := ReadSession(path)
	if got.Title != want.Title || got.LastReply != want.LastReply || got.FirstPrompt != want.FirstPrompt ||
		strings.Join(got.Touched, ",") != strings.Join(want.Touched, ",") || got.PendingTool != want.PendingTool {
		t.Fatalf("resumed parse differs:\n got %+v\nwant %+v", got, want)
	}
}

func TestRewriteSameSizeNoticed(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	a := `{"type":"user","cwd":"/a","message":{"role":"user","content":"aaaa"}}` + "\n"
	b := `{"type":"user","cwd":"/b","message":{"role":"user","content":"bbbbbbbb"}}` + "\n"
	os.WriteFile(path, []byte(a), 0o644)
	ReadSession(path)
	os.WriteFile(path, []byte(b), 0o644) // longer, different: a plain size check would resume
	if s, _ := ReadSession(path); s.Cwd != "/b" || s.FirstPrompt != "bbbbbbbb" {
		t.Fatalf("rewrite missed: %+v", s)
	}
}
