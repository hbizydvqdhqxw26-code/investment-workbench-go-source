package lhb

// 龙虎榜在线明细（东财数据中心）：个股买五卖五席位、当日榜单、游资 / 机构 / 跨股营业部汇总。
// 从桌面 data/lhb_seat_api.go 迁来；本地定稿快照仍走本包的 Daily（resolve 数据集），这里只管在线现取。
// 买入席位报表 RPT_BILLBOARD_DAILYDETAILSBUY（旧报表 RPT_BILLBOARD_TRADEDETAILSBUY 已下线），
// 卖出席位报表 RPT_BILLBOARD_DAILYDETAILSSELL，榜单 RPT_DAILYBILLBOARD_DETAILSNEW。

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"github.com/tidwall/gjson"
)

const lhbReferer = "https://data.eastmoney.com/stock/tradedetail.html"

// lhbGet 经行情出口读东财数据中心报表（查询参数按 params 编码）。
func lhbGet(ctx context.Context, params map[string]string) (gjson.Result, error) {
	q := url.Values{}
	for k, v := range params {
		q.Set(k, v)
	}
	body, err := viewReport(ctx, lhbSeatDataURL+"?"+q.Encode())
	if err != nil {
		return gjson.Result{}, err
	}
	return gjson.ParseBytes(body), nil
}

// dayOrLatest 空日期回退到 ctx 时钟下最近一个已发布龙虎榜的交易日。
func dayOrLatest(ctx context.Context, date string) string {
	if date != "" {
		return date
	}
	return LatestPublishedDay(resolve.SystemClock().ForContext(ctx).Now())
}

const lhbSeatDataURL = "https://datacenter-web.eastmoney.com/api/data/v1/get"

// LatestPublishedDay 返回 now 时点最近一个大概率已发布龙虎榜的交易日（北京时间）。
// 东财龙虎榜在交易日收盘后约 17 点发布：当天 17 点后取今天，
// 否则向前回退跳过周末（节假日无法本地判断，返回空数据属正常）。
func LatestPublishedDay(now time.Time) string {
	d := now.In(market.TradingLocation)
	if d.Hour() < 17 {
		d = d.AddDate(0, 0, -1)
	}
	for d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
		d = d.AddDate(0, 0, -1)
	}
	return d.Format("2006-01-02")
}

// LiveSeats 查询个股某交易日龙虎榜买5卖5席位明细。
// date 为空回退到最近一个已发布龙虎榜的交易日；返回买卖席位列表（含机构/游资/北向识别）。
// 返回值总不为 nil；任一方向请求失败时 err 非空，此时席位表不全，不能当作「未上榜」。
func LiveSeats(ctx context.Context, stockCode, date string) (*models.LhbSeatDetailData, error) {
	stockCode = contract.BareCode(stockCode)
	date = dayOrLatest(ctx, date)
	result := &models.LhbSeatDetailData{
		StockCode: stockCode,
		TradeDate: date,
	}
	var firstRow, sellFirstRow gjson.Result
	var buyErr, sellErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		result.BuySeats, firstRow, buyErr = fetchLhbSeatList(ctx, stockCode, date, "RPT_BILLBOARD_DAILYDETAILSBUY", "BUY")
	}()
	go func() {
		defer wg.Done()
		result.SellSeats, sellFirstRow, sellErr = fetchLhbSeatList(ctx, stockCode, date, "RPT_BILLBOARD_DAILYDETAILSSELL", "SELL")
	}()
	wg.Wait()
	if !firstRow.Exists() {
		firstRow = sellFirstRow
	}
	// 上榜原因/收盘价等公共字段从首条记录取
	if firstRow.Exists() {
		result.Explanation = firstRow.Get("EXPLANATION").String()
		result.ChangeRate = firstRow.Get("CHANGE_RATE").Float()
		result.ClosePrice = firstRow.Get("CLOSE_PRICE").Float()
		result.AccumAmount = firstRow.Get("ACCUM_AMOUNT").Float()
	}
	return result, errors.Join(buyErr, sellErr)
}

