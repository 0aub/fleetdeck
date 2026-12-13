// Package hub syncs a machine with the hub: a private git repository (usually
// on GitHub) shared by all your machines and read by your Claude chats.
//
// Layout of the hub repository:
//
//	main             written by controllers and fleetdeck
//	  CONTROLLER.md    how a Claude chat uses the hub
//	  controllers.json which chat may reach which sessions
//	  colors.json      project colors, shared by all machines
//	  requests/        messages and actions sent by controllers
//	status/<machine> one per machine, replaced on every update (no history)
//	  machine.json     the machine and when it last reported
//	  sessions.json    its sessions
//	board            the combined view, rebuilt by every machine
//	  board.md, board.json, colors/<project>.svg
//
// Every machine writes only its own status branch, so machines never
// conflict there. fleetdeck talks to the hub with the git command and the
// git login already on the machine.
package hub

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

// gitTimeout bounds every git call, so a network hang never blocks fleetdeck.
const gitTimeout = 90 * time.Second

// identity is used for the commits fleetdeck makes in the hub.
var identity = []string{"-c", "user.name=fleetdeck", "-c", "user.email=fleetdeck@users.noreply.github.com"}

// gitError carries git's own message.
type gitError struct {
	args   []string
	stderr string
	err    error
}

func (e *gitError) Error() string {
	msg := strings.TrimSpace(e.stderr)
	if msg == "" {
		msg = e.err.Error()
	}
	if i := strings.IndexByte(msg, '\n'); i > 0 && len(msg) > 300 {
		msg = msg[:i]
	}
	return fmt.Sprintf("git %s: %s", e.args[0], msg)
}

// run runs git in dir and returns its standard output.
func run(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	full := append(append([]string{}, identity...), args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=", "LC_ALL=C")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = fmt.Errorf("timed out after %s", gitTimeout)
		}
		return out.String(), &gitError{args: args, stderr: errb.String(), err: err}
	}
	return out.String(), nil
}

// HaveGit reports whether the git command is available.
func HaveGit() bool {
	_, err := exec.LookPath("git")
	return err == nil
}
