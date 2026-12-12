package data

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	marketmodels "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"go-stock/backend/util"
	"math"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"
	"github.com/coocood/freecache"
	"github.com/duke-git/lancet/v2/convertor"
	"github.com/go-resty/resty/v2"
	"github.com/robertkrimen/otto"
	"github.com/samber/lo"
)

// @Author spark
// @Date 2025/4/23 14:54
// @Desc
// -----------------------------------------------------------------------------------
type MarketNewsApi struct {
}

func NewMarketNewsApi() *MarketNewsApi {
	return &MarketNewsApi{}
}

// 新闻身份与正文状态（C12）：文章身份 = 来源 + 来源原始新闻 ID，标题是可修订内容。
// 正文取回状态由入库层一处维护，取值：
//
//	complete    正文已取到（列表自带全文，或详情取回成功且非空）
//	pending     详情请求失败，保留待补，下次抓取再试
//	unavailable 详情成功但来源没有正文
const (
	NewsBodyComplete    = "complete"
	NewsBodyPending     = "pending"
	NewsBodyUnavailable = "unavailable"
)

// 三个来源在库里用的 Source 值：身份键、判重与展示共用这一份。
const (
	newsSourceCls         = "财联社电报"
	newsSourceSina        = "新浪财经"
	newsSourceTradingView = "外媒"
)

// newsIdentity 给出文章身份键：有来源原始 ID 用「来源|id:」，缺 ID 的旧行按该来源给的 URL 认，
// 两者都没有返回空串（没有可验证身份）。
func newsIdentity(source, sourceId, url string) string {
	source = strings.TrimSpace(source)
	if sourceId = strings.TrimSpace(sourceId); sourceId != "" {
		return source + "|id:" + sourceId
	}
	if url = strings.TrimSpace(url); url != "" {
		return source + "|url:" + url
	}
	return ""
}

// newsNormalizeSourceId 源 ID 归一：按数值写的 ID 统一成整数串。
// 早期财联社 URL 用 %v 拼 float64，写成 2.526596e+06，和源给的 2526596 是同一篇文章。
func newsNormalizeSourceId(sourceId string) string {
	sourceId = strings.TrimSpace(sourceId)
	if sourceId == "" {
		return ""
	}
	if f, err := strconv.ParseFloat(sourceId, 64); err == nil && f == math.Trunc(f) {
		return strconv.FormatInt(int64(f), 10)
	}
	return sourceId
}

// newsSourceIdPtr 源 ID 归一后入库：空串存 NULL。SQLite 唯一索引允许多个 NULL，早期没有源 ID 的行不受约束。
func newsSourceIdPtr(sourceId string) *string {
	sourceId = newsNormalizeSourceId(sourceId)
	if sourceId == "" {
		return nil
	}
	return &sourceId
}

// newsLegacyByIdentity 找升级前同源、同源 ID 的旧行（源 ID 为空）：先比整条 URL，
// 再按同前缀的 URL 取末段源 ID 归一后比数值。
func newsLegacyByIdentity(source, sourceId, rawurl string) (models.Telegraph, bool) {
	var row models.Telegraph
	if err := db.Dao.Where("source = ? AND source_id IS NULL AND url = ?", source, rawurl).First(&row).Error; err == nil {
		return row, true
	}
	cut := strings.LastIndex(rawurl, "/")
	if cut < 0 {
		return row, false
	}
	want := newsNormalizeSourceId(sourceId)
	var rows []models.Telegraph
	if err := db.Dao.Where("source = ? AND source_id IS NULL AND url LIKE ?", source, rawurl[:cut+1]+"%").Order("id").Find(&rows).Error; err != nil {
		return row, false
	}
	for _, candidate := range rows {
		if newsNormalizeSourceId(candidate.Url[strings.LastIndex(candidate.Url, "/")+1:]) == want {
			return candidate, true
		}
	}
	return row, false
}

// newsBodyRank 正文状态的推进顺序：complete 最高，其次 unavailable，pending 最低。
// 入库只推进不后退：一次详情失败不会把已补全的正文标回 pending。
func newsBodyRank(status string) int {
	switch status {
	case NewsBodyComplete:
		return 3
	case NewsBodyUnavailable:
		return 2
	case NewsBodyPending:
		return 1
	}
	return 0
}

// newsNeedsBody 该身份是否还要取详情：库里没有，或正文没取全。
// 正文完整的文章再次刷新不再请求详情（该来源只给同一个源 ID，没有更新标识可对）。
func newsNeedsBody(source, sourceId string) bool {
	sourceId = strings.TrimSpace(sourceId)
	if sourceId == "" {
		return true
	}
	var row models.Telegraph
	if err := db.Dao.Select("id", "body_status").Where("source = ? AND source_id = ?", source, sourceId).First(&row).Error; err != nil {
		return true
	}
	return row.BodyStatus != NewsBodyComplete
}

// newsStored 入库结果：库里最终那条记录，加上是新建、认领旧行还是修订了标题。
type newsStored struct {
	Row          models.Telegraph
	Created      bool
	Adopted      bool
	TitleRevised bool
	Err          error
}

// newsStore 是新闻入库的唯一入口（C12）：按身份判重，命中就修订标题、补正文、推进正文状态，
// 未命中才新建。同一源 ID 在库里只有一条早期行（无源 ID）时按 URL 认领那一行，不另插一条。
func newsStore(t models.Telegraph, bodyStatus string) newsStored {
	if t.BodyStatus == "" {
		t.BodyStatus = bodyStatus
	}
	out := newsStored{Row: t}
	if db.Dao == nil {
		out.Err = fmt.Errorf("快讯数据库未打开")
		return out
	}
	sourceId := ""
	if t.SourceId != nil {
		sourceId = strings.TrimSpace(*t.SourceId)
	}
	ident := newsIdentity(t.Source, sourceId, t.Url)
	if ident == "" {
		out.Err = fmt.Errorf("%s快讯缺少来源身份", t.Source)
		return out
	}

	var existing models.Telegraph
	found := false
	switch {
	case sourceId != "":
		if err := db.Dao.Where("source = ? AND source_id = ?", t.Source, sourceId).First(&existing).Error; err == nil {
			found = true
		} else if strings.TrimSpace(t.Url) != "" {
			// 升级前的同源文章没有源 ID：按 URL 里的源 ID 认领那一行，不另插一条。
			if legacy, ok := newsLegacyByIdentity(t.Source, sourceId, t.Url); ok {
				existing = legacy
				found = true
				out.Adopted = true
			}
		}
	case strings.TrimSpace(t.Url) != "":
		if err := db.Dao.Where("source = ? AND url = ?", t.Source, t.Url).First(&existing).Error; err == nil {
			found = true
		}
	}

	if !found {
		if err := db.Dao.Create(&t).Error; err != nil {
			// 并发抓取同一身份会撞唯一索引：回查一次，按命中处理。
			if err2 := db.Dao.Where("source = ? AND source_id = ?", t.Source, sourceId).First(&existing).Error; err2 != nil {
				out.Err = fmt.Errorf("快讯入库：%w", err)
				return out
			}
		} else {
			out.Row = t
			out.Created = true
			return out
		}
	}

	updates := map[string]any{}
	if out.Adopted {
		updates["source_id"] = sourceId
	}
	if title := strings.TrimSpace(t.Title); title != "" && title != existing.Title {
		updates["title"] = title
		out.TitleRevised = true
		logger.SugaredLogger.Infof("新闻标题修订 %s：%q → %q", ident, existing.Title, title)
	}
	// 正文只在库里没有、或正文状态推进时写入，不拿一次空详情擦掉已有正文。
	if t.Content != "" && (existing.Content == "" || newsBodyRank(bodyStatus) > newsBodyRank(existing.BodyStatus)) {
		updates["content"] = t.Content
	}
	if newsBodyRank(bodyStatus) > newsBodyRank(existing.BodyStatus) {
		updates["body_status"] = bodyStatus
	}
	if len(updates) > 0 {
		if err := db.Dao.Model(&models.Telegraph{}).Where("id = ?", existing.ID).Updates(updates).Error; err != nil {
			out.Err = fmt.Errorf("更新快讯：%w", err)
			return out
		}
	}
	out.Row = existing
	if v, ok := updates["title"].(string); ok {
		out.Row.Title = v
	}
	if v, ok := updates["content"].(string); ok {
		out.Row.Content = v
	}
	if v, ok := updates["body_status"].(string); ok {
		out.Row.BodyStatus = v
	}
	if v, ok := updates["source_id"].(string); ok {
		out.Row.SourceId = newsSourceIdPtr(v)
	}
	return out
}

