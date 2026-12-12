package board

// 财联社板块异动锚点（www.cls.cn/v3/transaction/anchor）：某交易日哪些板块在几点异动、方向如何。
// 从桌面 data/cls_market_api.go 迁来；按日缓存，盘中 2 分钟、收盘后 20 分钟。

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type clsAnchorCacheEntry struct {
	at   time.Time
	rows []SectorAnchor
}

var clsAnchorCache = struct {
	sync.Mutex
	m map[string]clsAnchorCacheEntry
}{m: map[string]clsAnchorCacheEntry{}}

// SectorAnchor 板块异动事件
type SectorAnchor struct {
	SymbolCode string `json:"symbol_code"` // 板块代码
	SymbolName string `json:"symbol_name"` // 板块名称
	ArticleID  int    `json:"article_id"`  // 文章ID
	CTime      string `json:"c_time"`      // 异动时间
	Float      string `json:"float"`       // up=涨, down=跌
}

// The caller owns the requested date. Empty data or a failed source is not a
// reason to substitute another day's anchors, especially in a stock profile.
// SectorAnchors 取 date（空则 ctx 时钟的今天）的财联社板块异动锚点。
func SectorAnchors(ctx context.Context, date string) ([]SectorAnchor, error) {
	clock := resolve.SystemClock().ForContext(ctx)
	if date == "" {
		date = clock.Today()
	}
	day, err := clock.ParseDay(date)
	if err != nil {
		return nil, err
	}
	dateStr := day.Format("20060102")
	now := clock.Now()
	ttl := 2 * time.Minute
	if clock.PhaseAt(0) == resolve.PhaseClosed {
		ttl = 20 * time.Minute
	}
	clsAnchorCache.Lock()
	if entry, ok := clsAnchorCache.m[dateStr]; ok && now.Sub(entry.at) < ttl {
		cached := entry.rows
		clsAnchorCache.Unlock()
		return cached, nil
	}
	clsAnchorCache.Unlock()
	ctx, cancel := context.WithTimeout(ctx, market.DefaultJSONAttemptTimeout)
	defer cancel()
	rows, err := fetchSectorAnchors(ctx, day.Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	clsAnchorCache.Lock()
	clsAnchorCache.m[dateStr] = clsAnchorCacheEntry{at: clock.Now(), rows: rows}
	clsAnchorCache.Unlock()
	return rows, nil
}

func fetchSectorAnchors(ctx context.Context, date string) ([]SectorAnchor, error) {
	url := fmt.Sprintf("https://www.cls.cn/v3/transaction/anchor?app=CailianpressWeb&cdate=%s&os=web&sv=8.7.9", date)
	body, err := market.SourceJSONGet(ctx, url, "https://www.cls.cn/finance")
	if err != nil {
		return nil, err
	}
	var resp struct {
		Errno *int           `json:"errno"`
		Msg   string         `json:"msg"`
		Data  []SectorAnchor `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	if resp.Errno == nil || *resp.Errno != 0 || resp.Data == nil {
		return nil, fmt.Errorf("财联社板块锚点响应无效：%s", resp.Msg)
	}
	for i := range resp.Data {
		clock := strings.TrimSpace(resp.Data[i].CTime)
		if len(clock) == 5 && clock[2] == ':' {
			clock += ":00"
		}
		if len(clock) == 8 && clock[2] == ':' {
			resp.Data[i].CTime = date + " " + clock
		}
	}
	return resp.Data, nil
}

// SameName 财联社与东财的板块名写法不同（「半导体」对「半导体概念」），去掉常见后缀再比。
func SameName(a, b string) bool {
	norm := func(s string) string {
		s = strings.TrimSpace(s)
		for _, suf := range []string{"概念股", "概念", "板块", "行业", "Ⅱ", "Ⅲ"} {
			s = strings.TrimSuffix(s, suf)
		}
		return s
	}
	x, y := norm(a), norm(b)
	// 去掉写法后缀后必须相同：银行/浦发银行（个股）、半导体/半导体设备（另一个板块）都不算
	return len([]rune(x)) >= 2 && x == y
}
