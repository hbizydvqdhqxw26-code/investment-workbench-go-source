package market

import (
	"context"
	"fmt"
	"sync"
	"time"
)

const (
	marketCollectionInterval = 15 * time.Second
	marketCloseRetryInterval = 5 * time.Minute
	marketCloseAttemptLimit  = 4
)

type MarketCollectionHealth struct {
	Phase           string `json:"phase"`
	LastAttemptAt   string `json:"last_attempt_at,omitempty"`
	LastSuccessAt   string `json:"last_success_at,omitempty"`
	NextScheduledAt string `json:"next_scheduled_at,omitempty"`
	Error           string `json:"error,omitempty"`
	CloseComplete   bool   `json:"close_complete"`
}

type marketCollectionState struct {
	mu     sync.RWMutex
	health MarketCollectionHealth
}

func (s *marketCollectionState) begin(at time.Time) {
	s.mu.Lock()
	s.health.Phase = "refreshing"
	s.health.LastAttemptAt = formatMarketSnapshotStoredTime(at)
	s.health.NextScheduledAt = ""
	s.mu.Unlock()
}

func (s *marketCollectionState) finish(at, next time.Time, phase string, success bool, closeComplete bool, err error) {
	s.mu.Lock()
	s.health.Phase = phase
	s.health.NextScheduledAt = formatMarketSnapshotStoredTime(next)
	s.health.Error = ""
	if err != nil {
		s.health.Error = err.Error()
	}
	if success {
		s.health.LastSuccessAt = formatMarketSnapshotStoredTime(at)
	}
	s.health.CloseComplete = closeComplete
	s.mu.Unlock()
}

func (s *marketCollectionState) snapshot() MarketCollectionHealth {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.health
}

type marketCollectionAttempt struct {
	closeComplete bool
	success       bool
	err           error
}

// RunDesktopCollection 定时读一次全市场行情（盘中保持新鲜、收盘后由数据集定稿存库）。
// quotes 是全市场行情数据集的读取函数（datasets/quotes.Get）。
func RunDesktopCollection(ctx context.Context, quotes func(context.Context) (MarketQuotes, QuotesState)) {
	if quotes == nil {
		return
	}
	service := &Service{quotes: quotes}
	service.RunCollection(ctx)
}

func (s *Service) collectMarketAt(now time.Time) marketCollectionAttempt {
	q, st := s.quotes(context.Background())
	result := marketCollectionAttempt{
		success: st.Error == "" && q.IndexError == "" && len(q.Rows) > 0,
		err:     joinMarketProblemsError(st.Error, q.Warning, q.IndexError),
	}

	date := now.In(TradingLocation).Format(time.DateOnly)
	verdict := TradingDayAt(now)
	if !verdict.IsTrading || !InBreadthCloseCaptureWindow(now) {
		return result
	}
	if !result.success || st.Stale || q.Warning != "" {
		return result
	}
	closeRow, err := marketBreadthCloseFrom(now, q, st)
	if err != nil {
		result.err = joinMarketProblemsError(result.err, err)
		return result
	}
	result.closeComplete = closeRow.Date == date && closeRow.Phase == "close" && closeRow.Sample > 0 &&
		closeRow.Universe > 0 && closeRow.Quoted*100 >= closeRow.Universe*95
	if !result.closeComplete {
		result.err = joinMarketProblemsError(result.err, fmt.Errorf(
			"%s 收盘快照尚未完成：phase=%s sample=%d quoted=%d/%d %s",
			date, closeRow.Phase, closeRow.Sample, closeRow.Quoted, closeRow.Universe, closeRow.Note))
	}
	return result
}

func joinMarketProblemsError(problems ...any) error {
	parts := make([]string, 0, len(problems))
	for _, problem := range problems {
		switch value := problem.(type) {
		case string:
			if value != "" {
				parts = append(parts, value)
			}
		case error:
			if value != nil {
				parts = append(parts, value.Error())
			}
		case nil:
		default:
			parts = append(parts, fmt.Sprint(value))
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return fmt.Errorf("%s", joinMarketProblems(parts...))
}

func (s *Service) runCollection(
	ctx context.Context,
	now func() time.Time,
	wait func(context.Context, time.Duration) error,
	attempt func(time.Time) marketCollectionAttempt,
) {
	closeDate := ""
	closeAttempts := 0
	closeComplete := false
	for {
		at := now().In(TradingLocation)
		date := at.Format(time.DateOnly)
		if date != closeDate {
			closeDate = date
			closeAttempts = 0
			closeComplete = false
		}
		verdict := TradingDayAt(at)
		closeWindow := verdict.IsTrading && InBreadthCloseCaptureWindow(at)
		if closeWindow && !closeComplete {
			closeAttempts++
		}
		s.collection.begin(at)
		result := attempt(at)
		closeComplete = closeComplete || (closeWindow && result.closeComplete)

		phase := "idle"
		var next time.Time
		switch {
		case closeComplete:
			phase = "close_complete"
			next = nextMarketActivation(at)
		case closeWindow && closeAttempts < marketCloseAttemptLimit:
			phase = "close_pending"
			next = at.Add(marketCloseRetryInterval)
		case closeWindow:
			phase = "idle"
			next = nextMarketActivation(at)
		case TradingPhaseAt(at) != PhaseClosed:
			phase = "trading"
			next = at.Add(marketCollectionInterval)
			if !result.success {
				phase = "backoff"
			}
		default:
			next = nextMarketActivation(at)
		}
		finishedAt := now().In(TradingLocation)
		s.collection.finish(finishedAt, next, phase, result.success, closeComplete, result.err)
		if err := wait(ctx, next.Sub(finishedAt)); err != nil {
			return
		}
	}
}

func nextMarketActivation(at time.Time) time.Time {
	local := at.In(TradingLocation)
	minute := local.Hour()*60 + local.Minute()
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, TradingLocation)
	verdict := TradingDayAt(local)
	if verdict.IsTrading {
		switch {
		case minute < MinutePreOpenStart:
			return day.Add(time.Duration(MinutePreOpenStart) * time.Minute)
		case minute > minuteMorningClose && minute < minuteAfternoonOpen:
			return day.Add(time.Duration(minuteAfternoonOpen) * time.Minute)
		case TradingPhaseAt(local) != PhaseClosed:
			return local.Add(marketCollectionInterval)
		case minute < marketQuotesCloseMinute:
			return day.Add(time.Duration(marketQuotesCloseMinute) * time.Minute)
		}
	}
	for offset := 1; offset <= prevTradingDayLookback; offset++ {
		candidate := day.AddDate(0, 0, offset)
		if TradingDayAt(candidate).IsTrading {
			return candidate.Add(time.Duration(MinutePreOpenStart) * time.Minute)
		}
	}
	return day.AddDate(0, 0, 1).Add(time.Duration(MinutePreOpenStart) * time.Minute)
}

// formatMarketSnapshotStoredTime 采集健康状态里的时刻（上海时区，秒）。
func formatMarketSnapshotStoredTime(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.In(TradingLocation).Format(time.DateTime)
}
