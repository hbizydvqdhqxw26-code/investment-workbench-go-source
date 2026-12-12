package data

import (
	"go-stock/backend/testsupport"
	"os"
	"sync"
	"testing"
)

func TestPool(t *testing.T) {
	// 联网 + 真浏览器用例：默认跳过（复用仓库既有的 GO_STOCK_LIVE_BROWSER_TEST 开关）。
	if os.Getenv("GO_STOCK_LIVE_BROWSER_TEST") != "1" {
		t.Skip("默认跳过：会启动浏览器池抓取 fund.eastmoney.com；需要时设 GO_STOCK_LIVE_BROWSER_TEST=1 显式运行")
	}
	testsupport.RequireEnvDB(t, "GO_STOCK_TEST_DB")

	pool := NewBrowserPool(1)
	// 原写法末尾是 `select {}`：永不返回，整包测试必然撞 -timeout 被杀。
	// 改成等三只抓到（或失败）为止，显式运行时也有界。
	var wg sync.WaitGroup
	for _, url := range []string{
		"https://fund.eastmoney.com/016533.html",
		"https://fund.eastmoney.com/217021.html",
		"https://fund.eastmoney.com/001125.html",
	} {
		wg.Add(1)
		go func(url string) {
			defer wg.Done()
			_, _ = pool.FetchPage(url, "body")
		}(url)
	}
	wg.Wait()
}
