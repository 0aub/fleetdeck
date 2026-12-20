package actions

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0aub/fleetdeck/internal/config"
	"github.com/0aub/fleetdeck/internal/deliver"
	"github.com/0aub/fleetdeck/internal/fleet"
	"github.com/0aub/fleetdeck/internal/hub"
	"github.com/0aub/fleetdeck/internal/launch"
)

type fakeRunner struct{ calls []string }

func (f *fakeRunner) Deliver(t deliver.Target, text string) error {
	f.calls = append(f.calls, "deliver "+t.Name+": "+firstLine(text))
	return nil
}
func (f *fakeRunner) Start(s launch.Session, p string) error {
	f.calls = append(f.calls, "start "+s.Name)
	return nil
}
func (f *fakeRunner) Restart(s launch.Session, p string) error {
	f.calls = append(f.calls, "restart "+s.Name)
	return nil
}
func (f *fakeRunner) Stop(s launch.Session) error {
	f.calls = append(f.calls, "stop "+s.Name)
	return nil
}

func firstLine(s string) string { l, _, _ := strings.Cut(s, "\n"); return l }

func TestProcess(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	root := t.TempDir()
	t.Setenv("FLEETDECK_HOME", filepath.Join(root, "fd"))
	remote := filepath.Join(root, "hub.git")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", "--initial-branch=main", remote).CombinedOutput(); err != nil {
		t.Fatal(string(out))
	}
	h := hub.New(remote, filepath.Join(root, "fd"))
	if err := h.Ensure(hub.Starter()); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	err := h.Commit("setup", func(dir string) error {
		ctl := hub.Controllers{Controllers: map[string]hub.Controller{
			"duet":      {Scope: []string{"*"}},
			"architect": {Scope: []string{"api*"}},
		}}
		if err := ctl.Save(dir); err != nil {
			return err
		}
		reqs := map[string]string{
			hub.NewRequestPath("api", "message", at):                       hub.RequestContent("duet", hub.ActMessage, "run the tests"),
			hub.NewRequestPath("api", "message", at.Add(time.Second)):      hub.RequestContent("stranger", hub.ActMessage, "hi"),
			hub.NewRequestPath("web", "nudge", at.Add(2*time.Second)):      hub.RequestContent("architect", hub.ActNudge, ""),
			hub.NewRequestPath("worker", "message", at.Add(3*time.Second)): hub.RequestContent("duet", hub.ActMessage, "wake up"),
			hub.NewRequestPath("web", "stop", at.Add(4*time.Second)):       hub.RequestContent("duet", hub.ActStop, ""),
			hub.NewRequestPath("elsewhere", "nudge", at):                   hub.RequestContent("duet", hub.ActNudge, ""),
		}
		for p, c := range reqs {
			full := filepath.Join(dir, filepath.FromSlash(p))
			os.MkdirAll(filepath.Dir(full), 0o755)
			if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Machine = "desk"
	reg := &fleet.Registry{}
	reg.Add(fleet.Managed{Name: "worker", ID: "w"})
	entries := []fleet.Entry{
		{Name: "api", ID: "a", State: fleet.Idle},
		{Name: "web", ID: "b", State: fleet.Working, Project: "site"},
		{Name: "worker", ID: "w", State: fleet.Stopped, Managed: true},
	}
	run := &fakeRunner{}
	results, err := Process(h, cfg, reg, entries, run)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 5 {
		t.Fatalf("want 5 results (the request for another machine stays), got %d: %+v", len(results), results)
	}
	got := map[string]string{}
	for _, r := range results {
		got[r.Session+"/"+r.From+"/"+r.Action] = r.Result + " " + r.Detail
	}
	want := map[string]string{
		"api/duet/message":     "delivered ",
		"api/stranger/message": "refused unknown controller",
		"web/architect/nudge":  "refused architect may not reach web",
		"worker/duet/message":  "delivered started the stopped session",
		"web/duet/stop":        "delivered stopped",
	}
	for k, prefix := range want {
		if !strings.HasPrefix(got[k], prefix) {
			t.Errorf("%s: got %q, want it to start with %q", k, got[k], prefix)
		}
	}
	if len(run.calls) != 3 {
		t.Errorf("want deliver, start and stop only, got %v", run.calls)
	}

	// filed in done/, and the other machine's request is still waiting
	if err := h.Pull(); err != nil {
		t.Fatal(err)
	}
	left, _ := hub.ListRequests(h.Dir)
	if len(left) != 1 || left[0].Session != "elsewhere" {
		t.Fatalf("want only the other machine's request left, got %+v", left)
	}
	done, _ := filepath.Glob(filepath.Join(h.Dir, "done", "desk", "*", "*.md"))
	if len(done) != 5 {
		t.Fatalf("want 5 filed requests, got %d", len(done))
	}
	if len(RecentResults()) != 5 {
		t.Fatal("results not logged")
	}
}

func TestRenameRequest(t *testing.T) {
	t.Setenv("FLEETDECK_HOME", t.TempDir())
	reg := &fleet.Registry{}
	if err := reg.Add(fleet.Managed{Name: "old-name", ID: "id1", Cwd: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	e := fleet.Entry{Name: "old-name", ID: "id1", State: fleet.Working, Managed: true}
	res := Do("fleetdeck@desk", "you", hub.ActRename, "New-Name", e, hub.Controllers{}, config.Config{Machine: "desk"}, reg, &fakeRunner{})
	if res.Result != hub.Delivered || !strings.Contains(res.Detail, "next restart") {
		t.Fatalf("got %+v", res)
	}
	if _, ok := reg.ByName("new-name"); !ok {
		t.Fatal("not renamed")
	}
	if r := (hub.Request{From: "x", Action: hub.ActRename}).Validate(); r == "" {
		t.Fatal("a rename without a new name passed")
	}
}
