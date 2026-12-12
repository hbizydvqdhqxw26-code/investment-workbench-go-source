package lhb

import (
	"context"
	"fmt"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/tidwall/gjson"
)

type viewDateKey struct{}

// A summary fetches seats concurrently. Keep local cache reads and writes
// out of each other's SQLite transactions without serializing source calls.
var viewStorage sync.Mutex

// WithViewDate binds the exact published day to the public views. A stored
// source reply can serve any projection that uses that rank or seat report.
func WithViewDate(ctx context.Context, day string) context.Context {
	return context.WithValue(ctx, viewDateKey{}, day)
}

func viewReport(ctx context.Context, endpoint string) ([]byte, error) {
	day, _ := ctx.Value(viewDateKey{}).(string)
	if day == "" {
		if resolve.Offline(ctx) {
			return nil, resolve.ErrNotCached
		}
		return market.SourceJSONGet(ctx, endpoint, lhbReferer)
	}
	settled := day <= LatestPublishedDay(resolve.SystemClock().Now())
	cache := sources.Cache()
	const source = "eastmoney-lhb.views"
	var body []byte
	var err error
	stored := false
	if settled {
		viewStorage.Lock()
		body, stored, err = cache.GetVerified(resolve.WithOffline(ctx), source, day, endpoint, true, nil)
		viewStorage.Unlock()
	}
	if !stored {
		if resolve.Offline(ctx) {
			return nil, resolve.ErrNotCached
		}
		body, _, err = cache.GetVerified(ctx, source, day, endpoint, false, func(ctx context.Context) ([]byte, error) {
			return market.SourceJSONGet(ctx, endpoint, lhbReferer)
		})
		if err != nil {
			return nil, err
		}
	}
	if !validViewReport(gjson.ParseBytes(body), day) {
		return nil, fmt.Errorf("龙虎榜 %s 披露回包缺失、截断或日期不符", day)
	}
	if settled && !stored && resolve.Writable(cache.Store) {
		viewStorage.Lock()
		err := cache.Keep(ctx, source, day, endpoint, body)
		viewStorage.Unlock()
		if err != nil {
			return nil, fmt.Errorf("龙虎榜 %s 定稿写入失败：%w", day, err)
		}
	}
	return body, nil
}

func validViewReport(reply gjson.Result, day string) bool {
	data := reply.Get("result.data")
	if !data.IsArray() || reply.Get("result.pages").Int() > 1 ||
		(reply.Get("success").Exists() && !reply.Get("success").Bool()) {
		return false
	}
	for _, row := range data.Array() {
		if date := row.Get("TRADE_DATE").String(); date != "" && (len(date) < len(day) || date[:len(day)] != day) {
			return false
		}
	}
	return true
}
