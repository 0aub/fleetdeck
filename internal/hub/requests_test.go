package hub

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRequestsListValidateFile(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	write := func(rel, content string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
	}
	write(NewRequestPath("api", ActMessage, at), RequestContent("duet", ActMessage, "Please run the tests.\nThen report."))
	write("requests/api/20261213-120100-x.md", "from: duet\naction: dance\n")
	write("requests/web/20261213-120200-n.md", "from: duet\naction: nudge\n")
	write("requests/web/notes.txt", "ignored")

	reqs, err := ListRequests(dir)
	if err != nil || len(reqs) != 3 {
		t.Fatalf("want 3 requests, got %d %v", len(reqs), err)
	}
	if r := reqs[0]; r.Session != "api" || r.From != "duet" || r.Action != ActMessage || r.Text != "Please run the tests.\nThen report." || r.Validate() != "" {
		t.Fatalf("message parsed wrong: %+v (%s)", r, r.Validate())
	}
	if reqs[1].Validate() == "" {
		t.Error("unknown action should not validate")
	}
	if reqs[2].Action != ActNudge || reqs[2].Validate() != "" {
		t.Errorf("nudge parsed wrong: %+v", reqs[2])
	}

	if err := File(dir, "desk", reqs[0], Delivered, "", at); err != nil {
		t.Fatal(err)
	}
	done, err := os.ReadFile(filepath.Join(dir, "done", "desk", "api", filepath.Base(reqs[0].Path)))
	if err != nil {
		t.Fatal("request not moved to done/")
	}
	if !strings.HasSuffix(strings.TrimSpace(string(done)), "result: delivered (desk, 2026-12-13 12:00 UTC)") {
		t.Errorf("result line wrong:\n%s", done)
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(reqs[0].Path))); !os.IsNotExist(err) {
		t.Error("request still in requests/")
	}
}

func TestSenderSkipsRepeatedController(t *testing.T) {
	if got := (Result{From: "assistant", By: "phone assistant"}).Sender(); got != "phone assistant" {
		t.Fatalf("got %q", got)
	}
}
