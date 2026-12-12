package capability

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	sqlite "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// This database has no stock.db connection. Only normalized daily data and
// the selected cohort are copied into it. Queries see the current cutoff.
const reviewSchema = `
create table clock(day text,seq integer);
insert into clock values('',0);
create table sessions(date text primary key,seq integer unique);
create table quotes(seq integer,code text,name text,board text,prev real,o real,h real,l real,c real,shares real,yuan real,
 prev_high real,prev_low real,prev_vwap real,prev_yuan real,ret5 real,ma20 real,vol20 real,amount20 real,base_changed integer,primary key(seq,code)) without rowid;
create index quotes_code on quotes(code,seq);
create view daily as
 select s.date,q.seq-(select seq from clock) t,q.*,yuan/shares vwap,
 100*(c/prev-1) ret,100*(o/prev-1) gap,100*(l/prev-1) low_pct,100*(c/o-1) body,
 100*(c/h-1) from_high,100*(c-l)/nullif(h-l,0) location,100*(c*shares/yuan-1) vwap_gap,
 yuan-prev_yuan amount_delta,100*(yuan/prev_yuan-1) amount_change,
 case when yuan is null then null when abs(c-yuan/shares)<=1e-8 then 0 when c>yuan/shares then 1 else -1 end side
 from quotes q join sessions s on s.seq=q.seq;
create view latest as select * from daily where t=0;
-- 同一只股票可属于多个事前分组；无分组存空串，视图里还原为 NULL。
create table members(code text not null,anchor text,level real,cohort text not null default '',primary key(code,cohort));
-- 固定日与观察日之间出现价格基准变化（除权等）时，参考价不可比，level 置空、comparable=0。
create view selected as
 select x.*,case when x.broken then null else x.frozen_level end level,1-x.broken comparable from (
 select d.*,m.anchor,nullif(m.cohort,'') cohort,m.level frozen_level,
 exists(select 1 from quotes b join sessions bs on bs.seq=b.seq where b.code=d.code and b.base_changed=1
  and bs.date>min(d.date,m.anchor) and bs.date<=max(d.date,m.anchor)) broken
 from daily d join members m using(code)) x;
create table pool_days(seq integer primary key,date text,status text,fetched_at text,note text);
create table pool_rows(seq integer,pool text,code text,name text,board_count integer,prev_board integer,days integer,boards integer,
 first_seal text,last_seal text,seal_fund real,seal_breaks integer,amount real,float_mv real,turnover real,promoted integer,
 industry text,reason text,board_type text);
-- pools 只含窗口内各日冻结四池（zt/zb/dt/yzt），行业与涨停原因是当日归档标签，不回填。
create view pools as select s.date,p.seq-(select seq from clock) t,p.* from pool_rows p join sessions s on s.seq=p.seq;
create table index_quotes(seq integer,code text,name text,prev real,c real,yuan real,primary key(seq,code)) without rowid;
create view index_daily as select s.date,q.seq-(select seq from clock) t,q.*,100*(c/prev-1) ret from index_quotes q join sessions s on s.seq=q.seq;
-- 盘面全景的长表：obs 为逐日观测（关系 × 实体），attr 为事前属性（as_of 不晚于截止日前一交易日）。
create table obs_rows(seq integer,relation text,entity text,value real,n integer,primary key(seq,relation,entity)) without rowid;
create view obs as select s.date,o.seq-(select seq from clock) t,o.* from obs_rows o join sessions s on s.seq=o.seq;
create table attr(code text,key text,value text,as_of text);
create table concept_rows(seq integer,concept text,n integer,amount_share real,median_ret real,primary key(seq,concept)) without rowid;
create view concepts_daily as select s.date,c.seq-(select seq from clock) t,c.concept,c.n,c.amount_share,
 c.amount_share-p.amount_share share_change,c.median_ret from concept_rows c join sessions s on s.seq=c.seq
 left join concept_rows p on p.seq=c.seq-1 and p.concept=c.concept;
-- 分时特征（datasets/minute，通达信历史分时现算，只读本地）：分钟序号 09:31 为 1、10:00 为 30、14:30 为 210、15:00 为 240；
-- close_from_high 收盘距分时最高 %，first30 / last30 为 09:31→10:00 / 14:30→15:00 涨跌 %，above_avg 价在均价上方的分钟占比 %，
-- late_volume 14:30 后成交量占比 %。
create table minute_rows(seq integer,code text,high_minute integer,low_minute integer,close_from_high real,first30 real,last30 real,
 above_avg real,late_volume real,primary key(seq,code)) without rowid;
create view minute_daily as select s.date,m.seq-(select seq from clock) t,m.* from minute_rows m join sessions s on s.seq=m.seq;
create table feedback_obs(grp text,t integer,date text,code text,buy_date text,sell_date text,ret real,blocked integer);
create view track as
 with observed as (
 select s.date,s.seq-(select seq from clock) t,m.code,nullif(m.cohort,'') cohort,m.anchor,m.level frozen_level,q.name,q.board,q.o,q.h,q.l,q.c,q.prev,q.yuan,q.yuan/q.shares vwap,
 q.base_changed,p.c previous_close,
 max(case when s.date>m.anchor and (q.base_changed or q.c is null) then 1 else 0 end)
 over(partition by m.code,m.cohort order by s.date) broken
 from members m join sessions s on s.date>=m.anchor
 left join quotes q on q.seq=s.seq and q.code=m.code
 left join quotes p on p.seq=s.seq-1 and p.code=m.code
 ), priced as (select *,case when broken=0 then frozen_level end level from observed)
 select *,100*(c/level-1) distance_pct,
 case when c is null or frozen_level is null then 'missing'
 when broken then 'uncomparable'
 when date=anchor then 'anchor'
 when previous_close is null then 'unknown'
 when c>=level and previous_close>=level then 'held'
 when c<level and previous_close>=level then 'lost'
 when c>=level and previous_close<level then 'recovered'
 else 'below' end transition
 from priced;
create view groups_daily as
 select date,t,cohort,count(*) fixed_n,count(c) observed,count(level) comparable,
 median(100*(c/prev-1)) median_pct,min(100*(c/prev-1)) worst_pct,max(100*(c/prev-1)) best_pct,
 sum(c>prev) up,sum(c>=level) at_or_above,sum(l<level) pierced,
 count(vwap) vwap_n,sum(c>vwap+1e-8) above_vwap,sum(abs(c-vwap)<=1e-8) equal_vwap,
 count(yuan) amount_n,sum(yuan) amount_yuan
 from track group by date,t,cohort;
create view decisions as
 with path as (
 select date,t,code,name,cohort,c decision_close,
 lead(date) over w first_date,lead(o) over w first_open,lead(c) over w first_close,
 lead(base_changed) over w first_basis_break,
 lead(h=l) over w first_one_price,lead(date,2) over w next_date,lead(o,2) over w next_open,
 lead(h=l,2) over w next_one_price,lead(base_changed,2) over w basis_break
 from track window w as (partition by code,cohort order by date)
 ), classified as (
 select *,case when next_date is null then 'pending'
 when decision_close is null or first_open is null or next_open is null then 'missing'
 when basis_break is not 0 then 'check_basis' else 'observed' end status from path
 )
 select *,case when first_basis_break=0 then 100*(first_open/decision_close-1) end prior_gap_pct,
 100*(first_close/first_open-1) first_body_pct,
 case when basis_break=0 then 100*(next_open/first_close-1) end exit_gap_pct,
 case when status='observed' then 100*(next_open/first_open-1) end open_to_open_pct from classified;
`

