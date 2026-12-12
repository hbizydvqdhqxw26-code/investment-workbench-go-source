package capability

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/tidwall/gjson"
)

// 股指期货持仓与基差的每日归档（futures_position_daily）。桌面 stock.db 与独立 archive.db
// 用同一张表结构、同一个写入实现：每次对 IF/IH/IC/IM 各取当前主力合约最近 days 个交易日，
// 新行写入，空档顺带补上（只要主力合约没换）。只用东财按合约的数据，中金所 CSV 口径不同不混入。

// FuturesArchiveVarieties 归档的品种，顺序即执行顺序。
var FuturesArchiveVarieties = []string{"IF", "IH", "IC", "IM"}

// FuturesArchiveDays 每次回取的交易日数，覆盖长时间未运行的空档。
const FuturesArchiveDays = 120

// FuturesArchiveResult 一次归档的结果。各品种互不影响。
type FuturesArchiveResult struct {
	Rows     map[string]int    `json:"rows"`              // 品种 → 本次写入或更新的行数
	Latest   map[string]string `json:"latest_trade_date"` // 品种 → 本次取到的最新交易日
	Contract map[string]string `json:"contract"`          // 品种 → 本次归档的主力合约
	Errors   map[string]string `json:"errors"`            // 品种 → 失败原因
}

// FetchFuturesMainContract 向东财查询品种当前主力合约（如 IF2612）。查不到返回错误，不按月份猜。
func FetchFuturesMainContract(ctx context.Context, variety string) (string, error) {
	variety = strings.ToUpper(strings.TrimSpace(variety))
	u := "https://datacenter-web.eastmoney.com/api/data/v1/get?reportName=RPT_FUTU_POSITIONCODE&columns=ALL&pageSize=5&pageNumber=1&source=WEB&client=WEB&filter=" +
		url.QueryEscape(fmt.Sprintf("(TRADE_CODE=\"%s\")(IS_MAINCODE=\"1\")", variety))
	raw, err := market.SourceJSONGet(ctx, u, "https://data.eastmoney.com/")
	if err != nil {
		return "", err
	}
	code := strings.ToUpper(strings.TrimSpace(gjson.GetBytes(raw, "result.data.0.SECURITY_CODE").String()))
	if code == "" {
		return "", errors.New("未取到主力合约")
	}
	return code, nil
}

// ArchiveFuturesPositions 联网取数并写入 db 的 futures_position_daily。now 是本次取得时刻。
func ArchiveFuturesPositions(ctx context.Context, db *sql.DB, now time.Time, days int) FuturesArchiveResult {
	return archiveFuturesPositions(ctx, db, now, days, FetchFuturesMainContract, fetchFuturesArchiveRows)
}

func fetchFuturesArchiveRows(ctx context.Context, contract string, days int) ([]market.FuturesNetPosition, error) {
	body, err := market.FetchEastMoneyNetPositionBody(ctx, contract, days)
	if err != nil {
		return nil, err
	}
	rows, err := market.ParseEastMoneyNetPosition(body)
	if err == nil && len(rows) == 0 {
		err = errors.New("东财没有返回数据")
	}
	return rows, err
}

func archiveFuturesPositions(ctx context.Context, db *sql.DB, now time.Time, days int,
	mainContract func(context.Context, string) (string, error),
	fetch func(context.Context, string, int) ([]market.FuturesNetPosition, error),
) FuturesArchiveResult {
	result := FuturesArchiveResult{Rows: map[string]int{}, Latest: map[string]string{}, Contract: map[string]string{}, Errors: map[string]string{}}
	for _, variety := range FuturesArchiveVarieties {
		if err := ctx.Err(); err != nil {
			result.Errors[variety] = err.Error()
			continue
		}
		contract, err := mainContract(ctx, variety)
		contract = strings.ToUpper(strings.TrimSpace(contract))
		if err == nil && !strings.HasPrefix(contract, variety) {
			err = fmt.Errorf("主力合约 %q 与品种不符", contract)
		}
		if err != nil {
			result.Errors[variety] = "未取到主力合约：" + err.Error()
			continue
		}
		result.Contract[variety] = contract
		rows, err := fetch(ctx, contract, days)
		if err != nil {
			result.Errors[variety] = fmt.Sprintf("%s 拉取失败：%v", contract, err)
			continue
		}
		if err := saveFuturesArchiveRows(ctx, db, variety, contract, rows, now); err != nil {
			result.Errors[variety] = fmt.Sprintf("%s 写库失败：%v", contract, err)
			continue
		}
		result.Rows[variety] = len(rows)
		result.Latest[variety] = rows[len(rows)-1].TradeDate
	}
	return result
}

// saveFuturesArchiveRows 已有的行：持仓数值以最新一次为准，first_seen_at 保留第一次取到的时刻，
// main_observed 一旦为真不再改回。RPT_FUTU_NET_POSITION 对每个合约都附沪深300，只有 IF 的现货
// 是沪深300：其他品种不写这三列，也不覆盖已按同日指数日线补好的现货与基差。
func saveFuturesArchiveRows(ctx context.Context, db *sql.DB, variety, contract string, rows []market.FuturesNetPosition, now time.Time) error {
	if db == nil {
		return errors.New("归档库未打开")
	}
	at := now.Format(time.RFC3339)
	latest := rows[len(rows)-1].TradeDate
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO futures_position_daily
		(variety, contract, trade_date, source, settle_price, long_position, long_change, short_position, short_change,
		 net_position, index_close, index_change, basis, main_observed, first_seen_at, updated_at)
		VALUES (?,?,?,'eastmoney',?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(contract, trade_date) DO UPDATE SET
		 variety = excluded.variety, source = excluded.source, settle_price = excluded.settle_price,
		 long_position = excluded.long_position, long_change = excluded.long_change,
		 short_position = excluded.short_position, short_change = excluded.short_change, net_position = excluded.net_position,
		 index_close = CASE WHEN excluded.variety = 'IF' THEN excluded.index_close ELSE futures_position_daily.index_close END,
		 index_change = CASE WHEN excluded.variety = 'IF' THEN excluded.index_change ELSE futures_position_daily.index_change END,
		 basis = CASE WHEN excluded.variety = 'IF' THEN excluded.basis ELSE futures_position_daily.basis END,
		 main_observed = futures_position_daily.main_observed OR excluded.main_observed,
		 updated_at = excluded.updated_at`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, r := range rows {
		if variety != "IF" {
			r.IndexClose, r.IndexChange, r.Basis = nil, nil, nil
		}
		if _, err := stmt.ExecContext(ctx, variety, contract, r.TradeDate, r.SettlePrice, r.LongPosition, r.LongChange,
			r.ShortPosition, r.ShortChange, r.NetPosition, r.IndexClose, r.IndexChange, r.Basis, r.TradeDate == latest, at, at); err != nil {
			return err
		}
	}
	return tx.Commit()
}