// fetchLhbSeatList 拉取指定方向的席位明细并做类型识别；返回席位列表与首条原始记录
func fetchLhbSeatList(ctx context.Context, stockCode, date, reportName, sortColumn string) ([]models.LhbSeatItem, gjson.Result, error) {
	items := []models.LhbSeatItem{}
	var firstRow gjson.Result
	params := map[string]string{
		"sortColumns": sortColumn,
		"sortTypes":   "-1",
		"pageSize":    "50",
		"pageNumber":  "1",
		"reportName":  reportName,
		"columns":     "ALL",
		"source":      "WEB",
		"client":      "WEB",
		"filter":      fmt.Sprintf(`(SECURITY_CODE="%s")(TRADE_DATE='%s')`, stockCode, date),
	}
	resp, err := lhbGet(ctx, params)
	if err != nil {
		return items, firstRow, fmt.Errorf("龙虎榜席位明细(%s %s %s): %w", stockCode, date, reportName, err)
	}
	arr := resp.Get("result.data").Array()
	// 同一席位可能因多个上榜原因(EXPLANATION)重复出现（如"日涨幅偏离7%"+
	// "三日涨幅偏离20%"各返回一次），按席位名去重，保留成交额最大的一行，
	// 否则前端展示与游资动向聚合金额会翻倍
	pos := map[string]int{}
	for _, row := range arr {
		if !firstRow.Exists() {
			firstRow = row
		}
		seat := models.LhbSeatItem{
			OperateDeptName: row.Get("OPERATEDEPT_NAME").String(),
			Buy:             row.Get("BUY").Float(),
			Sell:            row.Get("SELL").Float(),
			Net:             row.Get("NET").Float(),
			BuyRatio:        row.Get("TOTAL_BUYRIO").Float(),
			SellRatio:       row.Get("TOTAL_SELLRIO").Float(),
		}
		if entry := lookupHotMoneySeat(seat.OperateDeptName); entry != nil {
			seat.SeatType = entry.category
			seat.HotMoneyName = entry.name
			seat.Tier = entry.tier
			seat.Style = entry.style
			seat.RiskLevel = entry.risk
		} else {
			seat.SeatType, seat.HotMoneyName = classifyLhbSeat(seat.OperateDeptName)
		}
		if old, ok := pos[seat.OperateDeptName]; ok {
			// 重复席位：保留买卖合计更大的一行（多榜单金额偶有差异）
			if seat.Buy+seat.Sell > items[old].Buy+items[old].Sell {
				items[old] = seat
			}
			continue
		}
		pos[seat.OperateDeptName] = len(items)
		items = append(items, seat)
	}
	return items, firstRow, nil
}

// classifyLhbSeat 识别席位类型：机构专用/北向通道/游资/散户集中营/量化/普通营业部。
// 返回 (席位类型, 标签)；游资的 tier/style/riskLevel 通过 lookupHotMoneySeat 获取。
func classifyLhbSeat(name string) (seatType, hotMoneyName string) {
	if strings.Contains(name, "机构专用") {
		return "机构", ""
	}
	if strings.Contains(name, "沪股通专用") || strings.Contains(name, "深股通专用") {
		return "北向资金", ""
	}
	if entry := lookupHotMoneySeat(name); entry != nil {
		return entry.category, entry.name
	}
	return "营业部", ""
}

// HotMoneySeatBranch 游资单个席位；primary=true 为该游资的核心席位
type HotMoneySeatBranch struct {
	Branch  string `json:"branch"`
	Primary bool   `json:"primary"`
}

// HotMoneySeat 游资条目：花名 + 画像（梯队/风格/风险） + 名下席位列表
type HotMoneySeat struct {
	Name     string               `json:"name"`
	RealName string               `json:"real_name"`
	Aliases  []string             `json:"aliases"`
	Tier     string               `json:"tier"`
	Style    string               `json:"style"`
	Risk     string               `json:"risk_level"`
	Seats    []HotMoneySeatBranch `json:"seats"`
}

// QuantSeat 量化/机构通道席位
type QuantSeat struct {
	Branch string `json:"branch"`
	Type   string `json:"type"`
}

// RetailClusterSeats 散户集中营席位（拉萨天团）
// 注意：Wails bindings 生成 TS 时对匿名嵌套 struct 会产出非法类型（[]data. 空名），
// 此处全部使用具名结构体
type RetailClusterSeats struct {
	Name  string   `json:"name"`
	Note  string   `json:"note"`
	Seats []string `json:"seats"`
}

// QuantChannelSeats 量化/机构通道席位
type QuantChannelSeats struct {
	Name  string      `json:"name"`
	Note  string      `json:"note"`
	Seats []QuantSeat `json:"seats"`
}

// HotMoneySpecialSeats 特殊席位：散户集中营（拉萨天团）与量化通道
type HotMoneySpecialSeats struct {
	RetailCluster RetailClusterSeats `json:"retail_cluster"`
	QuantSeats    QuantChannelSeats  `json:"quant_seats"`
}

