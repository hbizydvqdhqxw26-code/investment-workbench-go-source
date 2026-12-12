package data

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"go-stock/backend/db"
	"go-stock/backend/models"
)

// 新版工作台「AI 接入」页用到的视图与单条读写。
//
// 与 UpdateAiConfigsOnly 并存，区别有三：
//  1. 不把明文 Key 交给前端（前端只拿掩码），编辑已有连接时 Key 留空即保留原值；
//  2. 一次只改一条，不需要前端回传整张表，避免旧版整表替换把 Key 写空；
//  3. 测试连接返回可读错误（HTTP 状态 + 供应商回包），而不是空数组。

// AiConfigView 给前端看的连接信息；ApiKey 只给掩码。
type AiConfigView struct {
	ID          uint    `json:"id"`
	Name        string  `json:"name"`
	BaseUrl     string  `json:"baseUrl"`
	ModelName   string  `json:"modelName"`
	ApiKeyMask  string  `json:"apiKeyMask"`
	HasKey      bool    `json:"hasKey"`
	Temperature float64 `json:"temperature"`
	MaxTokens   int     `json:"maxTokens"`
	TimeOut     int     `json:"timeOut"`
	Thinking    bool    `json:"thinking"`
	// ContextWindow 已保存的模型上下文容量，0 表示未保存指定容量。
	ContextWindow int `json:"contextWindow"`
}

// AiConfigInput 保存或测试时前端送来的字段；ID 为 0 表示新建，ApiKey 为空表示沿用已存的 Key。
type AiConfigInput struct {
	ID          uint    `json:"id"`
	Name        string  `json:"name"`
	BaseUrl     string  `json:"baseUrl"`
	ApiKey      string  `json:"apiKey"`
	ModelName   string  `json:"modelName"`
	Temperature float64 `json:"temperature"`
	MaxTokens   int     `json:"maxTokens"`
	TimeOut     int     `json:"timeOut"`
	Thinking    bool    `json:"thinking"`
	// ContextWindow 上下文窗口。语义与 MaxTokens 不同，刻意不用「>0 才覆盖」：
	//   - 传 0  = 清除已保存的容量；
	//   - 传 >0 = 按该值写入；
	//   - 不传   = 保留库里的值（旧调用方/只管别名的表单不会把用户设的窗口冲掉）。
	// 用指针区分「没传」和「传了 0」，wire 上仍是一个 number。
	ContextWindow *int `json:"contextWindow"`
}

// AiConfigTest 测试连接的结果：能列出模型即视为通；失败时 Error 写清原因。
type AiConfigTest struct {
	OK     bool     `json:"ok"`
	Models []string `json:"models"`
	Error  string   `json:"error"`
	// Note 探测成功但有保留意见时的说明（模型列表端点不存在、按手填模型名通过等）；
	// OK 为 false 时说明在 Error 里。
	Note string `json:"note,omitempty"`
}

// MaskApiKey 只暴露头尾各四位，够用户认出来是哪把 Key，不构成明文。
func MaskApiKey(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	r := []rune(key)
	if len(r) <= 8 {
		return "已保存（" + fmt.Sprintf("%d", len(r)) + " 位）"
	}
	return string(r[:4]) + "…" + string(r[len(r)-4:])
}

func ToAiConfigView(cfg *AIConfig) AiConfigView {
	return AiConfigView{
		ID:            cfg.ID,
		Name:          cfg.Name,
		BaseUrl:       cfg.BaseUrl,
		ModelName:     cfg.ModelName,
		ApiKeyMask:    MaskApiKey(cfg.ApiKey),
		HasKey:        strings.TrimSpace(cfg.ApiKey) != "",
		Temperature:   cfg.Temperature,
		MaxTokens:     cfg.MaxTokens,
		TimeOut:       cfg.TimeOut,
		Thinking:      cfg.Thinking,
		ContextWindow: cfg.ContextWindow,
	}
}

// GetAiConfigViews 列出所有对话类连接（不返回向量模型条目）。
func GetAiConfigViews() []AiConfigView {
	views := make([]AiConfigView, 0)
	for _, cfg := range GetSettingConfig().AiConfigs {
		if cfg == nil || cfg.ModelType == "embedding" {
			continue
		}
		views = append(views, ToAiConfigView(cfg))
	}
	return views
}

