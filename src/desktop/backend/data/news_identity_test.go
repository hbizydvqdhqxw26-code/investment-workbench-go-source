package data

import (
	"errors"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-stock/backend/db"
	"go-stock/backend/models"
	"go-stock/backend/testsupport"

	"gorm.io/gorm"
)

// 本文件守 C12 的入库侧：身份 = 来源 + 来源原始 ID；标题可变；正文状态由入库层一处维护。
// 每条用例各自建临时库，不碰主库。

func newsIdentityTestDB(t *testing.T) {
	t.Helper()
	db.Init(filepath.Join(os.TempDir(), "news_identity_test.db"))
	if db.Dao == nil {
		t.Fatal("临时库初始化失败")
	}
	if err := db.Dao.AutoMigrate(&models.Telegraph{}, &models.Tags{}, &models.TelegraphTags{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}
	// 用例共用一个临时库文件（Windows 下连接不关时删不掉目录），每条用例从空表开始。
	// 必须 Unscoped：软删除的行仍占（source, source_id）唯一索引。
	for _, model := range []any{&models.TelegraphTags{}, &models.Telegraph{}, &models.Tags{}} {
		db.Dao.Unscoped().Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(model)
	}
}

func newsRowCount(t *testing.T) int64 {
	t.Helper()
	var n int64
	db.Dao.Model(&models.Telegraph{}).Count(&n)
	return n
}

func newsLoad(t *testing.T, id uint) models.Telegraph {
	t.Helper()
	var row models.Telegraph
	if err := db.Dao.First(&row, id).Error; err != nil {
		t.Fatalf("读库失败 id=%d: %v", id, err)
	}
	return row
}

func TestNewsIdentity(t *testing.T) {
	cases := []struct {
		name                  string
		source, sourceId, url string
		want                  string
	}{
		{"有源 ID", newsSourceCls, " 2530565 ", "https://www.cls.cn/telegraph/2530565", "财联社电报|id:2530565"},
		{"缺源 ID 用 URL", newsSourceSina, "", " https://finance.sina.cn/x ", "新浪财经|url:https://finance.sina.cn/x"},
		{"两者都没有", newsSourceTradingView, " ", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := newsIdentity(c.source, c.sourceId, c.url); got != c.want {
				t.Fatalf("identity = %q，期望 %q", got, c.want)
			}
		})
	}
}

// 同一 ID 改标题：不新增文章，改的是同一行，标题跟着更新。
func TestNewsIdentitySameIdDifferentTitleOneRow(t *testing.T) {
	newsIdentityTestDB(t)
	const url = "https://www.cls.cn/telegraph/2530565"
	first := newsStore(models.Telegraph{
		Title: "财联社11月10日电，Anthropic计划IPO", Content: "正文一",
		Source: newsSourceCls, SourceId: newsSourceIdPtr("2530565"), Url: url,
	}, NewsBodyComplete)
	if !first.Created {
		t.Fatal("第一条应新建")
	}
	second := newsStore(models.Telegraph{
		Title: "Anthropic 拟登陆纳斯达克", Content: "正文一",
		Source: newsSourceCls, SourceId: newsSourceIdPtr("2530565"), Url: url,
	}, NewsBodyComplete)
	if second.Created {
		t.Fatal("同一源 ID 不应新建")
	}
	if second.Row.ID != first.Row.ID {
		t.Fatalf("改标题后应是同一行：%d → %d", first.Row.ID, second.Row.ID)
	}
	if !second.TitleRevised {
		t.Fatal("标题变化应记为修订")
	}
	if n := newsRowCount(t); n != 1 {
		t.Fatalf("文章条数 = %d，期望 1", n)
	}
	row := newsLoad(t, first.Row.ID)
	if row.Title != "Anthropic 拟登陆纳斯达克" {
		t.Fatalf("库里标题没更新：%q", row.Title)
	}
	if row.Url != url {
		t.Fatalf("原始 URL 应保留：%q", row.Url)
	}
}