const reviewSummary = `select date,count(*) n,sum(ret>0) up,sum(ret=0) flat,sum(ret<0) down,median(ret) median_pct,
 sum(yuan) amount_yuan,count(yuan) amount_n,sum(side=1) above,sum(side=0) equal,sum(side=-1) below,
 sum(c>prev_high) over_high,sum(c<prev_low) under_low,count(prev_high) comparable,
 sum(ret>=5-1e-8) gain5,sum(ret<=-5+1e-8) loss5,median(gap) gap_pct,median(body) body_pct
 from selected group by date order by date`
const reviewTrack = `select date,count(*) n,sum(c>=level) at_or_above,sum(c<level) below,sum(transition='missing') missing,
 sum(transition='held') held,sum(transition='lost') lost,sum(transition='recovered') recovered,
 sum(transition='uncomparable') uncomparable,
 sum(transition='unknown') unknown_previous,sum(base_changed) changed_base,median(distance_pct) median_distance_pct,
 sum(c>vwap+1e-8) above_vwap,count(vwap) vwap_n,sum(yuan) amount_yuan from track group by date order by date`

type reviewQuantile struct {
	values []float64
	q      float64
	set    bool
}

func reviewNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case int64:
		return float64(n), true
	}
	return 0, false
}
func (a *reviewQuantile) Step(_ *sqlite.FunctionContext, v []driver.Value) error {
	q := 0.5
	if len(v) == 2 {
		var ok bool
		q, ok = reviewNumber(v[1])
		if !ok || q < 0 || q > 1 {
			return fmt.Errorf("quantile requires a fraction in [0,1]")
		}
	}
	if a.set && q != a.q {
		return fmt.Errorf("quantile fraction changed within a group")
	}
	a.q = q
	a.set = true
	if v[0] != nil {
		x, ok := reviewNumber(v[0])
		if !ok {
			return fmt.Errorf("expected numeric values")
		}
		a.values = append(a.values, x)
	}
	return nil
}
func (a *reviewQuantile) WindowInverse(_ *sqlite.FunctionContext, v []driver.Value) error {
	if v[0] == nil {
		return nil
	}
	x, _ := reviewNumber(v[0])
	i := slices.Index(a.values, x)
	if i < 0 {
		return fmt.Errorf("unknown window value")
	}
	a.values = slices.Delete(a.values, i, i+1)
	return nil
}
func (a *reviewQuantile) WindowValue(_ *sqlite.FunctionContext) (driver.Value, error) {
	if len(a.values) == 0 {
		return nil, nil
	}
	slices.Sort(a.values)
	return market.QuantileOf(a.values, a.q), nil
}
func (a *reviewQuantile) Final(_ *sqlite.FunctionContext) { a.values = nil }