// HotMoneySeatFileMeta 名录元信息
type HotMoneySeatFileMeta struct {
	Title   string `json:"title"`
	Version string `json:"version"`
}

// HotMoneySeatFile 游资名录外置文件（可编辑/可远程更新），结构见 data/hot_money_seats.json。
// remoteUrl 为本项目扩展字段：配置后启动时异步拉取远程名录刷新本地。
type HotMoneySeatFile struct {
	Meta         HotMoneySeatFileMeta `json:"meta"`
	RemoteURL    string               `json:"remoteUrl"`
	HotMoneyList []HotMoneySeat       `json:"hot_money_list"`
	SpecialSeats HotMoneySpecialSeats `json:"special_seats"`
}

// isLegacyGoStockSeatURL 识别旧 go-stock 上游仓库的游资名录地址。
// 观澜已切断该运行时远端依赖，命中老用户磁盘残留配置时自动跳过远程拉取，仅使用内置种子与用户本地维护内容；
// 若用户显式配置了自有远程 URL 则照常保留刷新能力。
func isLegacyGoStockSeatURL(raw string) bool {
	return strings.Contains(strings.ToLower(strings.TrimSpace(raw)), "arvinlovegood/go-stock")
}

// normalizeRemoteSeatURL 归一化远程名录 URL：GitHub blob 链接返回 HTML 页面而非 JSON，
// 需转为 raw 地址（github.com/OWNER/REPO/blob/REF/PATH → raw.githubusercontent.com/OWNER/REPO/REF/PATH）。
// gh-proxy 等反代直接透传完整 URL，转换后再拼接即可正常返回原始 JSON。
func normalizeRemoteSeatURL(url string) string {
	u := strings.TrimSpace(url)
	if u == "" {
		return u
	}
	const marker = "github.com/"
	idx := strings.Index(u, marker)
	if idx < 0 {
		return u
	}
	rest := u[idx+len(marker):]
	// rest 形如 OWNER/REPO/blob/REF/PATH
	parts := strings.SplitN(rest, "/", 5)
	if len(parts) == 5 && (parts[2] == "blob" || parts[2] == "raw") {
		return u[:idx] + "raw.githubusercontent.com/" + parts[0] + "/" + parts[1] + "/" + parts[3] + "/" + parts[4]
	}
	return u
}

// hotMoneyIndexEntry 归一化后的索引条目（用于席位全称模糊匹配）
type hotMoneyIndexEntry struct {
	branch   string // 归一化席位关键词
	category string // 游资 / 散户 / 量化
	name     string // 游资花名或席位标签
	tier     string
	style    string
	risk     string
}

// builtinHotMoneySeatsJSON 内置游资名录（完整标准格式，编译进二进制）。
// 外置 data/hot_money_seats.json 不存在时用它兜底并自动生成文件；
// 后续名录更新只需同步修改此文件。游资标签为社区推断性共识（非官方认定），
// 席位可能随券商更名/迁址变化，未命中仅表示"未收录"，不代表非游资。
//
//go:embed hot_money_seats_builtin.json
var builtinHotMoneySeatsJSON []byte

// builtinHotMoneySeatsSeed 解析内置名录
func builtinHotMoneySeatsSeed() HotMoneySeatFile {
	var f HotMoneySeatFile
	if err := json.Unmarshal(builtinHotMoneySeatsJSON, &f); err != nil {
		return HotMoneySeatFile{}
	}
	if isLegacyGoStockSeatURL(f.RemoteURL) {
		f.RemoteURL = ""
	}
	return f
}

var (
	hotMoneySeatsOnce sync.Once
	hotMoneySeatsMu   sync.RWMutex
	hotMoneySeatIndex []hotMoneyIndexEntry
)

// normalizeLhbBranch 席位名称归一化：剥离公司组织形式后缀，
// 使 "国泰君安证券上海江苏路证券营业部" 能匹配龙虎榜全称 "国泰君安证券股份有限公司上海江苏路证券营业部"。
var lhbBranchNormalizer = strings.NewReplacer("股份有限公司", "", "有限责任公司", "")

func normalizeLhbBranch(s string) string {
	return lhbBranchNormalizer.Replace(strings.TrimSpace(s))
}

