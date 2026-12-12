package chat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"

	"github.com/cloudwego/eino/schema"
)

const screenDraftBlueprint = `{
	"explanation":"昨首板、今红盘、成交额至少5亿",
	"spec":{"scope":{"kind":"market","value":"主板"},"where":{"kind":"all","enabled":true,"children":[
		{"kind":"rule","enabled":true,"rule":{"field":"prev_board","op":"==","value":1}},
		{"kind":"rule","enabled":true,"rule":{"field":"change_pct","op":">","value":0}},
		{"kind":"rule","enabled":true,"rule":{"field":"amount","op":">=","value":500000000}}
	]}},"unresolved":[],"warnings":[]
}`

type screenDraftModelRequest struct {
	Model    string            `json:"model"`
	Stream   bool              `json:"stream"`
	Messages []*schema.Message `json:"messages"`
}

func screenDraftModel(t *testing.T, name string, replies ...string) (Config, chan screenDraftModelRequest) {
	t.Helper()
	requests := make(chan screenDraftModelRequest, len(replies))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req screenDraftModelRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || req.Stream || req.Model != name {
			t.Errorf("unexpected request: %s %s, model=%q, stream=%v", r.Method, r.URL.Path, req.Model, req.Stream)
		}
		i := len(requests)
		if i >= len(replies) {
			t.Error("unexpected extra model request")
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		requests <- req
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"fixture","object":"chat.completion","model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":%s},"finish_reason":"stop"}]}`, name, agentFixtureJSON(t, replies[i]))
	}))
	t.Cleanup(server.Close)
	return Config{BaseURL: server.URL + "/v1", APIKey: "fixture", Model: name, Timeout: 5 * time.Second}, requests
}

func TestScreenDraftBlueprint(t *testing.T) {
	cfg, requests := screenDraftModel(t, "openai-fixture", screenDraftBlueprint)
	current := screener.ScreenSpec{Scope: screener.ScreenScope{Kind: "market", Value: "主板"}}
	catalog := ScreenerDraftCatalog{
		Fields: screener.Catalog(), Blocks: screener.Blocks(), Scopes: []string{"all", "market"},
		CustomIndicators: []screener.CustomIndicatorSpec{{
			ID: "my_momentum", Name: "自定义动量", RawFormula: "PRIVATE_FORMULA_FIXTURE",
			Outputs: []screener.CustomIndicatorOutput{{Key: "signal", Label: "动量信号", Type: "line"}},
		}},
	}
	query := "昨首板、今红盘、成交额至少5亿"
	proposal := ProposeScreenDraft(t.Context(), cfg, query, current, catalog, screener.ValidateDraft)
	if proposal.Mode != ScreenDraftModeLLM || !proposal.Validation.Valid || proposal.Model != cfg.Model || proposal.Error != "" {
		t.Fatalf("unexpected proposal: %+v", proposal)
	}
	if proposal.Spec.Scope.Kind != current.Scope.Kind || proposal.Spec.Scope.Value != current.Scope.Value || proposal.Spec.Mode != "live" || proposal.Explanation == "" {
		t.Fatalf("expected normalized spec, preserved scope and explanation: %+v", proposal)
	}
	rules := proposal.Spec.Where.ActiveRules()
	want := []struct {
		field string
		op    string
		value float64
	}{{"prev_board", "==", 1}, {"change_pct", ">", 0}, {"amount", ">=", 500000000}}
	if len(rules) != len(want) || proposal.Spec.Where.Kind != screener.RuleNodeAll || len(proposal.Unresolved) != 0 {
		t.Fatalf("unexpected blueprint tree: %+v", proposal)
	}
	for i, expected := range want {
		if r := rules[i]; r.Field != expected.field || r.Op != expected.op || r.Value != expected.value || r.ID == "" {
			t.Errorf("rule %d = %+v, want %+v with normalized ID", i, r, expected)
		}
	}
	if len(requests) != 1 {
		t.Fatalf("got %d model calls, want 1", len(requests))
	}
	messages := (<-requests).Messages
	if len(messages) != 2 || messages[0].Role != schema.System || messages[1].Role != schema.User {
		t.Fatalf("unexpected messages: %v", messages)
	}
	for _, term := range []string{`"id":"prev_board"`, `"label":"活跃 ≥3亿"`, `"id":"ma_golden_cross"`, `"field":"custom.my_momentum.signal"`} {
		if !strings.Contains(messages[0].Content, term) {
			t.Errorf("missing prompt catalog entry %q", term)
		}
	}
	if strings.Contains(messages[0].Content, "PRIVATE_FORMULA_FIXTURE") || !strings.Contains(messages[1].Content, query) || !strings.Contains(messages[1].Content, `"value":"主板"`) {
		t.Fatal("request must carry the current spec and query without raw indicator formulas")
	}
}

func TestScreenDraftNestedWhere(t *testing.T) {
	cfg, _ := screenDraftModel(t, "deepseek-fixture", `{"spec":{"where":{"kind":"all","enabled":true,"children":[
		{"kind":"rule","enabled":true,"rule":{"field":"prev_board","op":"==","value":1}},
		{"kind":"any","enabled":true,"children":[
			{"kind":"rule","enabled":true,"rule":{"field":"change_pct","op":">","value":0}},
			{"kind":"all","enabled":true,"children":[
				{"kind":"rule","enabled":true,"rule":{"field":"amount","op":">=","value":500000000}},
				{"kind":"rule","enabled":true,"rule":{"field":"block","op":"eval","value":{"id":"above_ma","params":{"n":10}}}}
			]}
		]}
	]}}}`)
	proposal := ProposeScreenDraft(t.Context(), cfg, "昨首板，且今红盘或（成交额至少5亿且收盘站上10日均线）", screener.ScreenSpec{}, ScreenerDraftCatalog{
		Fields: screener.Catalog(), Blocks: screener.Blocks(),
	}, screener.ValidateDraft)
	if proposal.Mode != ScreenDraftModeLLM || !proposal.Validation.Valid || len(proposal.Validation.CompiledBlocks) != 1 {
		t.Fatalf("unexpected nested draft: %+v", proposal)
	}
	root := proposal.Spec.Where
	if root == nil || root.Kind != screener.RuleNodeAll || len(root.Children) != 2 {
		t.Fatalf("unexpected root: %+v", root)
	}
	branch := root.Children[1]
	if branch.Kind != screener.RuleNodeAny || len(branch.Children) != 2 || branch.Children[1].Kind != screener.RuleNodeAll || len(branch.Children[1].Children) != 2 {
		t.Fatalf("AND/OR nesting lost: %+v", branch)
	}
}

func TestScreenDraftUnresolved(t *testing.T) {
	cfg, _ := screenDraftModel(t, "openai-fixture", `{
		"spec":{"where":{"kind":"rule","enabled":true,"rule":{"field":"change_pct","op":">","value":0}}},
		"unresolved":[{"text":"走势有气势","reason":"缺少可量化阈值","suggestedFeature":"结合涨幅或放量判断","suggestedFieldId":"change_pct","suggestedBlockId":"gentle_vol_expand"}],
		"warnings":["待确认走势阈值"]
	}`)
	proposal := ProposeScreenDraft(t.Context(), cfg, "今红盘、走势有气势", screener.ScreenSpec{}, ScreenerDraftCatalog{
		Fields: screener.Catalog(), Blocks: screener.Blocks(),
	}, screener.ValidateDraft)
	if proposal.Mode != ScreenDraftModeLLM || !proposal.Validation.Valid || len(proposal.Unresolved) != 1 || len(proposal.Spec.Where.ActiveRules()) != 1 {
		t.Fatalf("unexpected partial proposal: %+v", proposal)
	}
	item := proposal.Unresolved[0]
	if item.Text != "走势有气势" || item.Reason != "缺少可量化阈值" || item.SuggestedFeature != "结合涨幅或放量判断" || item.SuggestedFieldId != "change_pct" || item.SuggestedBlockId != "gentle_vol_expand" {
		t.Errorf("unexpected unresolved suggestion: %+v", item)
	}
	if len(proposal.Warnings) != 1 || proposal.Warnings[0] != "待确认走势阈值" {
		t.Errorf("missing model warning: %v", proposal.Warnings)
	}
}

func TestScreenDraftRepair(t *testing.T) {
	invalidField := strings.Replace(screenDraftBlueprint, `"field":"amount"`, `"field":"unknown_amount"`, 1)
	for _, tc := range []struct{ name, reply, feedback string }{
		{"invalid_field", invalidField, "unknown_amount"},
		{"malformed_json", "{", "JSON 格式错误"},
		{"trailing_json", screenDraftBlueprint + "{}", "单个 JSON 对象"},
		{"missing_spec", `{"explanation":"未生成"}`, "缺少 spec"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg, requests := screenDraftModel(t, "openai-fixture", tc.reply, screenDraftBlueprint)
			proposal := ProposeScreenDraft(t.Context(), cfg, "昨首板、今红盘、成交额至少5亿", screener.ScreenSpec{}, ScreenerDraftCatalog{Fields: screener.Catalog()}, screener.ValidateDraft)
			if proposal.Mode != ScreenDraftModeLLM || !proposal.Validation.Valid || len(requests) != 2 {
				t.Fatalf("repair failed after %d calls: %+v", len(requests), proposal)
			}
			<-requests
			messages := (<-requests).Messages
			if len(messages) != 4 || messages[2].Role != schema.Assistant || messages[2].Content != tc.reply || messages[3].Role != schema.User || !strings.Contains(messages[3].Content, tc.feedback) {
				t.Fatalf("repair request is missing the model answer or feedback: %v", messages)
			}
		})
	}
}

func TestScreenDraftOfflineFallback(t *testing.T) {
	assertFallback := func(t *testing.T, cfg Config, reason string) {
		t.Helper()
		proposal := ProposeScreenDraft(t.Context(), cfg, "今红盘", screener.ScreenSpec{}, ScreenerDraftCatalog{}, screener.ValidateDraft)
		if proposal.Mode != ScreenDraftModeOfflineFallback || proposal.Error == "" || !strings.Contains(proposal.Error, reason) || proposal.Validation.Valid || proposal.Spec.Where != nil {
			t.Fatalf("expected explicit fallback with %q: %+v", reason, proposal)
		}
		if cfg.APIKey != "" && strings.Contains(proposal.Error, cfg.APIKey) {
			t.Fatal("model error included the API key")
		}
	}
	t.Run("no_config", func(t *testing.T) {
		assertFallback(t, Config{}, "模型接口地址无效")
	})
	t.Run("service_error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			fmt.Fprint(w, `{"error":{"message":"token secret-fixture-key rejected","type":"server_error"}}`)
		}))
		defer server.Close()
		assertFallback(t, Config{BaseURL: server.URL, Model: "openai-fixture", APIKey: "secret-fixture-key", Timeout: 5 * time.Second}, "生成选股草案失败")
	})
	t.Run("timeout", func(t *testing.T) {
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			<-release
		}))
		defer server.Close()
		defer close(release)
		assertFallback(t, Config{BaseURL: server.URL, Model: "openai-fixture", Timeout: 150 * time.Millisecond}, "deadline exceeded")
	})
	t.Run("repair_exhausted", func(t *testing.T) {
		cfg, requests := screenDraftModel(t, "openai-fixture", "{", `{"spec":null}`)
		assertFallback(t, cfg, "缺少 spec")
		if len(requests) != 2 {
			t.Fatalf("got %d attempts, want 2", len(requests))
		}
	})
	t.Run("empty_spec_missing_where", func(t *testing.T) {
		cfg, requests := screenDraftModel(t, "openai-fixture", `{"spec":{}}`, `{"spec":{}}`)
		assertFallback(t, cfg, "必须显式提供 where")
		if len(requests) != 2 {
			t.Fatalf("got %d attempts, want 2", len(requests))
		}
	})
}

func TestScreenDraftRedactsEchoedSecret(t *testing.T) {
	secret := "sk-echo-secret-999"
	body := `{"explanation":"using ` + secret + `","spec":{"name":"draft-` + secret + `","scope":{"kind":"all"},"where":{"kind":"all","enabled":true,"children":[]}},"warnings":["key=` + secret + `"],"unresolved":[{"text":"x","reason":"` + secret + `"}]}`
	cfg, _ := screenDraftModel(t, "openai-fixture", body)
	cfg.APIKey = secret
	proposal := ProposeScreenDraft(t.Context(), cfg, "测试", screener.ScreenSpec{}, ScreenerDraftCatalog{}, screener.ValidateDraft)
	if proposal.Mode != ScreenDraftModeLLM {
		t.Fatalf("expected llm mode, got %+v", proposal)
	}
	raw, err := json.Marshal(proposal)
	if err != nil {
		t.Fatalf("marshal proposal: %v", err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatalf("secret leaked in serialized proposal: %s", string(raw))
	}

	// Secret hidden inside a rule value must be intercepted and downgraded to offline_fallback.
	ruleLeakBody := `{"explanation":"ok","spec":{"name":"s","scope":{"kind":"all"},"where":{"kind":"all","enabled":true,"children":[{"kind":"rule","enabled":true,"rule":{"field":"industry","op":"==","value":"` + secret + `"}}]}}}`
	cfg2, _ := screenDraftModel(t, "openai-fixture", ruleLeakBody)
	cfg2.APIKey = secret
	blocked := ProposeScreenDraft(t.Context(), cfg2, "测试", screener.ScreenSpec{}, ScreenerDraftCatalog{}, screener.ValidateDraft)
	rawBlocked, _ := json.Marshal(blocked)
	if blocked.Mode != ScreenDraftModeOfflineFallback || strings.Contains(string(rawBlocked), secret) {
		t.Fatalf("expected secret-bearing rule to be blocked cleanly: %+v", blocked)
	}
}