// clsTelegraphRow 财联社 roll_data 的一条转成库行：身份取源 ID news["id"]，URL 仍是 shareurl 或按源 ID 拼。
func clsTelegraphRow(news map[string]any) models.Telegraph {
	ctime, _ := convertor.ToInt(news["ctime"])
	dataTime := time.Unix(ctime, 0).In(TradingLocation)
	sourceId := strings.TrimSpace(convertor.ToString(news["id"]))
	shareURL := ""
	if su, ok := news["shareurl"].(string); ok && su != "" {
		shareURL = su
	}
	if shareURL == "" && sourceId != "" {
		shareURL = fmt.Sprintf("https://www.cls.cn/telegraph/%s", sourceId)
	}
	title, _ := news["title"].(string)
	content, _ := news["content"].(string)
	level, _ := news["level"].(string)
	return models.Telegraph{
		Title:    title,
		Content:  content,
		Time:     dataTime.Format("15:04:05"),
		DataTime: &dataTime,
		Url:      shareURL,
		Source:   newsSourceCls,
		SourceId: newsSourceIdPtr(sourceId),
		IsRed:    level != "C",
	}
}

// clsIngestRollData 财联社两处列表共用的入库循环：逐条按身份判重，新行入库并挂主题标签。
func clsIngestRollData(rollData []any) (*[]models.Telegraph, error) {
	telegraphs := []models.Telegraph{}
	for _, v := range rollData {
		news, ok := v.(map[string]any)
		if !ok {
			return &telegraphs, fmt.Errorf("财联社快讯条目格式无效")
		}
		stored := newsStore(clsTelegraphRow(news), NewsBodyComplete)
		if stored.Err != nil {
			return &telegraphs, stored.Err
		}
		if stored.Created {
			telegraphs = append(telegraphs, stored.Row)
		}
		subjects, _ := news["subjects"].([]any)
		for _, subject := range subjects {
			subMap, _ := subject.(map[string]any)
			name, _ := subMap["subject_name"].(string)
			if err := saveTelegraphTag(stored.Row.ID, name, "subject"); err != nil {
				return &telegraphs, err
			}
		}
	}
	return &telegraphs, nil
}

func saveTelegraphTag(telegraphID uint, name, tagType string) error {
	if name == "" {
		return nil
	}
	tag := models.Tags{Name: name, Type: tagType}
	if err := db.Dao.Where("name = ? AND type = ?", name, tagType).FirstOrCreate(&tag).Error; err != nil {
		return fmt.Errorf("保存快讯标签：%w", err)
	}
	link := models.TelegraphTags{TelegraphId: telegraphID, TagId: tag.ID}
	if err := db.Dao.Where("telegraph_id = ? AND tag_id = ?", telegraphID, tag.ID).FirstOrCreate(&link).Error; err != nil {
		return fmt.Errorf("保存快讯标签关联：%w", err)
	}
	return nil
}

func (m MarketNewsApi) TelegraphList(crawlTimeOut int64) *[]models.Telegraph {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(crawlTimeOut)*time.Second)
	defer cancel()
	rows, err := m.fetchCLSTelegraphs(ctx)
	if err != nil {
		logger.SugaredLogger.Warnf("刷新财联社快讯：%v", err)
	}
	return rows
}

func (m MarketNewsApi) fetchCLSTelegraphs(ctx context.Context) (*[]models.Telegraph, error) {
	rollData, err := fetchCLSRollData(ctx, "telegraph")
	if err == nil && len(rollData) > 0 {
		return clsIngestRollData(rollData)
	}
	fallback, fallbackErr := fetchCLSRollData(ctx, "telegraphList")
	if fallbackErr != nil {
		if err == nil {
			return clsIngestRollData(rollData)
		}
		return &[]models.Telegraph{}, errors.Join(err, fallbackErr)
	}
	return clsIngestRollData(fallback)
}

func (m MarketNewsApi) GetNewTelegraph(crawlTimeOut int64) *[]models.Telegraph {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(crawlTimeOut)*time.Second)
	defer cancel()
	rollData, err := fetchCLSRollData(ctx, "telegraphList")
	if err != nil {
		logger.SugaredLogger.Warnf("刷新财联社快讯：%v", err)
		return &[]models.Telegraph{}
	}
	rows, err := clsIngestRollData(rollData)
	if err != nil {
		logger.SugaredLogger.Warnf("保存财联社快讯：%v", err)
	}
	return rows
}

func fetchCLSRollData(ctx context.Context, name string) ([]any, error) {
	clsURL := "https://www.cls.cn/api/cache?app=CailianpressWeb&name=" + name + "&os=web&sv=8.7.9"
	res := struct {
		Errno *int `json:"errno"`
		Data  struct {
			RollData []any `json:"roll_data"`
		} `json:"data"`
	}{}
	resp, err := SharedHTTPClient.R().SetContext(ctx).
		SetHeader("Referer", "https://www.cls.cn/").
		SetHeader("User-Agent", omUA).
		Get(clsURL)
	if err != nil {
		return nil, err
	}
	if !resp.IsSuccess() {
		return nil, fmt.Errorf("财联社响应 HTTP %d", resp.StatusCode())
	}
	if err := json.Unmarshal(resp.Body(), &res); err != nil {
		return nil, err
	}
	if res.Errno == nil || *res.Errno != 0 || res.Data.RollData == nil {
		return nil, fmt.Errorf("财联社响应缺少有效快讯列表")
	}
	return res.Data.RollData, nil
}

