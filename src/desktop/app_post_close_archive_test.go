package main

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve/testkit"

	"github.com/robfig/cron/v3"
)

func TestPostCloseArchiveCronsRunInShanghaiFromEST(t *testing.T) {
	est := time.FixedZone("EST", -5*60*60)
	// Shanghai 2026-12-01 10:00 (Tuesday) == EST 2026-11-30 21:00
	now := time.Date(2026, 11, 30, 21, 0, 0, 0, est)
	c := cron.New(cron.WithSeconds(), cron.WithLocation(est))
	for _, tc := range []struct {
		expr         string
		hour, minute int
	}{
		{postCloseMinuteArchiveCron, 15, 25},
		{postCloseBoardArchiveCron, 16, 50},
		{postCloseLhbArchiveCron, 18, 10},
	} {
		id, err := c.AddFunc(tc.expr, func() {})
		if err != nil {
			t.Fatalf("%s invalid cron: %v", tc.expr, err)
		}
		want := time.Date(2026, 12, 1, tc.hour, tc.minute, 0, 0, market.TradingLocation)
		if got := c.Entry(id).Schedule.Next(now); !got.Equal(want) {
			t.Errorf("%s next = %s, want %s", tc.expr, got, want)
		}
	}
}

func TestRunPostCloseLHBArchiveEnrichesSeatsAndIsIdempotent(t *testing.T) {
	day := "2026-12-01"
	store := resolve.NewMemStore()

	// Intraday (before 17:00 LHB settle) must do zero work.
	intradayClock := testkit.ResolveClock(testkit.At(day+" 14:30"), testkit.Calendar{})
	lhbCalls := 0
	rep := runPostCloseLHBArchive(t.Context(), postCloseArchiveDeps{
		clock: intradayClock,
		store: store,
		fetchLHB: func(context.Context, string) (lhb.DailySnapshot, resolve.Envelope[lhb.DailySnapshot]) {
			lhbCalls++
			return lhb.DailySnapshot{}, resolve.Envelope[lhb.DailySnapshot]{}
		},
	})
	if !rep.NotReady || lhbCalls != 0 {
		t.Fatalf("intraday LHB archive should not run: rep=%+v calls=%d", rep, lhbCalls)
	}

	// Post-close (18:10) fetches daily list, enriches seats, and finalizes.
	postClock := testkit.ResolveClock(testkit.At(day+" 18:10"), testkit.Calendar{})
	seatCalls := 0
	deps := postCloseArchiveDeps{
		clock: postClock,
		store: store,
		fetchLHB: func(_ context.Context, d string) (lhb.DailySnapshot, resolve.Envelope[lhb.DailySnapshot]) {
			lhbCalls++
			snap := lhb.DailySnapshot{
				Date:           d,
				Provider:       lhb.SourceEastmoney,
				CoveredMarkets: []string{"sh", "sz", "bj"},
				Rows: []lhb.Row{
					{Code: "sh688820", Name: "示例股", TradeDate: d},
				},
			}
			return snap, resolve.Envelope[lhb.DailySnapshot]{
				Value:     snap,
				Status:    contract.StatusOK,
				Provider:  lhb.SourceEastmoney,
				AsOf:      d + " 15:00:00",
				FetchedAt: d + " 18:10:01",
			}
		},
		fetchLHBSeat: func(code, d string) *models.LhbSeatDetailData {
			seatCalls++
			return &models.LhbSeatDetailData{
				StockCode: code,
				TradeDate: d,
				BuySeats:  []models.LhbSeatItem{{OperateDeptName: "机构专用", SeatType: "机构", Buy: 5e7}},
			}
		},
	}
	rep = runPostCloseLHBArchive(t.Context(), deps)
	if rep.Archived != 1 || rep.Failed != 0 || lhbCalls != 1 || seatCalls != 1 {
		t.Fatalf("post-close LHB archive unexpected: rep=%+v lhbCalls=%d seatCalls=%d", rep, lhbCalls, seatCalls)
	}

	rec, ok, err := store.Get(t.Context(), resolve.Key{Dataset: lhb.DatasetID, Date: day})
	if err != nil || !ok || !rec.Finalized {
		t.Fatalf("expected finalized LHB record, got ok=%v finalized=%v err=%v", ok, rec.Finalized, err)
	}
	var saved lhb.DailySnapshot
	if err := json.Unmarshal(rec.Payload, &saved); err != nil {
		t.Fatalf("unmarshal saved LHB: %v", err)
	}
	if len(saved.Seats) != 1 || saved.Seats[0].StockCode != "sh688820" {
		t.Fatalf("expected enriched seats in finalized snapshot, got %+v", saved.Seats)
	}

	// Second run on the same day must skip with zero fetches.
	rep2 := runPostCloseLHBArchive(t.Context(), deps)
	if rep2.Skipped != 1 || rep2.Archived != 0 || lhbCalls != 1 || seatCalls != 1 {
		t.Fatalf("second LHB archive run should skip: rep=%+v lhbCalls=%d seatCalls=%d", rep2, lhbCalls, seatCalls)
	}
}

