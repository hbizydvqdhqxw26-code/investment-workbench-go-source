package mcpserver

import (
	"context"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMarketFactsRemainAvailableWithoutResearchLabels(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	serverSession, err := New(capability.AnomalySource{}).Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "facts-boundary-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	list, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	facts := map[string]bool{"market_state": false, "pool_snapshot": false, "daily_bars": false, "stock_quote": false, "lhb": false}
	for _, tool := range list.Tools {
		if tool.Name == "state_engine" {
			t.Error("research labels must not be offered to the model")
		}
		if _, ok := facts[tool.Name]; ok {
			facts[tool.Name] = true
		}
	}
	for name, found := range facts {
		if !found {
			t.Errorf("factual tool %s was removed with the research labels", name)
		}
	}
	// Old clients must not receive a state report through an unadvertised handler.
	if result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "state_engine", Arguments: map[string]any{"view": "bad"}}); err == nil && (result == nil || !result.IsError) {
		t.Fatalf("retired research tool remains callable: %+v", result)
	}
}
