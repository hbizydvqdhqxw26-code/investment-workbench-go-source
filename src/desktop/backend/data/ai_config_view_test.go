package data

// R-WB-190 环节 2：连接测试要认 Eino 的 8 家厂商，而不是只会 OpenAI 那一套。
//
// 三家各有自己的模型列表接口与鉴权方式（Anthropic 走 x-api-key、Gemini 走 ?key=、
// Ollama 原生 /api/tags），另有一批厂商（火山方舟 ep-* 等）根本没有列表端点。
// 认厂商只看接口地址（aiConfigVendor，纯函数，按真实地址钉住）；
// 各探测函数的网络行为用 httptest 本地假服务钉住，不连真网。

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"go-stock/backend/db"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormLogger "gorm.io/gorm/logger"
)

// aiConfigTestDB 把 db.Dao 指到本用例自己的临时库（用完恢复），不碰真实 stock.db。
func aiConfigTestDB(t *testing.T) {
	t.Helper()
	previous := db.Dao
	conn, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: "sqlite", DSN: filepath.Join(t.TempDir(), "ai-config-test.db")}),
		&gorm.Config{Logger: gormLogger.Default.LogMode(gormLogger.Silent)})
	if err != nil {
		t.Fatalf("打开测试库失败：%v", err)
	}
	if err := conn.AutoMigrate(&Settings{}, &AIConfig{}); err != nil {
		t.Fatalf("建表失败：%v", err)
	}
	db.Dao = conn
	t.Cleanup(func() {
		if sqlDB, err := conn.DB(); err == nil {
			_ = sqlDB.Close()
		}
		db.Dao = previous
	})
}

func TestAiConfigVendorIdentifiesProviders(t *testing.T) {
	cases := []struct {
		base string
		want string
	}{
		{"http://localhost:11434/v1", aiVendorOllama},
		{"http://127.0.0.1:11434", aiVendorOllama},
		{"http://192.168.1.20:11434/v1", aiVendorOllama},
		{"http://OLLAMA.local/v1", aiVendorOllama},
		{"https://api.anthropic.com", aiVendorAnthropic},
		{"https://api.anthropic.com/v1", aiVendorAnthropic},
		{"https://generativelanguage.googleapis.com", aiVendorGemini},
		{"https://generativelanguage.googleapis.com/v1beta", aiVendorGemini},
		{"https://generativelanguage.googleapis.com/v1beta/openai/", aiVendorOpenAI},
		{"https://api.deepseek.com/v1", aiVendorOpenAI},
		{"https://ark.cn-beijing.volces.com/api/v3", aiVendorOpenAI},
		{"https://dashscope.aliyuncs.com/compatible-mode/v1", aiVendorOpenAI},
		{" https://api.openai.com/v1 ", aiVendorOpenAI},
	}
	for _, c := range cases {
		if got := aiConfigVendor(c.base); got != c.want {
			t.Errorf("aiConfigVendor(%q) = %q，期望 %q", c.base, got, c.want)
		}
	}
}

func TestAiVendorRootKeepsOnlyOrigin(t *testing.T) {
	cases := map[string]string{
		"https://api.anthropic.com/v1":                 "https://api.anthropic.com",
		"https://api.anthropic.com/":                   "https://api.anthropic.com",
		"http://localhost:11434/v1":                    "http://localhost:11434",
		"https://generativelanguage.googleapis.com":    "https://generativelanguage.googleapis.com",
		"https://generativelanguage.googleapis.com/v1": "https://generativelanguage.googleapis.com",
	}
	for in, want := range cases {
		if got := aiVendorRoot(in); got != want {
			t.Errorf("aiVendorRoot(%q) = %q，期望 %q", in, got, want)
		}
	}
}