// buildHotMoneySeatIndex 由名录构建匹配索引：游资（跳过历史人物如徐翔）→ 散户集中营 → 量化
func buildHotMoneySeatIndex(f *HotMoneySeatFile) []hotMoneyIndexEntry {
	var idx []hotMoneyIndexEntry
	for _, hm := range f.HotMoneyList {
		// 历史人物（已退出）不参与现代数据匹配，避免席位被误标
		if strings.Contains(hm.Tier, "历史") || strings.Contains(hm.Style, "已退出") {
			continue
		}
		for _, s := range hm.Seats {
			idx = append(idx, hotMoneyIndexEntry{
				branch: normalizeLhbBranch(s.Branch), category: "游资",
				name: hm.Name, tier: hm.Tier, style: hm.Style, risk: hm.Risk,
			})
		}
	}
	for _, b := range f.SpecialSeats.RetailCluster.Seats {
		idx = append(idx, hotMoneyIndexEntry{
			branch: normalizeLhbBranch(b), category: "散户",
			name: f.SpecialSeats.RetailCluster.Name,
		})
	}
	for _, q := range f.SpecialSeats.QuantSeats.Seats {
		idx = append(idx, hotMoneyIndexEntry{
			branch: normalizeLhbBranch(q.Branch), category: "量化",
			name: q.Type,
		})
	}
	return idx
}

// loadHotMoneySeatIndex 懒加载游资名录索引：优先读外置 JSON（data/hot_money_seats.json），
// 文件不存在时用内置种子生成一份，之后用户可直接编辑该文件（进程重启生效）。
func loadHotMoneySeatIndex() []hotMoneyIndexEntry {
	hotMoneySeatsOnce.Do(func() {
		f, ok := readHotMoneySeatFile()
		if !ok {
			return
		}
		hotMoneySeatsMu.Lock()
		hotMoneySeatIndex = buildHotMoneySeatIndex(&f)
		hotMoneySeatsMu.Unlock()
		// 用户显式配置了自有远程名录源才异步刷新一次（跳过旧 go-stock 上游残留地址；失败静默回退本地）
		if strings.TrimSpace(f.RemoteURL) != "" && !isLegacyGoStockSeatURL(f.RemoteURL) {
			go func() { _ = RefreshHotMoneySeats(context.Background(), f.RemoteURL) }()
		}
	})
	hotMoneySeatsMu.RLock()
	defer hotMoneySeatsMu.RUnlock()
	return hotMoneySeatIndex
}

// readHotMoneySeatFile 读取外置名录文件；文件不存在时用内置种子生成一份并返回。
// ok=false 表示读取/解析均失败（调用方回退空索引，匹配退化为基础分类）。
// 未配置名录文件（ConfigureHotMoneySeatsFile）时只用内置名录，不落盘。
func readHotMoneySeatFile() (HotMoneySeatFile, bool) {
	hotMoneySeatsFile := hotMoneySeatsPath()
	if hotMoneySeatsFile == "" {
		return builtinHotMoneySeatsSeed(), true
	}
	raw, err := os.ReadFile(hotMoneySeatsFile)
	if err != nil {
		if !os.IsNotExist(err) {
			return HotMoneySeatFile{}, false
		}
		// 文件不存在：直接落盘内置名录原始内容（保留 meta 扩展字段），方便用户后续自行维护；写不进去也照常用内置名录
		_ = os.MkdirAll(filepath.Dir(hotMoneySeatsFile), 0755)
		_ = os.WriteFile(hotMoneySeatsFile, builtinHotMoneySeatsJSON, 0644)
		return builtinHotMoneySeatsSeed(), true
	}
	var f HotMoneySeatFile
	if err := json.Unmarshal(raw, &f); err != nil {
		return HotMoneySeatFile{}, false
	}
	return f, true
}

// writeHotMoneySeatFile 名录落盘
func writeHotMoneySeatFile(f *HotMoneySeatFile) error {
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化游资名录失败: %w", err)
	}
	hotMoneySeatsFile := hotMoneySeatsPath()
	if hotMoneySeatsFile == "" {
		return fmt.Errorf("未配置游资名录文件")
	}
	_ = os.MkdirAll(filepath.Dir(hotMoneySeatsFile), 0755)
	if err := os.WriteFile(hotMoneySeatsFile, b, 0644); err != nil {
		return fmt.Errorf("写游资名录文件失败: %w", err)
	}
	return nil
}

