package minute

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/bensema/gotdx/proto"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"
)

// fadeReply 冲高回落的一天：09:31 10 元，10:00 冲到 11 元，之后一路回落到 15:00 的 10 元；每分钟量相同，均价为累计均价。
func fadeReply() proto.GetHistoryMinuteTimeDataReply {
	reply := proto.GetHistoryMinuteTimeDataReply{Count: 240}
	sum := 0.0
	for seq := 1; seq <= 240; seq++ {
		price := 10 + float64(seq-1)/29
		if seq > 30 {
			price = 11 - float64(seq-30)/210
		}
		sum += price
		reply.List = append(reply.List, proto.HistoryMinuteTimeData{Price: price, Avg: sum / float64(seq), Vol: 100})
	}
	return reply
}

func TestDeriveFeaturesFromFadeDay(t *testing.T) {
	points, err := tdxHistoryPoints(fadeReply(), "sh600000", "2026-12-07")
	if err != nil {
		t.Fatal(err)
	}
	row, ok := DeriveFeatures("sh600000", points)
	if !ok || row.HighMinute != 30 || row.LowMinute != 1 || row.First30Pct != 10 || row.Last30Pct >= 0 {
		t.Fatalf("%+v", row)
	}
	if row.CloseFromHighPct != round4(100*(10.0/11-1)) || *row.Last30VolumeShare != 12.5 {
		t.Fatalf("%+v late=%v", row, *row.Last30VolumeShare)
	}
	// 冲高后累计均价还在抬升，价格要再回落约 55 分钟才跌破均价（t²+62t−6510=0 的近似），
	// 价在均价上方约 30+55=85 分钟，约占 35%。
	if s := *row.AboveAvgShare; s < 34 || s > 37 {
		t.Fatalf("above avg share %v", s)
	}
	if _, ok := DeriveFeatures("sh600000", points[:239]); ok {
		t.Fatal("incomplete day, no features")
	}
}

func batchJSON(codes []string) []byte {
	out := map[string]proto.GetHistoryMinuteTimeDataReply{}
	for _, code := range codes {
		out[code] = fadeReply()
	}
	out[codes[len(codes)-1]] = proto.GetHistoryMinuteTimeDataReply{} // 当天临时停牌，没有分时。
	body, _ := json.Marshal(out)
	return body
}

func TestFeaturesBatchesRetryAndRawPrune(t *testing.T) {
	const day = "2026-12-07"
	store := resolve.NewMemStore()
	clk := testkit.ResolveClock(testkit.At("2026-12-07 16:00"), testkit.Calendar{})
	codes := make([]string, 250)
	for i := range codes {
		codes[i] = fmt.Sprintf("sh6%05d", i)
	}
	calls, fail := 0, true
	var mu = make(chan struct{}, 1)
	fetch := func(_ context.Context, batch []string, d string) ([]byte, error) {
		mu <- struct{}{}
		calls++
		<-mu
		if len(batch) > featuresBatch || d != day {
			t.Errorf("batch %d on %s", len(batch), d)
		}
		if fail && batch[0] == "sh600100" {
			return nil, errors.New("连接被重置")
		}
		return batchJSON(batch), nil
	}
	universe := func(context.Context, string) ([]string, error) { return codes, nil }
	defer UseFeatures(NewFeaturesResolver(clk, store, universe, fetch))()
	ctx := t.Context()

	// 三批：第二批连不上，整批记为失败、当天不完整；其余两批各有一只当天没有分时，只算缺失。
	env := Features(ctx, day)
	if env.Status != "partial" || len(env.Value.Rows) != 148 || len(env.Value.Failed) != 100 || len(env.Value.Missing) != 2 || calls != 3 {
		t.Fatalf("first run: status=%s rows=%d failed=%d missing=%d calls=%d", env.Status, len(env.Value.Rows), len(env.Value.Failed), len(env.Value.Missing), calls)
	}
	// 失败的批次下次重取；已留存的批次不再联网。没有失败批次就是完整的一天，缺失的几只是数据事实，不再重取。
	fail = false
	env = Features(resolve.WithBypassMemo(ctx), day)
	if env.Status != "ok" || len(env.Value.Rows) != 247 || len(env.Value.Missing) != 3 || len(env.Value.Failed) != 0 || calls != 4 {
		t.Fatalf("retry: status=%s rows=%d calls=%d", env.Status, len(env.Value.Rows), calls)
	}
	// 原始分时删掉后，特征仍能只用本地读出。
	if n, err := PruneRawBefore(ctx, "2026-12-08"); err != nil || n != 3 {
		t.Fatalf("pruned %d %v", n, err)
	}
	got, ok := FeaturesCached(ctx, day)
	if !ok || got.Status != "ok" || len(got.Value.Rows) != 247 || got.Value.Rows[0].HighMinute != 30 {
		t.Fatalf("cached after prune: ok=%v status=%s rows=%d", ok, got.Status, len(got.Value.Rows))
	}
}

// 覆盖率不是完整的判据：一批里大半只没有分时（如通达信空包），只要没有批次失败，当天就是完整的，不会被反复重取。
func TestFeaturesManyMissingStillComplete(t *testing.T) {
	const day = "2026-12-07"
	clk := testkit.ResolveClock(testkit.At("2026-12-07 16:00"), testkit.Calendar{})
	codes := []string{"sh600000", "sh600001", "sh600002", "sh600003"}
	calls := 0
	fetch := func(_ context.Context, batch []string, _ string) ([]byte, error) {
		calls++
		out := map[string]proto.GetHistoryMinuteTimeDataReply{batch[0]: fadeReply()}
		for _, code := range batch[1:] {
			out[code] = proto.GetHistoryMinuteTimeDataReply{}
		}
		return json.Marshal(out)
	}
	universe := func(context.Context, string) ([]string, error) { return codes, nil }
	defer UseFeatures(NewFeaturesResolver(clk, resolve.NewMemStore(), universe, fetch))()
	for range 2 {
		if env := Features(resolve.WithBypassMemo(t.Context()), day); env.Status != "ok" || len(env.Value.Rows) != 1 || len(env.Value.Missing) != 3 {
			t.Fatalf("status=%s rows=%d missing=%d", env.Status, len(env.Value.Rows), len(env.Value.Missing))
		}
	}
	if calls != 1 {
		t.Fatalf("complete day refetched: %d calls", calls)
	}
}