// RefreshTelegraphSource waits for the collector for one source. A duplicate-only response
// succeeds, while transport, shape, and database errors reach the caller.
func (m MarketNewsApi) RefreshTelegraphSource(source string) error {
	if db.Dao == nil {
		return fmt.Errorf("快讯数据库未打开")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	switch source {
	case newsSourceCls:
		_, err := m.fetchCLSTelegraphs(ctx)
		return err
	case newsSourceSina:
		_, err := m.fetchSinaNews(ctx)
		return err
	case newsSourceTradingView:
		_, err := m.fetchTVNews()
		return err
	default:
		return fmt.Errorf("不支持的快讯来源 %q", source)
	}
}

func (m MarketNewsApi) GetTelegraphList(source string) ([]*models.Telegraph, error) {
	if db.Dao == nil {
		return nil, fmt.Errorf("快讯数据库未打开")
	}
	news := []*models.Telegraph{}
	query := db.Dao.Order("data_time desc,time desc").Limit(50)
	if source != "" {
		query = query.Where("source = ?", source)
	}
	if err := query.Find(&news).Error; err != nil {
		return nil, fmt.Errorf("读取快讯：%w", err)
	}
	if err := fillTelegraphTags(news); err != nil {
		return nil, err
	}
	return news, nil
}

// fillTelegraphTags 批量补齐快讯的标签名。
// 原实现逐条查询 Tags（50 条 = 50 次查询），这里改为两条批量查询：
// 先取这些快讯的全部标签关联，再一次性取出标签名，避免 N+1。
func fillTelegraphTags(news []*models.Telegraph) error {
	ids := make([]uint, 0, len(news))
	for _, item := range news {
		if item != nil {
			ids = append(ids, item.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}

	var links []models.TelegraphTags
	if err := db.Dao.Where("telegraph_id in ?", ids).Find(&links).Error; err != nil {
		return fmt.Errorf("读取快讯标签关联：%w", err)
	}

	tagIds := lo.Uniq(lo.Map(links, func(item models.TelegraphTags, _ int) uint {
		return item.TagId
	}))
	tagNames := map[uint]string{}
	if len(tagIds) > 0 {
		var tags []models.Tags
		if err := db.Dao.Where("id in ?", tagIds).Find(&tags).Error; err != nil {
			return fmt.Errorf("读取快讯标签：%w", err)
		}
		for _, tag := range tags {
			tagNames[tag.ID] = tag.Name
		}
	}

	byTelegraph := make(map[uint][]string, len(ids))
	for _, link := range links {
		if name, ok := tagNames[link.TagId]; ok {
			byTelegraph[link.TelegraphId] = append(byTelegraph[link.TelegraphId], name)
		}
	}
	for _, item := range news {
		if item == nil {
			continue
		}
		if names, ok := byTelegraph[item.ID]; ok {
			item.SubjectTags = names
		} else {
			// 保持与逐条查询时一致的 JSON 形态（空数组而非 null）
			item.SubjectTags = []string{}
		}
	}
	return nil
}

// CleanOldTelegraph 清理指定天数之前的快讯及其标签关联，返回删除的快讯数与关联数。
// 快讯表只增不减，而页面只展示每个源最新 50 条，历史数据会持续拖慢排序扫描并占用磁盘。
// 使用 Unscoped 做物理删除，否则 GORM 只会写 deleted_at 标记，表仍然膨胀。
func (m MarketNewsApi) CleanOldTelegraph(days int) (int64, int64) {
	return cleanOldTelegraphAt(days, time.Now())
}

func cleanOldTelegraphAt(days int, now time.Time) (int64, int64) {
	if days <= 0 {
		return 0, 0
	}
	cutoff := now.In(market.TradingLocation).AddDate(0, 0, -days).Format(time.RFC3339Nano)
	// 部分历史快讯（约 13 万行）data_time 为空，仅按 data_time 比较会永远漏掉它们，
	// 这类记录用入库时间兜底判断。
	cond := "CASE WHEN data_time IS NULL THEN " + sqliteInstant("created_at") +
		" ELSE " + sqliteInstant("data_time") + " END < julianday(?)"
	sub := db.Dao.Model(&models.Telegraph{}).Select("id").Where(cond, cutoff)
	linkRes := db.Dao.Unscoped().Where("telegraph_id in (?)", sub).Delete(&models.TelegraphTags{})
	newsRes := db.Dao.Unscoped().Where(cond, cutoff).Delete(&models.Telegraph{})
	return newsRes.RowsAffected, linkRes.RowsAffected
}

func (m MarketNewsApi) GetSinaNews(crawlTimeOut uint) *[]models.Telegraph {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(crawlTimeOut)*time.Second)
	defer cancel()
	rows, err := m.fetchSinaNews(ctx)
	if err != nil {
		logger.SugaredLogger.Warnf("刷新新浪快讯：%v", err)
	}
	return rows
}

func (m MarketNewsApi) fetchSinaNews(ctx context.Context) (*[]models.Telegraph, error) {
	telegraphs := []models.Telegraph{}
	items, err := market.FetchSinaNews(ctx, resolve.SystemClock().Now())
	if err != nil {
		return &telegraphs, err
	}
	for _, item := range items {
		dataTime := item.At
		telegraph := models.Telegraph{
			Source: newsSourceSina, SourceId: newsSourceIdPtr(item.SourceID), Url: item.URL,
			Content: item.Content, Title: item.Title, IsRed: item.IsRed, SubjectTags: item.Tags,
			Time: dataTime.Format(time.TimeOnly), DataTime: &dataTime,
		}
		stored := newsStore(telegraph, NewsBodyComplete)
		if stored.Err != nil {
			return &telegraphs, stored.Err
		}
		if stored.Created {
			telegraphs = append(telegraphs, stored.Row)
		}
		for _, tag := range item.Tags {
			if err := saveTelegraphTag(stored.Row.ID, tag, "sina_subject"); err != nil {
				return &telegraphs, err
			}
		}
	}
	return &telegraphs, nil
}

// GlobalStockIndexes 取全球主要指数（腾讯财经）。
// 取数失败、响应不是 JSON、缺 data 字段三种情况都返回空 map，由 GlobalStockIndexesToReadable
// 统一输出「暂无全球指数数据。」——调用方拿到的是一份空数据，不是一次崩溃。
func (m MarketNewsApi) GlobalStockIndexes(crawlTimeOut uint) map[string]any {
	req := SharedHTTPClient.R().
		SetHeader("Referer", "https://stockapp.finance.qq.com/mstats").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/117.0.0.0 Safari/537.36 Edg/117.0.2045.60")
	// 超时按本次请求设置：resty v2.17.2 的 Client.SetTimeout 改的是共享客户端的 httpClient.Timeout，
	// 会串到其它调用上；Request 这一层只有 SetContext，用带截止时间的 ctx 表达本次请求的超时。
	if crawlTimeOut > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), time.Duration(crawlTimeOut)*time.Second)
		defer cancel()
		req = req.SetContext(ctx)
	}
	response, err := req.Get("https://proxy.finance.qq.com/ifzqgtimg/appstock/app/rank/indexRankDetail2")
	if err != nil || response == nil {
		logger.SugaredLogger.Warnf("全球指数：取数失败，本轮按空处理：%v", err)
		return map[string]any{}
	}
	body := response.Body()
	res := make(map[string]any)
	if err := json.Unmarshal(body, &res); err != nil {
		logger.SugaredLogger.Warnf("全球指数：响应不是 JSON（%d 字节），本轮按空处理：%v", len(body), err)
		return map[string]any{}
	}
	data, ok := res["data"].(map[string]any)
	if !ok || data == nil {
		logger.SugaredLogger.Warnf("全球指数：响应缺少 data 字段，本轮按空处理")
		return map[string]any{}
	}
	return data
}