// RefreshHotMoneySeats 从远程 URL 拉取游资名录 JSON（标准格式）并落盘（覆盖本地文件、更新内存索引）。
// 用于接入用户自托管或社区维护的名录源；GitHub blob 链接会自动转为 raw 地址。
func RefreshHotMoneySeats(ctx context.Context, url string) error {
	if isLegacyGoStockSeatURL(url) {
		return fmt.Errorf("已停用旧 go-stock 远程游资名录地址，请使用本地名录或自有远程源")
	}
	rawURL := normalizeRemoteSeatURL(url)
	if rawURL == "" {
		return fmt.Errorf("远程名录 URL 为空")
	}
	body, err := market.SourceBytesGet(ctx, rawURL, "")
	if err != nil {
		return fmt.Errorf("拉取游资名录失败: %w", err)
	}
	var f HotMoneySeatFile
	if err := json.Unmarshal(body, &f); err != nil {
		return fmt.Errorf("游资名录 JSON 解析失败（URL 需指向 JSON 原始文件而非网页）: %w", err)
	}
	if len(f.HotMoneyList) == 0 {
		return fmt.Errorf("远程游资名录为空，已忽略")
	}
	// 保留 remoteUrl 配置（远程文件本身不含该字段，落盘后仍可持续自动更新）
	f.RemoteURL = strings.TrimSpace(url)
	if err := writeHotMoneySeatFile(&f); err != nil {
		return err
	}
	hotMoneySeatsMu.Lock()
	hotMoneySeatIndex = buildHotMoneySeatIndex(&f)
	hotMoneySeatsMu.Unlock()
	return nil
}

// lookupHotMoneySeat 按归一化子串匹配席位，返回命中的索引条目；未命中返回 nil
func lookupHotMoneySeat(deptName string) *hotMoneyIndexEntry {
	norm := normalizeLhbBranch(deptName)
	idx := loadHotMoneySeatIndex()
	for i := range idx {
		if idx[i].branch != "" && strings.Contains(norm, idx[i].branch) {
			return &idx[i]
		}
	}
	return nil
}

// lhbDailySummaryCache 当日汇总缓存（龙虎榜收盘后数据不变，10 分钟缓存避免重复全量抓取）
var (
	lhbDailySummaryMu    sync.Mutex
	lhbDailySummaryCache = map[string]*models.LhbDailySummary{}
)

// lhbBillboardStock 当日上榜个股（从龙虎榜榜单接口取基础信息）
type lhbBillboardStock struct {
	StockCode  string
	StockName  string
	ChangeRate float64
	ClosePrice float64
}

// fetchLhbBillboardStocks 拉取某交易日全部上榜个股（复用 RPT_DAILYBILLBOARD_DETAILSNEW 榜单报表）
func fetchLhbBillboardStocks(ctx context.Context, date string) ([]lhbBillboardStock, error) {
	params := map[string]string{
		"sortColumns": "TURNOVERRATE,TRADE_DATE,SECURITY_CODE",
		"sortTypes":   "-1,-1,1",
		"pageSize":    "500",
		"pageNumber":  "1",
		"reportName":  "RPT_DAILYBILLBOARD_DETAILSNEW",
		"columns":     "SECURITY_CODE,SECURITY_NAME_ABBR,TRADE_DATE,CHANGE_RATE,CLOSE_PRICE",
		"source":      "WEB",
		"client":      "WEB",
		"filter":      fmt.Sprintf("(TRADE_DATE<='%s')(TRADE_DATE>='%s')", date, date),
	}
	resp, err := lhbGet(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("龙虎榜榜单(%s): %w", date, err)
	}
	// 同一股票可能因多个上榜原因(EXPLANATION)重复出现，按代码去重
	var stocks []lhbBillboardStock
	seen := map[string]bool{}
	for _, row := range resp.Get("result.data").Array() {
		s := lhbBillboardStock{
			StockCode:  row.Get("SECURITY_CODE").String(),
			StockName:  row.Get("SECURITY_NAME_ABBR").String(),
			ChangeRate: row.Get("CHANGE_RATE").Float(),
			ClosePrice: row.Get("CLOSE_PRICE").Float(),
		}
		if seen[s.StockCode] {
			continue
		}
		seen[s.StockCode] = true
		stocks = append(stocks, s)
	}
	return stocks, nil
}

type lhbStockSeatsRow struct {
	stock lhbBillboardStock
	buys  []models.LhbSeatItem
	sells []models.LhbSeatItem
}

