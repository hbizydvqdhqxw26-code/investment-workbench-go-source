package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/board"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/lhb"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/quotes"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/models"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/data"
)

const (
	postCloseLhbArchiveCron    = "CRON_TZ=Asia/Shanghai 0 10 18,20 * * 1-5"
	postCloseMinuteArchiveCron = "CRON_TZ=Asia/Shanghai 0 25 15,16 * * 1-5"
	postCloseBoardArchiveCron  = "CRON_TZ=Asia/Shanghai 0 50 16 * * 1-5"

	postCloseStartupCatchupDelay = 90 * time.Second
	postCloseArchiveRunBudget    = 4 * time.Minute
	postCloseLhbSeatConcurrency  = 4
	postCloseMinuteTargetCap     = 200
	postCloseBoardRankPerKind    = 30
	postCloseBoardMaxFetchPerRun = 20
	postCloseBoardFreshDays      = 7
)

type postCloseArchiveDeps struct {
	clock         resolve.Clock
	store         resolve.Store
	fetchLHB      func(context.Context, string) (lhb.DailySnapshot, resolve.Envelope[lhb.DailySnapshot])
	fetchLHBSeat  func(string, string) *models.LhbSeatDetailData
	listWatchlist func() []string
	listTopStocks func(context.Context, string, int) []string
	fetchMinute   func(context.Context, string, string) resolve.Envelope[market.MinuteSeries]
	listBoards    func(context.Context) []string
	fetchBoard    func(context.Context, string) market.BKConstituentsFetch
	minuteCap     int
	boardFetchCap int
	boardFreshDay int
}

type postCloseArchiveReport struct {
	Day       string
	Archived  int
	Skipped   int
	Failed    int
	NotReady  bool
	SkippedBy string
}

var (
	postCloseLhbMu    sync.Mutex
	postCloseMinuteMu sync.Mutex
	postCloseBoardMu  sync.Mutex
)

