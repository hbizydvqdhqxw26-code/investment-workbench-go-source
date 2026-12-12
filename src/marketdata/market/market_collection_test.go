package market

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
)

func useWeekdayTradingCalendar(t *testing.T) {
	t.Helper()
	old := TradingDayLookup
	TradingDayLookup = func(at time.Time) (bool, string, error) {
		weekday := at.In(TradingLocation).Weekday()
		return weekday != time.Saturday && weekday != time.Sunday, "weekday fixture", nil
	}
	ClearCalendarFailure()
	t.Cleanup(func() {
		TradingDayLookup = old
		ClearCalendarFailure()
	})
}

func TestCollectionStartsImmediatelyAndUsesTradingInterval(t *testing.T) {
	useWeekdayTradingCalendar(t)
	service := &Service{}
	at := time.Date(2026, 11, 16, 10, 0, 0, 0, TradingLocation)
	calls := 0
	var delay time.Duration
	service.runCollection(context.Background(), func() time.Time { return at },
		func(_ context.Context, wait time.Duration) error {
			delay = wait
			return context.Canceled
		},
		func(time.Time) marketCollectionAttempt {
			calls++
			return marketCollectionAttempt{success: true}
		})
	if calls != 1 || delay != marketCollectionInterval {
		t.Fatalf("startup calls=%d delay=%s", calls, delay)
	}
	health := service.collection.snapshot()
	if health.Phase != "trading" || health.LastAttemptAt == "" || health.LastSuccessAt == "" || health.NextScheduledAt == "" {
		t.Fatalf("health=%+v", health)
	}
}

func TestCollectionDoesNotPollOverWeekend(t *testing.T) {
	useWeekdayTradingCalendar(t)
	service := &Service{}
	at := time.Date(2026, 11, 15, 12, 0, 0, 0, TradingLocation)
	calls := 0
	var delay time.Duration
	service.runCollection(context.Background(), func() time.Time { return at },
		func(_ context.Context, wait time.Duration) error {
			delay = wait
			return context.Canceled
		},
		func(time.Time) marketCollectionAttempt {
			calls++
			return marketCollectionAttempt{success: true}
		})
	next := at.Add(delay)
	if calls != 1 || next.Format(time.DateTime) != "2026-11-16 09:15:00" {
		t.Fatalf("calls=%d next=%s", calls, next.Format(time.DateTime))
	}
}

func TestCollectionStopsAfterCompletedClose(t *testing.T) {
	useWeekdayTradingCalendar(t)
	service := &Service{}
	at := time.Date(2026, 11, 16, 15, 31, 0, 0, TradingLocation)
	calls := 0
	var delay time.Duration
	service.runCollection(context.Background(), func() time.Time { return at },
		func(_ context.Context, wait time.Duration) error {
			delay = wait
			return context.Canceled
		},
		func(time.Time) marketCollectionAttempt {
			calls++
			return marketCollectionAttempt{success: true, closeComplete: true}
		})
	next := at.Add(delay)
	if calls != 1 || next.Format(time.DateTime) != "2026-11-17 09:15:00" {
		t.Fatalf("calls=%d next=%s", calls, next.Format(time.DateTime))
	}
	if health := service.collection.snapshot(); health.Phase != "close_complete" || !health.CloseComplete {
		t.Fatalf("health=%+v", health)
	}
}

func TestCollectionBoundsIncompleteCloseRetries(t *testing.T) {
	useWeekdayTradingCalendar(t)
	service := &Service{}
	at := time.Date(2026, 11, 16, 15, 31, 0, 0, TradingLocation)
	calls := 0
	service.runCollection(context.Background(), func() time.Time { return at },
		func(_ context.Context, delay time.Duration) error {
			at = at.Add(delay)
			if calls == marketCloseAttemptLimit {
				return context.Canceled
			}
			return nil
		},
		func(time.Time) marketCollectionAttempt {
			calls++
			return marketCollectionAttempt{err: errors.New("incomplete close")}
		})
	if calls != marketCloseAttemptLimit {
		t.Fatalf("close attempts=%d", calls)
	}
	if at.Format(time.DateTime) != "2026-11-17 09:15:00" {
		t.Fatalf("next activation=%s", at.Format(time.DateTime))
	}
	health := service.collection.snapshot()
	if health.Phase != "idle" || health.CloseComplete || health.Error == "" {
		t.Fatalf("health=%+v", health)
	}
}