// aggregateLhbDeptCross 按营业部全量聚合当日跨股买卖（剔除机构专用与南北向汇总通道），
// 保留涉及 >=2 只上榜股的营业部，双向跨股（既有净买股又有净卖股）排最前。
// 同一股票内同一营业部可能仅登单侧榜但同时披露双边买卖金额，也可能同时登上买卖两榜并携带相同买卖额，
// 先按「营业部 + 股票」合并保留完整双边金额并去重，再汇总跨股总额与净额。
func aggregateLhbDeptCross(results []lhbStockSeatsRow) []models.LhbDeptCrossActivity {
	deptMap := map[string]*models.LhbDeptCrossActivity{}
	add := func(stock lhbBillboardStock, seat models.LhbSeatItem) {
		if seat.SeatType == "机构" || seat.SeatType == "北向资金" {
			return
		}
		name := strings.TrimSpace(seat.OperateDeptName)
		if name == "" {
			return
		}
		act, ok := deptMap[name]
		if !ok {
			act = &models.LhbDeptCrossActivity{
				OperateDeptName: name,
				SeatType:        seat.SeatType,
				HotMoneyName:    seat.HotMoneyName,
			}
			deptMap[name] = act
		} else {
			if act.HotMoneyName == "" && seat.HotMoneyName != "" {
				act.HotMoneyName = seat.HotMoneyName
			}
			if (act.SeatType == "" || act.SeatType == "营业部") && seat.SeatType != "" {
				act.SeatType = seat.SeatType
			}
		}
		var sa *models.LhbHotMoneyStockAction
		for j := range act.Stocks {
			if act.Stocks[j].StockCode == stock.StockCode {
				sa = &act.Stocks[j]
				break
			}
		}
		if sa == nil {
			act.Stocks = append(act.Stocks, models.LhbHotMoneyStockAction{
				StockCode:  stock.StockCode,
				StockName:  stock.StockName,
				ChangeRate: stock.ChangeRate,
				ClosePrice: stock.ClosePrice,
			})
			sa = &act.Stocks[len(act.Stocks)-1]
		}
		if seat.Buy > sa.Buy {
			sa.Buy = seat.Buy
		}
		if seat.Sell > sa.Sell {
			sa.Sell = seat.Sell
		}
		sa.Net = sa.Buy - sa.Sell
	}

	for _, r := range results {
		for _, seat := range r.buys {
			add(r.stock, seat)
		}
		for _, seat := range r.sells {
			add(r.stock, seat)
		}
	}

	out := make([]models.LhbDeptCrossActivity, 0, len(deptMap))
	for _, act := range deptMap {
		if len(act.Stocks) < 2 {
			continue
		}
		act.StockCount = len(act.Stocks)
		netPos, netNeg := 0, 0
		for _, sa := range act.Stocks {
			act.TotalBuy += sa.Buy
			act.TotalSell += sa.Sell
			if sa.Buy > 0 {
				act.BuyStockCount++
			}
			if sa.Sell > 0 {
				act.SellStockCount++
			}
			if sa.Net > 0 {
				netPos++
			} else if sa.Net < 0 {
				netNeg++
			}
		}
		act.Net = act.TotalBuy - act.TotalSell
		act.IsTwoWay = netPos >= 1 && netNeg >= 1
		sort.Slice(act.Stocks, func(i, j int) bool {
			ti := act.Stocks[i].Buy + act.Stocks[i].Sell
			tj := act.Stocks[j].Buy + act.Stocks[j].Sell
			if ti != tj {
				return ti > tj
			}
			return act.Stocks[i].StockCode < act.Stocks[j].StockCode
		})
		out = append(out, *act)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsTwoWay != out[j].IsTwoWay {
			return out[i].IsTwoWay
		}
		ti := out[i].TotalBuy + out[i].TotalSell
		tj := out[j].TotalBuy + out[j].TotalSell
		if ti != tj {
			return ti > tj
		}
		return out[i].OperateDeptName < out[j].OperateDeptName
	})
	return out
}

