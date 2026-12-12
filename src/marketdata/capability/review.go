package capability

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"math"
	"slices"
	"strings"
	"time"
)

type ReviewInput struct {
	Codes   []string `json:"codes,omitempty"`
	Group   string   `json:"group,omitempty"`
	Anchors []string `json:"anchors,omitempty"`
	Days    int      `json:"days,omitempty"`
	Date    string   `json:"date,omitempty"`
}

type reviewSecurity struct{ code, name string }

// Selection reads existing watchlists, accepting both old and soft-deleted schemas.
func (s AnomalySource) reviewSelection(ctx context.Context, in ReviewInput) ([]reviewSecurity, error) {
	if (len(in.Codes) == 0) == (strings.TrimSpace(in.Group) == "") {
		return nil, fmt.Errorf("须且只能提供 codes 或 group")
	}
	codes := slices.Clone(in.Codes)
	names := map[string]string{}
	activeCodes := map[string]bool{}
	if s.HistoryDB != "" && !s.Standalone {
		db, err := openArchiveSQLite(s.HistoryDB)
		if err != nil {
			return nil, err
		}
		defer db.Close()
		active := func(table, alias string) (string, error) {
			rows, err := db.QueryContext(ctx, "PRAGMA table_info("+table+")")
			if err != nil {
				return "", err
			}
			defer rows.Close()
			filters := []string{}
			found := false
			for rows.Next() {
				var cid, notnull, pk int
				var name, kind string
				var def any
				if err := rows.Scan(&cid, &name, &kind, &notnull, &def, &pk); err != nil {
					return "", err
				}
				found = true
				if name == "is_del" {
					filters = append(filters, alias+"is_del = 0")
				}
				if name == "deleted_at" {
					filters = append(filters, alias+"deleted_at IS NULL")
				}
			}
			if !found {
				return "", fmt.Errorf("表 %s 不存在", table)
			}
			if len(filters) == 0 {
				return "1=1", rows.Err()
			}
			return strings.Join(filters, " AND "), rows.Err()
		}
		followed, followErr := active("followed_stock", "")
		if followErr == nil {
			rows, err := db.QueryContext(ctx, "SELECT stock_code, COALESCE(name,'') FROM followed_stock WHERE "+followed)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var raw, name string
				if err := rows.Scan(&raw, &name); err != nil {
					rows.Close()
					return nil, err
				}
				if code, ok := contract.NormalizeCode(raw); ok {
					names[code] = name
					activeCodes[code] = true
				}
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return nil, err
			}
		}
		if in.Group != "" {
			groups, err := active("stock_groups", "g.")
			if err != nil {
				return nil, err
			}
			members, err := active("group_stock_info", "m.")
			if err != nil {
				return nil, err
			}
			rows, err := db.QueryContext(ctx, "SELECT m.stock_code FROM group_stock_info m JOIN stock_groups g ON g.id=m.group_id WHERE g.name=? AND "+groups+" AND "+members, in.Group)
			if err != nil {
				return nil, err
			}
			for rows.Next() {
				var raw string
				if err := rows.Scan(&raw); err != nil {
					rows.Close()
					return nil, err
				}
				code, ok := contract.NormalizeCode(raw)
				if ok && (followErr != nil || activeCodes[code]) {
					codes = append(codes, code)
				}
			}
			err = rows.Err()
			rows.Close()
			if err != nil {
				return nil, err
			}
		}
	} else if in.Group != "" {
		return nil, fmt.Errorf("group 需要本地 SQLite 库")
	}
	out := []reviewSecurity{}
	seen := map[string]bool{}
	for _, raw := range codes {
		code, ok := contract.NormalizeCode(strings.TrimSpace(raw))
		if !ok {
			return nil, fmt.Errorf("无效证券代码 %q", raw)
		}
		if !seen[code] {
			out = append(out, reviewSecurity{code, names[code]})
			seen[code] = true
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("所选范围没有未删除的证券")
	}
	return out, nil
}