var registerReviewFunctions = sync.OnceValue(func() error {
	for name, n := range map[string]int32{"median": 1, "quantile": 2} {
		err := sqlite.RegisterFunction(name, &sqlite.FunctionImpl{NArgs: n, MakeAggregate: func(sqlite.FunctionContext) (sqlite.AggregateFunction, error) { return &reviewQuantile{}, nil }})
		if err != nil {
			return err
		}
	}
	return nil
})

func openReviewDB(ctx context.Context) (*sql.Conn, func(), error) {
	if err := registerReviewFunctions(); err != nil {
		return nil, nil, err
	}
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, nil, err
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	closeDB := func() { conn.Close(); db.Close() }
	if _, err = sqlite.Limit(conn, sqlite3.SQLITE_LIMIT_ATTACHED, 0); err == nil {
		_, err = conn.ExecContext(ctx, reviewSchema)
	}
	if err != nil {
		closeDB()
		return nil, nil, err
	}
	return conn, closeDB, nil
}

func reviewRead(ctx context.Context, db *sql.Conn, query string, limit int) (out []map[string]any, more bool, err error) {
	query = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(query), ";"))
	words := strings.Fields(query)
	if len(words) == 0 || (!strings.EqualFold(words[0], "select") && !strings.EqualFold(words[0], "with")) || strings.ContainsAny(query, ";\x00") {
		return nil, false, fmt.Errorf("use one SELECT or WITH query")
	}
	if _, err = db.ExecContext(ctx, "pragma query_only=on"); err != nil {
		return nil, false, err
	}
	defer func() {
		_, e := db.ExecContext(ctx, "pragma query_only=off")
		if err == nil {
			err = e
		}
	}()
	rs, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, false, err
	}
	defer rs.Close()
	cols, err := rs.Columns()
	if err != nil {
		return nil, false, err
	}
	seen := map[string]bool{}
	for _, k := range cols {
		if seen[k] {
			return nil, false, fmt.Errorf("duplicate column %q, use AS", k)
		}
		seen[k] = true
	}
	out = []map[string]any{}
	vals := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i := range vals {
		dest[i] = &vals[i]
	}
	for rs.Next() {
		if limit > 0 && len(out) == limit {
			return out, true, nil
		}
		if err = rs.Scan(dest...); err != nil {
			return nil, false, err
		}
		row := map[string]any{}
		for i, k := range cols {
			row[k] = vals[i]
		}
		out = append(out, row)
	}
	return out, false, rs.Err()
}