// LiveSummary 汇总某交易日龙虎榜游资/机构动向：
// 拉取当日上榜个股列表，并发抓取每只个股买5卖5席位明细，按游资/机构/跨股营业部聚合。
// 榜单取不到时返回 err（不能当作当日无人上榜）；个股席位单只失败沿用旧行为不计入。
func LiveSummary(ctx context.Context, date string) (*models.LhbDailySummary, error) {
	date = dayOrLatest(ctx, date)
	_, publicView := ctx.Value(viewDateKey{}).(string)
	strict := publicView && (sources.Cache().Store != nil || resolve.Offline(ctx))
	if !publicView {
		lhbDailySummaryMu.Lock()
		c := lhbDailySummaryCache[date]
		lhbDailySummaryMu.Unlock()
		if c != nil {
			return c, nil
		}
	}

	summary := &models.LhbDailySummary{Date: date}
	stocks, err := fetchLhbBillboardStocks(ctx, date)
	if err != nil {
		return nil, err
	}
	if len(stocks) == 0 {
		return summary, nil
	}
	summary.StockCount = len(stocks)

	results := make([]lhbStockSeatsRow, len(stocks))
	failures := make([]error, len(stocks))
	sem := make(chan struct{}, 8) // 并发限制，避免触发东财限流
	var wg sync.WaitGroup
	for i, s := range stocks {
		wg.Add(1)
		go func(i int, s lhbBillboardStock) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			buys, _, buyErr := fetchLhbSeatList(ctx, s.StockCode, date, "RPT_BILLBOARD_DAILYDETAILSBUY", "BUY")
			sells, _, sellErr := fetchLhbSeatList(ctx, s.StockCode, date, "RPT_BILLBOARD_DAILYDETAILSSELL", "SELL")
			results[i] = lhbStockSeatsRow{stock: s, buys: buys, sells: sells}
			failures[i] = errors.Join(buyErr, sellErr)
		}(i, s)
	}
	wg.Wait()
	if strict {
		for _, err := range failures {
			if err != nil {
				return nil, err
			}
		}
	}

	// 聚合游资动向
	hmMap := map[string]*models.LhbHotMoneyActivity{}
	for _, r := range results {
		hmStock := func(seat models.LhbSeatItem, isBuy bool) {
			act, ok := hmMap[seat.HotMoneyName]
			if !ok {
				act = &models.LhbHotMoneyActivity{
					HotMoneyName: seat.HotMoneyName,
					Tier:         seat.Tier,
					Style:        seat.Style,
					RiskLevel:    seat.RiskLevel,
				}
				hmMap[seat.HotMoneyName] = act
			}
			// 同一游资同一股票合并（可能买卖双向）
			var sa *models.LhbHotMoneyStockAction
			for j := range act.Stocks {
				if act.Stocks[j].StockCode == r.stock.StockCode {
					sa = &act.Stocks[j]
					break
				}
			}
			if sa == nil {
				act.Stocks = append(act.Stocks, models.LhbHotMoneyStockAction{
					StockCode:  r.stock.StockCode,
					StockName:  r.stock.StockName,
					ChangeRate: r.stock.ChangeRate,
					ClosePrice: r.stock.ClosePrice,
				})
				sa = &act.Stocks[len(act.Stocks)-1]
			}
			if isBuy {
				sa.Buy += seat.Buy
				act.TotalBuy += seat.Buy
			} else {
				sa.Sell += seat.Sell
				act.TotalSell += seat.Sell
			}
			sa.Net = sa.Buy - sa.Sell
		}
		for _, seat := range r.buys {
			if seat.SeatType == "游资" {
				hmStock(seat, true)
			}
		}
		for _, seat := range r.sells {
			if seat.SeatType == "游资" {
				hmStock(seat, false)
			}
		}
	}
	for _, act := range hmMap {
		summary.HotMoneyActivities = append(summary.HotMoneyActivities, *act)
	}
	// 按当日合计买入+卖出（成交活跃度）降序
	sort.Slice(summary.HotMoneyActivities, func(i, j int) bool {
		a, b := summary.HotMoneyActivities[i], summary.HotMoneyActivities[j]
		if a.TotalBuy+a.TotalSell == b.TotalBuy+b.TotalSell {
			return a.HotMoneyName < b.HotMoneyName
		}
		return a.TotalBuy+a.TotalSell > b.TotalBuy+b.TotalSell
	})

	// 聚合机构席位动向（按个股）
	instMap := map[string]*models.LhbInstitutionStockAction{}
	for _, r := range results {
		var ia *models.LhbInstitutionStockAction
		get := func() *models.LhbInstitutionStockAction {
			if ia == nil {
				ia = &models.LhbInstitutionStockAction{
					StockCode:  r.stock.StockCode,
					StockName:  r.stock.StockName,
					ChangeRate: r.stock.ChangeRate,
				}
				instMap[r.stock.StockCode] = ia
			}
			return ia
		}
		for _, seat := range r.buys {
			if seat.SeatType == "机构" {
				a := get()
				a.BuyCount++
				a.Buy += seat.Buy
			}
		}
		for _, seat := range r.sells {
			if seat.SeatType == "机构" {
				a := get()
				a.SellCount++
				a.Sell += seat.Sell
			}
		}
	}
	for _, ia := range instMap {
		ia.Net = ia.Buy - ia.Sell
		summary.InstitutionActions = append(summary.InstitutionActions, *ia)
	}
	sort.Slice(summary.InstitutionActions, func(i, j int) bool {
		a, b := summary.InstitutionActions[i], summary.InstitutionActions[j]
		if a.Net == b.Net {
			return a.StockCode < b.StockCode
		}
		return a.Net > b.Net
	})
	summary.DeptCrossActivities = aggregateLhbDeptCross(results)

	if publicView {
		return summary, nil
	}
	// 缓存 10 分钟（当日龙虎榜收盘后数据不再变化）
	lhbDailySummaryMu.Lock()
	lhbDailySummaryCache[date] = summary
	lhbDailySummaryMu.Unlock()
	go func() {
		time.Sleep(10 * time.Minute)
		lhbDailySummaryMu.Lock()
		delete(lhbDailySummaryCache, date)
		lhbDailySummaryMu.Unlock()
	}()
	return summary, nil
}