func reviewPacket(projection string, in ReviewInput) Packet {
	return Packet{Layer: resolve.LayerFrozen, Projection: projection, Status: contract.StatusUnavailable, Params: map[string]any{"codes": in.Codes, "group": in.Group, "date": in.Date}, Errors: map[string]string{}, Note: text("只读本地归档；缺失字段保留 null。")}
}

func (s AnomalySource) CostMatrix(ctx context.Context, in ReviewInput) (Packet, error) {
	return s.costMatrixWithClock(ctx, resolve.SystemClock().ForContext(ctx), in)
}

func (s AnomalySource) costMatrixWithClock(ctx context.Context, clock resolve.Clock, in ReviewInput) (Packet, error) {
	p := reviewPacket("cost_matrix", in)
	selected, err := s.reviewSelection(resolve.WithOffline(ctx), in)
	if err != nil {
		p.Errors["selection"] = err.Error()
		return p, nil
	}
	through := in.Date
	if through == "" {
		through = clock.Today()
	}
	if !validDay(through) {
		p.Errors["date"] = "无效日期"
		return p, nil
	}
	for _, d := range in.Anchors {
		if !validDay(d) || d > through {
			p.Errors["anchors"] = "锚定日期须有效且不晚于截止日"
			return p, nil
		}
	}
	var ready bool
	ctx, ready = prepareDailyWindow(ctx, &p, clock, through, 20, in.Anchors,
		[]string{"review", "cost-matrix", "--date", through, "--code", strings.Join(in.Codes, ",")})
	if !ready {
		return p, nil
	}
	ctx = resolve.WithOffline(ctx)
	dates, err := sources.TDXStoredDates(ctx, through, 550)
	if err != nil {
		p.Errors["daily"] = err.Error()
		return p, nil
	}
	if len(dates) == 0 {
		p.Errors["daily"] = "本地无 raw.tdx.day 日线"
		return p, nil
	}
	slices.Sort(dates)
	history := map[string]map[string]market.TDXDailyRow{}
	for _, sec := range selected {
		history[sec.code] = map[string]market.TDXDailyRow{}
	}
	gaps := []string{}
	for _, d := range dates {
		bars, e := sources.TDXDay(ctx, d, true)
		if e != nil {
			gaps = append(gaps, d+": "+e.Error())
			continue
		}
		for _, bar := range bars {
			if h, ok := history[bar.Market+bar.Code]; ok {
				h[d] = bar
			}
		}
	}
	latest := dates[len(dates)-1]
	storedDateSet := make(map[string]bool, len(dates))
	for _, d := range dates {
		storedDateSet[d] = true
	}
	expectedWindow, calErr := clock.TradingDaysBack(latest, 20)
	if calErr != nil {
		gaps = append(gaps, "交易日历不可用，窗口连续性未校验")
	}
	windowComplete := func(n int) ([]string, bool) {
		if calErr == nil {
			if len(expectedWindow) < n {
				return nil, false
			}
			win := expectedWindow[:n]
			missing := []string{}
			for _, d := range win {
				if !storedDateSet[d] {
					missing = append(missing, d)
				}
			}
			if len(missing) > 0 {
				msg := fmt.Sprintf("近 %d 交易日窗口缺少归档日：%s，相关窗口指标为 null", n, strings.Join(missing, ","))
				if !slices.Contains(gaps, msg) {
					gaps = append(gaps, msg)
				}
				return nil, false
			}
			return win, true
		}
		if len(dates) < n {
			return nil, false
		}
		return dates[len(dates)-n:], true
	}
	quoteRows := map[string]market.MarketSnapshotRow{}
	quoteDate := ""
	if store := sources.Cache().Store; store != nil {
		rec, found, e := store.LatestFinalized(ctx, resolve.Key{Dataset: quotes.DatasetID, Date: through}, quotes.Basis)
		if e != nil {
			gaps = append(gaps, e.Error())
		} else if found {
			var snapshot market.MarketQuotes
			if e = json.Unmarshal(rec.Payload, &snapshot); e != nil {
				gaps = append(gaps, e.Error())
			} else {
				quoteDate = rec.Key.Date
				for _, q := range snapshot.Rows {
					code, ok := contract.NormalizeCode(q.Code)
					if ok {
						quoteRows[code] = q
					}
				}
			}
		}
	}
	rows := []map[string]any{}
	for _, sec := range selected {
		bars := history[sec.code]
		last, found := bars[latest]
		var close *float64
		if found {
			close = positiveDailyNumber(last.Close)
		}
		q, qfound := quoteRows[sec.code]
		name := sec.name
		if name == "" {
			name = last.Name
		}
		row := map[string]any{"code": sec.code, "name": name, "date": latest, "close": close, "pct_3d": nil, "pct_10d": nil, "pct_20d": nil, "from_20d_high_pct": nil, "total_mv": nil, "float_mv": nil, "turnover": nil, "amount_3d": nil, "quote_date": nil}
		if qfound {
			row["total_mv"], row["float_mv"], row["turnover"], row["quote_date"] = q.TotalMV, q.FloatMV, q.Turnover, quoteDate
		} else {
			gaps = append(gaps, sec.code+" 缺 quotes.market，市值与换手为 null")
		}
		for _, n := range []int{3, 10, 20} {
			win, ok := windowComplete(n)
			if !ok {
				continue
			}
			growth := 1.0
			valid := true
			for _, d := range win {
				r, ok := bars[d]
				if !ok || r.Close <= 0 || r.PrevClose <= 0 {
					valid = false
					break
				}
				growth *= r.Close / r.PrevClose
			}
			if valid {
				row[fmt.Sprintf("pct_%dd", n)] = (growth - 1) * 100
			}
		}
		if win3, ok := windowComplete(3); ok {
			amount := 0.0
			valid := true
			for _, d := range win3 {
				r, ok := bars[d]
				if !ok || r.TradeAmount() == nil {
					valid = false
					break
				}
				amount += *r.TradeAmount()
			}
			if valid {
				row["amount_3d"] = amount
			}
		}
		if win20, ok := windowComplete(20); ok && close != nil {
			high := 0.0
			valid := true
			for _, d := range win20 {
				r, ok := bars[d]
				if !ok || r.High <= 0 {
					valid = false
					break
				}
				high = max(high, r.High)
			}
			if valid {
				row["from_20d_high_pct"] = (*close/high - 1) * 100
			}
		}
		anchors := map[string]any{}
		for _, d := range in.Anchors {
			var vwap, profit *float64
			if r, ok := bars[d]; ok {
				vol := float64(r.Volume) / 100
				vwap = dailyVWAP(r.TradeAmount(), &vol, positiveDailyNumber(r.Low), positiveDailyNumber(r.High))
				if close != nil && vwap != nil {
					v := (*close / *vwap - 1) * 100
					profit = &v
				}
			}
			anchors[d] = map[string]any{"vwap": vwap, "buyer_pnl_pct": profit}
		}
		row["anchors"] = anchors
		rows = append(rows, row)
	}
	if len(dates) < 20 {
		gaps = append(gaps, "不足 20 个归档交易日，长窗口字段为 null")
	}
	p.Status = contract.StatusOK
	if len(gaps) > 0 {
		p.Status = contract.StatusPartial
	}
	p.AsOf = text(latest)
	p.Provider = text("raw.tdx.day + quotes.market")
	p.Params["anchors"] = in.Anchors
	p.Note = text("涨幅按各交易日 close/prev_close 连乘；20 日高点为未复权最高价。锚定 VWAP 指锚定当日成交成本，买盘盈亏=(最新收盘/当日VWAP-1)×100，并非实际持仓结算。quote_date 单列快照日期。")
	p.Data = &Result{CurrentState: map[string]any{"rows": rows}, Gaps: gaps}
	return p, nil
}

