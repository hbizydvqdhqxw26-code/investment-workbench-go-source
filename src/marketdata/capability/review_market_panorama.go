package capability

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/concepts"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/minute"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
)

// 盘面全景（panorama）：不告诉模型该查什么，而是把几条固定关系逐日算成长表 obs，
// 再拿今日值和此前各日（不含今日）比，按罕见程度排给模型看。只描述，不打分、不贴标签、不含新闻。
//
// 四个原子操作：变化（今日减昨日）、排位（在此前各日中的分位）、分组（同一关系按事前属性拆开）、
// 分布（收在均价上的占比、中位数这类截面统计）。事前属性写在 attr，as_of 不晚于截止日前一交易日。

// panoramaExpand 每条关系展开的分组数，只控制篇幅，不是判定门槛。
const panoramaExpand = 3

// panoramaMinMembers 概念参与截面排名的最少成员数：少于 10 只时中位数被个股左右，排名无意义。
const panoramaMinMembers = 10

var (
	panoramaConceptsFn = concepts.LatestStored
	panoramaMinuteFn   = minute.FeaturesCached
)

var panoramaWord = regexp.MustCompile(`(?i)\b(obs|obs_rows|attr|concepts_daily|concept_rows|minute_daily|minute_rows)\b`)

func reviewNeedsPanorama(in MarketReviewInput) bool {
	return in.View == "panorama" || panoramaWord.MatchString(in.SQL)
}

type panoramaRelation struct {
	id, headline, question, unit, groupUnit, groupNote string
	drill                                              []string
}

var panoramaRelations = []panoramaRelation{
	{id: "index_vs_median", headline: "sh000001", unit: "百分点", groupUnit: "百分点",
		question:  "上证指数涨跌减全市场个股涨跌中位数：指数与多数股票是否同向",
		groupNote: "sz399106 为深证综指；amount_weighted 为成交额加权涨跌减中位数",
		drill: []string{"select code,name,ret,yuan from latest order by yuan desc limit 30",
			"select date,t,entity,value from obs where relation='index_vs_median' order by t desc,entity"}},
	{id: "yesterday_zt", headline: "all", unit: "百分数", groupUnit: "百分数",
		question:  "昨日涨停股今日涨跌中位数（承接）",
		groupNote: "按昨日已知属性分组：first_board / multi_board 为昨日首板 / 连板；seal_0935、seal_1030、seal_am、seal_pm 为昨日首封时段",
		drill:     []string{"select p.code,p.name,p.first_seal,p.board_count,d.ret,d.body,d.side from pools p join latest d using(code) where p.pool='zt' and p.t=-1 order by d.ret"}},
	{id: "concept_flow_vs_return", headline: "market", unit: "相关系数（-1 到 1）", groupUnit: "排名差（-1 到 1）",
		question:  "概念成交额占比的日变化与概念涨跌中位数，两者截面排名的相关：资金去向与涨跌是否一致",
		groupNote: "分组为单个概念：占比变化的分位减涨跌的分位，正值为占比上升而涨幅排名靠后，负值相反",
		drill:     []string{"select * from concepts_daily where t=0 order by share_change desc limit 30"}},
	{id: "close_vs_vwap", headline: "market", unit: "%", groupUnit: "%",
		question:  "收盘在当日均价之上的股票占比（尾盘相对全天的强弱分布）",
		groupNote: "按板块分组",
		drill: []string{"select board,count(*) n,sum(side=1) above,sum(side=-1) below,median(vwap_gap) vwap_gap from latest group by board",
			"select code,name,ret,vwap_gap,yuan from latest where side=-1 order by yuan desc limit 30"}},
	{id: "fade_from_high", headline: "market", unit: "%", groupUnit: "%",
		question:  "收盘距分时最高的中位数（冲高回落的普遍程度：0 为收在最高，越负回落越深）",
		groupNote: "按板块分组；分时最高取每分钟价，不是日 K 最高价",
		drill: []string{"select d.board,count(*) n,median(m.close_from_high) close_from_high,median(m.high_minute) high_minute from minute_daily m join latest d using(code) where m.t=0 group by d.board",
			"select m.code,d.name,d.board,m.close_from_high,m.high_minute,d.ret,d.yuan from minute_daily m join latest d using(code) where m.t=0 order by d.yuan desc limit 30"}},
	{id: "late_session", headline: "market", unit: "%", groupUnit: "%",
		question:  "14:30 到收盘涨跌的中位数（尾盘方向）",
		groupNote: "按板块分组；late_volume 为 14:30 后成交量占全天比例",
		drill: []string{"select d.board,count(*) n,median(m.last30) last30,median(m.late_volume) late_volume from minute_daily m join latest d using(code) where m.t=0 group by d.board",
			"select m.code,d.name,d.board,m.last30,m.late_volume,d.ret,d.yuan from minute_daily m join latest d using(code) where m.t=0 order by d.yuan desc limit 30"}},
	{id: "early_high", headline: "market", unit: "%", groupUnit: "%",
		question:  "分时最高出现在 10:00 及以前的股票占比（冲高集中在早盘的程度）",
		groupNote: "按板块分组",
		drill:     []string{"select (m.high_minute-1)/30 half_hour,count(*) n,median(m.close_from_high) close_from_high,median(d.ret) ret from minute_daily m join latest d using(code) where m.t=0 group by 1 order by 1"}},
}