// 不同 ID 同标题：两篇文章，不合并。
func TestNewsIdentityDifferentIdSameTitleTwoRows(t *testing.T) {
	newsIdentityTestDB(t)
	const title = "央行开展逆回购操作"
	a := newsStore(models.Telegraph{Title: title, Content: "来源一", Source: newsSourceCls, SourceId: newsSourceIdPtr("1001"), Url: "https://www.cls.cn/telegraph/1001"}, NewsBodyComplete)
	b := newsStore(models.Telegraph{Title: title, Content: "来源二", Source: newsSourceSina, SourceId: newsSourceIdPtr("2002"), Url: "https://finance.sina.cn/2002"}, NewsBodyComplete)
	if !a.Created || !b.Created {
		t.Fatalf("不同身份应各自新建：a.Created=%v b.Created=%v", a.Created, b.Created)
	}
	if a.Row.ID == b.Row.ID {
		t.Fatal("不同身份被合并成了同一行")
	}
	if n := newsRowCount(t); n != 2 {
		t.Fatalf("文章条数 = %d，期望 2", n)
	}
}

// 升级前的旧行没有源 ID：同源同 URL 的新行认领它，不另插一条。
func TestNewsStoreAdoptsLegacyRowByUrl(t *testing.T) {
	newsIdentityTestDB(t)
	legacy := models.Telegraph{Title: "旧行标题", Content: "旧正文", Source: newsSourceCls, Url: "https://www.cls.cn/telegraph/3003"}
	if err := db.Dao.Create(&legacy).Error; err != nil {
		t.Fatalf("写入旧行失败: %v", err)
	}
	stored := newsStore(models.Telegraph{
		Title: "旧行标题", Content: "旧正文",
		Source: newsSourceCls, SourceId: newsSourceIdPtr("3003"), Url: "https://www.cls.cn/telegraph/3003",
	}, NewsBodyComplete)
	if !stored.Adopted {
		t.Fatal("应认领旧行")
	}
	if stored.Created {
		t.Fatal("认领旧行不应新建")
	}
	if n := newsRowCount(t); n != 1 {
		t.Fatalf("认领后文章条数 = %d，期望 1", n)
	}
	row := newsLoad(t, legacy.ID)
	if row.SourceId == nil || *row.SourceId != "3003" {
		t.Fatalf("旧行没补上源 ID：%v", row.SourceId)
	}
	if row.Title != "旧行标题" || row.Content != "旧正文" {
		t.Fatalf("认领不应改写旧行内容：%q / %q", row.Title, row.Content)
	}
}

// 早期财联社 URL 用 %v 拼 float64，写成 2.526596e+06；新抓取按源 ID 写成 2526596。
// 两者是同一篇文章，认领要按 URL 末段源 ID 归一后比数值。
func TestNewsStoreAdoptsLegacyRowWithScientificUrlId(t *testing.T) {
	newsIdentityTestDB(t)
	legacy := models.Telegraph{Title: "旧行标题", Content: "旧正文", Source: newsSourceCls, Url: "https://www.cls.cn/telegraph/2.526596e+06"}
	if err := db.Dao.Create(&legacy).Error; err != nil {
		t.Fatalf("写入旧行失败: %v", err)
	}
	stored := newsStore(models.Telegraph{
		Title: "旧行标题", Content: "旧正文",
		Source: newsSourceCls, SourceId: newsSourceIdPtr("2526596"), Url: "https://www.cls.cn/telegraph/2526596",
	}, NewsBodyComplete)
	if !stored.Adopted || stored.Created {
		t.Fatalf("科学计数旧 URL 没被认领：adopted=%v created=%v", stored.Adopted, stored.Created)
	}
	if n := newsRowCount(t); n != 1 {
		t.Fatalf("认领后文章条数 = %d，期望 1", n)
	}
	row := newsLoad(t, legacy.ID)
	if row.SourceId == nil || *row.SourceId != "2526596" {
		t.Fatalf("旧行没补上归一后的源 ID：%v", row.SourceId)
	}
	if row.Url != "https://www.cls.cn/telegraph/2.526596e+06" {
		t.Fatalf("认领不改写旧行 URL：%q", row.Url)
	}
}

