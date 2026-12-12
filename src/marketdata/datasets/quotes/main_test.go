package quotes

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// TestMain 默认套件不联网：通达信盘后包（tdxProvider 的来源）默认断开，扶摇没有 Key 不参与。
// 否则只给腾讯、东财装了假源的用例会在已收盘日去实网下真实的盘后包并定稿，结果随网络而变。
// 需要盘后包的用例自己用 usePackage 装假包。
func TestMain(m *testing.M) {
	sources.TDXFetch = func(context.Context, string) ([]market.TDXDailyRow, error) {
		return nil, errors.New("测试不联网：通达信盘后包未装假数据")
	}
	os.Unsetenv("FUYAO_API_KEY")
	os.Exit(m.Run())
}
