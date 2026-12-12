package data

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/db"
	"go-stock/backend/models"
)

// 政策新闻模块桌面适配层：抓取、解析与 policy_news 写入统一在 src/marketdata（market + capability），
// 这里只保留桌面内存缓存、旧库读取与 Markdown 渲染兼容入口。

// GovDepartment 政府部门（含官网链接），与 market 共用同一类型。
type GovDepartment = market.GovDepartment

// PolicyNewsItem 政策新闻条目，与 market 共用同一类型。
type PolicyNewsItem = market.PolicyNewsItem

type PolicyNewsApi struct{}

func NewPolicyNewsApi() *PolicyNewsApi {
	return &PolicyNewsApi{}
}

var (
	policyNewsCache      = map[string][]PolicyNewsItem{}
	policyNewsCacheAt    = map[string]time.Time{}
	policyNewsCacheMutex sync.RWMutex
)

const policyNewsCacheTTL = 5 * time.Minute

// GetGovDepartments 从中国政府网获取国务院各部门网站列表（共享实现，缓存 24 小时）。
func (p PolicyNewsApi) GetGovDepartments() *[]GovDepartment {
	depts := market.FetchGovDepartments(context.Background(), resolve.SystemClock().Now())
	return &depts
}

// GetPolicyNews 获取指定部门发布的最新政策新闻。
func (p PolicyNewsApi) GetPolicyNews(department string, limit int) *[]PolicyNewsItem {
	if limit <= 0 {
		limit = 30
	}
	now := resolve.SystemClock().Now()
	policyNewsCacheMutex.RLock()
	if cache, ok := policyNewsCache["dept:"+department]; ok && now.Sub(policyNewsCacheAt["dept:"+department]) < policyNewsCacheTTL {
		defer policyNewsCacheMutex.RUnlock()
		return &cache
	}
	policyNewsCacheMutex.RUnlock()

	items := p.crawlDepartment(department, limit)
	savePolicyNews(items)
	policyNewsCacheMutex.Lock()
	policyNewsCache["dept:"+department] = items
	policyNewsCacheAt["dept:"+department] = now
	policyNewsCacheMutex.Unlock()
	return &items
}

// GetAllDeptPolicyNews 聚合全部部门最新政策新闻（浅抓取 + 10 并发），结果同步落库。
func (p PolicyNewsApi) GetAllDeptPolicyNews(limit int) *[]PolicyNewsItem {
	if limit <= 0 {
		limit = 100
	}
	now := resolve.SystemClock().Now()
	policyNewsCacheMutex.RLock()
	if cache, ok := policyNewsCache["alldept:all"]; ok && now.Sub(policyNewsCacheAt["alldept:all"]) < policyNewsCacheTTL {
		defer policyNewsCacheMutex.RUnlock()
		return &cache
	}
	policyNewsCacheMutex.RUnlock()

	all := market.FetchAllDeptPolicyNews(context.Background(), now, limit)
	savePolicyNews(all)
	policyNewsCacheMutex.Lock()
	policyNewsCache["alldept:all"] = all
	policyNewsCacheAt["alldept:all"] = now
	policyNewsCacheMutex.Unlock()
	return &all
}

// savePolicyNews 通过共享的 capability.SavePolicyNews 写入桌面 stock.db（按 URL 唯一索引去重）。
func savePolicyNews(items []PolicyNewsItem) int {
	if len(items) == 0 || db.Dao == nil {
		return 0
	}
	sqlDB, err := db.Dao.DB()
	if err != nil || sqlDB == nil {
		return 0
	}
	saved, err := capability.SavePolicyNews(context.Background(), sqlDB, items, resolve.SystemClock().Now())
	if err != nil {
		logger.SugaredLogger.Warnf("政策新闻落库失败:%v", err)
		return int(saved)
	}
	if saved > 0 {
		logger.SugaredLogger.Infof("政策新闻落库新增 %d 条", saved)
	}
	return int(saved)
}