// 正文状态只推进不后退：详情失败（pending）不得把已补全的正文标回待补。
func TestNewsStoreBodyStatusNeverRegresses(t *testing.T) {
	newsIdentityTestDB(t)
	const url = "https://cn.tradingview.com/news/panews:abc:0"
	stored := newsStore(models.Telegraph{Title: "标题", Content: "正文完整", Source: newsSourceTradingView, SourceId: newsSourceIdPtr("panews:abc:0"), Url: url}, NewsBodyComplete)
	if stored.Row.BodyStatus != NewsBodyComplete {
		t.Fatalf("首次入库状态 = %q", stored.Row.BodyStatus)
	}
	again := newsStore(models.Telegraph{Title: "标题", Source: newsSourceTradingView, SourceId: newsSourceIdPtr("panews:abc:0"), Url: url}, NewsBodyPending)
	if again.Row.BodyStatus != NewsBodyComplete {
		t.Fatalf("状态被回退成 %q", again.Row.BodyStatus)
	}
	if row := newsLoad(t, stored.Row.ID); row.Content != "正文完整" || row.BodyStatus != NewsBodyComplete {
		t.Fatalf("空正文擦掉了已取正文：%q / %q", row.Content, row.BodyStatus)
	}
}

// C12 情景：同一原文「有标题但详情失败 → 详情成功 → 改标题」。
func TestTradingViewBodyPendingThenComplete(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	newsIdentityTestDB(t)
	const id = "panews:05fb39edae3f9:0"
	headline := func(title string) []market.TradingViewHeadline {
		return []market.TradingViewHeadline{{ID: id, Title: title, Published: time.Unix(1794310405, 0).In(TradingLocation),
			URL: "https://cn.tradingview.com/news/" + id}}
	}
	feed := headline("软银第二财季净亏损约70亿美元")
	detailCalls := 0
	detailFail := true
	prevFeed, prevDetail := tvNewsFeed, tvNewsDetail
	tvNewsFeed = func() ([]market.TradingViewHeadline, error) { return feed, nil }
	tvNewsDetail = func(gotID string) (string, error) {
		detailCalls++
		if gotID != id {
			t.Fatalf("详情请求的 ID 不对：%q", gotID)
		}
		if detailFail {
			return "", errors.New("详情请求超时")
		}
		return "软银当季净亏损1.12万亿日元，调整了美国AI数据中心发电设备采购。", nil
	}
	defer func() { tvNewsFeed, tvNewsDetail = prevFeed, prevDetail }()

	// 第一次：列表给了标题，详情失败 → 正文留空、状态 pending。
	NewMarketNewsApi().TradingViewNews()
	var row models.Telegraph
	if err := db.Dao.Where("source = ? AND source_id = ?", newsSourceTradingView, id).First(&row).Error; err != nil {
		t.Fatalf("第一次入库没找到行: %v", err)
	}
	if row.BodyStatus != NewsBodyPending || row.Content != "" {
		t.Fatalf("详情失败后状态/正文 = %q / %q，期望 pending / 空", row.BodyStatus, row.Content)
	}
	if detailCalls != 1 {
		t.Fatalf("详情请求次数 = %d，期望 1", detailCalls)
	}

	// 第二次：详情成功、标题也变了 → 同一行补正文、状态 complete、标题更新。
	detailFail = false
	feed = headline("软银第二财季净亏损约70亿美元（更正）")
	NewMarketNewsApi().TradingViewNews()
	row = newsLoad(t, row.ID)
	if row.BodyStatus != NewsBodyComplete || row.Content == "" {
		t.Fatalf("详情成功后状态/正文 = %q / %q，期望 complete / 非空", row.BodyStatus, row.Content)
	}
	if row.Title != "软银第二财季净亏损约70亿美元（更正）" {
		t.Fatalf("标题没跟着更新：%q", row.Title)
	}
	if detailCalls != 2 {
		t.Fatalf("详情请求次数 = %d，期望 2", detailCalls)
	}
	if n := newsRowCount(t); n != 1 {
		t.Fatalf("文章条数 = %d，期望 1", n)
	}

	// 第三次：正文已完整 → 不再请求详情，也不新增文章。
	NewMarketNewsApi().TradingViewNews()
	if detailCalls != 2 {
		t.Fatalf("正文完整后仍请求了详情：共 %d 次", detailCalls)
	}
	if n := newsRowCount(t); n != 1 {
		t.Fatalf("第三次刷新后文章条数 = %d，期望 1", n)
	}
}