func (s AnomalySource) Catalysts(ctx context.Context, in ReviewInput) (Packet, error) {
	p := reviewPacket("catalysts", in)
	ctx = resolve.WithOffline(ctx)
	selected, err := s.reviewSelection(ctx, in)
	if err != nil {
		p.Errors["selection"] = err.Error()
		return p, nil
	}
	day := in.Date
	if day == "" {
		day = resolve.SystemClock().ForContext(ctx).Today()
	}
	end, err := time.Parse(time.DateOnly, day)
	if err != nil {
		p.Errors["date"] = err.Error()
		return p, nil
	}
	days := in.Days
	if days == 0 {
		days = 7
	}
	if days < 1 || days > 366 {
		p.Errors["days"] = "days 须为 1 至 366"
		return p, nil
	}
	rows := []map[string]any{}
	gaps := []string{}
	covered := false
	for i := days - 1; i >= 0; i-- {
		date := end.AddDate(0, 0, -i).Format(time.DateOnly)
		articles, _, _, e := queryTelegraphArchiveSQLite(ctx, s.HistoryDB, date, "", "", math.MaxInt)
		if e != nil {
			if !slices.Contains(gaps, e.Error()) {
				gaps = append(gaps, e.Error())
			}
		} else {
			covered = true
		}
		for _, article := range articles {
			codes := []string{}
			body := article.Title + "\n" + article.Content
			for _, sec := range selected {
				if strings.Contains(body, contract.BareCode(sec.code)) || sec.name != "" && strings.Contains(body, sec.name) {
					codes = append(codes, sec.code)
				}
			}
			if len(codes) == 0 {
				continue
			}
			risk, catalyst := reviewFlags(body)
			rows = append(rows, map[string]any{"codes": codes, "kind": "telegraph_or_announcement", "source_id": article.SourceID, "source": article.Source, "time": article.Time, "title": article.Title, "content": article.Content, "url": article.URL, "risk_flags": risk, "catalyst_flags": catalyst})
		}
		for _, sec := range selected {
			events, e := readStockChangeEvents(ctx, s.HistoryDB, sec.code, date, false)
			if e != nil {
				if !slices.Contains(gaps, e.Error()) {
					gaps = append(gaps, e.Error())
				}
				continue
			}
			covered = true
			for _, event := range events {
				title := ""
				if event.TypeName != nil {
					title = *event.TypeName
				}
				risk, catalyst := reviewFlags(title)
				rows = append(rows, map[string]any{"codes": []string{sec.code}, "kind": "anomaly", "source_id": event.EvidenceID, "source": "stock_change_history", "time": event.At, "title": event.TypeName, "content": event, "risk_flags": risk, "catalyst_flags": catalyst})
			}
		}
	}
	if !covered {
		p.Errors["archive"] = strings.Join(gaps, "; ")
		return p, nil
	}
	gaps = append(gaps, "公告覆盖仅限本地 telegraph_list 已归档条目；证券关联按代码或自选名称匹配，未归档及仅行业别名关联的公告不在覆盖内。")
	p.Status = contract.StatusPartial
	p.Provider = text("telegraph_list + stock_change_history")
	p.AsOf = text(day)
	p.Params["days"] = days
	p.Data = &Result{CurrentState: map[string]any{"rows": rows, "total": len(rows)}, Gaps: gaps}
	p.Note = text("完整保留匹配证券的原始电报/公告标题、正文、时间与来源；关键词仅高亮，不筛掉未命中条目，也不表示事实已核验。")
	return p, nil
}

func reviewFlags(body string) ([]string, []string) {
	risks := []string{}
	catalysts := []string{}
	for _, word := range []string{"澄清", "辟谣", "未与华为合作", "解除合同", "违约", "停牌核查", "立案", "减持"} {
		if strings.Contains(body, word) {
			risks = append(risks, word)
		}
	}
	for _, word := range []string{"采购合同", "定增获批", "增资", "回购", "预增"} {
		if strings.Contains(body, word) {
			catalysts = append(catalysts, word)
		}
	}
	return risks, catalysts
}
