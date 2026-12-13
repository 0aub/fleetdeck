//go:build windows

package launch

import "os"

// terminate ends a process. Windows has no polite signal for another
// process's console program, so this ends it directly; Claude Code saves
// its conversation as it goes.
func terminate(p *os.Process) error { return p.Kill() }