func panoramaFill(afternoon string) []string {
	bucket := `case when length(trim(coalesce(y.first_seal,'')))<5 then null
 when substr(trim(y.first_seal),1,5)<='09:35' then 'seal_0935'
 when substr(trim(y.first_seal),1,5)<='10:30' then 'seal_1030'
 when substr(trim(y.first_seal),1,5)<='` + afternoon + `' then 'seal_am' else 'seal_pm' end`
	return []string{
		`insert into obs_rows(seq,relation,entity,value,n)
 with m as (select seq,median(100*(c/prev-1)) med,count(*) n from quotes group by seq),
 w as (select seq,sum(yuan*100*(c/prev-1))/sum(yuan) wret,count(*) n from quotes where yuan is not null group by seq)
 select q.seq,'index_vs_median',q.code,100*(q.c/q.prev-1)-m.med,m.n from index_quotes q join m using(seq)
 union all select w.seq,'index_vs_median','amount_weighted',w.wret-m.med,w.n from w join m using(seq)`,
		`insert into obs_rows(seq,relation,entity,value,n)
 with r as (select y.seq+1 seq,y.board_count,` + bucket + ` bucket,100*(q.c/q.prev-1) ret
  from pool_rows y join quotes q on q.seq=y.seq+1 and q.code=y.code where y.pool='zt')
 select seq,'yesterday_zt','all',median(ret),count(*) from r group by seq
 union all select seq,'yesterday_zt',case when board_count>=2 then 'multi_board' else 'first_board' end,median(ret),count(*)
  from r where board_count is not null group by seq,board_count>=2
 union all select seq,'yesterday_zt',bucket,median(ret),count(*) from r where bucket is not null group by seq,bucket`,
		fmt.Sprintf(`insert into concept_rows(seq,concept,n,amount_share,median_ret)
 with tot as (select seq,sum(yuan) amt from quotes where yuan is not null group by seq)
 select q.seq,a.value,count(*),sum(q.yuan)/max(tot.amt),median(100*(q.c/q.prev-1))
 from quotes q join attr a on a.code=q.code and a.key='concept' join tot on tot.seq=q.seq
 where q.yuan is not null group by q.seq,a.value having count(*)>=%d`, panoramaMinMembers),
		`insert into obs_rows(seq,relation,entity,value,n)
 with c as (select c.seq,c.concept,c.n,c.amount_share-p.amount_share share_change,c.median_ret
  from concept_rows c join concept_rows p on p.seq=c.seq-1 and p.concept=c.concept),
 r as (select seq,concept,n,percent_rank() over(partition by seq order by share_change) rs,
  percent_rank() over(partition by seq order by median_ret) rr from c),
 s as (select seq,count(*) n,avg(rs) ms,avg(rr) mr,avg(rs*rr) msr,avg(rs*rs) mss,avg(rr*rr) mrr from r group by seq)
 select seq,'concept_flow_vs_return',concept,rs-rr,n from r
 union all select seq,'concept_flow_vs_return','market',
  case when (mss-ms*ms)*(mrr-mr*mr)>0 then (msr-ms*mr)/sqrt((mss-ms*ms)*(mrr-mr*mr)) end,n from s where n>=3`,
		`insert into obs_rows(seq,relation,entity,value,n)
 with m as (select m.seq,q.board,m.close_from_high,m.last30,m.high_minute from minute_rows m join quotes q on q.seq=m.seq and q.code=m.code)
 select seq,'fade_from_high','market',median(close_from_high),count(*) from m group by seq
 union all select seq,'fade_from_high',board,median(close_from_high),count(*) from m group by seq,board
 union all select seq,'late_session','market',median(last30),count(*) from m group by seq
 union all select seq,'late_session',board,median(last30),count(*) from m group by seq,board
 union all select seq,'early_high','market',100.0*sum(high_minute<=30)/count(*),count(*) from m group by seq
 union all select seq,'early_high',board,100.0*sum(high_minute<=30)/count(*),count(*) from m group by seq,board`,
		`insert into obs_rows(seq,relation,entity,value,n)
 select seq,'close_vs_vwap','market',100.0*sum(side=1)/nullif(count(side),0),count(side) from daily group by seq
 union all select seq,'close_vs_vwap',board,100.0*sum(side=1)/nullif(count(side),0),count(side) from daily group by seq,board`,
	}
}

