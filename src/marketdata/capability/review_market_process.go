package capability

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"math"
	"slices"
	"strings"
)

// Keep the whole group, including contrary observations. The benchmark
// includes the stock itself. Equal lows and actual breaches stay separate.
const reviewRelative = `with x as (
 select *,100*(c/prev-1) ret,100*(l/level-1) low_vs_level_pct,
 100*(c/vwap-1) vwap_gap from track
), g as (
 select date,cohort,count(ret) quoted,median(ret) group_median_pct,count(distance_pct) comparable,
 sum(c>=level) held_or_above,sum(l<level) pierced from x group by date,cohort
), ranked as (
 select x.*,g.quoted,g.group_median_pct,g.comparable,g.held_or_above,g.pierced,
 case when ret is not null then rank() over(partition by x.date,x.cohort order by ret desc) end day_rank,
 case when distance_pct is not null then rank() over(partition by x.date,x.cohort order by distance_pct desc) end position_rank,
 sum(case when x.date>anchor and abs(l-level)<1e-8 then 1 else 0 end) over w touches,
 sum(case when x.date>anchor and l<level-1e-8 then 1 else 0 end) over w breaches
 from x join g on g.date=x.date and g.cohort is x.cohort window w as (partition by x.code,x.cohort order by x.date)
)
select date,code,name,board,cohort,level,l,c,transition,low_vs_level_pct,distance_pct,touches,breaches,
 ret,group_median_pct,ret-group_median_pct gap_pp,day_rank,lag(day_rank) over w prior_rank,
 position_rank,quoted,comparable,held_or_above,pierced,vwap_gap,yuan,
 100*(yuan/lag(yuan) over w-1) amount_change
 from ranked window w as (partition by code,cohort order by date)
 order by date desc,cohort,day_rank is null,day_rank,code`

// Close-to-close excursions from a running closing high. A missing session or
// a changed price basis ends the segment. The next segment starts from scratch.
const reviewReactions = `with spans as (
 select *,sum(case when c is null or base_changed then 1 else 0 end) over(partition by code,cohort order by date) segment
 from track
), highs as (
 select *,max(c) over(partition by code,cohort,segment order by date) peak
 from spans where c is not null
), marked as (
 select *,max(case when c=peak then date end) over w peak_day,
 lead(date) over w next_day,lead(c) over w next_c,lead(yuan) over w next_yuan,
 lead(c,2) over w after_c
 from highs window w as (partition by code,cohort,segment order by date)
), declines as (
 select *,row_number() over(partition by code,cohort,segment,peak_day order by c,date) worst
 from marked where c<peak
), episodes as (
select code,cohort,peak_day,peak,min(date) first_below,max(case when worst=1 then date end) trough,
 round(100*(min(c)/peak-1),6) drawdown_pct,round(100*(min(l)/peak-1),6) low_pct,
 count(*) below_days,max(case when next_c>=peak then next_day end) recovery,
 case when max(next_c>=peak)=1 then count(*)+1 end recovery_days,
 case when count(yuan)=count(*) then sum(yuan) end below_yuan,
 max(case when next_c>=peak then next_yuan end) recovery_yuan,
 max(case when next_c>=peak then 100*(after_c/next_c-1) end) next_session_pct,
 case when max(next_c>=peak)=1 then 'recovered' when max(t)=0 then 'open' else 'interrupted' end status
 from declines group by code,cohort,segment,peak_day,peak
), breadth as (select date,cohort,count(level) comparable,sum(c>=level) at_or_above from track group by date,cohort)
 select e.*,b.comparable-(r.level is not null) others_comparable,
 b.at_or_above-coalesce(r.c>=r.level,0) others_at_or_above
 from episodes e left join breadth b on b.date=e.recovery and b.cohort is e.cohort
 left join track r on r.date=e.recovery and r.code=e.code and r.cohort is e.cohort order by peak_day,e.cohort,e.code`
const reviewCompare = `select date,cohort,count(*) n,
 sum(yuan) amount_yuan,count(prev_yuan) paired_n,sum(amount_delta) paired_delta_yuan,
 quantile(ret,.25) p25,median(ret) median_pct,quantile(ret,.75) p75,median(gap) gap_pct,median(body) body_pct,
 sum(c>o) positive_body,sum(side=1) above,sum(side=0) equal,sum(side=-1) below,sum(c>prev_high) over_high,sum(c<prev_low) under_low
 from (select d.*,case when exists(select 1 from members m where m.code=d.code) then 'fixed' else 'outside' end cohort from daily d)
 group by date,cohort order by date,cohort`

