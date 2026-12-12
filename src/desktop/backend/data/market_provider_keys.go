package data

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
)

const marketProviderKeyProbeTimeout = 8 * time.Second

// MarketProviderKeyStatus 向前端返回行情数据源 API Key 状态（仅脱敏串，绝不返回明文）。
type MarketProviderKeyStatus struct {
	Provider    string `json:"provider"`
	DisplayName string `json:"displayName"`
	EnvVar      string `json:"envVar"`
	Configured  bool   `json:"configured"`
	Source      string `json:"source"` // "local" | "env" | "none"
	Masked      string `json:"masked"`
	HasLocal    bool   `json:"hasLocal"`
	HasEnv      bool   `json:"hasEnv"`
}

// MarketProviderKeySaveResult 保存/清除行情数据源 Key 的返回结果。
type MarketProviderKeySaveResult struct {
	Ok      bool                    `json:"ok"`
	Reason  string                  `json:"reason,omitempty"` // "empty" | "unsupported" | "invalid" | "network" | "io"
	Message string                  `json:"message"`
	Status  MarketProviderKeyStatus `json:"status"`
}

var marketProviderKeyProbeFunc = probeMarketProviderKeyLive

func marketProviderDisplayName(provider string) string {
	switch provider {
	case market.ProviderKeyFuyao:
		return "扶摇"
	case market.ProviderKeyTickFlow:
		return "TickFlow"
	default:
		return provider
	}
}

func marketProviderKeyStatus(provider string) MarketProviderKeyStatus {
	envVar, _ := market.ProviderKeyEnvVar(provider)
	key, source := market.ProviderAPIKeyWithSource(provider)
	hasLocal, hasEnv := market.ProviderAPIKeyFlags(provider)
	return MarketProviderKeyStatus{
		Provider:    provider,
		DisplayName: marketProviderDisplayName(provider),
		EnvVar:      envVar,
		Configured:  key != "",
		Source:      source,
		Masked:      market.MaskProviderAPIKey(key),
		HasLocal:    hasLocal,
		HasEnv:      hasEnv,
	}
}

// GetMarketProviderKeys 返回所有支持配置 API Key 的行情数据源状态。
func GetMarketProviderKeys() []MarketProviderKeyStatus {
	return []MarketProviderKeyStatus{
		marketProviderKeyStatus(market.ProviderKeyFuyao),
		marketProviderKeyStatus(market.ProviderKeyTickFlow),
	}
}

// SaveMarketProviderKey 沿用 TSP「先探后存」原则：先用真实接口验证 Key 有效，再落盘生效。
func SaveMarketProviderKey(ctx context.Context, provider, rawKey string) MarketProviderKeySaveResult {
	norm := strings.ToLower(strings.TrimSpace(provider))
	if _, ok := market.ProviderKeyEnvVar(norm); !ok {
		return MarketProviderKeySaveResult{
			Ok:      false,
			Reason:  "unsupported",
			Message: fmt.Sprintf("不支持的数据源：%s", provider),
		}
	}
	key := strings.TrimSpace(rawKey)
	if key == "" {
		return MarketProviderKeySaveResult{
			Ok:      false,
			Reason:  "empty",
			Message: "请先粘贴 API Key",
			Status:  marketProviderKeyStatus(norm),
		}
	}
	if strings.ContainsAny(key, "\r\n\t ") {
		return MarketProviderKeySaveResult{
			Ok:      false,
			Reason:  "invalid",
			Message: "API Key 不能包含空格或换行，请检查后重试（未保存）",
			Status:  marketProviderKeyStatus(norm),
		}
	}

	probeCtx, cancel := context.WithTimeout(ctx, marketProviderKeyProbeTimeout)
	defer cancel()
	reason, probeErr := marketProviderKeyProbeFunc(probeCtx, norm, key)
	if probeErr != nil {
		logger.SugaredLogger.Warnf("行情数据源 Key 校验失败 provider=%s reason=%s err=%v", norm, reason, probeErr)
		return MarketProviderKeySaveResult{
			Ok:      false,
			Reason:  reason,
			Message: probeErr.Error(),
			Status:  marketProviderKeyStatus(norm),
		}
	}

	if err := market.SetLocalProviderAPIKey(norm, key); err != nil {
		return MarketProviderKeySaveResult{
			Ok:      false,
			Reason:  "io",
			Message: "写入本地配置失败：" + err.Error(),
			Status:  marketProviderKeyStatus(norm),
		}
	}
	if norm == market.ProviderKeyFuyao {
		market.ClearCalendarFailure()
	}
	return MarketProviderKeySaveResult{
		Ok:      true,
		Message: marketProviderDisplayName(norm) + " API Key 验证通过并已保存",
		Status:  marketProviderKeyStatus(norm),
	}
}

