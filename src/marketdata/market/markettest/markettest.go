// Package markettest 测试支撑：用在线源的原始返回做夹具，经真实抓取路径得到结果，不另写一套旧格式读取器。
package markettest

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

var eastmoneyKinds = map[string]string{
	"getTopicZTPool": "zt", "getTopicZBPool": "zb", "getTopicDTPool": "dt", "getYesterdayZTPool": "yzt",
}

// PoolSnapshot 把各池的在线原始返回经 market.FetchPoolsForDate 变成某个交易日（YYYYMMDD）的四池快照。
// rows 的键：zt / zb / dt / yzt（东财 push2ex 的 pool 行）与 ths（同花顺涨停池 info 行）；
// 值是逗号分隔的行 JSON（空串 = 空池），"corrupt" = 返回坏 JSON。没有给出的键 = 该请求失败。
func PoolSnapshot(day string, fetchedAt time.Time, rows map[string]string) market.PoolSnapshot {
	get := func(_ context.Context, endpoint, _ string) ([]byte, error) {
		u, err := url.Parse(endpoint)
		if err != nil {
			return nil, err
		}
		kind := "ths"
		if u.Host == "push2ex.eastmoney.com" {
			kind = eastmoneyKinds[strings.TrimPrefix(u.Path, "/")]
		}
		row, ok := rows[kind]
		switch {
		case !ok:
			return nil, errors.New("测试：" + kind + " 没有返回")
		case row == "corrupt":
			return []byte("{broken"), nil
		case kind == "ths":
			return []byte(fmt.Sprintf(`{"status_code":0,"data":{"date":"%s","info":[%s]}}`, day, row)), nil
		}
		count := 0
		if row != "" {
			count = strings.Count(row, "},{") + 1
		}
		return []byte(fmt.Sprintf(`{"rc":0,"data":{"tc":%d,"qdate":%s,"pool":[%s]}}`, count, day, row)), nil
	}
	snap, _ := market.FetchPoolsForDate(context.Background(), get, day, fetchedAt)
	return snap
}