// SaveAiConfig 新建或更新一条连接。只改前端送来的字段；ApiKey 为空时保留库里原值。
func SaveAiConfig(input AiConfigInput) (*AiConfigView, error) {
	name := strings.TrimSpace(input.Name)
	base := strings.TrimRight(strings.TrimSpace(input.BaseUrl), "/")
	model := strings.TrimSpace(input.ModelName)
	if base == "" {
		return nil, errors.New("接口地址不能为空")
	}
	if model == "" {
		return nil, errors.New("模型名不能为空")
	}
	if name == "" {
		name = model
	}

	var cfg AIConfig
	if input.ID > 0 {
		if err := db.Dao.First(&cfg, input.ID).Error; err != nil {
			return nil, fmt.Errorf("没有找到这条连接：%w", err)
		}
	}
	cfg.Name = name
	cfg.BaseUrl = base
	cfg.ModelName = model
	// Key 允许为空：本地 Ollama 与同机部署的 OpenAI 兼容网关都不鉴权；留空等于保留原值，
	// 新连接留空就是一把 Key 都不存（R-WB-190：8 厂商里 Ollama 本来就没有 Key）。
	if k := strings.TrimSpace(input.ApiKey); k != "" {
		cfg.ApiKey = k
	}
	if cfg.ModelType == "" {
		cfg.ModelType = "chat"
	}
	if input.Temperature > 0 {
		cfg.Temperature = input.Temperature
	}
	if input.MaxTokens > 0 {
		cfg.MaxTokens = input.MaxTokens
	}
	if input.TimeOut > 0 {
		cfg.TimeOut = input.TimeOut
	}
	if cfg.TimeOut <= 0 {
		cfg.TimeOut = 300
	}
	cfg.Thinking = input.Thinking
	// 上下文窗口按传值写（不抄 MaxTokens 的「>0 才覆盖」）：0 清除已保存的容量；
	// 没传（nil）才保留原值。见 AiConfigInput.ContextWindow 的注释。
	if input.ContextWindow != nil {
		cw := *input.ContextWindow
		if cw < 0 {
			cw = 0
		}
		cfg.ContextWindow = cw
	}
	var err error
	if input.ID > 0 {
		err = db.Dao.Save(&cfg).Error
	} else {
		err = db.Dao.Create(&cfg).Error
	}
	if err != nil {
		logger.SugaredLogger.Errorf("保存 AI 连接失败: %v", err)
		return nil, fmt.Errorf("保存失败：%w", err)
	}
	// 刷新内存里的配置缓存
	ConfigureFromSettings(GetSettingConfig())
	view := ToAiConfigView(&cfg)
	return &view, nil
}

// DeleteAiConfig 删除一条连接；删完同样刷新缓存。
func DeleteAiConfig(id uint) error {
	if id == 0 {
		return errors.New("缺少连接 ID")
	}
	if err := db.Dao.Delete(&AIConfig{}, id).Error; err != nil {
		return fmt.Errorf("删除失败：%w", err)
	}
	ConfigureFromSettings(GetSettingConfig())
	return nil
}

// TestAiConfig 按厂商探测连通性并顺便列出模型。前端没填 Key 时（编辑已有连接）取库里保存的那把。
//
// 厂商不同，模型列表接口与鉴权头都不同（R-WB-190 环节 2）：OpenAI 兼容 /models + Bearer、
// 原生 Anthropic /v1/models + x-api-key、Gemini /v1beta/models?key=、本地 Ollama /api/tags。
// 认厂商只看接口地址（aiConfigVendor）；各探测函数都吃一个 base，测试用 httptest 直接喂。
func TestAiConfig(input AiConfigInput) *AiConfigTest {
	base, key, cfg := resolveAiTestTarget(input)
	if base == "" {
		return &AiConfigTest{Error: "接口地址为空"}
	}
	switch aiConfigVendor(base) {
	case aiVendorOllama:
		return testOllamaModels(base, key, cfg)
	case aiVendorAnthropic:
		return testAnthropicModels(base, key, cfg)
	case aiVendorGemini:
		return testGeminiModels(base, key, cfg)
	}
	return testOpenAICompatibleModels(base, key, cfg, strings.TrimSpace(input.ModelName))
}

// resolveAiTestTarget 取这一轮要测的地址/Key 与库里的那条连接（Key 留空时沿用已保存的）。
func resolveAiTestTarget(input AiConfigInput) (string, string, *AIConfig) {
	base := strings.TrimRight(strings.TrimSpace(input.BaseUrl), "/")
	key := strings.TrimSpace(input.ApiKey)
	var cfg *AIConfig
	if input.ID > 0 {
		for _, c := range GetSettingConfig().AiConfigs {
			if c != nil && c.ID == input.ID {
				cfg = c
				break
			}
		}
	}
	if base == "" && cfg != nil {
		base = cfg.BaseUrl
	}
	if key == "" && cfg != nil {
		key = cfg.ApiKey
	}
	return base, key, cfg
}

// 厂商标识：只有这几家有自己的一套模型列表接口，其余按 OpenAI 兼容处理。
const (
	aiVendorOpenAI    = "openai"
	aiVendorOllama    = "ollama"
	aiVendorAnthropic = "anthropic"
	aiVendorGemini    = "gemini"
)

