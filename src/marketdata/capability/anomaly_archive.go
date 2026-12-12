package capability

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/anomaly"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// 盘口异动明细的留存（stock_change_history）。东财异动流只给最新一页，错过就没有，
// 桌面 stock.db 与独立 archive.db 用同一张表结构、同一个写入实现。

// AnomalyPageSize 每次留存读取的异动条数（最新一页）。
const AnomalyPageSize = 500

// SaveStockChanges 把某交易日的一批异动写进 db。同一条异动（日期、时刻、代码、类型、量价额）只留一行；
// 已有行缺行业或概念、新一批带上时才补上。返回新增与补全的行数。
func SaveStockChanges(ctx context.Context, db *sql.DB, day string, rows []anomaly.Change, at time.Time) (int64, error) {
	if db == nil {
		return 0, errors.New("归档库未打开")
	}
	if len(rows) == 0 {
		return 0, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO stock_change_history
		(change_date, change_time, stock_code, stock_name, market, change_type, type_name, volume, price, change_rate,
		 amount, industry, concept, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(change_date, change_time, stock_code, change_type, volume, price, change_rate, amount) DO UPDATE SET
		 industry = CASE WHEN COALESCE(stock_change_history.industry, '') = '' AND excluded.industry != '' THEN excluded.industry ELSE stock_change_history.industry END,
		 concept = CASE WHEN COALESCE(stock_change_history.concept, '') = '' AND excluded.concept != '' THEN excluded.concept ELSE stock_change_history.concept END
		WHERE (COALESCE(stock_change_history.industry, '') = '' AND excluded.industry != '')
		   OR (COALESCE(stock_change_history.concept, '') = '' AND excluded.concept != '')`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	created := at.Format(time.RFC3339)
	var total int64
	for _, r := range rows {
		res, err := stmt.ExecContext(ctx, day, r.Time, anomalyBareCode(r.Code), r.Name, r.Market, r.ChangeType, r.TypeName,
			r.Volume, r.Price, r.ChangeRate, r.Amount, r.Industry, r.Concept, created)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		total += n
	}
	return total, tx.Commit()
}

// anomalyBareCode 归一为 6 位代码（与桌面 all_stock_info 的口径一致）。
func anomalyBareCode(code string) string {
	if norm, ok := contract.NormalizeCode(code); ok && len(norm) == 8 {
		return norm[2:]
	}
	return strings.TrimSpace(code)
}

// AnomalyCollectResult 一次异动留存：交易日、本页条数、写入行数与本页最早、最晚时刻。
type AnomalyCollectResult struct {
	Date     string `json:"date"`
	Fetched  int    `json:"fetched"`
	Saved    int64  `json:"saved"`
	Earliest string `json:"earliest,omitempty"`
	Latest   string `json:"latest,omitempty"`
}

// CollectStockChanges 实时读取全部类型的最新一页异动并写入 db。只留存本次在线取到的结果，
// 回退到的草稿或过期快照不重复写。
func CollectStockChanges(ctx context.Context, db *sql.DB, at time.Time) (AnomalyCollectResult, error) {
	env := anomaly.Changes(resolve.WithFresh(ctx), anomaly.AllTypes, 0, AnomalyPageSize)
	result := AnomalyCollectResult{Date: env.Key.Date}
	if env.Layer != resolve.LayerLive || (env.Status != contract.StatusOK && env.Status != contract.StatusEmpty) {
		reason := env.Status
		for _, issue := range env.Issues {
			reason += "：" + issue.Detail
		}
		return result, fmt.Errorf("未取到实时异动（%s）", reason)
	}
	rows := env.Value.Rows
	result.Fetched = len(rows)
	for _, r := range rows {
		if result.Earliest == "" || r.Time < result.Earliest {
			result.Earliest = r.Time
		}
		if r.Time > result.Latest {
			result.Latest = r.Time
		}
	}
	saved, err := SaveStockChanges(ctx, db, env.Key.Date, rows, at)
	result.Saved = saved
	return result, err
}
