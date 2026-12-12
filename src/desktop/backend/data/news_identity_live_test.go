//go:build live

package data

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-stock/backend/db"
	"go-stock/backend/models"
)

// 真实抓取取证（C12）：财联社、新浪、外媒各取一轮，打印源 ID、URL 与正文状态。
// 库用临时文件，不碰用户数据目录。单个来源网络超时按重试两次处理，仍空则记为证据边界。
func TestNewsSourcesSourceIdLive(t *testing.T) {
	path := filepath.Join(os.TempDir(), "news_identity_live.db")
	_ = os.Remove(path)
	db.Init(path)
	if db.Dao == nil {
		t.Fatal("临时库初始化失败")
	}
	if err := db.Dao.AutoMigrate(&models.Telegraph{}, &models.Tags{}, &models.TelegraphTags{}); err != nil {
		t.Fatalf("建表失败: %v", err)
	}

	try := func(label string, fetch func() *[]models.Telegraph) *[]models.Telegraph {
		for attempt := 1; attempt <= 2; attempt++ {
			rows := fetch()
			if len(*rows) > 0 {
				return rows
			}
			t.Logf("%s：第 %d 次抓取为空（上游超时或接口不可用）", label, attempt)
			time.Sleep(3 * time.Second)
		}
		return &[]models.Telegraph{}
	}

	dump := func(label string, rows *[]models.Telegraph) {
		if len(*rows) == 0 {
			t.Logf("证据边界：%s 本轮一条未取到", label)
			return
		}
		withId, withBody := 0, 0
		for i, row := range *rows {
			if row.SourceId != nil && *row.SourceId != "" {
				withId++
			}
			if row.BodyStatus != "" {
				withBody++
			}
			if i < 3 {
				sourceId := "<nil>"
				if row.SourceId != nil {
					sourceId = *row.SourceId
				}
				t.Logf("%s[%d] sourceId=%s bodyStatus=%s url=%s title=%.30s", label, i, sourceId, row.BodyStatus, row.Url, row.Title)
			}
		}
		t.Logf("%s：本轮新入库 %d 条，带源 ID %d 条，带正文状态 %d 条", label, len(*rows), withId, withBody)
		if withId != len(*rows) {
			t.Errorf("%s：%d/%d 行带源 ID", label, withId, len(*rows))
		}
		if withBody != len(*rows) {
			t.Errorf("%s：%d/%d 行带正文状态", label, withBody, len(*rows))
		}
	}

	cls := try("财联社电报", func() *[]models.Telegraph { return NewMarketNewsApi().TelegraphList(30) })
	dump("财联社电报", cls)

	sina := try("新浪财经", func() *[]models.Telegraph { return NewMarketNewsApi().GetSinaNews(30) })
	dump("新浪财经", sina)

	tv := try("外媒", func() *[]models.Telegraph { return NewMarketNewsApi().TradingViewNews() })
	dump("外媒", tv)

	var total int64
	db.Dao.Model(&models.Telegraph{}).Count(&total)
	t.Logf("库内文章合计 %d 条", total)

	// 再抓一轮：身份相同不新增；正文状态已推进的不再请求详情。
	if len(*cls) > 0 {
		if again := NewMarketNewsApi().TelegraphList(30); len(*again) != 0 {
			t.Errorf("财联社第二轮又新入库 %d 条", len(*again))
		}
	}
	if len(*tv) > 0 {
		if again := NewMarketNewsApi().TradingViewNews(); len(*again) != 0 {
			t.Errorf("外媒第二轮又新入库 %d 条", len(*again))
		}
	}
	var totalAgain int64
	db.Dao.Model(&models.Telegraph{}).Count(&totalAgain)
	if totalAgain != total {
		t.Fatalf("第二轮后库内 %d 条，第一轮后 %d 条", totalAgain, total)
	}
	if len(*cls)+len(*sina)+len(*tv) == 0 {
		t.Fatal("三个来源本轮全部未取到：网络不可用，本用例无真实取证")
	}
}
