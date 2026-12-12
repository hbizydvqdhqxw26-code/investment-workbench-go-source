package capability

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"slices"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

type reviewDay map[string]market.TDXDailyRow

func reviewAmount(b market.TDXDailyRow) any {
	if b.AmountMissing || b.AmountYuan <= 0 {
		return nil
	}
	return b.AmountYuan
}
func reviewVWAP(b market.TDXDailyRow) any {
	if reviewAmount(b) == nil || b.Volume == 0 {
		return nil
	}
	return b.AmountYuan / float64(b.Volume)
}

// No forward fill. A missing session breaks the corresponding lookback.
// 收盘价均线跨价格基准变化（除权）不可比：窗口内出现基准变化时 ma20 置空；
// 涨幅类按当日昨收逐日连乘，不受基准变化影响。
func reviewRolling(history []reviewDay, code string) (r5, ma, vol, amount any) {
	factor, sum, mean, m2 := 1., 0., 0., 0.
	var amounts [20]float64
	validAmount := true
	basisBroken := false
	var later *market.TDXDailyRow
	for n := 1; n <= min(20, len(history)); n++ {
		b, ok := history[len(history)-n][code]
		if !ok {
			break
		}
		if later != nil && math.Abs(b.Close-later.PrevClose) > 0.001 {
			basisBroken = true
		}
		bb := b
		later = &bb
		factor *= b.Close / b.PrevClose
		sum += b.Close
		x := 100 * (b.Close/b.PrevClose - 1)
		delta := x - mean
		mean += delta / float64(n)
		m2 += delta * (x - mean)
		amounts[n-1] = b.AmountYuan
		validAmount = validAmount && reviewAmount(b) != nil
		if n == 5 {
			r5 = 100 * (factor - 1)
		}
		if n == 20 {
			if !basisBroken {
				ma = sum / 20
			}
			vol = math.Sqrt(max(0, m2/19))
			if validAmount {
				slices.Sort(amounts[:])
				amount = (amounts[9] + amounts[10]) / 2
			}
		}
	}
	return
}

func reviewDates(ctx context.Context, end string, n int) ([]string, []string, error) {
	stored, err := sources.TDXStoredDates(ctx, end, n)
	if err != nil {
		return nil, nil, err
	}
	if len(stored) == 0 || stored[0] != end {
		_, _ = sources.TDXDay(ctx, end, true)
		return nil, nil, fmt.Errorf("%s 无定稿日线，未改用其他日期", end)
	}
	// Preserve missing exchange sessions as holes wherever the calendar is known.
	expected, e := resolve.SystemClock().ForContext(ctx).TradingDaysBack(end, n)
	gaps := []string{}
	if e == nil && len(expected) == n && expected[0] == end {
		stored = expected
	} else {
		gaps = append(gaps, "交易日历未完整覆盖，按归档日期排列，无法排除整日缺档")
	}
	slices.Reverse(stored)
	return stored, gaps, nil
}

// readReviewDay 读一日定稿日线：个股进 out，归档里同包的两只指数（上证、深综）另放 indexes。
func readReviewDay(ctx context.Context, date string) (out, indexes reviewDay, err error) {
	rows, err := sources.TDXDay(ctx, date, true)
	if err != nil {
		return nil, nil, err
	}
	out, indexes = make(reviewDay, len(rows)), reviewDay{}
	for _, b := range rows {
		code, kind, ok := contract.ClassifyCode(b.Market + b.Code)
		if ok && kind == contract.KindIndex && b.Close > 0 && b.PrevClose > 0 && (b.Date == "" || b.Date == date) {
			indexes[code] = b
			continue
		}
		if !ok || kind != contract.KindStock || b.Open <= 0 || b.Close <= 0 || b.PrevClose <= 0 || b.Low <= 0 || b.High < b.Low || b.Volume == 0 {
			continue
		}
		if b.Date != "" && b.Date != date {
			return nil, nil, fmt.Errorf("日线日期与归档不符 %s", date)
		}
		if _, dup := out[code]; dup {
			return nil, nil, fmt.Errorf("重复日线 %s %s", date, code)
		}
		out[code] = b
	}
	if len(out) == 0 {
		return nil, nil, fmt.Errorf("%s 无有效日线", date)
	}
	return out, indexes, nil
}

func appendReviewDay(ctx context.Context, db *sql.Conn, date string, seq int, history []reviewDay, indexes reviewDay) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "insert into sessions values(?,?)", date, seq); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "update clock set day=?,seq=?", date, seq); err != nil {
		return err
	}
	stmt, err := tx.PrepareContext(ctx, "insert into quotes values(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for code, b := range indexes {
		if _, err = tx.ExecContext(ctx, "insert into index_quotes values(?,?,?,?,?,?)", seq, code, b.Name, b.PrevClose, b.Close, reviewAmount(b)); err != nil {
			return err
		}
	}
	for code, b := range history[len(history)-1] {
		board := contract.BoardForCode(code)
		if board == "主板" {
			if code[:2] == "sh" {
				board = "沪市主板"
			} else {
				board = "深市主板"
			}
		}
		var high, low, w, amt, changed any
		if len(history) > 1 {
			if p, ok := history[len(history)-2][code]; ok {
				isChanged := math.Abs(p.Close-b.PrevClose) > 0.001
				changed = isChanged
				amt = reviewAmount(p)
				// 基准变化当日，前一日最高、最低、均价与今日价格不在同一基准，置空避免假突破、假失守。
				if !isChanged {
					high, low, w = p.High, p.Low, reviewVWAP(p)
				}
			}
		}
		r5, ma, vol, amount := reviewRolling(history, code)
		if _, err = stmt.ExecContext(ctx, seq, code, b.Name, board, b.PrevClose, b.Open, b.High, b.Low, b.Close, b.Volume, reviewAmount(b), high, low, w, amt, r5, ma, vol, amount, changed); err != nil {
			return err
		}
	}
	return tx.Commit()
}
