package data

import (
	"encoding/json"
	"github.com/google/uuid"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"os"
	"strings"
)

// ParseHeaders 解析 JSON 格式的 HTTP Headers 字符串为 map。
// 供 agent 层在 einomcp.Config.CustomHeaders 中使用，确保工具调用（tools/call）
// 请求时也带上自定义 header（如 X-api-key），而不仅仅是 transport 层的 initialize/list 请求。
func ParseHeaders(headersStr string) map[string]string {
	if headersStr == "" {
		return nil
	}
	var headers map[string]string
	if err := json.Unmarshal([]byte(headersStr), &headers); err != nil {
		logger.SugaredLogger.Warnf("解析MCP Headers失败: %v", err)
		return nil
	}
	return headers
}

// ExpandHeaderVars 展开 Header 值中的模板变量。
// 支持的变量：
//   - {{sessionId}} / {{conversationId}}：替换为传入的 sessionId（为空则自动生成 UUID）
//   - {{uuid}}：每次调用生成新的 UUID
//   - {{env.VAR_NAME}}：读取环境变量（如 {{env.WESTOCK_TOKEN}}），
//     适合存放 API Token 等敏感凭证，避免明文进数据库
func ExpandHeaderVars(val, sessionId string) string {
	s := sessionId
	if s == "" {
		s = uuid.NewString()
	}
	val = strings.ReplaceAll(val, "{{sessionId}}", s)
	val = strings.ReplaceAll(val, "{{conversationId}}", s)
	val = strings.ReplaceAll(val, "{{uuid}}", uuid.NewString())
	// {{env.VAR}} 环境变量展开（未定义的变量替换为空串）
	if start := strings.Index(val, "{{env."); start >= 0 {
		if end := strings.Index(val[start:], "}}"); end > 0 {
			name := val[start+len("{{env.") : start+end]
			envVal := os.Getenv(name)
			val = strings.ReplaceAll(val, "{{env."+name+"}}", envVal)
		}
	}
	return val
}

// BuildExtraHeaders 解析 AIConfig.ExtraHeaders（JSON 字符串）并展开模板变量，
// 返回可直接用于 HTTP 请求的 header map。sessionId 为空时自动生成。
func BuildExtraHeaders(extraHeadersStr, sessionId string) map[string]string {
	raw := ParseHeaders(extraHeadersStr)
	if len(raw) == 0 {
		return nil
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		out[k] = ExpandHeaderVars(v, sessionId)
	}
	return out
}