// GlobalStockIndexesReadable 获取全球指数并转换为 AI 易读的 Markdown 文本。
func (m MarketNewsApi) GlobalStockIndexesReadable(crawlTimeOut uint) string {
	data := m.GlobalStockIndexes(crawlTimeOut)
	return m.GlobalStockIndexesToReadable(data)
}

// GlobalStockIndexesToReadable 将 GlobalStockIndexes 返回的 JSON 转为 AI 易读格式（Markdown）。
//
//	输入示例：map[string]any{
//	  "america": []any{...},
//	  "asia":    []any{...},
//	  "europe":  []any{...},
//	  "other":   []any{...},
//	  "common":  []any{...},
//	}
func (m MarketNewsApi) GlobalStockIndexesToReadable(data map[string]any) string {
	if len(data) == 0 {
		return "暂无全球指数数据。"
	}
	type regionDef struct {
		Key   string
		Title string
	}
	regions := []regionDef{
		{Key: "common", Title: "重点关注"},
		{Key: "asia", Title: "亚洲市场"},
		{Key: "america", Title: "美洲市场"},
		{Key: "europe", Title: "欧洲市场"},
		{Key: "other", Title: "其他市场"},
	}

	stateText := func(v string) string {
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "open":
			return "开盘"
		case "close":
			return "收盘"
		default:
			if v == "" {
				return "-"
			}
			return v
		}
	}

	var sb strings.Builder
	sb.WriteString("# 全球主要指数概览\n")
	sb.WriteString("> 数据来源：腾讯财经，已按区域整理。\n\n")

	written := 0
	for _, region := range regions {
		raw, ok := data[region.Key]
		if !ok || raw == nil {
			continue
		}
		list, ok := raw.([]any)
		if !ok || len(list) == 0 {
			continue
		}
		written++
		sb.WriteString("## ")
		sb.WriteString(region.Title)
		sb.WriteString("\n")
		sb.WriteString("| 指数 | 地区 | 最新点位 | 涨跌幅(%) | 状态 |\n")
		sb.WriteString("| --- | --- | ---: | ---: | --- |\n")

		for _, item := range list {
			row, ok := item.(map[string]any)
			if !ok {
				continue
			}
			name := convertor.ToString(row["name"])
			location := convertor.ToString(row["location"])
			zxj := convertor.ToString(row["zxj"])
			zdf := convertor.ToString(row["zdf"])
			state := stateText(convertor.ToString(row["state"]))
			if name == "" {
				name = convertor.ToString(row["code"])
			}
			sb.WriteString(fmt.Sprintf("| %s | %s | %s | %s | %s |\n", name, location, zxj, zdf, state))
		}
		sb.WriteString("\n")
	}

	if written == 0 {
		return "暂无可解析的全球指数数据。"
	}
	return sb.String()
}

func (m MarketNewsApi) GetIndustryMoneyRankSina(fenlei, sort string) []map[string]any {
	rows, err := m.FetchIndustryMoneyRankSina(fenlei, sort)
	if err != nil {
		logger.SugaredLogger.Error(err)
		return []map[string]any{}
	}
	return rows
}

func (m MarketNewsApi) FetchIndustryMoneyRankSina(fenlei, sort string) ([]map[string]any, error) {
	return fetchSinaMoneyRank("MoneyFlow.ssl_bkzj_bk", url.Values{"sort": {sort}, "fenlei": {fenlei}})
}

func (m MarketNewsApi) GetMoneyRankSina(sort string) []map[string]any {
	rows, err := m.FetchMoneyRankSina(sort)
	if err != nil {
		logger.SugaredLogger.Error(err)
		return []map[string]any{}
	}
	return rows
}

func (m MarketNewsApi) FetchMoneyRankSina(sort string) ([]map[string]any, error) {
	if sort == "" {
		sort = "netamount"
	}
	return fetchSinaMoneyRank("MoneyFlow.ssl_bkzj_ssggzj", url.Values{"sort": {sort}, "bankuai": {""}, "shichang": {""}})
}

func fetchSinaMoneyRank(api string, query url.Values) ([]map[string]any, error) {
	query.Set("page", "1")
	query.Set("num", "20")
	query.Set("asc", "0")
	endpoint := "https://vip.stock.finance.sina.com.cn/quotes_service/api/json_v2.php/" + api + "?" + query.Encode()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	body, err := market.SourceJSONGet(ctx, endpoint, "https://finance.sina.com.cn")
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	if err := json.Unmarshal(body, &rows); err != nil {
		return nil, fmt.Errorf("新浪资金流向：%w", err)
	}
	return rows, nil
}

func (m MarketNewsApi) LongTiger(date string) *[]marketmodels.LongTigerRankData {
	if ranks := m.longTiger(date, true); ranks != nil {
		return ranks
	}
	empty := []marketmodels.LongTigerRankData{}
	return &empty
}

func (m MarketNewsApi) longTiger(date string, persist bool) *[]marketmodels.LongTigerRankData {
	list, err := lhb.LiveRank(context.Background(), date)
	if err != nil {
		return nil
	}
	ranks := &list
	if !persist || db.Dao == nil {
		return ranks
	}
	for _, rankData := range *ranks {
		temp := &marketmodels.LongTigerRankData{}
		db.Dao.Model(temp).Where(&marketmodels.LongTigerRankData{
			TRADEDATE: rankData.TRADEDATE,
			SECUCODE:  rankData.SECUCODE,
		}).First(temp)
		if temp.SECURITYTYPECODE == "" {
			db.Dao.Model(temp).Create(&rankData)
		}
	}
	return ranks
}

func (m MarketNewsApi) StockResearchReport(stockCode string, days int) []any {
	window, err := market.NewResearchWindow(time.Now(), "", days)
	if err != nil {
		return nil
	}
	page, err := market.ReadStockResearchReports(context.Background(), sharedHTTPClient, stockCode, window, 1, 50)
	return desktopDisclosureRows(page, err)
}

func (m MarketNewsApi) StockNotice(stockList string) []any {
	page, err := market.ReadStockNotices(context.Background(), sharedHTTPClient, strings.Split(stockList, ","), 1, 50)
	return desktopDisclosureRows(page, err)
}

// A verified empty page is []; nil means the desktop's existing feed should report a failure.
func desktopDisclosureRows(page market.DisclosurePage, err error) []any {
	if err != nil || page.OutsideWindow > 0 {
		return nil
	}
	rows := make([]any, len(page.Rows))
	for i, row := range page.Rows {
		rows[i] = row
	}
	return rows
}

