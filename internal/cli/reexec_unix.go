//go:build !windows

package cli

import (
	"os"
	"syscall"
)

// reexec replaces this process with the program at path, keeping stdin and
// stdout, so an MCP connection carries on with the new version.
func reexec(path string, env []string) { syscall.Exec(path, os.Args, env) }
