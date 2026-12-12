package market

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
)

const fuyaoAdjustmentURL = "https://fuyao.aicubes.cn/api/a-share/corporate-actions/adjustment-factors"
const fuyaoAdjustmentResponseLimit = 1 << 20

// FuyaoAdjustmentEvent 是扶摇除权除息事件表的一行（每股口径）。
// 实测（2026-12-04，600030 / 600036 / 600519 / 000001 共 119 行）：BonusPerShare 是送股与转增合计；
// 配股不给条款，多数只留一行现金与送转都为 0 的日期占位，个别与同日分红合在一行、没有任何标记。
type FuyaoAdjustmentEvent struct {
	ExDate        string
	CashPerShare  float64
	BonusPerShare float64
}

// FetchFuyaoAdjustmentEvents 读取扶摇个股的全部除权除息事件（端点 corporate-actions/adjustment-factors，需扶摇 Key），
// 按除权日升序，只保留 through（含）之前的事件。经行情出口；带 Key 的请求不跟随重定向。
func FetchFuyaoAdjustmentEvents(ctx context.Context, code string, through time.Time) ([]FuyaoAdjustmentEvent, error) {
	key := strings.TrimSpace(ProviderAPIKey(ProviderKeyFuyao))
	if key == "" {
		return nil, fmt.Errorf("未配置扶摇 Key")
	}
	symbol, ok := fuyaoIndexSymbol(code)
	if _, kind, valid := contract.ClassifyCode(code); !ok || !valid || kind != contract.KindStock {
		return nil, fmt.Errorf("扶摇除权事件只支持 A 股个股: %s", code)
	}
	query := url.Values{"thscode": {symbol}}.Encode()
	body, err := recordedFetch(ctx, "exrights.fuyao", query, func(ctx context.Context) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fuyaoAdjustmentURL+"?"+query, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("X-API-Key", key)
		transport := egressJSONClient.GetClient().Transport
		if transport == nil {
			transport = egress.Transport()
		}
		resp, err := transport.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("扶摇除权事件 HTTP %d", resp.StatusCode)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, fuyaoAdjustmentResponseLimit+1))
		if err == nil && len(body) > fuyaoAdjustmentResponseLimit {
			err = fmt.Errorf("扶摇除权事件响应超过上限")
		}
		return body, err
	})
	if err != nil {
		return nil, err
	}
	return ParseFuyaoAdjustmentEvents(body, symbol, through.In(TradingLocation).Format(time.DateOnly))
}

// ParseFuyaoAdjustmentEvents 解析原始返回：同一除权日的多行合并，按除权日升序，只留 through（含）之前的。
func ParseFuyaoAdjustmentEvents(body []byte, symbol, through string) ([]FuyaoAdjustmentEvent, error) {
	var reply struct {
		Code    *int   `json:"code"`
		Message string `json:"message"`
		Data    struct {
			Symbol string `json:"thscode"`
			Items  []struct {
				ExDateMS int64    `json:"ex_date_ms"`
				Cash     *float64 `json:"dividend_per_share"`
				Bonus    *float64 `json:"per_share_bonus"`
			} `json:"item"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		return nil, fmt.Errorf("扶摇除权事件格式异常: %w", err)
	}
	if reply.Code == nil || *reply.Code != 0 {
		return nil, fmt.Errorf("扶摇除权事件返回错误: %s", reply.Message)
	}
	if reply.Data.Symbol != symbol {
		return nil, fmt.Errorf("扶摇未返回 %s 的除权事件", symbol)
	}
	byDay := map[string]*FuyaoAdjustmentEvent{}
	for _, item := range reply.Data.Items {
		at := time.UnixMilli(item.ExDateMS).In(TradingLocation)
		if at.Hour() == 23 && at.Year() < 1992 {
			at = at.Add(time.Hour) // 1986–1991 夏令时期间的时间戳落在前一天 23 点
		}
		if at.Hour() != 0 || at.Minute() != 0 || item.Cash == nil || item.Bonus == nil ||
			*item.Cash < 0 || *item.Bonus < 0 || math.IsNaN(*item.Cash) || math.IsNaN(*item.Bonus) {
			return nil, fmt.Errorf("扶摇 %s 除权事件行无效: %d", symbol, item.ExDateMS)
		}
		day := at.Format(time.DateOnly)
		if day > through {
			continue
		}
		event := byDay[day]
		if event == nil {
			event = &FuyaoAdjustmentEvent{ExDate: day}
			byDay[day] = event
		}
		event.CashPerShare += *item.Cash
		event.BonusPerShare += *item.Bonus
	}
	events := make([]FuyaoAdjustmentEvent, 0, len(byDay))
	for _, event := range byDay {
		events = append(events, *event)
	}
	slices.SortFunc(events, func(a, b FuyaoAdjustmentEvent) int { return strings.Compare(a.ExDate, b.ExDate) })
	return events, nil
}