func (m MarketNewsApi) EMDictCode(code string, cache *freecache.Cache) []any {
	respMap := map[string]any{}

	d, _ := cache.Get([]byte(code))
	if d != nil {
		json.Unmarshal(d, &respMap)
		return respMap["data"].([]any)
	}

	url := "https://reportapi.eastmoney.com/report/bk"

	params := map[string]string{
		"bkCode": code,
	}
	resp, err := NewSharedRequest(time.Duration(15)*time.Second).
		SetHeader("Host", "reportapi.eastmoney.com").
		SetHeader("Origin", "https://data.eastmoney.com").
		SetHeader("Referer", "https://data.eastmoney.com/report/industry.jshtml").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0").
		SetHeader("Content-Type", "application/json").
		SetQueryParams(params).Get(url)

	if err != nil {
		return []any{}
	}
	json.Unmarshal(resp.Body(), &respMap)
	//logger.SugaredLogger.Infof("resp:%+v", respMap["data"])
	cache.Set([]byte(code), resp.Body(), 60*60*24)
	return respMap["data"].([]any)
}

// 测试注入点：外媒新闻的列表与详情各一处取数，用例替换它们注入假传输层。
// 取数与解析在 market（独立产品的 telegraph 采集共用），这里只按“海外代理”设置建客户端。
var tvNewsFeed = func() ([]market.TradingViewHeadline, error) {
	return market.FetchTradingViewHeadlines(context.Background(), tradingViewClient())
}
var tvNewsDetail = func(id string) (string, error) {
	return market.FetchTradingViewSummary(context.Background(), tradingViewClient(), id)
}
var tvNewsNow = time.Now
var tvNewsFailure = struct {
	sync.Mutex
	count int
	next  time.Time
}{}

func tradingViewClient() *resty.Client {
	proxy := ""
	if config := GetSettingConfig(); config.HttpProxyEnabled && config.HttpProxy != "" {
		proxy = config.HttpProxy
	}
	return CreateProxiedHTTPClient(0, proxy)
}

// TradingViewNews 外媒新闻入库：身份取 a.Id；详情失败留 pending，正文已完整的文章不再请求详情。
func (m MarketNewsApi) TradingViewNews() *[]models.Telegraph {
	tvNewsFailure.Lock()
	now := tvNewsNow()
	if now.Before(tvNewsFailure.next) {
		tvNewsFailure.Unlock()
		return &[]models.Telegraph{}
	}
	tvNewsFailure.Unlock()
	rows, err := m.fetchTVNews()
	tvNewsFailure.Lock()
	if err == nil {
		tvNewsFailure.count, tvNewsFailure.next = 0, time.Time{}
	} else {
		tvNewsFailure.count++
		shift := min(tvNewsFailure.count-1, 4)
		tvNewsFailure.next = now.Add(30 * time.Second * time.Duration(1<<shift))
	}
	tvNewsFailure.Unlock()
	if err != nil {
		logger.SugaredLogger.Warnf("刷新外媒快讯：%v", err)
	}
	return rows
}

func (m MarketNewsApi) fetchTVNews() (*[]models.Telegraph, error) {
	news := &[]models.Telegraph{}
	heads, err := tvNewsFeed()
	if err != nil {
		return news, err
	}
	for _, head := range heads {
		dataTime := head.Published
		description := ""
		bodyStatus := NewsBodyPending
		if newsNeedsBody(newsSourceTradingView, head.ID) {
			if summary, detailErr := tvNewsDetail(head.ID); detailErr == nil {
				description = summary
				if description == "" {
					bodyStatus = NewsBodyUnavailable
				} else {
					bodyStatus = NewsBodyComplete
				}
			}
		}
		telegraph := models.Telegraph{
			Title:    head.Title,
			Content:  description,
			DataTime: &dataTime,
			Time:     dataTime.Format(time.TimeOnly),
			Source:   newsSourceTradingView,
			SourceId: newsSourceIdPtr(head.ID),
			Url:      head.URL,
		}
		stored := newsStore(telegraph, bodyStatus)
		if stored.Err != nil {
			return news, stored.Err
		}
		if stored.Created {
			*news = append(*news, stored.Row)
		}
	}
	return news, nil
}

func (m MarketNewsApi) XUEQIUHotStock(size int, marketType string) *[]models.HotItem {
	url := fmt.Sprintf("https://stock.xueqiu.com/v5/stock/hot_stock/list.json?page=1&size=%d&_type=%s&type=%s", size, marketType, marketType)
	empty := &[]models.HotItem{}

	const maxRetries = 2
	for attempt := 0; attempt < maxRetries; attempt++ {
		cookieHeader, cookieErr := FetchXueqiuCookiesViaChromedp("", 30*time.Second, "https://xueqiu.com/hq#hot")
		if cookieErr != nil {
			logger.SugaredLogger.Warnf("雪球 chromedp 获取 cookie 失败 (attempt %d): %v", attempt+1, cookieErr)
		}

		res := &models.XUEQIUHot{}
		request := NewSharedRequest(time.Duration(30) * time.Second)
		request.SetHeader("Host", "stock.xueqiu.com").
			SetHeader("Origin", "https://xueqiu.com").
			SetHeader("Referer", "https://xueqiu.com/").
			SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0")
		if cookieErr == nil && cookieHeader != "" {
			request.SetHeader("Cookie", cookieHeader)
		}
		_, err := request.SetResult(res).Get(url)
		if err != nil {
			logger.SugaredLogger.Errorf("XUEQIUHotStock err (attempt %d):%s", attempt+1, err.Error())
			if attempt < maxRetries-1 {
				InvalidateXueqiuCookieCache()
				time.Sleep(time.Second)
				continue
			}
			return empty
		}
		if res.ErrorCode != 0 {
			logger.SugaredLogger.Errorf("XUEQIUHotStock API error (attempt %d): code=%d, desc=%s", attempt+1, res.ErrorCode, res.ErrorDescription)
			if attempt < maxRetries-1 {
				InvalidateXueqiuCookieCache()
				time.Sleep(time.Second)
				continue
			}
			return empty
		}
		return &res.Data.Items
	}
	return empty
}

func (m MarketNewsApi) HotEvent(size int) *[]models.HotEvent {
	cookieHeader, cookieErr := FetchXueqiuCookiesViaChromedp("", 30*time.Second, "https://xueqiu.com/hq#hot")
	if cookieErr != nil {
		logger.SugaredLogger.Warnf("雪球 chromedp 获取 cookie 失败: %v", cookieErr)
	}

	events := &[]models.HotEvent{}
	sprintf := fmt.Sprintf("https://xueqiu.com/hot_event/list.json?count=%d", size)
	request := NewSharedRequest(time.Duration(30) * time.Second)
	request.SetHeader("Host", "xueqiu.com").
		SetHeader("Referer", "https://xueqiu.com/").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0")
	if cookieErr == nil && cookieHeader != "" {
		request.SetHeader("Cookie", cookieHeader)
	}
	resp, err := request.Get(sprintf)
	if err != nil {
		logger.SugaredLogger.Errorf("HotEvent err:%s", err.Error())
		return events
	}
	respMap := map[string]any{}
	err = json.Unmarshal(resp.Body(), &respMap)
	if err != nil {
		logger.SugaredLogger.Errorf("HotEvent json unmarshal err:%s", err.Error())
		return events
	}
	items, err := json.Marshal(respMap["list"])
	if err != nil {
		return events
	}
	json.Unmarshal(items, events)
	return events
}

