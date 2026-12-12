//go:build !windows

package acpclient

// MCPLaunchConfig describes an explicitly configured MCP executable on
// platforms where the desktop bridge does not publish a launcher.
type MCPLaunchConfig struct {
	Command string
	Args    []string
}