// 财联社两处列表共用同一入库循环：身份取 roll_data 的 id，改标题不新增。
func TestClsIngestUsesSourceId(t *testing.T) {
	newsIdentityTestDB(t)
	item := map[string]any{
		"id":      2530565,
		"ctime":   1794310887,
		"title":   "财联社11月10日电，Anthropic计划IPO",
		"content": "财联社11月10日电，Anthropic表示，计划在纳斯达克IPO。",
		"level":   "B",
		"subjects": []any{
			map[string]any{"subject_name": "美股IPO动态"},
		},
	}
	first, err := clsIngestRollData([]any{item})
	if err != nil {
		t.Fatal(err)
	}
	if len(*first) != 1 {
		t.Fatalf("首次入库返回 %d 条，期望 1", len(*first))
	}
	row := (*first)[0]
	if row.SourceId == nil || *row.SourceId != "2530565" {
		t.Fatalf("源 ID 没入库：%v", row.SourceId)
	}
	if row.Url != "https://www.cls.cn/telegraph/2530565" {
		t.Fatalf("URL 没按源 ID 拼：%q", row.Url)
	}
	if row.BodyStatus != NewsBodyComplete {
		t.Fatalf("财联社列表自带正文，状态应为 complete：%q", row.BodyStatus)
	}

	item["title"] = "Anthropic 拟登陆纳斯达克，目标市值约 1 万亿美元"
	second, err := clsIngestRollData([]any{item})
	if err != nil {
		t.Fatal(err)
	}
	if len(*second) != 0 {
		t.Fatalf("同一 ID 再抓又入库 %d 条", len(*second))
	}
	if n := newsRowCount(t); n != 1 {
		t.Fatalf("文章条数 = %d，期望 1", n)
	}
	if got := newsLoad(t, row.ID).Title; got != "Anthropic 拟登陆纳斯达克，目标市值约 1 万亿美元" {
		t.Fatalf("标题没更新：%q", got)
	}
}

// 读取出口不再按标题二次去重：同标题不同 ID 的两篇都要出现。
func TestNewsReadersKeepSameTitleDifferentId(t *testing.T) {
	testsupport.RequireNetworkDB(t)

	newsIdentityTestDB(t)
	const title = "两市成交额突破两万亿"
	newsStore(models.Telegraph{Title: title, Content: "财联社版本", Source: newsSourceCls, SourceId: newsSourceIdPtr("5001"), Url: "https://www.cls.cn/telegraph/5001"}, NewsBodyComplete)
	newsStore(models.Telegraph{Title: title, Content: "新浪版本", Source: newsSourceSina, SourceId: newsSourceIdPtr("5002"), Url: "https://finance.sina.cn/5002"}, NewsBodyComplete)

	list, total := NewMarketNewsApi().GetNewsListData("", time.Now().Add(-time.Hour), 1, 10)
	if total != 2 || len(*list) != 2 {
		t.Fatalf("分页读取 = %d 条（total=%d），期望 2", len(*list), total)
	}
	recent := NewMarketNewsApi().GetNews24HoursList("", 10)
	if len(*recent) != 2 {
		t.Fatalf("24 小时列表 = %d 条，期望 2（不再按标题去重）", len(*recent))
	}
}