// aiConfigVendor 从接口地址认厂商。只看地址：Key 的形态不可靠，地址是用户自己填的。
func aiConfigVendor(base string) string {
	lower := strings.ToLower(strings.TrimSpace(base))
	switch {
	case strings.Contains(lower, "11434"), strings.Contains(lower, "ollama"):
		return aiVendorOllama
	case strings.Contains(lower, "anthropic"):
		return aiVendorAnthropic
	case strings.Contains(lower, "generativelanguage.googleapis.com") && !strings.Contains(lower, "/openai"):
		// Gemini 的 OpenAI 兼容口（…/v1beta/openai/）按 OpenAI 那一套测，其余走原生 v1beta。
		return aiVendorGemini
	}
	return aiVendorOpenAI
}

// aiVendorRoot 取 scheme://host：模型列表接口的路径由各厂商固定，
// 用户填的 /v1、/v1beta 之类的路径不参与拼接，避免拼出 /v1/v1/models。
func aiVendorRoot(base string) string {
	if u, err := url.Parse(strings.TrimSpace(base)); err == nil && u.Host != "" {
		return u.Scheme + "://" + u.Host
	}
	return strings.TrimRight(strings.TrimSpace(base), "/")
}

// newAiTestRequest 建探测请求：统一的 Content-Type + 调用方配置里的额外请求头。
func newAiTestRequest(key string, cfg *AIConfig) *resty.Request {
	req := CreateHTTPClientWithTimeout(20*time.Second).R().
		SetHeader("Content-Type", "application/json")
	if key != "" {
		req = req.SetHeader("Authorization", "Bearer "+key)
	}
	if cfg != nil {
		if extra := BuildExtraHeaders(cfg.ExtraHeaders, ""); len(extra) > 0 {
			req = req.SetHeaders(extra)
		}
	}
	return req
}

// testOpenAICompatibleModels OpenAI 兼容的 /models：Bearer 鉴权，返回 {"data":[{"id":...}]}。
// 有些厂商（火山方舟的 ep-* 推理接入点等）没有模型列表端点：404/405 表示该端点不存在，
// 不是连接失败；填了模型名就把这条连接判为可用，并说明「列表端点不存在」。
func testOpenAICompatibleModels(base, key string, cfg *AIConfig, model string) *AiConfigTest {
	endpoint, _ := OpenAIChatEndpoint(base)
	resp, err := newAiTestRequest(key, cfg).Get(endpoint + "/models")
	if err != nil {
		return &AiConfigTest{Error: "连不上：" + err.Error()}
	}
	if resp.StatusCode() == 404 || resp.StatusCode() == 405 {
		if model != "" {
			return &AiConfigTest{
				OK:     true,
				Models: []string{model},
				Note:   "该地址不提供模型列表（HTTP " + strconv.Itoa(resp.StatusCode()) + "），已按手填的模型名通过；能否真正对话请在侧栏发一句验证",
			}
		}
		return &AiConfigTest{Error: "该地址不提供模型列表（HTTP " + strconv.Itoa(resp.StatusCode()) + "），请手工填写模型名后再测"}
	}
	if resp.StatusCode() != 200 {
		return &AiConfigTest{Error: openAIHTTPErrorMessage(resp.StatusCode(), resp.Body())}
	}
	models := parseOpenAIModelIDs(resp.Body())
	if len(models) == 0 {
		return &AiConfigTest{Error: "接口通了，但没有返回模型列表；请手工填写模型名"}
	}
	return &AiConfigTest{OK: true, Models: models}
}

// testAnthropicModels 原生 Anthropic：GET /v1/models + x-api-key + anthropic-version。
// 用 Bearer 会被拒（401），这是适配层里 Claude 一直测不通的原因。
func testAnthropicModels(base, key string, cfg *AIConfig) *AiConfigTest {
	req := newAiTestRequest("", cfg).
		SetHeader("x-api-key", key).
		SetHeader("anthropic-version", "2023-06-01")
	if key == "" {
		return &AiConfigTest{Error: "Anthropic 需要 API Key（x-api-key）"}
	}
	resp, err := req.Get(aiVendorRoot(base) + "/v1/models")
	if err != nil {
		return &AiConfigTest{Error: "连不上：" + err.Error()}
	}
	if resp.StatusCode() != 200 {
		return &AiConfigTest{Error: openAIHTTPErrorMessage(resp.StatusCode(), resp.Body())}
	}
	models := parseOpenAIModelIDs(resp.Body())
	if len(models) == 0 {
		return &AiConfigTest{Error: "接口通了，但没有返回模型列表；请手工填写模型名"}
	}
	return &AiConfigTest{OK: true, Models: models}
}

