package capability

import (
	"testing"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

func TestCurrentTimeAt(t *testing.T) {
	old := market.TradingDayLookup
	t.Cleanup(func() { market.TradingDayLookup = old; market.ClearCalendarFailure() })
	market.ClearCalendarFailure()
	market.TradingDayLookup = func(at time.Time) (bool, string, error) {
		return at.Weekday() != time.Saturday && at.Weekday() != time.Sunday, "", nil
	}
	for _, tc := range []struct {
		instant, zone string
		want          currentTimeState
		asOf          string
	}{
		{"2026-11-13T20:10:00Z", "America/New_York", currentTimeState{"America/New_York", "2026-11-13T15:10:00-05:00", "2026-11-13T20:10:00Z", "Friday", false, market.TradingContext{}}, "2026-11-14 04:10:00"},
		{"2026-11-13T20:10:00Z", "", currentTimeState{"Asia/Shanghai", "2026-11-14T04:10:00+08:00", "2026-11-13T20:10:00Z", "Saturday", false, market.TradingContext{}}, "2026-11-14 04:10:00"},
		{"2026-07-15T17:10:00Z", "America/New_York", currentTimeState{"America/New_York", "2026-07-15T13:10:00-04:00", "2026-07-15T17:10:00Z", "Wednesday", true, market.TradingContext{}}, "2026-07-16 01:10:00"},
	} {
		t.Run(tc.instant+"/"+tc.zone, func(t *testing.T) {
			instant, err := time.Parse(time.RFC3339, tc.instant)
			if err != nil {
				t.Fatal(err)
			}
			packet, err := currentTimeAt(t.Context(), CurrentTimeInput{Timezone: tc.zone}, instant)
			if err != nil {
				t.Fatal(err)
			}
			got := packet.Data.CurrentState.(currentTimeState)
			anchors := got.TradingContext
			if !anchors.CalendarKnown || anchors.ShanghaiDate != tc.asOf[:10] ||
				anchors.SessionDate == nil || anchors.PrevTradingDay == nil ||
				anchors.TradingPhase == nil || *anchors.TradingPhase != market.PhaseClosed {
				t.Fatalf("trading context = %+v", anchors)
			}
			if anchors.ShanghaiDate == "2026-11-14" && (*anchors.IsTradingDay || *anchors.SessionDate != "2026-11-13" || *anchors.PrevTradingDay != "2026-11-12") {
				t.Fatalf("weekend anchors are incorrect: %+v", anchors)
			}
			got.TradingContext = market.TradingContext{}
			if got != tc.want {
				t.Errorf("state = %+v, want %+v", got, tc.want)
			}
			if packet.AsOf == nil || *packet.AsOf != tc.asOf || packet.FetchedAt == nil || *packet.FetchedAt != tc.asOf {
				t.Error("packet timestamps do not represent the instant in Asia/Shanghai")
			}
			if _, err := packet.JSON(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCurrentTimeRejectsUnknownTimezone(t *testing.T) {
	for _, zone := range []string{"America/Not_A_Zone", "Local"} {
		if _, err := CurrentTime(CurrentTimeInput{Timezone: zone}); err == nil {
			t.Errorf("invalid IANA zone %q accepted", zone)
		}
	}
}

func TestCurrentTimeOfflineDoesNotUseOnlineCalendar(t *testing.T) {
	old := market.TradingDayLookup
	t.Cleanup(func() { market.TradingDayLookup = old })
	market.TradingDayLookup = func(time.Time) (bool, string, error) {
		t.Fatal("offline get_current_time queried the online calendar")
		return false, "", nil
	}
	at := time.Date(2026, time.December, 5, 9, 30, 0, 0, market.TradingLocation)
	p, err := currentTimeAt(resolve.WithOffline(t.Context()), CurrentTimeInput{}, at)
	if err != nil || p.Status != "ok" {
		t.Fatalf("offline time packet: %+v, %v", p, err)
	}
	day := p.Data.CurrentState.(currentTimeState).TradingContext.IsTradingDay
	if day == nil || *day {
		t.Fatalf("known modern Saturday should be closed, got %v", day)
	}
}
