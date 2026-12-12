package acpclient

import (
	"os"
	"slices"
	"strings"
)

// AgentProbeStatus reports whether a declared ACP Agent executable can be
// resolved by LaunchFactory on this host without starting the agent process.
type AgentProbeStatus struct {
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	RegistryID     string          `json:"registry_id,omitempty"`
	Argv           []string        `json:"argv"`
	Stage          CapabilityStage `json:"stage"`
	Available      bool            `json:"available"`
	ExecutablePath string          `json:"executable_path,omitempty"`
	Reason         string          `json:"reason,omitempty"`
}

// Probe resolves each built-in Agent declaration through LaunchFactory.Resolve
// without spawning child processes or making network calls.
func (c AgentCatalog) Probe(cwd string, factory LaunchFactory) []AgentProbeStatus {
	probeDir := strings.TrimSpace(cwd)
	if probeDir == "" {
		probeDir = os.TempDir()
	}
	builtins := c.Builtins()
	out := make([]AgentProbeStatus, 0, len(builtins))
	for _, decl := range builtins {
		status := AgentProbeStatus{
			ID:         decl.ID,
			Name:       decl.Name,
			RegistryID: decl.RegistryID,
			Argv:       slices.Clone(decl.Argv),
			Stage:      decl.Stage,
		}
		cmd, err := factory.Resolve(LaunchSpec{Argv: decl.Argv, CWD: probeDir})
		if err != nil {
			status.Available = false
			status.Reason = err.Error()
		} else {
			status.Available = true
			status.ExecutablePath = displayExecutable(cmd.Executable, cmd.Args)
		}
		out = append(out, status)
	}
	return out
}

// displayExecutable surfaces the resolved batch/script path when Windows wraps
// a .cmd/.bat launcher through cmd.exe /d /v:off /c [call] <path>.
func displayExecutable(exe string, args []string) string {
	if len(args) >= 4 && strings.EqualFold(args[0], "/d") && strings.EqualFold(args[2], "/c") {
		if strings.EqualFold(args[3], "call") && len(args) >= 5 {
			return args[4]
		}
		return args[3]
	}
	return exe
}