func (m MarketNewsApi) InvestCalendar(yearMonth string) []any {
	if yearMonth == "" {
		yearMonth = time.Now().In(market.TradingLocation).Format("2006-01")
	}

	// 韭研公社网站 JS 逆向：token = md5("Uu0KfOB8iUP69d3c:" + timestamp)
	// 无需 SESSION cookie，匿名访问即可
	timestamp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	signSrc := "Uu0KfOB8iUP69d3c:" + timestamp
	md5Sum := md5.Sum([]byte(signSrc))
	token := hex.EncodeToString(md5Sum[:])

	url := "https://app.jiuyangongshe.com/jystock-app/api/v1/timeline/list"
	resp, err := NewSharedRequest(time.Duration(30)*time.Second).
		SetHeader("Host", "app.jiuyangongshe.com").
		SetHeader("Origin", "https://www.jiuyangongshe.com").
		SetHeader("Referer", "https://www.jiuyangongshe.com/timeline").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0").
		SetHeader("Content-Type", "application/json").
		SetHeader("platform", "3").
		SetHeader("Accept-Language", "en-US, zh; q=0.9, en; q=0.8").
		SetHeader("X-Requested-With", "XMLHttpRequest").
		SetHeader("timestamp", timestamp).
		SetHeader("token", token).
		SetBody(map[string]string{
			"date":  yearMonth,
			"grade": "0",
		}).
		Post(url)
	if err != nil {
		logger.SugaredLogger.Errorf("InvestCalendar err:%s", err.Error())
		return []any{}
	}
	respMap := map[string]any{}
	err = json.Unmarshal(resp.Body(), &respMap)
	if err != nil {
		logger.SugaredLogger.Errorf("InvestCalendar unmarshal err:%s,body:%s", err.Error(), resp.Body())
		return []any{}
	}
	// errCode != 0 时 data 为空对象 {}，需类型断言保护避免 panic
	if data, ok := respMap["data"].([]any); ok {
		return data
	}
	logger.SugaredLogger.Errorf("InvestCalendar unexpected response:%s", resp.Body())
	return []any{}

}

func (m MarketNewsApi) ClsCalendar() []any {
	url := "https://www.cls.cn/api/calendar/web/list?app=CailianpressWeb&flag=0&os=web&sv=8.4.6&type=0&sign=4b839750dc2f6b803d1c8ca00d2b40be"
	resp, err := NewSharedRequest(time.Duration(30)*time.Second).
		SetHeader("Host", "www.cls.cn").
		SetHeader("Origin", "https://www.cls.cn").
		SetHeader("Referer", "https://www.cls.cn/").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0").
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("ClsCalendar err:%s", err.Error())
		return []any{}
	}
	respMap := map[string]any{}
	err = json.Unmarshal(resp.Body(), &respMap)
	return respMap["data"].([]any)
}

func (m MarketNewsApi) GetGDP() *models.GDPResp {
	res := &models.GDPResp{}

	url := "https://datacenter-web.eastmoney.com/api/data/v1/get?callback=data&columns=REPORT_DATE%2CTIME%2CDOMESTICL_PRODUCT_BASE%2CFIRST_PRODUCT_BASE%2CSECOND_PRODUCT_BASE%2CTHIRD_PRODUCT_BASE%2CSUM_SAME%2CFIRST_SAME%2CSECOND_SAME%2CTHIRD_SAME&pageNumber=1&pageSize=20&sortColumns=REPORT_DATE&sortTypes=-1&source=WEB&client=WEB&reportName=RPT_ECONOMY_GDP&p=1&pageNo=1&pageNum=1&_=" + strconv.FormatInt(time.Now().Unix(), 10)
	resp, err := NewSharedRequest(time.Duration(30)*time.Second).
		SetHeader("Host", "datacenter-web.eastmoney.com").
		SetHeader("Origin", "https://datacenter.eastmoney.com").
		SetHeader("Referer", "https://data.eastmoney.com/cjsj/gdp.html").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0").
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("GDP err:%s", err.Error())
		return res
	}
	body := resp.Body()
	////logger.SugaredLogger.Debugf("GDP:%s", body)
	vm := otto.New()
	vm.Run("function data(res){return res};")

	val, err := vm.Run(body)
	if err != nil {
		logger.SugaredLogger.Errorf("GDP err:%s", err.Error())
		return res
	}
	data, _ := val.Object().Value().Export()
	//logger.SugaredLogger.Infof("GDP:%v", data)
	marshal, err := json.Marshal(data)
	if err != nil {
		return res
	}
	if err := json.Unmarshal(marshal, &res); err != nil {
		logger.SugaredLogger.Errorf("GDP unmarshal err:%v", err)
	}
	//logger.SugaredLogger.Infof("GDP:%+v", res)
	return res
}

func (m MarketNewsApi) GetCPI() *models.CPIResp {
	res := &models.CPIResp{}

	url := "https://datacenter-web.eastmoney.com/api/data/v1/get?callback=data&columns=REPORT_DATE%2CTIME%2CNATIONAL_SAME%2CNATIONAL_BASE%2CNATIONAL_SEQUENTIAL%2CNATIONAL_ACCUMULATE%2CCITY_SAME%2CCITY_BASE%2CCITY_SEQUENTIAL%2CCITY_ACCUMULATE%2CRURAL_SAME%2CRURAL_BASE%2CRURAL_SEQUENTIAL%2CRURAL_ACCUMULATE&pageNumber=1&pageSize=20&sortColumns=REPORT_DATE&sortTypes=-1&source=WEB&client=WEB&reportName=RPT_ECONOMY_CPI&p=1&pageNo=1&pageNum=1&_=" + strconv.FormatInt(time.Now().Unix(), 10)
	resp, err := NewSharedRequest(time.Duration(30)*time.Second).
		SetHeader("Host", "datacenter-web.eastmoney.com").
		SetHeader("Origin", "https://datacenter.eastmoney.com").
		SetHeader("Referer", "https://data.eastmoney.com/cjsj/gdp.html").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0").
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("GetCPI err:%s", err.Error())
		return res
	}
	body := resp.Body()
	////logger.SugaredLogger.Debugf("GetCPI:%s", body)
	vm := otto.New()
	vm.Run("function data(res){return res};")

	val, err := vm.Run(body)
	if err != nil {
		logger.SugaredLogger.Errorf("GetCPI err:%s", err.Error())
		return res
	}
	data, _ := val.Object().Value().Export()
	//logger.SugaredLogger.Infof("GetCPI:%v", data)
	marshal, err := json.Marshal(data)
	if err != nil {
		return res
	}
	if err := json.Unmarshal(marshal, &res); err != nil {
		logger.SugaredLogger.Errorf("GetCPI unmarshal err:%v", err)
	}
	//logger.SugaredLogger.Infof("GetCPI:%+v", res)
	return res
}

