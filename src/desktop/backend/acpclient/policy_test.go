package acpclient

import (
	"context"
	"testing"
	"time"

	acp "github.com/caelis-labs/acp-go-sdk"
)

func TestEventMapperUnknownStopIsError(t *testing.T) {
	result := (EventMapper{}).Terminal(acp.StopReason("future_stop"))
	if result.Kind != EventError || result.StopReason != "future_stop" {
		t.Fatalf("unknown stop reason must be error, got %s (%s)", result.Kind, result.StopReason)
	}
}

func TestPermissionBrokerTimeoutRejects(t *testing.T) {
	const timeout = 25 * time.Millisecond
	stamp := time.Unix(101, 0)
	audit := make(chan PermissionAudit, 1)
	broker := newPermissionBroker(PermissionBroker{
		Timeout: timeout,
		Clock:   func() time.Time { return stamp },
		Decide: func(ctx context.Context, _ PermissionRequest) PermissionDecision {
			<-ctx.Done()
			return PermissionDecision{Choice: PermissionAllowOnce, OptionID: "yes"}
		},
		Audit: func(a PermissionAudit) { audit <- a },
	})
	response := broker.request(context.Background(), PermissionRequest{Request: permissionFixture()})
	if response.Outcome.Selected == nil || response.Outcome.Selected.OptionId != "no" {
		t.Fatalf("timeout must select reject_once, got %+v", response.Outcome)
	}
	a := <-audit
	if a.Reason != PermissionTimedOut || a.Choice != PermissionReject || !a.At.Equal(stamp) {
		t.Fatalf("missing timeout denial audit: %+v", a)
	}
}

func TestPermissionBrokerExplicitDecisions(t *testing.T) {
	for _, tt := range []struct {
		name     string
		decision PermissionDecision
		selected acp.PermissionOptionId
	}{
		{"allow once", PermissionDecision{Choice: PermissionAllowOnce, OptionID: "yes"}, "yes"},
		{"reject", PermissionDecision{Choice: PermissionReject}, "no"},
		{"cancel", PermissionDecision{Choice: PermissionCancel}, ""},
		{"reject persistent approval", PermissionDecision{Choice: PermissionAllowOnce, OptionID: "all"}, "no"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			broker := newPermissionBroker(PermissionBroker{
				Decide: func(context.Context, PermissionRequest) PermissionDecision { return tt.decision },
			})
			r := broker.request(context.Background(), PermissionRequest{Request: permissionFixture()})
			if tt.selected == "" {
				if r.Outcome.Cancelled == nil {
					t.Fatal("expected protocol cancelled outcome")
				}
			} else if r.Outcome.Selected == nil || r.Outcome.Selected.OptionId != tt.selected {
				t.Fatalf("expected selection %q, got %+v", tt.selected, r.Outcome)
			}
		})
	}
	broker := newPermissionBroker(PermissionBroker{})
	req := permissionFixture()
	req.Options = req.Options[:2]
	if r := broker.request(context.Background(), PermissionRequest{Request: req}); r.Outcome.Cancelled == nil {
		t.Fatal("fail closed when the Agent offers no reject_once option")
	}
}

func permissionFixture() acp.RequestPermissionRequest {
	return acp.RequestPermissionRequest{Options: []acp.PermissionOption{
		{OptionId: "yes", Kind: acp.PermissionOptionKindAllowOnce},
		{OptionId: "all", Kind: acp.PermissionOptionKindAllowAlways},
		{OptionId: "no", Kind: acp.PermissionOptionKindRejectOnce},
	}}
}

func TestAgentCatalogStagesAndCustom(t *testing.T) {
	catalog := AgentCatalog{}
	agents := catalog.Builtins()
	if len(agents) != 5 {
		t.Fatalf("expected five declared agents, got %d", len(agents))
	}
	for _, agent := range agents {
		if agent.Stage != CapabilityDeclared || len(agent.Argv) == 0 || agent.ID == "" {
			t.Fatalf("bad declaration: %+v", agent)
		}
	}
	stage := CapabilityDeclared
	if stage.CanAdvanceTo(CapabilityVerified) || !stage.CanAdvanceTo(CapabilityAdvertised) ||
		!CapabilityAdvertised.CanAdvanceTo(CapabilityVerified) || !CapabilityVerified.CanAdvanceTo(CapabilityUIReady) ||
		CapabilityUIReady.CanAdvanceTo(CapabilityDeclared) {
		t.Fatal("capability stages must progress in evidence order")
	}
	argv := []string{"custom-agent", "acp"}
	custom, err := catalog.Custom("my-agent", argv)
	argv[0] = "modified"
	if err != nil || custom.Stage != CapabilityDeclared || custom.Argv[0] != "custom-agent" {
		t.Fatalf("invalid custom declaration: %+v, %v", custom, err)
	}
}
