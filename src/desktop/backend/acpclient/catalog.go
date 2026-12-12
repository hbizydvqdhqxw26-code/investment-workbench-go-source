// Package acpclient binds Guanlan sessions to external ACP v1 Agent processes.
package acpclient

import (
	"errors"
	"slices"
	"strings"
)

type CapabilityStage string

const (
	CapabilityDeclared   CapabilityStage = "declared"
	CapabilityAdvertised CapabilityStage = "advertised"
	CapabilityVerified   CapabilityStage = "verified"
	CapabilityUIReady    CapabilityStage = "ui_ready"
)

// CanAdvanceTo requires separate evidence for each stage.
func (s CapabilityStage) CanAdvanceTo(next CapabilityStage) bool {
	return s == CapabilityDeclared && next == CapabilityAdvertised ||
		s == CapabilityAdvertised && next == CapabilityVerified ||
		s == CapabilityVerified && next == CapabilityUIReady
}

type AgentDeclaration struct {
	ID         string
	Name       string
	RegistryID string
	Argv       []string
	Stage      CapabilityStage
}

type AgentCatalog struct{}

// Builtins names installed entry points. A declaration does not run an
// installer or certify a protocol implementation.
func (AgentCatalog) Builtins() []AgentDeclaration {
	return []AgentDeclaration{
		{ID: "codex", Name: "Codex CLI", RegistryID: "codex-acp", Argv: []string{"codex-acp"}, Stage: CapabilityDeclared},
		{ID: "claude", Name: "Claude Code", RegistryID: "claude-acp", Argv: []string{"claude-agent-acp"}, Stage: CapabilityDeclared},
		{ID: "antigravity", Name: "Antigravity", RegistryID: "antigravity-acp", Argv: []string{"agy", "acp"}, Stage: CapabilityDeclared},
		{ID: "deepseek", Name: "DeepSeek Harness", Argv: []string{"dsh", "acp"}, Stage: CapabilityDeclared},
		{ID: "hermes", Name: "Hermes Agent", Argv: []string{"hermes-acp"}, Stage: CapabilityDeclared},
	}
}

func (c AgentCatalog) LookupBuiltin(id string) (AgentDeclaration, bool) {
	want := strings.TrimSpace(id)
	if want == "" {
		return AgentDeclaration{}, false
	}
	for _, builtin := range c.Builtins() {
		if strings.EqualFold(builtin.ID, want) {
			builtin.Argv = slices.Clone(builtin.Argv)
			return builtin, true
		}
	}
	return AgentDeclaration{}, false
}

func (c AgentCatalog) Custom(id string, argv []string) (AgentDeclaration, error) {
	if strings.TrimSpace(id) == "" || len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return AgentDeclaration{}, errors.New("custom Agent requires an ID and executable")
	}
	for _, builtin := range c.Builtins() {
		if strings.EqualFold(builtin.ID, id) {
			return AgentDeclaration{}, errors.New("custom Agent ID conflicts with a built-in declaration")
		}
	}
	return AgentDeclaration{ID: id, Name: id, Argv: slices.Clone(argv), Stage: CapabilityDeclared}, nil
}