func (a *App) registerPostCloseReviewArchive(ctx context.Context) {
	a.registerBuiltinTask(cronBuiltinMaintenance, "PostCloseLhbArchive", postCloseLhbArchiveCron, a.archivePostCloseLHB)
	a.registerBuiltinTask(cronBuiltinMaintenance, "PostCloseMinuteArchive", postCloseMinuteArchiveCron, a.archivePostCloseMinutes)
	a.registerBuiltinTask(cronBuiltinMaintenance, "PostCloseBoardConstituentsArchive", postCloseBoardArchiveCron, a.archivePostCloseBoardConstituents)

	// 桌面端盘后重启时延迟补跑一次（盘中未到定稿点自动零请求跳过，已定稿项自动跳过）。
	go func() {
		timer := time.NewTimer(postCloseStartupCatchupDelay)
		defer timer.Stop()
		if ctx == nil {
			<-timer.C
		} else {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
		a.archivePostCloseMinutes()
		a.archivePostCloseLHB()
		a.archivePostCloseBoardConstituents()
	}()
}

func defaultPostCloseArchiveDeps() postCloseArchiveDeps {
	clock := resolve.SystemClock()
	store := sources.Cache().Store
	return postCloseArchiveDeps{
		clock:    clock,
		store:    store,
		fetchLHB: lhb.Daily,
		fetchLHBSeat: func(code, day string) *models.LhbSeatDetailData {
			return data.NewLhbSeatApi().GetLhbSeatDetail(code, day)
		},
		listWatchlist: func() []string {
			list, err := data.NewStockDataApi().GetFollowList(0)
			if err != nil {
				return nil
			}
			out := make([]string, 0, len(list))
			for _, item := range list {
				out = append(out, item.StockCode)
			}
			return out
		},
		listTopStocks: func(ctx context.Context, day string, limit int) []string {
			return topAmountStocksFromLocal(ctx, store, day, limit)
		},
		fetchMinute: minute.Get,
		listBoards: func(ctx context.Context) []string {
			out := make([]string, 0, postCloseBoardRankPerKind*2)
			for _, kind := range []string{"industry", "concept"} {
				res := board.ReadRank(ctx, kind, "main", false, postCloseBoardRankPerKind)
				for _, row := range res.Rows {
					out = append(out, row.Code)
				}
			}
			return out
		},
		fetchBoard:    board.Constituents,
		minuteCap:     postCloseMinuteTargetCap,
		boardFetchCap: postCloseBoardMaxFetchPerRun,
		boardFreshDay: postCloseBoardFreshDays,
	}
}

func (a *App) archivePostCloseLHB() {
	defer PanicHandler()
	if a.ctx == nil || !postCloseLhbMu.TryLock() {
		return
	}
	defer postCloseLhbMu.Unlock()
	ctx, cancel := context.WithTimeout(a.ctx, postCloseArchiveRunBudget)
	defer cancel()
	rep := runPostCloseLHBArchive(ctx, defaultPostCloseArchiveDeps())
	if rep.Archived > 0 || rep.Failed > 0 {
		logger.SugaredLogger.Infof("盘后龙虎榜定稿(%s)：入库=%d 跳过=%d 失败=%d", rep.Day, rep.Archived, rep.Skipped, rep.Failed)
	}
}

func (a *App) archivePostCloseMinutes() {
	defer PanicHandler()
	if a.ctx == nil || !postCloseMinuteMu.TryLock() {
		return
	}
	defer postCloseMinuteMu.Unlock()
	ctx, cancel := context.WithTimeout(a.ctx, postCloseArchiveRunBudget)
	defer cancel()
	rep := runPostCloseMinuteArchive(ctx, defaultPostCloseArchiveDeps())
	if rep.Archived > 0 || rep.Failed > 0 {
		logger.SugaredLogger.Infof("盘后分时定稿(%s)：入库=%d 跳过=%d 失败=%d", rep.Day, rep.Archived, rep.Skipped, rep.Failed)
	}
}

func (a *App) archivePostCloseBoardConstituents() {
	defer PanicHandler()
	if a.ctx == nil || !postCloseBoardMu.TryLock() {
		return
	}
	defer postCloseBoardMu.Unlock()
	ctx, cancel := context.WithTimeout(a.ctx, postCloseArchiveRunBudget)
	defer cancel()
	rep := runPostCloseBoardArchive(ctx, defaultPostCloseArchiveDeps())
	if rep.Archived > 0 || rep.Failed > 0 {
		logger.SugaredLogger.Infof("周频板块成分定稿(%s)：入库=%d 跳过=%d 失败=%d", rep.Day, rep.Archived, rep.Skipped, rep.Failed)
	}
}

func runPostCloseLHBArchive(ctx context.Context, deps postCloseArchiveDeps) postCloseArchiveReport {
	if deps.store == nil || !resolve.Writable(deps.store) {
		return postCloseArchiveReport{NotReady: true, SkippedBy: "store_unwritable"}
	}
	spec := lhb.Spec()
	day := deps.clock.SessionDay(spec.FinalizeAfter)
	settlement, known := deps.clock.SettlementOf(day, spec.FinalizeAfter)
	if day == "" || !known || settlement != resolve.Settled {
		return postCloseArchiveReport{Day: day, NotReady: true, SkippedBy: "not_settled"}
	}
	if rec, ok, err := deps.store.Get(ctx, resolve.Key{Dataset: lhb.DatasetID, Date: day}); err == nil && ok && rec.Finalized && rec.Basis == spec.Basis {
		var existing lhb.DailySnapshot
		if json.Unmarshal(rec.Payload, &existing) == nil && (len(existing.Seats) > 0 || len(existing.Rows) == 0) {
			return postCloseArchiveReport{Day: day, Skipped: 1, SkippedBy: "already_finalized"}
		}
	}
	if deps.fetchLHB == nil {
		return postCloseArchiveReport{Day: day, NotReady: true, SkippedBy: "no_fetcher"}
	}
	snap, env := deps.fetchLHB(ctx, day)
	if len(snap.Rows) == 0 || !snap.CoversAllMarkets() {
		return postCloseArchiveReport{Day: day, Failed: 1}
	}
	if len(snap.Seats) == 0 && deps.fetchLHBSeat != nil {
		codes := make([]string, 0, len(snap.Rows))
		seen := make(map[string]bool, len(snap.Rows))
		for _, row := range snap.Rows {
			code, kind, ok := contract.ClassifyCode(row.Code)
			if !ok || kind != contract.KindStock || seen[code] {
				continue
			}
			seen[code] = true
			codes = append(codes, code)
		}
		seats := make([]*models.LhbSeatDetailData, len(codes))
		sem := make(chan struct{}, postCloseLhbSeatConcurrency)
		var wg sync.WaitGroup
		for i, code := range codes {
			if ctx.Err() != nil {
				break
			}
			wg.Add(1)
			go func(idx int, sym string) {
				defer wg.Done()
				select {
				case sem <- struct{}{}:
					defer func() { <-sem }()
				case <-ctx.Done():
					return
				}
				detail := deps.fetchLHBSeat(sym, day)
				if detail != nil && (len(detail.BuySeats) > 0 || len(detail.SellSeats) > 0) {
					detail.StockCode = sym
					if detail.TradeDate == "" {
						detail.TradeDate = day
					}
					seats[idx] = detail
				}
			}(i, code)
		}
		wg.Wait()
		for _, s := range seats {
			if s != nil {
				snap.Seats = append(snap.Seats, *s)
			}
		}
	}
	meta := resolve.Meta{
		Provider:  firstNonEmptyArchiveText(env.Provider, snap.Provider, lhb.SourceEastmoney),
		AsOf:      firstNonEmptyArchiveText(env.AsOf, sessionCloseAsOf(day)),
		FetchedAt: firstNonEmptyArchiveText(env.FetchedAt, deps.clock.Now().In(market.TradingLocation).Format(contract.AsOfDateTimeLayout)),
		Issues:    env.Issues,
	}
	if err := lhb.Finalize(resolve.WithForceRefresh(ctx), deps.clock, deps.store, snap, meta); err != nil {
		return postCloseArchiveReport{Day: day, Failed: 1}
	}
	return postCloseArchiveReport{Day: day, Archived: 1}
}

func runPostCloseMinuteArchive(ctx context.Context, deps postCloseArchiveDeps) postCloseArchiveReport {
	if deps.store == nil || !resolve.Writable(deps.store) {
		return postCloseArchiveReport{NotReady: true, SkippedBy: "store_unwritable"}
	}
	spec := minute.Spec(deps.clock)
	day := minute.SessionDay(deps.clock)
	settlement, known := deps.clock.SettlementOf(day, spec.FinalizeAfter)
	if day == "" || !known || settlement != resolve.Settled {
		return postCloseArchiveReport{Day: day, NotReady: true, SkippedBy: "not_settled"}
	}
	capLimit := deps.minuteCap
	if capLimit <= 0 {
		capLimit = postCloseMinuteTargetCap
	}
	targets := buildMinuteArchiveTargets(ctx, deps, day, capLimit)
	rep := postCloseArchiveReport{Day: day}
	if len(targets) == 0 || deps.fetchMinute == nil {
		return rep
	}
	for _, code := range targets {
		if ctx.Err() != nil {
			break
		}
		key := resolve.Key{Dataset: minute.DatasetID, Subject: code, Date: day}
		if rec, ok, err := deps.store.Get(ctx, key); err == nil && ok && rec.Finalized && rec.Basis == spec.Basis {
			rep.Skipped++
			continue
		}
		env := deps.fetchMinute(ctx, code, day)
		if !env.HasValue() {
			rep.Failed++
			continue
		}
		if rec, ok, err := deps.store.Get(ctx, key); err == nil && ok && rec.Finalized && rec.Basis == spec.Basis {
			rep.Archived++
			continue
		}
		meta := resolve.Meta{
			Provider:  firstNonEmptyArchiveText(env.Provider, minute.SourceTencent),
			AsOf:      firstNonEmptyArchiveText(env.AsOf, sessionCloseAsOf(day)),
			FetchedAt: firstNonEmptyArchiveText(env.FetchedAt, deps.clock.Now().In(market.TradingLocation).Format(contract.AsOfDateTimeLayout)),
			Issues:    env.Issues,
		}
		if err := minute.Finalize(ctx, deps.clock, deps.store, env.Value, meta); err != nil {
			rep.Failed++
			continue
		}
		rep.Archived++
	}
	return rep
}

func runPostCloseBoardArchive(ctx context.Context, deps postCloseArchiveDeps) postCloseArchiveReport {
	if deps.store == nil || !resolve.Writable(deps.store) {
		return postCloseArchiveReport{NotReady: true, SkippedBy: "store_unwritable"}
	}
	day := deps.clock.SessionDay(board.ConstituentsFinalizeAfter)
	settlement, known := deps.clock.SettlementOf(day, board.ConstituentsFinalizeAfter)
	if day == "" || !known || settlement != resolve.Settled {
		return postCloseArchiveReport{Day: day, NotReady: true, SkippedBy: "not_settled"}
	}
	rep := postCloseArchiveReport{Day: day}
	if deps.listBoards == nil || deps.fetchBoard == nil {
		return rep
	}
	freshDays := deps.boardFreshDay
	if freshDays <= 0 {
		freshDays = postCloseBoardFreshDays
	}
	maxFetch := deps.boardFetchCap
	if maxFetch <= 0 {
		maxFetch = postCloseBoardMaxFetchPerRun
	}
	todayAt, err := time.ParseInLocation(time.DateOnly, day, market.TradingLocation)
	if err != nil {
		return postCloseArchiveReport{Day: day, NotReady: true, SkippedBy: "invalid_day"}
	}
	seen := map[string]bool{}
	fetched := 0
	for _, raw := range deps.listBoards(ctx) {
		if ctx.Err() != nil || fetched >= maxFetch {
			break
		}
		code, ok := contract.NormalizeBoardCode(raw)
		if !ok || seen[code] {
			continue
		}
		seen[code] = true
		if rec, hit, err := deps.store.LatestFinalized(ctx, resolve.Key{
			Dataset: board.ConstituentsDatasetID, Subject: code, Date: day,
		}, board.ConstituentsBasis); err == nil && hit {
			if storedAt, parseErr := time.ParseInLocation(time.DateOnly, rec.Key.Date, market.TradingLocation); parseErr == nil {
				if int(todayAt.Sub(storedAt)/(24*time.Hour)) < freshDays {
					rep.Skipped++
					continue
				}
			}
		}
		fetched++
		res := deps.fetchBoard(ctx, code)
		if res.State != contract.StatusOK || len(res.Rows) == 0 {
			rep.Failed++
			continue
		}
		key := resolve.Key{Dataset: board.ConstituentsDatasetID, Subject: code, Date: day}
		if rec, ok, err := deps.store.Get(ctx, key); err == nil && ok && rec.Finalized && rec.Basis == board.ConstituentsBasis {
			rep.Archived++
			continue
		}
		if res.AsOf == "" {
			res.AsOf = sessionCloseAsOf(day)
		}
		meta := resolve.Meta{
			Provider:  firstNonEmptyArchiveText(res.Provider, "eastmoney-bk-constituents"),
			AsOf:      res.AsOf,
			FetchedAt: firstNonEmptyArchiveText(res.FetchedAt, deps.clock.Now().In(market.TradingLocation).Format(contract.AsOfDateTimeLayout)),
		}
		if err := board.Finalize(ctx, deps.clock, deps.store, res, meta); err != nil {
			rep.Failed++
			continue
		}
		rep.Archived++
	}
	return rep
}

func buildMinuteArchiveTargets(ctx context.Context, deps postCloseArchiveDeps, day string, limit int) []string {
	out := make([]string, 0, limit)
	seen := make(map[string]bool, limit)
	add := func(raw string) {
		if len(out) >= limit {
			return
		}
		code, kind, ok := contract.ClassifyCode(raw)
		if !ok || kind != contract.KindStock || seen[code] {
			return
		}
		seen[code] = true
		out = append(out, code)
	}
	if deps.listWatchlist != nil {
		watch := append([]string(nil), deps.listWatchlist()...)
		sort.Strings(watch)
		for _, code := range watch {
			add(code)
		}
	}
	if len(out) < limit && deps.listTopStocks != nil {
		for _, code := range deps.listTopStocks(ctx, day, limit) {
			add(code)
		}
	}
	return out
}

func topAmountStocksFromLocal(ctx context.Context, store resolve.Store, day string, limit int) []string {
	type ranked struct {
		code   string
		amount float64
	}
	var items []ranked
	if store != nil {
		rows, err := sources.ReadTDXDay(resolve.WithOffline(ctx), resolve.RawCache{Store: store}, day, true)
		if err == nil && len(rows) > 0 {
			items = make([]ranked, 0, len(rows))
			for _, row := range rows {
				code, kind, ok := contract.ClassifyCode(row.Market + row.Code)
				if !ok || kind != contract.KindStock {
					continue
				}
				amt := row.TradeAmount()
				if amt == nil || *amt <= 0 {
					continue
				}
				items = append(items, ranked{code: code, amount: *amt})
			}
		}
	}
	if len(items) == 0 {
		if q, _, ok := quotes.SettledOn(resolve.WithOffline(ctx), day); ok && len(q.Rows) > 0 {
			items = make([]ranked, 0, len(q.Rows))
			for _, row := range q.Rows {
				code, kind, ok := contract.ClassifyCode(row.Code)
				if !ok || kind != contract.KindStock || row.Amount == nil || *row.Amount <= 0 {
					continue
				}
				items = append(items, ranked{code: code, amount: *row.Amount})
			}
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].amount != items[j].amount {
			return items[i].amount > items[j].amount
		}
		return items[i].code < items[j].code
	})
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.code
	}
	return out
}

func sessionCloseAsOf(day string) string {
	closeMin := market.TradingSessionBounds().Close
	return fmt.Sprintf("%s %02d:%02d:00", day, closeMin/60, closeMin%60)
}

func firstNonEmptyArchiveText(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