func TestDesktopCollectionTriggersQuoteDatasetAtClose(t *testing.T) {
	useWeekdayTradingCalendar(t)
	msTestRestore(t)
	tradeDay := time.Date(2026, 11, 20, 0, 0, 0, 0, TradingLocation)
	continuousClose := tradeDay.Add(time.Duration(MinuteAfternoonClose) * time.Minute)
	at := continuousClose.Add(time.Minute)
	universe := msTestUniverse(4000)
	rows := make([]MarketSnapshotRow, len(universe))
	price, change, turn, floatMV := 12.0, 1.0, 1.5, 750e6
	for i, security := range universe {
		rows[i] = MarketSnapshotRow{
			Code: security.market + security.code, Name: security.name,
			Price: &price, ChangePct: &change, Turnover: &turn, FloatMV: &floatMV,
			AsOf: continuousClose.Format(time.DateTime), // 像 SQLite 恢复的行情一样没有进程内的 ts。
		}
	}
	q := MarketQuotes{Rows: rows, Universe: len(universe), AsOf: continuousClose.Format(time.DateTime), Provider: "archive fixture"}
	var sourceCalls atomic.Int32
	marketSourceClient = resty.NewWithClient(&http.Client{Transport: quoteTransport(func(*http.Request) (*http.Response, error) {
		sourceCalls.Add(1)
		return nil, errors.New("收盘采集器不应自己请求数据源")
	})})
	quoteCalls := 0
	service := &Service{quotes: func(context.Context) (MarketQuotes, QuotesState) {
		quoteCalls++
		return q, QuotesState{FetchedAt: at.Format(time.DateTime)}
	}}
	service.runCollection(context.Background(), func() time.Time { return at }, func(_ context.Context, delay time.Duration) error {
		at = at.Add(delay)
		if quoteCalls == 1 {
			if at.Format(time.DateTime) != "2026-11-20 15:31:00" {
				t.Fatalf("15:01 collection scheduled %s instead of the same day's capture", at)
			}
			return nil
		}
		return context.Canceled
	}, service.collectMarketAt)

	health := service.collection.snapshot()
	if quoteCalls != 2 || !health.CloseComplete || health.NextScheduledAt != "2026-11-23 09:15:00" {
		t.Fatalf("close capture must stop once complete: calls=%d health=%+v", quoteCalls, health)
	}
	if calls := sourceCalls.Load(); calls != 0 {
		t.Fatalf("desktop close made %d legacy source requests", calls)
	}
}

func TestCollectionDoesNotCompleteOnPartialQuotes(t *testing.T) {
	useWeekdayTradingCalendar(t)
	at := time.Date(2026, 11, 20, 15, 31, 0, 0, TradingLocation)
	price, change := 12.0, 1.0
	service := &Service{quotes: func(context.Context) (MarketQuotes, QuotesState) {
		return MarketQuotes{
			Rows:     []MarketSnapshotRow{{Price: &price, ChangePct: &change, AsOf: "2026-11-20 15:00:00"}},
			Universe: 1,
			AsOf:     "2026-11-20 15:00:00",
			Warning:  "报价不完整",
		}, QuotesState{FetchedAt: at.Format(time.DateTime)}
	}}
	if result := service.collectMarketAt(at); result.closeComplete || result.err == nil {
		t.Fatalf("partial quotes must still be eligible for another attempt: %+v", result)
	}
}