var (
	hotMoneySeatsFileMu sync.RWMutex
	hotMoneySeatsFile   string
)

// ConfigureHotMoneySeatsFile 由入口指定用户可编辑的游资名录文件（不存在时用内置名录生成一份）；返回恢复函数。
// 未配置时只用内置名录。须在首次查询席位之前调用（名录懒加载一次）。
func ConfigureHotMoneySeatsFile(path string) (restore func()) {
	hotMoneySeatsFileMu.Lock()
	defer hotMoneySeatsFileMu.Unlock()
	old := hotMoneySeatsFile
	hotMoneySeatsFile = path
	return func() {
		hotMoneySeatsFileMu.Lock()
		defer hotMoneySeatsFileMu.Unlock()
		hotMoneySeatsFile = old
	}
}

func hotMoneySeatsPath() string {
	hotMoneySeatsFileMu.RLock()
	defer hotMoneySeatsFileMu.RUnlock()
	return hotMoneySeatsFile
}

// LiveRank 当日龙虎榜上榜明细（RPT_DAILYBILLBOARD_DETAILSNEW，按换手率降序，最多 500 行）。
// 上游回包缺 result.data 视为失败；空数组是「当日无记录或尚未披露」。
func LiveRank(ctx context.Context, date string) ([]models.LongTigerRankData, error) {
	resp, err := lhbGet(ctx, map[string]string{
		"sortColumns": "TURNOVERRATE,TRADE_DATE,SECURITY_CODE",
		"sortTypes":   "-1,-1,1",
		"pageSize":    "500",
		"pageNumber":  "1",
		"reportName":  "RPT_DAILYBILLBOARD_DETAILSNEW",
		"columns":     "SECURITY_CODE,SECUCODE,SECURITY_NAME_ABBR,TRADE_DATE,EXPLAIN,CLOSE_PRICE,CHANGE_RATE,BILLBOARD_NET_AMT,BILLBOARD_BUY_AMT,BILLBOARD_SELL_AMT,BILLBOARD_DEAL_AMT,ACCUM_AMOUNT,DEAL_NET_RATIO,DEAL_AMOUNT_RATIO,TURNOVERRATE,FREE_MARKET_CAP,EXPLANATION,D1_CLOSE_ADJCHRATE,D2_CLOSE_ADJCHRATE,D5_CLOSE_ADJCHRATE,D10_CLOSE_ADJCHRATE,SECURITY_TYPE_CODE",
		"source":      "WEB",
		"client":      "WEB",
		"filter":      fmt.Sprintf("(TRADE_DATE<='%s')(TRADE_DATE>='%s')", date, date),
	})
	if err != nil {
		return nil, fmt.Errorf("龙虎榜日榜(%s): %w", date, err)
	}
	return decodeRank([]byte(resp.Raw))
}

func decodeRank(body []byte) ([]models.LongTigerRankData, error) {
	var response struct {
		Result struct {
			Data []models.LongTigerRankData `json:"data"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("龙虎榜日榜: %w", err)
	}
	if response.Result.Data == nil {
		return nil, fmt.Errorf("龙虎榜日榜回包缺 result.data")
	}
	return response.Result.Data, nil
}