// GetStoredPolicyNews 从数据库读取已持久化的政策新闻（支持按部门/关键词过滤，日期倒序分页）。
func (p PolicyNewsApi) GetStoredPolicyNews(department, keyword string, page, pageSize int) *[]PolicyNewsItem {
	if db.Dao == nil {
		return &[]PolicyNewsItem{}
	}
	if pageSize <= 0 {
		pageSize = 30
	}
	if page < 1 {
		page = 1
	}
	query := db.Dao.Model(&models.PolicyNews{})
	if department != "" {
		query = query.Where("source like ?", "%"+department+"%")
	}
	if keyword != "" {
		query = query.Where("title like ?", "%"+keyword+"%")
	}
	records := &[]models.PolicyNews{}
	query.Order("date desc, created_at desc").Offset((page - 1) * pageSize).Limit(pageSize).Find(records)
	items := make([]PolicyNewsItem, 0, len(*records))
	for _, r := range *records {
		items = append(items, PolicyNewsItem{
			Title:  r.Title,
			Url:    r.Url,
			Date:   r.Date,
			Source: r.Source,
		})
	}
	return &items
}

func (p PolicyNewsApi) crawlDepartment(department string, limit int) []PolicyNewsItem {
	now := resolve.SystemClock().Now()
	depts := market.FetchGovDepartments(context.Background(), now)
	return market.CrawlPolicyDepartment(context.Background(), now, depts, department, limit)
}

func (p PolicyNewsApi) crawlDepartmentsByKeyword(keyword string, limit int) *[]PolicyNewsItem {
	depts := *p.GetGovDepartments()
	for _, d := range depts {
		if d.Name == keyword {
			return p.GetPolicyNews(keyword, limit)
		}
	}
	var matched []string
	for _, d := range depts {
		if strings.Contains(d.Name, keyword) {
			matched = append(matched, d.Name)
			if len(matched) >= 8 {
				break
			}
		}
	}
	if len(matched) == 0 {
		logger.SugaredLogger.Warnf("政策新闻：部门关键词[%s]未命中任何部门", keyword)
		return &[]PolicyNewsItem{}
	}
	now := resolve.SystemClock().Now()
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		all []PolicyNewsItem
		sem = make(chan struct{}, 5)
	)
	for _, name := range matched {
		wg.Add(1)
		go func(deptName string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			items := market.CrawlPolicyDepartment(context.Background(), now, depts, deptName, limit)
			mu.Lock()
			all = append(all, items...)
			mu.Unlock()
		}(name)
	}
	wg.Wait()
	all = market.DedupeAndSortPolicyNews(all, len(matched)*limit)
	savePolicyNews(all)
	return &all
}

// GetPolicyNewsToMarkdown 政策新闻列表渲染为 Markdown（AI 工具输出用）。
func (p PolicyNewsApi) GetPolicyNewsToMarkdown(department, keyword string, limit int) string {
	if limit <= 0 {
		limit = 20
	}
	var items []PolicyNewsItem
	var title string
	if keyword != "" {
		items = *p.GetStoredPolicyNews(department, keyword, 1, limit)
		title = fmt.Sprintf("政策新闻搜索：%s", keyword)
		if department != "" {
			title += "（" + department + "）"
		}
	} else {
		stored := *p.GetStoredPolicyNews(department, "", 1, limit)
		if len(stored) > 0 {
			items = stored
		} else if department != "" {
			items = *p.crawlDepartmentsByKeyword(department, limit)
		} else {
			items = *p.GetAllDeptPolicyNews(limit)
		}
		if department != "" {
			title = department + " 最新政策新闻"
		} else {
			title = "全部部门最新政策新闻"
		}
	}
	if len(items) == 0 {
		if keyword != "" {
			return fmt.Sprintf("## %s\n\n未找到匹配的政策新闻，建议先不带关键词获取最新政策列表，或更换关键词", title)
		}
		return fmt.Sprintf("## %s\n\n暂未抓取到政策新闻", title)
	}
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## %s（共 %d 条）\n\n", title, len(items)))
	sb.WriteString("| 日期 | 部门 | 标题 | 链接 |\n")
	sb.WriteString("| --- | --- | --- | --- |\n")
	for _, item := range items {
		sb.WriteString(fmt.Sprintf("| %s | %s | %s | %s |\n", item.Date, item.Source, item.Title, item.Url))
	}
	sb.WriteString("\n> 提示：可调用 GetPolicyNewsDetail 工具并传入链接获取某条政策的全文内容\n")
	return sb.String()
}
