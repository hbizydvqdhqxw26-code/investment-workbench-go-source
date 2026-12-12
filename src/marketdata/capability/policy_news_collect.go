package capability

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// 部委政策新闻的统一写入与定时归档（policy_news，按 url 去重、永久保留）。
// 桌面 stock.db 与独立 archive.db 共用同一抓取器、同一写入函数与同一每日两轮调度时刻。

const (
	PolicyArchivePerDept     = 30
	PolicyArchiveConcurrency = 5
)

// PolicyArchiveSlots 上海时间每天两轮归档时刻（距零点的分钟数），升序：08:20 与 18:20。
var PolicyArchiveSlots = []int{8*60 + 20, 18*60 + 20}

// PolicyCollectResult 一轮部委政策采集的结果。
type PolicyCollectResult struct {
	Departments int    `json:"departments"`
	Empty       int    `json:"empty"`
	Fetched     int    `json:"fetched"`
	Saved       int64  `json:"saved"`
	LatestDate  string `json:"latest_date,omitempty"`
}

// SavePolicyNews 把一批政策新闻写入 policy_news（按 url 唯一索引去重，已存在跳过），返回新增条数。
func SavePolicyNews(ctx context.Context, db *sql.DB, items []market.PolicyNewsItem, at time.Time) (int64, error) {
	if db == nil {
		return 0, errors.New("归档库未打开")
	}
	if len(items) == 0 {
		return 0, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO policy_news
		(title, url, date, source, created_at, updated_at)
		VALUES (?,?,?,?,?,?)
		ON CONFLICT(url) DO NOTHING`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	ts := at.In(market.TradingLocation).Format(time.RFC3339)
	var saved int64
	for _, item := range items {
		link := strings.TrimSpace(item.Url)
		if link == "" {
			continue
		}
		res, err := stmt.ExecContext(ctx, item.Title, link, item.Date, item.Source, ts, ts)
		if err != nil {
			return saved, err
		}
		n, _ := res.RowsAffected()
		saved += n
	}
	return saved, tx.Commit()
}

// CollectPolicyNews 抓取全部国务院部门政策新闻并写入 db。至少一个部门取到数据才算成功，
// 全部失败或部门目录不可用时返回错误。
func CollectPolicyNews(ctx context.Context, db *sql.DB, now time.Time) (PolicyCollectResult, error) {
	if db == nil {
		return PolicyCollectResult{}, errors.New("归档库未打开")
	}
	depts := market.FetchGovDepartments(ctx, now)
	if len(depts) == 0 {
		return PolicyCollectResult{}, errors.New("未取到国务院部门网站列表")
	}
	names := make([]string, 0, len(depts))
	for _, d := range depts {
		names = append(names, d.Name)
	}
	res, err := collectPolicyNews(ctx, names,
		func(ctx context.Context, dept string) []market.PolicyNewsItem {
			return market.CrawlPolicyDepartment(ctx, now, depts, dept, PolicyArchivePerDept)
		},
		func(ctx context.Context, items []market.PolicyNewsItem) (int64, error) {
			return SavePolicyNews(ctx, db, items, now)
		},
		PolicyArchiveConcurrency,
	)
	if err != nil {
		return res, err
	}
	if res.Departments > 0 && res.Empty >= res.Departments {
		return res, errors.New("全部部门均未取到政策新闻")
	}
	return res, nil
}

func collectPolicyNews(
	ctx context.Context,
	depts []string,
	crawl func(ctx context.Context, dept string) []market.PolicyNewsItem,
	save func(ctx context.Context, items []market.PolicyNewsItem) (int64, error),
	concurrency int,
) (PolicyCollectResult, error) {
	if concurrency <= 0 {
		concurrency = 1
	}
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		sem      = make(chan struct{}, concurrency)
		result   = PolicyCollectResult{Departments: len(depts)}
		firstErr error
	)
	for _, dept := range depts {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(dept string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			items := crawl(ctx, dept)
			mu.Lock()
			defer mu.Unlock()
			if len(items) == 0 {
				result.Empty++
				return
			}
			result.Fetched += len(items)
			for _, it := range items {
				if validDay(it.Date) && it.Date > result.LatestDate {
					result.LatestDate = it.Date
				}
			}
			saved, err := save(ctx, items)
			if err != nil && firstErr == nil {
				firstErr = err
			}
			result.Saved += saved
		}(dept)
	}
	wg.Wait()
	if firstErr == nil && ctx.Err() != nil && result.Fetched == 0 {
		firstErr = ctx.Err()
	}
	return result, firstErr
}

// LastPolicyArchiveSlot 不晚于 now 的最近一个归档时刻（上海时间）。
func LastPolicyArchiveSlot(now time.Time) time.Time {
	local := now.In(market.TradingLocation)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, market.TradingLocation)
	for i := len(PolicyArchiveSlots) - 1; i >= 0; i-- {
		slot := midnight.Add(time.Duration(PolicyArchiveSlots[i]) * time.Minute)
		if !slot.After(local) {
			return slot
		}
	}
	return midnight.AddDate(0, 0, -1).Add(time.Duration(PolicyArchiveSlots[len(PolicyArchiveSlots)-1]) * time.Minute)
}

// NextPolicyCollect 计算部委政策的下一次应采时刻（上海时间每日 08:20 与 18:20）。
// watermark 记录已完成的槽位或完成时刻（如 "2026-12-07 18:20"）；若当前最近槽位尚未完成且已过点，仍排在下一槽位，
// 启动首次立即跑完后按槽位推进。
func NextPolicyCollect(now time.Time, watermark string) time.Time {
	local := now.In(market.TradingLocation)
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, market.TradingLocation)
	for offset := range 3 {
		day := midnight.AddDate(0, 0, offset)
		for _, mins := range PolicyArchiveSlots {
			slot := day.Add(time.Duration(mins) * time.Minute)
			if !slot.After(local) {
				continue
			}
			if watermark != "" && slot.Format("2006-01-02 15:04") <= watermark {
				continue
			}
			return slot
		}
	}
	return local.Add(12 * time.Hour)
}
