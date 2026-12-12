//go:build live

package data

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
)

// 遗留入库点的认领取证（C12 范围外两处）：把现役库复制一份，跑与启动时同一条 AutoMigrate，
// 量这两条路径的历史行有多少能按 URL/源 ID 认领，再按认领规则逐条试一遍。
// 只在副本上写，不碰现役库。
func TestNewsLeftoversMigrationOnLiveCopy(t *testing.T) {
	src := os.Getenv("WB_NEWS_LIVE_DB")
	if src == "" {
		src = filepath.Join("..", "..", "data", "stock.db")
	}
	if _, err := os.Stat(src); err != nil {
		t.Skipf("没有现役库可复制：%v", err)
	}
	dst := filepath.Join(os.TempDir(), "news_leftovers_copy.db")
	if err := copyNewsDB(src, dst); err != nil {
		t.Fatalf("复制现役库失败：%v", err)
	}
	// 现役库是 WAL 模式：-wal/-shm 一起复制，单独复制主文件会读到不完整的数据。
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(src + suffix); err == nil {
			if err := copyNewsDB(src+suffix, dst+suffix); err != nil {
				t.Fatalf("复制 %s 失败：%v", suffix, err)
			}
		}
	}
	t.Logf("现役库副本：%s", dst)

	db.Init(dst)
	if db.Dao == nil {
		t.Fatal("副本初始化失败")
	}
	if err := db.Dao.AutoMigrate(&models.Telegraph{}); err != nil {
		t.Fatalf("AutoMigrate 失败：%v", err)
	}

	type bucket struct {
		name   string
		where  string
		args   []any
		source string
	}
	buckets := []bucket{
		{name: "华尔街见闻（本卡入库点 2.2）", where: "source LIKE ?", args: []any{"华尔街见闻%"}},
		{name: "ntfy 落库（本卡入库点 2.1，推送不带 URL）", where: "source IN ?", args: []any{[]string{newsSourceCls, newsSourceSina, newsSourceTradingView}}},
	}
	for _, b := range buckets {
		var total, legacy, withURL, claimable int64
		db.Dao.Model(&models.Telegraph{}).Where(b.where, b.args...).Count(&total)
		db.Dao.Model(&models.Telegraph{}).Where(b.where+" AND source_id IS NULL", b.args...).Count(&legacy)
		db.Dao.Model(&models.Telegraph{}).Where(b.where+" AND source_id IS NULL AND url IS NOT NULL AND url <> ''", b.args...).Count(&withURL)
		// 与 newsLegacyByIdentity 同一条判据：URL 末段能归一成源 ID 的才算认领得到。
		var rows []models.Telegraph
		db.Dao.Where(b.where+" AND source_id IS NULL AND url IS NOT NULL AND url <> ''", b.args...).Find(&rows)
		for _, row := range rows {
			cut := strings.LastIndex(row.Url, "/")
			if cut < 0 {
				continue
			}
			if newsNormalizeSourceId(path.Base(row.Url)) != "" {
				claimable++
			}
		}
		t.Logf("%s：共 %d 行，其中旧行（无源 ID）%d 条，带 URL 的 %d 条，按 URL 末段可认领 %d 条", b.name, total, legacy, withURL, claimable)
	}

	// ntfy 那组的旧行连 URL 都没有：newsLegacyByIdentity 无从比对，按实库条数报。
	var noIdentity int64
	db.Dao.Model(&models.Telegraph{}).
		Where("source IN ? AND source_id IS NULL AND (url IS NULL OR url = '')", []string{newsSourceCls, newsSourceSina, newsSourceTradingView}).
		Count(&noIdentity)
	t.Logf("ntfy 同类旧行（无源 ID 且无 URL）%d 条，认领 0 条", noIdentity)

	// 逐条验证判据本身：取一条带 URL 的旧行，按它自己的 URL 认领，必须命中同一行。
	var legacyRow models.Telegraph
	if err := db.Dao.Where("source LIKE ? AND source_id IS NULL AND url IS NOT NULL AND url <> ''", "华尔街见闻%").
		Order("id").First(&legacyRow).Error; err == nil {
		sourceId := newsNormalizeSourceId(path.Base(legacyRow.Url))
		stored := newsStore(models.Telegraph{
			Title: legacyRow.Title, Content: legacyRow.Content,
			Source: legacyRow.Source, SourceId: newsSourceIdPtr(sourceId), Url: legacyRow.Url,
		}, NewsBodyComplete)
		if !stored.Adopted || stored.Created || stored.Row.ID != legacyRow.ID {
			t.Fatalf("带 URL 的旧行没按 URL 认领：adopted=%v created=%v id=%d/%d", stored.Adopted, stored.Created, stored.Row.ID, legacyRow.ID)
		}
		t.Logf("认领示例：旧行 id=%d url=%s → source_id=%s", legacyRow.ID, legacyRow.Url, sourceId)
	} else {
		t.Logf("现役库里没有华尔街见闻旧行，认领只由单测证明（TestWscnIngestAdoptsLegacyRowByUri）")
	}
}