func TestTestAiConfigOpenAICompatible(t *testing.T) {
	var gotPath, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"object":"list","data":[{"id":"deepseek-chat"},{"id":"deepseek-reasoner"}]}`))
	}))
	defer srv.Close()

	res := TestAiConfig(AiConfigInput{BaseUrl: srv.URL + "/v1", ApiKey: "sk-test"})
	if !res.OK {
		t.Fatalf("应判为可用，实际 error=%q", res.Error)
	}
	if gotPath != "/v1/models" {
		t.Errorf("请求路径 = %q，期望 /v1/models", gotPath)
	}
	if gotAuth != "Bearer sk-test" {
		t.Errorf("Authorization = %q，期望 Bearer sk-test", gotAuth)
	}
	if len(res.Models) != 2 || res.Models[0] != "deepseek-chat" {
		t.Errorf("模型列表解析不对：%v", res.Models)
	}
	if res.Note != "" {
		t.Errorf("正常探测不该带备注：%q", res.Note)
	}
}

// 火山方舟的 ep-* 推理接入点没有 /models 端点：填了模型名应按可用通过，而不是判「连不通」。
func TestTestAiConfigWithoutModelListEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	defer srv.Close()

	res := TestAiConfig(AiConfigInput{BaseUrl: srv.URL, ApiKey: "ark-key", ModelName: "ep-20250101-abcde"})
	if !res.OK {
		t.Fatalf("填了模型名时 404 应判可用，实际 error=%q", res.Error)
	}
	if len(res.Models) != 1 || res.Models[0] != "ep-20250101-abcde" {
		t.Errorf("应按手填模型名通过：%v", res.Models)
	}
	if !strings.Contains(res.Note, "404") {
		t.Errorf("应说明列表端点不存在，实际 note=%q", res.Note)
	}

	// 没填模型名就无从判断，必须说清楚下一步：手工填模型名。
	res = TestAiConfig(AiConfigInput{BaseUrl: srv.URL, ApiKey: "ark-key"})
	if res.OK {
		t.Fatal("没填模型名时不该判可用")
	}
	if !strings.Contains(res.Error, "手工填写模型名") {
		t.Errorf("错误应指向手工填写模型名，实际 %q", res.Error)
	}
}

func TestTestAiConfigAnthropicUsesAPIKeyHeader(t *testing.T) {
	var gotPath, gotKey, gotVersion, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("x-api-key")
		gotVersion = r.Header.Get("anthropic-version")
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"claude-sonnet-4-5"},{"id":"claude-opus-4-1"}],"has_more":false}`))
	}))
	defer srv.Close()

	res := testAnthropicModels(srv.URL+"/v1", "sk-ant-xxx", nil)
	if !res.OK {
		t.Fatalf("应判为可用，实际 error=%q", res.Error)
	}
	if gotPath != "/v1/models" {
		t.Errorf("请求路径 = %q，期望 /v1/models", gotPath)
	}
	if gotKey != "sk-ant-xxx" {
		t.Errorf("x-api-key = %q，期望 sk-ant-xxx", gotKey)
	}
	if gotVersion != "2023-06-01" {
		t.Errorf("anthropic-version = %q，期望 2023-06-01", gotVersion)
	}
	if gotAuth != "" {
		t.Errorf("Anthropic 不该带 Bearer 头，实际 %q", gotAuth)
	}
	if len(res.Models) != 2 || res.Models[0] != "claude-sonnet-4-5" {
		t.Errorf("模型列表解析不对：%v", res.Models)
	}
}

func TestTestAiConfigAnthropicRequiresKey(t *testing.T) {
	res := testAnthropicModels("https://api.anthropic.com", "", nil)
	if res.OK || !strings.Contains(res.Error, "API Key") {
		t.Fatalf("缺 Key 应报可读错误，实际 ok=%v error=%q", res.OK, res.Error)
	}
}

func TestTestAiConfigGeminiStripsModelsPrefix(t *testing.T) {
	var gotPath, gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.URL.Query().Get("key")
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"models":[{"name":"models/gemini-2.5-pro"},{"name":"models/gemini-2.5-flash"}]}`))
	}))
	defer srv.Close()

	res := testGeminiModels(srv.URL, "gm-key", nil)
	if !res.OK {
		t.Fatalf("应判为可用，实际 error=%q", res.Error)
	}
	if gotPath != "/v1beta/models" {
		t.Errorf("请求路径 = %q，期望 /v1beta/models", gotPath)
	}
	if gotKey != "gm-key" {
		t.Errorf("key 参数 = %q，期望 gm-key", gotKey)
	}
	if len(res.Models) != 2 || res.Models[0] != "gemini-2.5-pro" {
		t.Errorf("模型名应去掉 models/ 前缀：%v", res.Models)
	}
}

func TestTestAiConfigGeminiRequiresKey(t *testing.T) {
	res := testGeminiModels("https://generativelanguage.googleapis.com", "", nil)
	if res.OK || !strings.Contains(res.Error, "API Key") {
		t.Fatalf("缺 Key 应报可读错误，实际 ok=%v error=%q", res.OK, res.Error)
	}
}

// 本地 Ollama：/v1/models 不是 200 时回退原生 /api/tags，且不需要 Key。
func TestTestAiConfigOllamaFallsBackToTag(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.URL.Path == "/v1/models" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"models":[{"name":"qwen3:8b"},{"name":"deepseek-r1:7b"}]}`))
	}))
	defer srv.Close()

	res := testOllamaModels(srv.URL+"/v1", "", nil)
	if !res.OK {
		t.Fatalf("应判为可用，实际 error=%q", res.Error)
	}
	if len(res.Models) != 2 || res.Models[0] != "qwen3:8b" {
		t.Errorf("模型列表解析不对：%v", res.Models)
	}
	if len(paths) != 2 || paths[0] != "/v1/models" || paths[1] != "/api/tags" {
		t.Errorf("应先试 OpenAI 兼容再回退 /api/tags，实际路径 %v", paths)
	}
}