// GetPPI PPI
func (m MarketNewsApi) GetPPI() *models.PPIResp {
	res := &models.PPIResp{}
	url := "https://datacenter-web.eastmoney.com/api/data/v1/get?callback=data&columns=REPORT_DATE,TIME,BASE,BASE_SAME,BASE_ACCUMULATE&pageNumber=1&pageSize=20&sortColumns=REPORT_DATE&sortTypes=-1&source=WEB&client=WEB&reportName=RPT_ECONOMY_PPI&p=1&pageNo=1&pageNum=1&_=" + strconv.FormatInt(time.Now().Unix(), 10)
	resp, err := NewSharedRequest(time.Duration(30)*time.Second).
		SetHeader("Host", "datacenter-web.eastmoney.com").
		SetHeader("Origin", "https://datacenter.eastmoney.com").
		SetHeader("Referer", "https://data.eastmoney.com/cjsj/gdp.html").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0").
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("GetPPI err:%s", err.Error())
		return res
	}
	body := resp.Body()
	vm := otto.New()
	vm.Run("function data(res){return res};")

	val, err := vm.Run(body)
	if err != nil {
		return res
	}
	data, _ := val.Object().Value().Export()
	marshal, err := json.Marshal(data)
	if err != nil {
		return res
	}
	json.Unmarshal(marshal, &res)
	return res
}

func (m MarketNewsApi) GetPMI() *models.PMIResp {
	res := &models.PMIResp{}
	url := "https://datacenter-web.eastmoney.com/api/data/v1/get?callback=data&columns=REPORT_DATE%2CTIME%2CMAKE_INDEX%2CMAKE_SAME%2CNMAKE_INDEX%2CNMAKE_SAME&pageNumber=1&pageSize=20&sortColumns=REPORT_DATE&sortTypes=-1&source=WEB&client=WEB&reportName=RPT_ECONOMY_PMI&p=1&pageNo=1&pageNum=1&_=" + strconv.FormatInt(time.Now().Unix(), 10)
	resp, err := NewSharedRequest(time.Duration(30)*time.Second).
		SetHeader("Host", "datacenter-web.eastmoney.com").
		SetHeader("Origin", "https://datacenter.eastmoney.com").
		SetHeader("Referer", "https://data.eastmoney.com/cjsj/gdp.html").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0").
		Get(url)
	if err != nil {
		return res
	}
	body := resp.Body()
	vm := otto.New()
	vm.Run("function data(res){return res};")

	val, err := vm.Run(body)
	if err != nil {
		return res
	}
	data, _ := val.Object().Value().Export()
	marshal, err := json.Marshal(data)
	if err != nil {
		return res
	}
	json.Unmarshal(marshal, &res)
	return res

}
func (m MarketNewsApi) GetIndustryReportInfo(infoCode string) string {
	url := "https://data.eastmoney.com/report/zw_industry.jshtml?infocode=" + infoCode
	resp, err := NewSharedRequest(time.Duration(30)*time.Second).
		SetHeader("Host", "data.eastmoney.com").
		SetHeader("Origin", "https://data.eastmoney.com").
		SetHeader("Referer", "https://data.eastmoney.com/report/industry.jshtml").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0").
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("GetIndustryReportInfo err:%s", err.Error())
		return ""
	}
	body := resp.Body()
	////logger.SugaredLogger.Debugf("GetIndustryReportInfo:%s", body)
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
	title, _ := doc.Find("div.c-title").Html()
	content, _ := doc.Find("div.ctx-content").Html()
	//logger.SugaredLogger.Infof("GetIndustryReportInfo:\n%s\n%s", title, content)
	markdown, err := util.HTMLToMarkdown(title + content)
	if err != nil {
		return ""
	}
	//logger.SugaredLogger.Infof("GetIndustryReportInfo markdown:\n%s", markdown)
	return markdown
}

func (receiver MarketNewsApi) GetSecuritiesCompanyOpinion(startDate string, endDate string) *models.SecuritiesCompanyOpinionResp {
	res := models.SecuritiesCompanyOpinionResp{}

	url := fmt.Sprintf("https://reportapi.eastmoney.com/report/jg?cb=data&pageSize=50&beginTime=%s&endTime=%s&pageNo=1&fields=&qType=4&orgCode=&author=&p=1&pageNum=1&pageNumber=1&_=%d", startDate, endDate, time.Now().Unix())
	resp, err := NewSharedRequest(time.Duration(30)*time.Second).
		SetHeader("Host", "reportapi.eastmoney.com").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0").
		Get(url)
	if err != nil {
		logger.SugaredLogger.Errorf("GetSecuritiesCompanyOpinion err:%s", err.Error())
		return &res
	}
	body := resp.Body()
	vm := otto.New()
	vm.Run("function data(res){return res};")

	val, _ := vm.Run(body)

	data, _ := val.Object().Value().Export()
	marshal, _ := json.Marshal(data)

	json.Unmarshal(marshal, &res)

	for _, d := range (&res).Data {
		//logger.SugaredLogger.Debugf("PublishDate: %s,OrgSName: %s,Title: %s,EncodeUrl: %s", d.PublishDate, d.OrgSName, d.Title, d.EncodeUrl)
		markdown := receiver.GetSecuritiesCompanyOpinionContent(d.OrgSName, d.EncodeUrl)
		d.OpinionData = markdown
	}
	return &res
}

func (m MarketNewsApi) GetSecuritiesCompanyOpinionContent(OrgSName, encodeUrl string) string {
	url := "https://data.eastmoney.com/report/zw_brokerreport.jshtml?encodeUrl=" + encodeUrl
	resp, _ := SharedHTTPClient.R().
		SetHeader("Host", "data.eastmoney.com").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:140.0) Gecko/20100101 Firefox/140.0").
		Get(url)
	body := resp.Body()
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
	title, _ := doc.Find("div.c-title").Html()
	content, _ := doc.Find("div.ctx-content").Html()
	markdown, err := util.HTMLToMarkdown("<h1>" + OrgSName + "</h1>" + title + content)
	if err != nil {
	}
	return markdown
}

func (m MarketNewsApi) InteractiveAnswer(page int, pageSize int, keyWord string) *models.InteractiveAnswer {
	config := GetSettingConfig()
	proxy := ""
	if config.HttpProxyEnabled && config.HttpProxy != "" {
		proxy = config.HttpProxy
	}
	client := CreateProxiedHTTPClient(5*time.Second, proxy)
	url := fmt.Sprintf("https://irm.cninfo.com.cn/newircs/index/search?_t=%d", time.Now().Unix())
	answers := &models.InteractiveAnswer{}
	//logger.SugaredLogger.Infof("请求url:%s", url)
	_, err := client.SetTimeout(time.Duration(5)*time.Second).R().
		SetHeader("Host", "irm.cninfo.com.cn").
		SetHeader("Origin", "https://irm.cninfo.com.cn").
		SetHeader("Referer", "https://irm.cninfo.com.cn/views/interactiveAnswer").
		SetHeader("handleError", "true").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:142.0) Gecko/20100101 Firefox/142.0").
		SetFormData(map[string]string{
			"pageNo":      convertor.ToString(page),
			"pageSize":    convertor.ToString(pageSize),
			"searchTypes": "11",
			"highLight":   "true",
			"keyWord":     keyWord,
		}).
		SetResult(answers).
		Post(url)
	if err != nil {
		logger.SugaredLogger.Errorf("InteractiveAnswer-err:%+v", err)
	}
	//logger.SugaredLogger.Debugf("InteractiveAnswer-resp:%s", resp.Body())
	return answers

}