// loadPanoramaAttr 写入事前属性：概念成员取截止日前一交易日及以前最新的完整快照。
// 返回快照日；取不到时返回空串，概念关系随之缺失。
func loadPanoramaAttr(ctx context.Context, db *sql.Conn, before string) (string, error) {
	snap, ok := panoramaConceptsFn(ctx, before)
	if !ok || snap.AsOf == "" || snap.AsOf > before {
		return "", nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, "insert into attr values(?,?,?,?)")
	if err != nil {
		return "", err
	}
	defer stmt.Close()
	for _, row := range snap.Rows {
		code, ok := contract.NormalizeCode(row.Code)
		if !ok {
			continue
		}
		for _, name := range slices.Compact(slices.Sorted(slices.Values(row.Concepts))) {
			if name = strings.TrimSpace(name); name == "" {
				continue
			}
			if _, err = stmt.ExecContext(ctx, code, "concept", name, snap.AsOf); err != nil {
				return "", err
			}
		}
	}
	return snap.AsOf, tx.Commit()
}

// loadPanoramaMinute 把窗口内各交易日的分时特征写进 minute_rows（只读本地，不联网）；
// 返回本地没有的日子与不完整（有批次未取到）的日子，由调用方写进缺口。
func loadPanoramaMinute(ctx context.Context, db *sql.Conn) (missing, partial []string, err error) {
	type session struct {
		date string
		seq  int
	}
	var days []session
	q, err := db.QueryContext(ctx, "select date,seq from sessions order by seq")
	if err != nil {
		return nil, nil, err
	}
	for q.Next() {
		var s session
		if err = q.Scan(&s.date, &s.seq); err != nil {
			q.Close()
			return nil, nil, err
		}
		days = append(days, s)
	}
	q.Close()
	if err = q.Err(); err != nil {
		return nil, nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, "insert into minute_rows values(?,?,?,?,?,?,?,?,?)")
	if err != nil {
		return nil, nil, err
	}
	defer stmt.Close()
	for _, day := range days {
		env, ok := panoramaMinuteFn(ctx, day.date)
		if !ok {
			missing = append(missing, day.date)
			continue
		}
		if env.Status != contract.StatusOK {
			partial = append(partial, day.date)
		}
		for _, r := range env.Value.Rows {
			if _, err = stmt.ExecContext(ctx, day.seq, r.Code, r.HighMinute, r.LowMinute, r.CloseFromHighPct, r.First30Pct, r.Last30Pct,
				r.AboveAvgShare, r.Last30VolumeShare); err != nil {
				return nil, nil, err
			}
		}
	}
	return missing, partial, tx.Commit()
}

