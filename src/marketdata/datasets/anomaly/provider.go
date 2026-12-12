package anomaly

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

const (
	stockChangesURL     = "https://push2ex.eastmoney.com/getAllStockChanges"
	stockChangesReferer = "https://quote.eastmoney.com/"
	stockChangesUT      = "7eea3edcaed734bea9cbfc24409ed989"
)

// AllTypes 全部 22 种异动类型码：桌面定时保存与独立 data collect 都按这一份全集采集。
var AllTypes = []int{
	8201, 8202, 8193, 4, 32, 64, 8207, 8209, 8211, 8213, 8215,
	8204, 8203, 8194, 8, 16, 128, 8208, 8210, 8212, 8214, 8216,
}

// changeTypeNames 异动类型码 → 中文（与前端 model.CHANGE_TYPES 同一份口径）。
var changeTypeNames = map[int]string{
	8201: "火箭发射", 8202: "快速反弹", 8193: "大笔买入", 4: "封涨停板",
	32: "打开跌停板", 64: "有大买盘", 8207: "竞价上涨", 8209: "高开5日线",
	8211: "向上缺口", 8213: "60日新高", 8215: "60日大幅上涨", 8204: "加速下跌",
	8203: "高台跳水", 8194: "大笔卖出", 8: "封跌停板", 16: "打开涨停板",
	128: "有大卖盘", 8208: "竞价下跌", 8210: "低开5日线", 8212: "向下缺口",
	8214: "60日新低", 8216: "60日大幅下跌",
}

// paramsKey 把查询条件编码成解析器的 Key.Params（不同预设 / 分页各自独立缓存）。
func paramsKey(changeTypes []int, pageIndex, pageSize int) string {
	typeStrs := make([]string, len(changeTypes))
	for i, t := range changeTypes {
		typeStrs[i] = strconv.Itoa(t)
	}
	return strings.Join(typeStrs, ",") + "|" + strconv.Itoa(pageIndex) + "|" + strconv.Itoa(pageSize)
}

// parseParams 从 Key.Params 解出查询条件；解不出来时按「空参数」处理（不崩溃）。
func parseParams(params string) (changeTypes []int, pageIndex, pageSize int) {
	parts := strings.Split(params, "|")
	if len(parts) != 3 {
		return nil, 0, 0
	}
	pageIndex, _ = strconv.Atoi(parts[1])
	pageSize, _ = strconv.Atoi(parts[2])
	for _, s := range strings.Split(parts[0], ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			changeTypes = append(changeTypes, n)
		}
	}
	return changeTypes, pageIndex, pageSize
}

// eastmoneyProvider 东财 push2ex 实时异动主源；响应只带时分秒，只服务上海当日。
type eastmoneyProvider struct {
	get   market.JSONGetter
	clock resolve.Clock
}

func (eastmoneyProvider) Name() string { return SourceEastmoney }

func (p eastmoneyProvider) Supports(req resolve.Request) (resolve.Capability, bool) {
	if req.Key.Date != req.Today {
		return resolve.Capability{}, false
	}
	return resolve.Capability{Priority: 0, Timeout: 10 * time.Second}, true
}