// ClearMarketProviderKey 清除界面保存的本地 Key（若系统环境变量有同名变量则自动回退）。
func ClearMarketProviderKey(provider string) MarketProviderKeySaveResult {
	norm := strings.ToLower(strings.TrimSpace(provider))
	if _, ok := market.ProviderKeyEnvVar(norm); !ok {
		return MarketProviderKeySaveResult{
			Ok:      false,
			Reason:  "unsupported",
			Message: fmt.Sprintf("不支持的数据源：%s", provider),
		}
	}
	if err := market.ClearLocalProviderAPIKey(norm); err != nil {
		return MarketProviderKeySaveResult{
			Ok:      false,
			Reason:  "io",
			Message: "清除失败：" + err.Error(),
			Status:  marketProviderKeyStatus(norm),
		}
	}
	status := marketProviderKeyStatus(norm)
	msg := "已清除本地保存的 " + status.DisplayName + " API Key"
	if status.HasEnv {
		msg += "（系统环境变量中的 " + status.EnvVar + " 仍生效）"
	} else {
		msg += "，当前自动使用免费公共源"
	}
	return MarketProviderKeySaveResult{
		Ok:      true,
		Message: msg,
		Status:  status,
	}
}

func probeMarketProviderKeyLive(ctx context.Context, provider, key string) (string, error) {
	return probeMarketProviderKeyWithClient(ctx, newMarketProviderProbeClient(egress.Transport()), provider, key)
}

func probeMarketProviderKeyWithClient(ctx context.Context, client *http.Client, provider, key string) (string, error) {
	switch provider {
	case market.ProviderKeyFuyao:
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://fuyao.aicubes.cn/api/a-share/calendar/trading-days", nil)
		if err != nil {
			return "network", fmt.Errorf("构造扶摇验证请求失败：%v", err)
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Mozilla/5.0")
		req.Header.Set("X-API-Key", key)
		resp, err := client.Do(req)
		if err != nil {
			return "network", fmt.Errorf("无法连接扶摇服务，请检查网络后重试（未保存）")
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return "invalid", fmt.Errorf("扶摇 API Key 无效或已过期（HTTP %d），未保存", resp.StatusCode)
		}
		if resp.StatusCode != http.StatusOK {
			return "network", fmt.Errorf("扶摇验证返回 HTTP %d，请稍后重试（未保存）", resp.StatusCode)
		}
		var reply struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
			Data    struct {
				Item []json.RawMessage `json:"item"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &reply); err != nil {
			return "network", fmt.Errorf("扶摇验证返回格式异常，未保存")
		}
		if !fuyaoCodeZero(reply.Code) {
			if msg := strings.TrimSpace(reply.Message); msg != "" {
				return "invalid", fmt.Errorf("扶摇拒绝该 Key：%s（未保存）", msg)
			}
			return "invalid", fmt.Errorf("扶摇拒绝该 Key（code=%v），未保存", reply.Code)
		}
		if len(reply.Data.Item) == 0 {
			return "network", fmt.Errorf("扶摇验证返回空日历，请稍后重试（未保存）")
		}
		return "", nil

	case market.ProviderKeyTickFlow:
		params := url.Values{
			"symbols": {"000001.SH"},
			"period":  {"1d"},
			"adjust":  {"none"},
			"count":   {"1"},
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.tickflow.org/v1/klines/batch?"+params.Encode(), nil)
		if err != nil {
			return "network", fmt.Errorf("构造 TickFlow 验证请求失败：%v", err)
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "Mozilla/5.0")
		req.Header.Set("X-API-Key", key)
		resp, err := client.Do(req)
		if err != nil {
			return "network", fmt.Errorf("无法连接 TickFlow 服务，请检查网络后重试（未保存）")
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return "invalid", fmt.Errorf("TickFlow API Key 无效或已过期（HTTP %d），未保存", resp.StatusCode)
		}
		if resp.StatusCode != http.StatusOK {
			return "network", fmt.Errorf("TickFlow 验证返回 HTTP %d，请稍后重试（未保存）", resp.StatusCode)
		}
		var reply struct {
			Data map[string]struct {
				Timestamp []int64 `json:"timestamp"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &reply); err != nil || len(reply.Data["000001.SH"].Timestamp) == 0 {
			return "network", fmt.Errorf("TickFlow 验证返回异常，请稍后重试（未保存）")
		}
		return "", nil

	default:
		return "unsupported", fmt.Errorf("不支持的数据源：%s", provider)
	}
}

func fuyaoCodeZero(code any) bool {
	switch v := code.(type) {
	case nil:
		return true
	case float64:
		return v == 0
	case string:
		return v == "" || v == "0"
	default:
		return false
	}
}

func newMarketProviderProbeClient(transport http.RoundTripper) *http.Client {
	client := *market.MarketSourceClient().GetClient()
	client.Transport = transport
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &client
}
