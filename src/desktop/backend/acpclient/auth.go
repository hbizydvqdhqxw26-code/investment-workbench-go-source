package acpclient

import (
	"encoding/json"
	"maps"
	"slices"

	acp "github.com/caelis-labs/acp-go-sdk"
)

type AuthKind string

const (
	AuthAgent          AuthKind = "agent"
	AuthTerminal       AuthKind = "terminal"
	AuthLegacyTerminal AuthKind = "legacy_terminal"
)

// AuthMethod describes an advertised login route. Its arguments and environment
// are untrusted inputs for a future interactive login flow.
type AuthMethod struct {
	ID          acp.AuthMethodId
	Kind        AuthKind
	Name        string
	Description string
	Label       string
	Command     string
	Args        []string
	Env         map[string]any
}

type AuthRequiredError struct {
	Methods []AuthMethod
}

func (*AuthRequiredError) Error() string { return "ACP Agent requires authentication" }

func authMethods(methods []acp.AuthMethod) []AuthMethod {
	var result []AuthMethod
	for _, method := range methods {
		switch {
		case method.Terminal != nil:
			m := method.Terminal
			result = append(result, AuthMethod{
				ID: m.Id, Kind: AuthTerminal, Name: m.Name, Description: description(m.Description),
				Args: slices.Clone(m.Args), Env: maps.Clone(m.Env),
			})
		case method.Agent != nil:
			m := method.Agent
			auth := AuthMethod{ID: m.Id, Kind: AuthAgent, Name: m.Name, Description: description(m.Description)}
			if raw := m.Meta["terminal-auth"]; len(raw) != 0 {
				var legacy struct {
					Label   string
					Command string
					Args    []string
					Env     map[string]any
				}
				if json.Unmarshal(raw, &legacy) == nil && legacy.Command != "" {
					auth.Kind, auth.Label, auth.Command = AuthLegacyTerminal, legacy.Label, legacy.Command
					auth.Args, auth.Env = legacy.Args, legacy.Env
				}
			}
			result = append(result, auth)
		}
	}
	return result
}

func description(value *string) string {
	if value != nil {
		return *value
	}
	return ""
}