func (p eastmoneyProvider) Fetch(ctx context.Context, req resolve.Request) (Snapshot, resolve.Meta, error) {
	types, page, size := parseParams(req.Key.Params)
	typeStrs := make([]string, len(types))
	for i, t := range types {
		typeStrs[i] = strconv.Itoa(t)
	}
	url := fmt.Sprintf("%s?type=%s&ut=%s&pageindex=%d&pagesize=%d&dpt=wzchanges&_=%d",
		stockChangesURL, strings.Join(typeStrs, ","), stockChangesUT, page, size, p.clock.Now().UnixMilli())

	body, err := p.get(ctx, url, stockChangesReferer)
	if err != nil {
		return Snapshot{}, resolve.Meta{}, err
	}
	jsonStr := stripJSONP(string(body))
	if strings.TrimSpace(jsonStr) == "" {
		return Snapshot{}, resolve.Meta{}, fmt.Errorf("push2ex 异动返回为空")
	}
	var apiResp struct {
		Data struct {
			Tc       int `json:"tc"`
			Allstock []struct {
				Tm int    `json:"tm"`
				C  string `json:"c"`
				M  int    `json:"m"`
				N  string `json:"n"`
				T  int    `json:"t"`
				I  string `json:"i"`
			} `json:"allstock"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &apiResp); err != nil {
		return Snapshot{}, resolve.Meta{}, fmt.Errorf("解析 push2ex 异动失败: %w", err)
	}

	rows := make([]Change, 0, len(apiResp.Data.Allstock))
	latest := ""
	for _, item := range apiResp.Data.Allstock {
		// 归一证券代码（C02）：数据集统一产出 sh|sz|bj + 6 位；源不认的形态保留原样不猜市场。
		code, _ := contract.NormalizeCode(item.C)
		if code == "" {
			code = strings.TrimSpace(item.C)
		}
		row := Change{
			Time:       formatClock(item.Tm),
			Code:       code,
			Name:       strings.TrimSpace(item.N),
			Market:     item.M,
			ChangeType: item.T,
			TypeName:   changeTypeName(item.T),
			Industry:   market.LookupStockIndustry(code),
		}
		parseItemFields(item.I, &row, item.T)
		if row.Time > latest {
			latest = row.Time
		}
		rows = append(rows, row)
	}

	meta := resolve.Meta{
		Provider:  SourceEastmoney,
		FetchedAt: p.clock.Now().In(p.clock.Location).Format("2006-01-02 15:04:05"),
	}
	if latest != "" {
		meta.AsOf = req.Key.Date + " " + latest
	}
	return Snapshot{Date: req.Key.Date, Rows: rows}, meta, nil
}

// stripJSONP 去掉可能的 jsonp 包裹（历史上东财某些端点返回 name(...)）。
var jsonpWrap = regexp.MustCompile(`^\w+\((.*)\)$`)

func stripJSONP(raw string) string {
	if m := jsonpWrap.FindStringSubmatch(strings.TrimSpace(raw)); len(m) > 1 {
		return m[1]
	}
	return raw
}

// formatClock 东财 tm（如 145039）→ HH:MM:SS。
func formatClock(tm int) string {
	hour, minute, second := tm/10000, (tm%10000)/100, tm%100
	return fmt.Sprintf("%02d:%02d:%02d", hour, minute, second)
}

func changeTypeName(t int) string {
	if name, ok := changeTypeNames[t]; ok {
		return name
	}
	return fmt.Sprintf("类型%d", t)
}

// parseItemFields 把东财异动行里的 i 字段（逗号分隔，不同类型位序不同）归一成价量幅额。
func parseItemFields(data string, item *Change, changeType int) {
	parts := strings.Split(data, ",")
	rate := func(i int) {
		if len(parts) > i {
			if v, err := strconv.ParseFloat(parts[i], 64); err == nil {
				item.ChangeRate = v * 100
			}
		}
	}
	price := func(i int) {
		if len(parts) > i {
			if v, err := strconv.ParseFloat(parts[i], 64); err == nil {
				item.Price = v
			}
		}
	}
	vol := func(i int) {
		if len(parts) > i {
			if v, err := strconv.ParseInt(parts[i], 10, 64); err == nil {
				item.Volume = v
			}
		}
	}
	amount := func(i int) {
		if len(parts) > i {
			if v, err := strconv.ParseFloat(parts[i], 64); err == nil {
				item.Amount = v
			}
		}
	}
	switch changeType {
	case 8201, 8202, 8203, 8204, 8207, 8208, 8209, 8210:
		rate(0)
		price(1)
	case 8193, 8194:
		vol(0)
		price(1)
		rate(2)
		amount(3)
	case 4, 8:
		price(0)
		vol(1)
		rate(3)
	case 16, 32:
		price(0)
		rate(1)
	case 64, 128:
		vol(0)
		price(1)
		rate(2)
		amount(3)
	case 8213, 8214:
		price(0)
		rate(2)
	case 8211, 8212, 8215, 8216:
		// 8211/8212(向上/向下缺口) 与 8215/8216(60日大幅上涨/下跌) 的 i 字段均为「阶段幅度,现价,当日涨跌幅」；
		// parts[2] 才是当日真实涨跌幅，parts[0] 在 8215/8216 上与当日涨幅不同。
		price(1)
		rate(2)
	default:
		vol(0)
		price(1)
		rate(2)
		amount(3)
	}
}
