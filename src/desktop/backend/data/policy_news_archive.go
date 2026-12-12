package data

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/apppath"
	"go-stock/backend/db"
)

// 部委政策新闻的桌面定时归档入口：与独立 CLI data collect --domain policy 共用同一抓取、
// 写入与每日两轮槽位定义（08:20 / 18:20 上海时间），桌面仅保留本地补采标记文件。

// PolicyArchiveCron 归档时刻（上海时间每天两次），与 capability.PolicyArchiveSlots 保持一致。
const PolicyArchiveCron = "CRON_TZ=Asia/Shanghai 0 20 8,18 * * *"

const policyArchiveMarkerName = "policy_news_archive.last"

// PolicyArchiveResult 一轮归档的结果。
type PolicyArchiveResult struct {
	Departments int
	Empty       int
	Fetched     int
	Saved       int
}

// ArchivePolicyNews 通过共享的 capability.CollectPolicyNews 抓取全部部门并写入桌面 stock.db。
func (p PolicyNewsApi) ArchivePolicyNews() PolicyArchiveResult {
	if db.Dao == nil {
		return PolicyArchiveResult{}
	}
	sqlDB, err := db.Dao.DB()
	if err != nil || sqlDB == nil {
		return PolicyArchiveResult{}
	}
	now := resolve.SystemClock().Now()
	res, err := capability.CollectPolicyNews(context.Background(), sqlDB, now)
	out := PolicyArchiveResult{
		Departments: res.Departments,
		Empty:       res.Empty,
		Fetched:     res.Fetched,
		Saved:       int(res.Saved),
	}
	if err != nil {
		logger.SugaredLogger.Warnf("政策新闻归档失败：%v（%d 个部门，%d 个未取到，取到 %d 条，新增 %d 条）",
			err, out.Departments, out.Empty, out.Fetched, out.Saved)
		return out
	}
	logger.SugaredLogger.Infof("政策新闻归档：%d 个部门，%d 个未取到，取到 %d 条，新增 %d 条",
		out.Departments, out.Empty, out.Fetched, out.Saved)
	if out.Departments > 0 && out.Empty < out.Departments {
		writePolicyArchiveMarker(now)
	}
	return out
}

// PolicyArchiveDue 报告启动时是否需要补一轮：上次完成早于最近一个应跑时刻（或从未完成）。
func PolicyArchiveDue(now time.Time) bool {
	last, ok := readPolicyArchiveMarker()
	if !ok {
		return true
	}
	return last.Before(capability.LastPolicyArchiveSlot(now))
}

var policyArchiveMarkerPath = func() string { return apppath.File(policyArchiveMarkerName) }

func readPolicyArchiveMarker() (time.Time, bool) {
	raw, err := os.ReadFile(policyArchiveMarkerPath())
	if err != nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(raw)))
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func writePolicyArchiveMarker(t time.Time) {
	if err := os.WriteFile(policyArchiveMarkerPath(), []byte(t.Format(time.RFC3339)+"\n"), 0o644); err != nil {
		logger.SugaredLogger.Warnf("政策新闻归档：写完成标记失败：%v", err)
	}
}
