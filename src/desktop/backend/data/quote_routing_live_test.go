//go:build live

package data

// 联网对照：WB-035 把「腾讯/新浪」分流收进 QuoteProvider 后，取数侧的批次分组必须与原前缀规则一致。
// 用一批覆盖沪/深/指数/港/美股/北交所的代码打一次真实接口，按返回顺序打印每行的实际数据商；
// 腾讯那批先返回、新浪那批后返回，顺序即分组，改前改后各跑一遍可直接比对。
//
//	go test -tags live ./backend/data/ -run TestQuoteRoutingLiveSample -v
//
// 只在临时库里写行情快照，不碰运行中的正式库。

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"go-stock/backend/db"
)

// quoteRoutingSample 覆盖各分流前缀：沪、深、券商/指数（sh000001）、港、美股 gb_、北交所 bj。
var quoteRoutingSample = []string{
	"sh600519", "sz002352", "sh000001", "sz399001",
	"hk00700", "hk09660", "gb_aapl", "usTSLA", "bj430047",
}

func TestQuoteRoutingLiveSample(t *testing.T) {
	dbPath := filepath.Join(os.TempDir(), "go-stock-quote-routing.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(dbPath + suffix)
	}
	db.Init(dbPath)

	infos, err := NewStockDataApi().GetStockCodeRealTimeData(quoteRoutingSample...)
	if err != nil {
		t.Fatalf("取数失败: %v", err)
	}
	if infos == nil {
		t.Fatal("返回 nil")
	}
	// 落库是并发的后台协程，等它跑完再退出，避免日志里出现关库后的写错误
	time.Sleep(500 * time.Millisecond)

	t.Logf("请求 %d 个代码：%v", len(quoteRoutingSample), quoteRoutingSample)
	for i, info := range *infos {
		t.Logf("ROW %02d  code=%-12s provider=%-4s name=%s", i, info.Code, QuoteProvider(info.Code), info.Name)
	}
	if len(*infos) == 0 {
		t.Fatal("一行也没返回，无法对照")
	}
}