// Choose neighbors without the comparison date. Subtract each day's market
// median before computing Pearson correlation, then measure today's gap.
func reviewPeers(ctx context.Context, db *sql.Conn, plan ReviewPlan, n, limit int) ([]map[string]any, bool, []string, error) {
	type series struct {
		name, board string
		v           []float64
		today       any
	}
	rows, err := db.QueryContext(ctx, "select code,name,board,t,ret from daily order by t,code")
	if err != nil {
		return nil, false, nil, err
	}
	defer rows.Close()
	obs := map[string]*series{}
	hist := map[int][]float64{}
	for rows.Next() {
		var code, name, board string
		var t int
		var r float64
		if err = rows.Scan(&code, &name, &board, &t, &r); err != nil {
			return nil, false, nil, err
		}
		s := obs[code]
		if s == nil {
			s = &series{}
			obs[code] = s
		}
		s.name = name
		s.board = board
		if t == 0 {
			s.today = r
		} else {
			s.v = append(s.v, r)
			hist[t] = append(hist[t], r)
		}
	}
	if err = rows.Err(); err != nil {
		return nil, false, nil, err
	}
	gaps := []string{}
	if len(hist) < 3 {
		return nil, false, []string{"同伴至少需要三个完整的历史交易日，建议 --days 61"}, nil
	}
	centers := make([]float64, len(hist))
	for t, v := range hist {
		if t < -len(hist) {
			return nil, false, []string{"同伴窗口缺交易日"}, nil
		}
		centers[t+len(hist)] = reviewMedian(v)
	}
	valid := []string{}
	for code, s := range obs {
		if len(s.v) != len(hist) {
			continue
		}
		avg := 0.
		for i := range s.v {
			s.v[i] -= centers[i]
			avg += s.v[i]
		}
		avg /= float64(len(s.v))
		ss := 0.
		for i := range s.v {
			s.v[i] -= avg
			ss += s.v[i] * s.v[i]
		}
		if ss < 1e-16 {
			continue
		}
		for i := range s.v {
			s.v[i] /= math.Sqrt(ss)
		}
		valid = append(valid, code)
	}
	slices.Sort(valid)
	type link struct {
		code string
		rho  float64
	}
	result := []map[string]any{}
	skipped := 0
	done := map[string]bool{}
	for _, m := range plan.Members {
		if err := ctx.Err(); err != nil {
			return nil, false, nil, err
		}
		if done[m.Code] {
			continue
		}
		done[m.Code] = true
		if _, ok := slices.BinarySearch(valid, m.Code); !ok {
			skipped++
			continue
		}
		s := obs[m.Code]
		links := make([]link, 0, len(valid))
		for _, code := range valid {
			if code == m.Code {
				continue
			}
			v := obs[code].v
			r := 0.
			for i, x := range s.v {
				r += x * v[i]
			}
			links = append(links, link{code, r})
		}
		slices.SortFunc(links, func(a, b link) int {
			if a.rho > b.rho {
				return -1
			}
			if a.rho < b.rho {
				return 1
			}
			return strings.Compare(a.code, b.code)
		})
		detail := []map[string]any{}
		returns := []float64{}
		for _, l := range links[:min(n, len(links))] {
			p := obs[l.code]
			detail = append(detail, map[string]any{"code": l.code, "name": p.name, "board": p.board, "correlation": l.rho, "ret": p.today})
			if x, ok := reviewNumber(p.today); ok {
				returns = append(returns, x)
			}
		}
		row := map[string]any{"code": m.Code, "name": s.name, "board": s.board, "ret": s.today, "peer_n": len(detail), "valid_n": len(returns), "history_days": len(hist), "peers": detail, "gap_pp": nil, "peer_median": nil}
		if len(returns) > 0 {
			med := reviewMedian(returns)
			row["peer_median"] = med
			if x, ok := reviewNumber(s.today); ok && len(returns)*5 >= 4*len(detail) {
				row["gap_pp"] = x - med
			}
		}
		result = append(result, row)
	}
	if skipped > 0 {
		gaps = append(gaps, fmt.Sprintf("%d 只同伴历史不完整或无波动", skipped))
	}
	slices.SortStableFunc(result, func(a, b map[string]any) int {
		x, ok := reviewNumber(a["gap_pp"])
		if !ok {
			x = -1
		} else {
			x = math.Abs(x)
		}
		y, ok := reviewNumber(b["gap_pp"])
		if !ok {
			y = -1
		} else {
			y = math.Abs(y)
		}
		if x > y {
			return -1
		}
		if x < y {
			return 1
		}
		return 0
	})
	if limit > 0 && len(result) > limit {
		return result[:limit], true, gaps, nil
	}
	return result, false, gaps, nil
}

func reviewMedian(a []float64) float64 { slices.Sort(a); return market.QuantileOf(a, .5) }