// testGeminiModels 原生 Gemini：GET /v1beta/models?key=…，返回 {"models":[{"name":"models/..."}]}。
func testGeminiModels(base, key string, cfg *AIConfig) *AiConfigTest {
	if key == "" {
		return &AiConfigTest{Error: "Gemini 需要 API Key"}
	}
	target := aiVendorRoot(base) + "/v1beta/models?key=" + url.QueryEscape(key)
	resp, err := newAiTestRequest("", cfg).Get(target)
	if err != nil {
		return &AiConfigTest{Error: "连不上：" + err.Error()}
	}
	if resp.StatusCode() != 200 {
		return &AiConfigTest{Error: openAIHTTPErrorMessage(resp.StatusCode(), resp.Body())}
	}
	var parsed struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(resp.Body(), &parsed); err != nil {
		return &AiConfigTest{Error: "响应不是 Gemini 的模型列表格式：" + err.Error()}
	}
	models := make([]string, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		name := strings.TrimPrefix(strings.TrimSpace(m.Name), "models/")
		if name != "" {
			models = append(models, name)
		}
	}
	if len(models) == 0 {
		return &AiConfigTest{Error: "接口通了，但没有返回模型列表；请手工填写模型名"}
	}
	return &AiConfigTest{OK: true, Models: models}
}

// testOllamaModels 本地 Ollama：先按 OpenAI 兼容试 /v1/models，不通再回退原生 /api/tags。
// 免 Key：本地服务不需要鉴权，Key 为空是正常配置，不是漏填。
func testOllamaModels(base, key string, cfg *AIConfig) *AiConfigTest {
	endpoint, _ := OpenAIChatEndpoint(base)
	var firstErr string
	if resp, err := newAiTestRequest(key, cfg).Get(endpoint + "/models"); err != nil {
		firstErr = "连不上：" + err.Error()
	} else if resp.StatusCode() == 200 {
		if models := parseOpenAIModelIDs(resp.Body()); len(models) > 0 {
			return &AiConfigTest{OK: true, Models: models}
		}
		firstErr = "OpenAI 兼容接口通了，但没有模型列表"
	} else {
		firstErr = openAIHTTPErrorMessage(resp.StatusCode(), resp.Body())
	}

	resp, err := newAiTestRequest("", cfg).Get(aiVendorRoot(base) + "/api/tags")
	if err != nil {
		return &AiConfigTest{Error: firstErr + "；原生 /api/tags 也连不上：" + err.Error()}
	}
	if resp.StatusCode() != 200 {
		return &AiConfigTest{Error: firstErr + "；原生 /api/tags：" + openAIHTTPErrorMessage(resp.StatusCode(), resp.Body())}
	}
	var parsed struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(resp.Body(), &parsed); err != nil {
		return &AiConfigTest{Error: "响应不是 Ollama 的 /api/tags 格式：" + err.Error()}
	}
	models := make([]string, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		if name := strings.TrimSpace(m.Name); name != "" {
			models = append(models, name)
		}
	}
	if len(models) == 0 {
		return &AiConfigTest{Error: "Ollama 连上了，但本地没有可用模型（ollama pull 一个再试）"}
	}
	return &AiConfigTest{OK: true, Models: models}
}

// parseOpenAIModelIDs 解析 {"data":[{"id":"..."}]}（OpenAI 兼容与 Anthropic 同一形状）。
func parseOpenAIModelIDs(body []byte) []string {
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}
	models := make([]string, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		if id := strings.TrimSpace(m.ID); id != "" {
			models = append(models, id)
		}
	}
	return models
}

func openAIHTTPErrorMessage(statusCode int, bodyBytes []byte) string {
	bodyText := strings.TrimSpace(string(bodyBytes))
	if bodyText == "" {
		return fmt.Sprintf("HTTP %d", statusCode)
	}

	res := &models.Resp{}
	if err := json.Unmarshal(bodyBytes, res); err == nil {
		if res.Error.Message != "" {
			return fmt.Sprintf("HTTP %d: %s", statusCode, res.Error.Message)
		}
		if res.Message != "" {
			return fmt.Sprintf("HTTP %d: %s", statusCode, res.Message)
		}
	}
	return fmt.Sprintf("HTTP %d: %s", statusCode, bodyText)
}

// OpenAIChatEndpoint separates an optional chat/completions path from its base URL.
func OpenAIChatEndpoint(baseURL string) (string, string) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return base, "/chat/completions"
	}

	if u, err := url.Parse(base); err == nil && u.Path != "" {
		path := strings.TrimRight(u.Path, "/")
		if strings.HasSuffix(path, "/chat/completions") {
			u.Path = strings.TrimSuffix(path, "/chat/completions")
			if u.Path == "" {
				u.Path = "/"
			}
			return strings.TrimRight(u.String(), "/"), "/chat/completions"
		}
	}

	if strings.HasSuffix(base, "/chat/completions") {
		return strings.TrimSuffix(base, "/chat/completions"), "/chat/completions"
	}
	return base, "/chat/completions"
}
