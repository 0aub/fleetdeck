package cli

// reexec isn't possible on Windows: the MCP server keeps running the old
// version until the app restarts it.
func reexec(string, []string) {}