func (m MarketNewsApi) CailianpressWeb(searchWords string) *models.CailianpressWeb {
	res := &models.CailianpressWeb{}
	_, err := NewSharedRequest(time.Second*10).
		SetHeader("Content-Type", "application/json").
		SetHeader("Host", "www.cls.cn").
		SetHeader("Origin", "https://www.cls.cn").
		SetHeader("Referer", "https://www.cls.cn/telegraph").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/117.0.0.0 Safari/537.36 Edg/117.0.2045.60").
		SetBody(fmt.Sprintf(`{"app":"CailianpressWeb","os":"web","sv":"8.4.6","category":"","keyword":"%s"}`, searchWords)).
		SetResult(res).
		Post("https://www.cls.cn/api/csw?app=CailianpressWeb&os=web&sv=8.4.6&sign=9f8797a1f4de66c2370f7a03990d2737")
	if err != nil {
		return nil
	}
	logger.SugaredLogger.Debug(res)

	return res
}

func (m MarketNewsApi) GetNews24HoursList(source string, limit int) *[]*models.Telegraph {
	news := &[]*models.Telegraph{}
	if source != "" {
		db.Dao.Model(news).Preload("TelegraphTags").Where("source=? and created_at>?", source, time.Now().Add(-24*time.Hour)).Order("data_time desc,is_red desc").Limit(limit).Find(news)
	} else {
		db.Dao.Model(news).Preload("TelegraphTags").Where("created_at>?", time.Now().Add(-24*time.Hour)).Order("data_time desc,is_red desc").Limit(limit).Find(news)
	}
	// 不在展示层按内容或标题二次去重：一篇文章一行，身份由入库层按来源 + 源 ID 保证（C12）。
	for _, item := range *news {
		tags := &[]models.Tags{}
		db.Dao.Model(&models.Tags{}).Where("id in ?", lo.Map(item.TelegraphTags, func(item models.TelegraphTags, index int) uint {
			return item.TagId
		})).Find(&tags)
		tagNames := lo.Map(*tags, func(item models.Tags, index int) string {
			return item.Name
		})
		item.SubjectTags = tagNames
	}
	return news
}

// GetNewsListData 分页获取新闻列表，page 从 1 开始，pageSize 为每页条数（<=0 时默认 20）。返回本页列表与总条数。
func (m MarketNewsApi) GetNewsListData(keyWord string, startTime time.Time, page, pageSize int) (*[]*models.Telegraph, int64) {
	if pageSize <= 0 {
		pageSize = 20
	}
	if page < 1 {
		page = 1
	}
	whereCond := "created_at>? and (title like ? or content like ?)"
	args := []any{startTime, "%" + keyWord + "%", "%" + keyWord + "%"}
	var total int64
	db.Dao.Model(&models.Telegraph{}).Where(whereCond, args...).Count(&total)
	offset := (page - 1) * pageSize
	news := &[]*models.Telegraph{}
	db.Dao.Model(news).Preload("TelegraphTags").Where(whereCond, args...).Order("data_time desc,is_red desc").Offset(offset).Limit(pageSize).Find(news)
	// 不在展示层按标题或内容二次去重：一篇文章一行，身份由入库层按来源 + 源 ID 保证（C12）。
	return news, total
}

// 涨停梯队查询短缓存：AI 会话中多个涨停工具（板块/个股/炸板）与回退循环会重复请求同一外部 API，
// 用 60s TTL 缓存原始响应，避免重复的慢请求。
var (
	uplimitHotCacheMu sync.Mutex
	uplimitHotCache   = map[string]uplimitHotCacheEntry{}
)

type uplimitHotCacheEntry struct {
	body     []byte
	expireAt time.Time
}

const uplimitHotCacheTTL = 60 * time.Second

func (m MarketNewsApi) GetUplimitHot(date string, limit int) map[string]any {
	if limit <= 0 {
		limit = 20
	}
	if date == "" {
		date = time.Now().In(market.TradingLocation).Format("2006-01-02")
	}
	cacheKey := fmt.Sprintf("%s:%d", date, limit)
	uplimitHotCacheMu.Lock()
	if entry, ok := uplimitHotCache[cacheKey]; ok && time.Now().Before(entry.expireAt) {
		uplimitHotCacheMu.Unlock()
		var cached map[string]any
		if err := json.Unmarshal(entry.body, &cached); err == nil {
			return cached
		}
	} else {
		uplimitHotCacheMu.Unlock()
	}
	apiUrl := fmt.Sprintf("https://api.zizizaizai.com/v3/open/review/uplimit/hot?date1=%s&limit=%d", date, limit)
	resp, err := NewSharedRequest(15*time.Second).
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/117.0.0.0 Safari/537.36").
		SetHeader("Accept", "application/json").
		Get(apiUrl)
	if err != nil {
		logger.SugaredLogger.Errorf("GetUplimitHot error: %v", err)
		return map[string]any{"code": 50000, "message": "请求失败"}
	}
	var result map[string]any
	if err := json.Unmarshal(resp.Body(), &result); err != nil {
		logger.SugaredLogger.Errorf("GetUplimitHot unmarshal error: %v", err)
		return map[string]any{"code": 50000, "message": "数据解析失败"}
	}
	if code, ok := result["code"].(float64); ok && int(code) == 20000 {
		uplimitHotCacheMu.Lock()
		uplimitHotCache[cacheKey] = uplimitHotCacheEntry{body: resp.Body(), expireAt: time.Now().Add(uplimitHotCacheTTL)}
		uplimitHotCacheMu.Unlock()
	}
	return result
}

// GetUplimitHotSmart 带回退的涨停梯队查询（AI 工具用）：
// date 为空时从今天起逐日向前回退（最多 6 天），返回最近一个有数据的交易日结果，
// 避免周末/节假日查询当天拿到空数据；返回值二参为实际数据日期，供 AI 工具标注。
func (m MarketNewsApi) GetUplimitHotSmart(date string, limit int) (map[string]any, string) {
	if date == "" {
		now := time.Now().In(market.TradingLocation)
		var last map[string]any
		for i := 0; i <= 6; i++ {
			t := now.AddDate(0, 0, -i)
			// 周末无涨停数据，直接跳过，减少无效的慢请求
			if t.Weekday() == time.Saturday || t.Weekday() == time.Sunday {
				continue
			}
			try := t.Format("2006-01-02")
			res := m.GetUplimitHot(try, limit)
			if code, _ := res["code"].(float64); int(code) != 20000 {
				last = res
				continue
			}
			dataMap, _ := res["data"].(map[string]any)
			stocks, _ := dataMap["stocks"].(string)
			if strings.TrimSpace(stocks) != "" {
				return res, try
			}
			last = res
		}
		return last, now.Format("2006-01-02")
	}
	return m.GetUplimitHot(date, limit), date
}