func makeCompleteMinuteSeries(code, day string) market.MinuteSeries {
	rows := make([]market.MinuteRow, 0, 242)
	addRange := func(startH, startM, endH, endM int) {
		for m := startH*60 + startM; m <= endH*60+endM; m++ {
			vol, amt := 100.0, 105000.0
			rows = append(rows, market.MinuteRow{
				Date:   day,
				Time:   fmt.Sprintf("%02d:%02d", m/60, m%60),
				Price:  10.5,
				Volume: &vol,
				Amount: &amt,
			})
		}
	}
	addRange(9, 30, 11, 30)
	addRange(13, 0, 15, 0)
	return market.MinuteSeries{Code: code, PreClose: 10.0, Rows: rows}
}

func TestRunPostCloseMinuteArchiveMergesWatchlistAndTopAndSkipsStored(t *testing.T) {
	day := "2026-12-01"
	store := resolve.NewMemStore()
	clock := testkit.ResolveClock(testkit.At(day+" 15:25"), testkit.Calendar{})

	// Pre-store one stock as already finalized.
	preSeries := makeCompleteMinuteSeries("sh600519", day)
	if err := minute.Finalize(t.Context(), clock, store, preSeries, resolve.Meta{
		Provider: minute.SourceTencent, AsOf: day + " 15:00:00", FetchedAt: day + " 15:20:00",
	}); err != nil {
		t.Fatalf("seed finalized minute: %v", err)
	}

	var fetched []string
	rep := runPostCloseMinuteArchive(t.Context(), postCloseArchiveDeps{
		clock:         clock,
		store:         store,
		listWatchlist: func() []string { return []string{"600519", "sz000001", "sh000001"} }, // index sh000001 ignored
		listTopStocks: func(context.Context, string, int) []string { return []string{"sz000001", "sz300750", "sh688820"} },
		minuteCap:     3, // should keep sh600519 (watch), sz000001 (watch), sz300750 (top), excluding sh688820
		fetchMinute: func(_ context.Context, code, d string) resolve.Envelope[market.MinuteSeries] {
			fetched = append(fetched, code)
			s := makeCompleteMinuteSeries(code, d)
			return resolve.Envelope[market.MinuteSeries]{
				Value:     s,
				Status:    contract.StatusOK,
				Provider:  minute.SourceTencent,
				AsOf:      d + " 15:00:00",
				FetchedAt: d + " 15:25:01",
			}
		},
	})
	if rep.Skipped != 1 || rep.Archived != 2 || rep.Failed != 0 {
		t.Fatalf("unexpected minute archive report: %+v fetched=%v", rep, fetched)
	}
	if len(fetched) != 2 || fetched[0] != "sz000001" || fetched[1] != "sz300750" {
		t.Fatalf("expected fetched [sz000001 sz300750], got %v", fetched)
	}
	for _, code := range []string{"sz000001", "sz300750"} {
		if rec, ok, _ := store.Get(t.Context(), resolve.Key{Dataset: minute.DatasetID, Subject: code, Date: day}); !ok || !rec.Finalized {
			t.Fatalf("expected %s minute.day finalized in store", code)
		}
	}
}

