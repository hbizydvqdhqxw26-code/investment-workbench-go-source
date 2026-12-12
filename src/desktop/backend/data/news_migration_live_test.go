//go:build live

package data

import (
	"io"
	"os"
	"path"
	"path/filepath"
	"testing"

	"go-stock/backend/db"
	"go-stock/backend/models"
)

func copyNewsDB(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// 迁移取证（C12）：把现役库复制一份，跑与启动时同一条 AutoMigrate，统计存量行与可认领的旧行，
// 再验证「同一篇文章再抓一次不新增」。只在副本上写，不碰现役库。
func TestNewsMigrationOnLiveCopy(t *testing.T) {
	src := os.Getenv("WB_NEWS_LIVE_DB")
	if src == "" {
		src = filepath.Join("..", "..", "data", "stock.db")
	}
	if _, err := os.Stat(src); err != nil {
		t.Skipf("没有现役库可复制：%v", err)
	}
	dst := filepath.Join(os.TempDir(), "news_migration_copy.db")
	if err := copyNewsDB(src, dst); err != nil {
		t.Fatalf("复制现役库失败：%v", err)
	}
	// 现役库是 WAL 模式：-wal/-shm 一起复制，单独复制主文件会读到不完整的 schema。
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
	for _, column := range []string{"source_id", "body_status"} {
		if !db.Dao.Migrator().HasColumn(&models.Telegraph{}, column) {
			t.Fatalf("迁移后缺列 %s", column)
		}
	}
	if !db.Dao.Migrator().HasIndex(&models.Telegraph{}, "idx_telegraph_source_id") {
		t.Fatal("迁移后缺 (source, source_id) 唯一索引")
	}

	var total, legacy int64
	db.Dao.Model(&models.Telegraph{}).Count(&total)
	db.Dao.Model(&models.Telegraph{}).Where("source_id IS NULL").Count(&legacy)
	t.Logf("迁移后：共 %d 行之，其中 source_id 为空（迁移前入库的旧行）%d 条", total, legacy)

	for _, item := range []struct{ source, pattern string }{
		{newsSourceCls, "https://www.cls.cn/telegraph/%"},
		{newsSourceTradingView, "https://cn.tradingview.com/news/%"},
		{newsSourceSina, "https://finance.sina.%"},
	} {
		var rows, adoptable int64
		db.Dao.Model(&models.Telegraph{}).Where("source = ? AND source_id IS NULL", item.source).Count(&rows)
		db.Dao.Model(&models.Telegraph{}).Where("source = ? AND source_id IS NULL AND url LIKE ?", item.source, item.pattern).Count(&adoptable)
		t.Logf("%s：旧行 %d 条，可按 URL 认领 %d 条", item.source, rows, adoptable)
	}

	// 取一条财联社旧行，用它的 URL 反推源 ID，再按新身份入库一次：应认领，不新增。
	var legacyRow models.Telegraph
	if err := db.Dao.Where("source = ? AND source_id IS NULL AND url LIKE ?", newsSourceCls, "https://www.cls.cn/telegraph/%").Order("id").First(&legacyRow).Error; err != nil {
		t.Fatalf("没有可认领的财联社旧行：%v", err)
	}
	sourceId := newsNormalizeSourceId(path.Base(legacyRow.Url))
	var before int64
	db.Dao.Model(&models.Telegraph{}).Count(&before)
	// 新抓取按源 ID 拼出的 URL 与旧行不同（旧行是 2.526596e+06 那种写法），认领按 URL 末段源 ID 归一后比。
	newURL := "https://www.cls.cn/telegraph/" + sourceId
	stored := newsStore(models.Telegraph{
		Title: legacyRow.Title, Content: legacyRow.Content,
		Source: newsSourceCls, SourceId: newsSourceIdPtr(sourceId), Url: newURL,
	}, NewsBodyComplete)
	var after int64
	db.Dao.Model(&models.Telegraph{}).Count(&after)
	if !stored.Adopted || stored.Created {
		t.Fatalf("旧行没被认领：adopted=%v created=%v", stored.Adopted, stored.Created)
	}
	if after != before {
		t.Fatalf("认领后又多出 %d 行", after-before)
	}
	adopted := newsLoad(t, legacyRow.ID)
	if adopted.SourceId == nil || *adopted.SourceId != sourceId {
		t.Fatalf("旧行 id=%d 没补上源 ID %q：%v", legacyRow.ID, sourceId, adopted.SourceId)
	}
	t.Logf("认领示例：旧行 id=%d url=%s → source_id=%s，行数 %d → %d", legacyRow.ID, legacyRow.Url, sourceId, before, after)
}
