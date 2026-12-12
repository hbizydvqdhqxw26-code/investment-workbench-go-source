package capability

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// 快讯三源：财联社电报、新浪财经、外媒（TradingView 中文）。独立产品的 telegraph 采集把三源都留进 archive.db，
// 只在显式查询（telegraph 工具、review_market 的 catalysts 视图）时读出，不进任何默认输出。

const (
	TelegraphSourceCLS         = telegraphSourceCLS
	TelegraphSourceSina        = "新浪财经"
	TelegraphSourceTradingView = "外媒"

	TelegraphBodyComplete    = "complete"
	TelegraphBodyPending     = "pending"
	TelegraphBodyUnavailable = "unavailable"
)

// CollectSinaTelegraphs 读取新浪 7x24 最新 20 条并写入 telegraph_list。
// 本批与库里已有的同源快讯一条都不重合时，记一条可能的漏采。
func CollectSinaTelegraphs(ctx context.Context, db *sql.DB, now time.Time) (TelegraphCollectResult, error) {
	items, err := market.FetchSinaNews(ctx, now)
	if err != nil {
		return TelegraphCollectResult{}, err
	}
	rows := make([]DesktopTelegraphRow, 0, len(items))
	for _, item := range items {
		rows = append(rows, DesktopTelegraphRow{SourceID: item.SourceID, Source: TelegraphSourceSina,
			Time: item.At.Format(time.DateTime), Title: item.Title, Content: item.Content, URL: item.URL, IsRed: item.IsRed})
	}
	return saveTelegraphBatch(ctx, db, TelegraphSourceSina, rows)
}

// CollectTradingViewTelegraphs 读取 TradingView 中文新闻前 11 条并写入 telegraph_list。
// 库里正文未补全的才取正文；取不到记为待补，下次再取。client 为 nil 时走行情出口。
func CollectTradingViewTelegraphs(ctx context.Context, db *sql.DB, client *resty.Client) (TelegraphCollectResult, error) {
	heads, err := market.FetchTradingViewHeadlines(ctx, client)
	if err != nil {
		return TelegraphCollectResult{}, err
	}
	rows := make([]DesktopTelegraphRow, 0, len(heads))
	for _, head := range heads {
		row := DesktopTelegraphRow{SourceID: head.ID, Source: TelegraphSourceTradingView,
			Time: head.Published.Format(time.DateTime), Title: head.Title, URL: head.URL, BodyStatus: TelegraphBodyPending}
		var stored string
		err := db.QueryRowContext(ctx, `SELECT COALESCE(body_status, '') FROM telegraph_list WHERE source = ? AND source_id = ?`,
			TelegraphSourceTradingView, head.ID).Scan(&stored)
		if err != nil && err != sql.ErrNoRows {
			return TelegraphCollectResult{}, err
		}
		if stored != TelegraphBodyComplete {
			if summary, err := market.FetchTradingViewSummary(ctx, client, head.ID); err == nil {
				row.Content, row.BodyStatus = summary, TelegraphBodyComplete
				if summary == "" {
					row.BodyStatus = TelegraphBodyUnavailable
				}
			}
		}
		rows = append(rows, row)
	}
	return saveTelegraphBatch(ctx, db, TelegraphSourceTradingView, rows)
}

func saveTelegraphBatch(ctx context.Context, db *sql.DB, source string, rows []DesktopTelegraphRow) (TelegraphCollectResult, error) {
	var result TelegraphCollectResult
	ids := []any{source}
	for _, row := range rows {
		if row.Time == "" || row.SourceID == "" {
			continue
		}
		ids = append(ids, row.SourceID)
		result.Fetched++
		if result.Earliest == "" || row.Time < result.Earliest {
			result.Earliest = row.Time
		}
		if row.Time > result.Latest {
			result.Latest = row.Time
		}
	}
	if result.Fetched > 0 {
		var stored, overlap int
		err := db.QueryRowContext(ctx, `SELECT count(*), count(CASE WHEN source_id IN (?`+strings.Repeat(",?", len(ids)-2)+`) THEN 1 END)
			FROM telegraph_list WHERE source = ?`, append(ids[1:], source)...).Scan(&stored, &overlap)
		if err != nil {
			return result, err
		}
		if stored > 0 && overlap == 0 {
			result.Gap = fmt.Sprintf("%s：本批最早 %s，与已留存的快讯没有重合，中间可能漏采", source, result.Earliest)
		}
	}
	if err := (AnomalySource{ArchiveDB: db}).saveTelegraphs(ctx, rows); err != nil {
		return result, err
	}
	return result, nil
}