// Ollama 自己也会答 /v1/models（新版兼容层）：这时不该多打一次 /api/tags。
func TestTestAiConfigOllamaPrefersOpenAICompatible(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"data":[{"id":"qwen3:8b"}]}`))
	}))
	defer srv.Close()

	res := testOllamaModels(srv.URL+"/v1", "", nil)
	if !res.OK || len(res.Models) != 1 || res.Models[0] != "qwen3:8b" {
		t.Fatalf("OpenAI 兼容可用时应直接用：ok=%v models=%v error=%q", res.OK, res.Models, res.Error)
	}
	if len(paths) != 1 || paths[0] != "/v1/models" {
		t.Errorf("不该再回退 /api/tags，实际路径 %v", paths)
	}
}

// 端点通了但本地一个模型都没拉：要说清楚原因，而不是「连不通」。
func TestTestAiConfigOllamaWithoutLocalModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"models":[]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	res := testOllamaModels(srv.URL+"/v1", "", nil)
	if res.OK {
		t.Fatal("没有本地模型时不该判可用")
	}
	if !strings.Contains(res.Error, "ollama pull") {
		t.Errorf("错误应指向 ollama pull，实际 %q", res.Error)
	}
}

// 地址为空：不发请求，直接给可读错误。
func TestTestAiConfigEmptyBaseURL(t *testing.T) {
	res := TestAiConfig(AiConfigInput{ApiKey: "sk-test"})
	if res.OK || res.Error == "" {
		t.Fatalf("空地址应报错，实际 ok=%v error=%q", res.OK, res.Error)
	}
}

// 本地 Ollama 没有 Key 也要能存进库：免 Key 是它的正常形态，不是漏填。
func TestSaveAiConfigAcceptsKeylessOllama(t *testing.T) {
	aiConfigTestDB(t)

	view, err := SaveAiConfig(AiConfigInput{
		Name:      "本机 Ollama",
		BaseUrl:   "http://localhost:11434/v1",
		ModelName: "qwen3:8b",
	})
	if err != nil {
		t.Fatalf("免 Key 保存失败：%v", err)
	}
	if view.HasKey {
		t.Errorf("没填 Key 的连接不该显示为已有 Key：%+v", view)
	}
	if view.ApiKeyMask != "" {
		t.Errorf("没填 Key 时不该有掩码：%q", view.ApiKeyMask)
	}

	// 编辑已有连接且 Key 留空：保留库里原值，不能被空串冲掉。
	if _, err := SaveAiConfig(AiConfigInput{ID: view.ID, BaseUrl: view.BaseUrl, ModelName: view.ModelName, ApiKey: "sk-keep"}); err != nil {
		t.Fatalf("带 Key 更新失败：%v", err)
	}
	if _, err := SaveAiConfig(AiConfigInput{ID: view.ID, BaseUrl: view.BaseUrl, ModelName: "qwen3:14b"}); err != nil {
		t.Fatalf("留空 Key 更新失败：%v", err)
	}
	var saved AIConfig
	if err := db.Dao.First(&saved, view.ID).Error; err != nil {
		t.Fatalf("读回连接失败：%v", err)
	}
	if saved.ApiKey != "sk-keep" {
		t.Errorf("留空更新把原 Key 冲掉了：%q", saved.ApiKey)
	}
	if saved.ModelName != "qwen3:14b" {
		t.Errorf("模型名没更新：%q", saved.ModelName)
	}
}