func TestRunPostCloseBoardArchiveRespectsWeeklyFreshnessAndCap(t *testing.T) {
	day := "2026-12-01"
	store := resolve.NewMemStore()
	clock := testkit.ResolveClock(testkit.At(day+" 16:50"), testkit.Calendar{})

	// BK0475 finalized 4 calendar days ago (Friday 2026-11-27) -> fresh (< 7 days), must skip.
	freshClock := testkit.ResolveClock(testkit.At("2026-11-27 16:50"), testkit.Calendar{})
	if err := board.Finalize(t.Context(), freshClock, store, market.BKConstituentsFetch{
		Code: "BK0475", State: contract.StatusOK, Provider: "eastmoney-bk-constituents",
		AsOf: "2026-11-27 15:00:00", OldestAsOf: "2026-11-27 15:00:00", FetchedAt: "2026-11-27 16:50:00",
		Rows: []market.BKConstituentStock{{Code: "600519", Name: "贵州茅台"}},
	}, resolve.Meta{Provider: "eastmoney-bk-constituents", AsOf: "2026-11-27 15:00:00", FetchedAt: "2026-11-27 16:50:00"}); err != nil {
		t.Fatalf("seed fresh board: %v", err)
	}
	// BK0995 finalized 11 calendar days ago (Friday 2026-11-20) -> stale (>= 7 days), must refresh.
	staleClock := testkit.ResolveClock(testkit.At("2026-11-20 16:50"), testkit.Calendar{})
	if err := board.Finalize(t.Context(), staleClock, store, market.BKConstituentsFetch{
		Code: "BK0995", State: contract.StatusOK, Provider: "eastmoney-bk-constituents",
		AsOf: "2026-11-20 15:00:00", OldestAsOf: "2026-11-20 15:00:00", FetchedAt: "2026-11-20 16:50:00",
		Rows: []market.BKConstituentStock{{Code: "000001", Name: "平安银行"}},
	}, resolve.Meta{Provider: "eastmoney-bk-constituents", AsOf: "2026-11-20 15:00:00", FetchedAt: "2026-11-20 16:50:00"}); err != nil {
		t.Fatalf("seed stale board: %v", err)
	}

	var fetched []string
	rep := runPostCloseBoardArchive(t.Context(), postCloseArchiveDeps{
		clock:         clock,
		store:         store,
		listBoards:    func(context.Context) []string { return []string{"BK0475", "BK0995", "BK1000", "BK1001"} },
		boardFreshDay: 7,
		boardFetchCap: 2,
		fetchBoard: func(_ context.Context, code string) market.BKConstituentsFetch {
			fetched = append(fetched, code)
			return market.BKConstituentsFetch{
				Code:       code,
				State:      contract.StatusOK,
				Provider:   "eastmoney-bk-constituents",
				AsOf:       day + " 15:00:00",
				OldestAsOf: day + " 15:00:00",
				FetchedAt:  day + " 16:50:01",
				Rows:       []market.BKConstituentStock{{Code: "000001", Name: "平安银行"}},
			}
		},
	})
	if rep.Skipped != 1 || rep.Archived != 2 || rep.Failed != 0 {
		t.Fatalf("unexpected board archive report: %+v fetched=%v", rep, fetched)
	}
	if len(fetched) != 2 || fetched[0] != "BK0995" || fetched[1] != "BK1000" {
		t.Fatalf("expected fetched [BK0995 BK1000], got %v", fetched)
	}
	if rec, ok, _ := store.Get(t.Context(), resolve.Key{Dataset: board.ConstituentsDatasetID, Subject: "BK0995", Date: day}); !ok || !rec.Finalized {
		t.Fatalf("expected BK0995 finalized in store")
	}
}