func materializePanorama(ctx context.Context, db *sql.Conn) error {
	b := market.TradingSessionBounds()
	for _, q := range panoramaFill(fmt.Sprintf("%02d:%02d", b.AfternoonOpen/60, b.AfternoonOpen%60)) {
		if _, err := db.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

// panoramaStat 一个（关系，实体）的今日值与它在此前各日中的位置。
type panoramaStat struct {
	entity             string
	value, prev        *float64
	n                  any
	history            []float64
	percentile         float64
	extreme, windowLen int
	side               string
}

func (s *panoramaStat) rank() {
	s.windowLen = len(s.history)
	if s.value == nil || s.windowLen == 0 {
		return
	}
	v := *s.value
	below, equal, atLeast, atMost := 0, 0, 0, 0
	for _, h := range s.history {
		switch {
		case h < v:
			below++
		case h == v:
			equal++
		}
		if h >= v {
			atLeast++
		}
		if h <= v {
			atMost++
		}
	}
	s.percentile = (float64(below) + float64(equal)/2) / float64(s.windowLen)
	s.side, s.extreme = "high", atLeast
	if s.percentile < 0.5 {
		s.side, s.extreme = "low", atMost
	}
}

// baseRate 此前各日中至少同样极端的比例；今日缺值时为 2，排在最后。
func (s panoramaStat) baseRate() float64 {
	if s.value == nil || s.windowLen == 0 {
		return 2
	}
	return float64(s.extreme) / float64(s.windowLen)
}

func (s panoramaStat) row(unit string) map[string]any {
	out := map[string]any{"entity": s.entity, "unit": unit, "n": s.n, "value": nil, "prev": nil, "change": nil,
		"window_days": s.windowLen}
	if s.value != nil {
		out["value"] = roundTo(*s.value, 4)
	}
	if s.prev != nil {
		out["prev"] = roundTo(*s.prev, 4)
		if s.value != nil {
			out["change"] = roundTo(*s.value-*s.prev, 4)
		}
	}
	if s.value != nil && s.windowLen > 0 {
		out["percentile"] = roundTo(s.percentile, 3)
		out["side"] = s.side
		out["as_extreme_days"] = s.extreme
		out["base_rate"] = roundTo(s.baseRate(), 3)
	}
	return out
}

func sqlQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// reviewPanorama 读 obs，给出每条关系的今日位置；关系按头条的罕见程度排序，分组各取最罕见的几个。
func reviewPanorama(ctx context.Context, db *sql.Conn) (rows []map[string]any, quality []map[string]any, err error) {
	q, err := db.QueryContext(ctx, `select relation,entity,t,value,n from obs where value is not null order by relation,entity,t`)
	if err != nil {
		return nil, nil, err
	}
	defer q.Close()
	stats := map[string]map[string]*panoramaStat{}
	for q.Next() {
		var rel, entity string
		var t int
		var value float64
		var n any
		if err = q.Scan(&rel, &entity, &t, &value, &n); err != nil {
			return nil, nil, err
		}
		if stats[rel] == nil {
			stats[rel] = map[string]*panoramaStat{}
		}
		s := stats[rel][entity]
		if s == nil {
			s = &panoramaStat{entity: entity}
			stats[rel][entity] = s
		}
		v := value
		switch {
		case t == 0:
			s.value, s.n = &v, n
		case t < 0:
			s.history = append(s.history, v)
			if t == -1 {
				s.prev = &v
			}
		}
	}
	if err = q.Err(); err != nil {
		return nil, nil, err
	}
	type ranked struct {
		rate float64
		row  map[string]any
	}
	out := []ranked{}
	for _, r := range panoramaRelations {
		head := stats[r.id][r.headline]
		if head == nil {
			head = &panoramaStat{entity: r.headline}
		}
		head.rank()
		groups := []*panoramaStat{}
		for name, s := range stats[r.id] {
			if name == r.headline {
				continue
			}
			s.rank()
			if s.value != nil && s.windowLen > 0 {
				groups = append(groups, s)
			}
		}
		slices.SortFunc(groups, func(a, b *panoramaStat) int {
			if c := cmp.Compare(a.baseRate(), b.baseRate()); c != 0 {
				return c
			}
			if c := cmp.Compare(math.Abs(b.percentile-0.5), math.Abs(a.percentile-0.5)); c != 0 {
				return c
			}
			return strings.Compare(a.entity, b.entity)
		})
		expanded := []map[string]any{}
		for _, g := range groups[:min(panoramaExpand, len(groups))] {
			row := g.row(r.groupUnit)
			if r.id == "concept_flow_vs_return" {
				row["drill"] = "select code,name,ret,yuan,side from latest where code in (select code from attr where key='concept' and value=" +
					sqlQuote(g.entity) + ") order by yuan desc"
			}
			expanded = append(expanded, row)
		}
		row := head.row(r.unit)
		row["relation"] = r.id
		row["question"] = r.question
		row["groups"] = expanded
		row["groups_compared"] = len(groups)
		row["group_note"] = r.groupNote
		row["drill"] = r.drill
		out = append(out, ranked{head.baseRate(), row})
		quality = append(quality, map[string]any{"relation": r.id, "today": head.value != nil, "n": head.n, "window_days": head.windowLen})
	}
	slices.SortStableFunc(out, func(a, b ranked) int { return cmp.Compare(a.rate, b.rate) })
	for _, r := range out {
		rows = append(rows, r.row)
	}
	return rows, quality, nil
}
