package data

import (
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

type TradingPhase = market.TradingPhase
type TradingDayVerdict = market.TradingDayVerdict
type HolidayDayInfo = market.HolidayDayInfo

const (
	PhaseClosed          = market.PhaseClosed
	PhasePreOpen         = market.PhasePreOpen
	PhaseContinuous      = market.PhaseContinuous
	minutePreOpenStart   = market.MinutePreOpenStart
	minuteContinuousOpen = market.MinuteContinuousOpen
	minuteAfternoonClose = market.MinuteAfternoonClose
)

var TradingLocation = market.TradingLocation

func IsTradingDay(t time.Time) bool                                 { return market.IsTradingDay(t) }
func TradingPhaseAt(t time.Time) TradingPhase                       { return market.TradingPhaseAt(t) }
func InTradingWindow(t time.Time) bool                              { return market.InTradingWindow(t) }
func SessionDate(t time.Time) (time.Time, TradingDayVerdict, error) { return market.SessionDate(t) }
func NextTradingDayAfter(t time.Time, days int) (time.Time, error) {
	return market.NextTradingDayAfter(t, days)
}
