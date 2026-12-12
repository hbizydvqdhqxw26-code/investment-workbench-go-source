package capability

import (
	"bytes"
	"context"
	"encoding/json"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// stockReplay is the offline boundary for public stock lookups. The archived
// response preserves the exact publication window, coverage and observed time.
func stockReplay(ctx context.Context, p Packet, input any, liveQuote bool, read func() (Packet, error)) (Packet, error) {
	encoded, err := json.Marshal(input)
	if err != nil {
		return Packet{}, err
	}
	clock := resolve.SystemClock()
	today := clock.Now().In(clock.Location).Format(time.DateOnly)
	source, key := "stock.lookup.v1."+p.Projection, string(encoded)
	cache := sources.Cache()
	cache.Now = clock.Now
	if resolve.Offline(ctx) || !liveQuote {
		day := today
		if resolve.Offline(ctx) {
			dates, _ := cache.ListStoredDates(ctx, source, key, today, 1)
			if len(dates) > 0 {
				day = dates[0]
			}
		}
		if body, _, err := cache.GetVerified(resolve.WithOffline(ctx), source, day, key, true, nil); err == nil {
			decoder := json.NewDecoder(bytes.NewReader(body))
			decoder.UseNumber()
			var cached Packet
			if err := decoder.Decode(&cached); err == nil && cached.Projection == p.Projection && cached.Data != nil {
				cached.Layer = resolve.LayerFrozen
				return cached, nil
			}
		}
	}
	if resolve.Offline(ctx) {
		if p.Params == nil {
			p.Params = map[string]any{}
			_ = json.Unmarshal(encoded, &p.Params)
		}
		p.Status, p.Layer = contract.StatusUnavailable, resolve.LayerFrozen
		p.Errors = map[string]string{"cache": "离线模式没有此查询的缓存，请先在线查询一次"}
		p.Note = text(p.Errors["cache"])
		return p, nil
	}
	packet, err := read()
	if err == nil && resolve.Writable(cache.Store) && packet.Data != nil && packet.Status != contract.StatusUnavailable {
		if body, encodeErr := packet.JSON(); encodeErr == nil {
			write := ctx
			if liveQuote {
				write = resolve.WithForceRefresh(ctx)
			}
			_ = cache.Keep(write, source, today, key, body)
		}
	}
	return packet, err
}
