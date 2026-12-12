package capability

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"fmt"
	"regexp"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/pools"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
)

// reviewRegime 逐日给出全市场过程：成交与广度、昨日成交前 50 的承接、四池梯队与晋级。
// 只描述，不打分；四池缺档的日期相应列为 NULL。
const reviewRegime = `with mk as (
 select date,t,count(*) n,sum(ret>0) up,round(100.0*sum(ret>0)/nullif(count(ret),0),2) up_pct,
 median(ret) median_pct,sum(yuan) amount_yuan,sum(ret>=9.8) up_9_8,sum(ret<=-9.8) down_9_8
 from daily group by date,t
), mk2 as (
 select *,100.0*(amount_yuan/lag(amount_yuan) over(order by t)-1) amount_change_pct from mk
), ranked as (
 select code,t,row_number() over(partition by t order by yuan desc,code) rk from daily where yuan is not null
), top as (
 select r.t+1 t,count(d.code) top50_n,sum(d.side=1) top50_above_vwap,median(d.body) top50_body_pct,median(d.ret) top50_median_pct
 from ranked r join daily d on d.code=r.code and d.t=r.t+1 where r.rk<=50 group by r.t+1
), pz as (
 select t,sum(pool='zt') zt,sum(pool='zt' and board_count=1) first_board,sum(pool='zt' and board_count>=2) multi_board,
 max(case when pool='zt' then board_count end) max_board,sum(pool='zb') zb,sum(pool='dt') dt,
 sum(pool='yzt' and prev_board>=2) prev_multi,
 sum(pool='yzt' and prev_board>=2 and exists(select 1 from pools z where z.t=p.t and z.pool='zt' and z.code=p.code)) prev_multi_promoted
 from pools p group by t
), tops as (
 select t,group_concat(name,'/') max_board_names from pools p
 where pool='zt' and board_count=(select max(board_count) from pools q where q.t=p.t and q.pool='zt') group by t
), ind as (
 select t,group_concat(industry||':'||n,' ') zt_top_industries from (
  select t,industry,count(*) n,row_number() over(partition by t order by count(*) desc,industry) r
  from pools where pool='zt' and coalesce(industry,'')<>'' group by t,industry) where r<=5 group by t
), pd as (select seq-(select seq from clock) t,status pools_status from pool_days)
select m.date,m.t,m.n,m.up,m.up_pct,m.median_pct,m.amount_yuan,m.amount_change_pct,m.up_9_8,m.down_9_8,
 top.top50_n,top.top50_above_vwap,top.top50_body_pct,top.top50_median_pct,
 pd.pools_status,pz.zt,pz.first_board,pz.multi_board,pz.max_board,tops.max_board_names,pz.zb,pz.dt,
 pz.prev_multi,pz.prev_multi_promoted,ind.zt_top_industries
from mk2 m left join top using(t) left join pz using(t) left join tops using(t) left join ind using(t) left join pd using(t)
order by m.t`

// reviewFeedbackFill 物化已结算的参与方式反馈：信号日 s 收盘可知的分组，
// 结果取 s+1 开盘买、s+2 开盘卖；只有 s+2 不晚于当前截止日才计入，跨基准与一字买不到单列。
const reviewFeedbackFill = `insert into feedback_obs(grp,t,date,code,buy_date,sell_date,ret,blocked)
with prevrank as (
 select code,t,row_number() over(partition by t order by yuan desc,code) rk from daily where yuan is not null
), strong as (
 select code,t,side,yuan,percent_rank() over(partition by t order by ret5) pr from daily where ret5 is not null
), sig as (
 select d.code,d.t,'active50' grp from daily d join prevrank p on p.code=d.code and p.t=d.t-1 and p.rk<=50
 union all select d.code,d.t,'others' from daily d join prevrank p on p.code=d.code and p.t=d.t-1 and p.rk>50
 union all select code,t,case when side=1 then 'strong_above_vwap' else 'strong_not_above' end from strong where pr>=0.9 and yuan>=5e8
 union all select code,t,case when board_count>=2 then 'zt_multi' else 'zt_first' end from pools where pool='zt'
)
select s.grp,s.t,ss.date,s.code,d1.date,d2.date,
 case when d1.h>d1.l and d2.base_changed=0 then 100*(d2.o/d1.o-1) end,
 case when d1.h<=d1.l then 1 else 0 end
from sig s join sessions ss on ss.seq-(select seq from clock)=s.t
join daily d1 on d1.code=s.code and d1.t=s.t+1
join daily d2 on d2.code=s.code and d2.t=s.t+2`

const reviewFeedback = `select date signal_date,t,grp,count(*) n,count(ret) settled,sum(blocked) blocked,
 median(ret) median_ret_pct,round(100.0*avg(ret>0) filter(where ret is not null),2) win_pct,max(buy_date) buy_date,max(sell_date) sell_date
 from feedback_obs group by date,t,grp order by t desc,grp`

func reviewFeedbackRolling(n int) string {
	return fmt.Sprintf(`with days as (select t from (select distinct t from feedback_obs where ret is not null) order by t desc limit %d)
 select grp,count(distinct t) signals,count(ret) n,median(ret) median_ret_pct,round(100.0*avg(ret>0),2) win_pct
 from feedback_obs where ret is not null and t in (select t from days) group by grp order by grp`, n)
}

var poolsWord = regexp.MustCompile(`(?i)\bpools\b`)
var feedbackWord = regexp.MustCompile(`(?i)\bfeedback_obs\b`)
var amountWord = regexp.MustCompile(`(?i)\b(vwap|vwap_gap|side|yuan|amount\w*)\b`)

func reviewNeeds(in MarketReviewInput) (needPools, feedback bool) {
	text := in.SQL + " " + in.Pick + " " + in.Expect
	if in.Plan != nil {
		text += " " + in.Plan.Pick + " " + in.Plan.Expect
	}
	feedback = in.View == "feedback" || feedbackWord.MatchString(text)
	needPools = feedback || in.View == "regime" || reviewNeedsPanorama(in) || poolsWord.MatchString(text)
	return
}

func nullInt(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}
func nullFloat(p *float64) any {
	if p == nil {
		return nil
	}
	return *p
}
func nullBool(p *bool) any {
	if p == nil {
		return nil
	}
	if *p {
		return 1
	}
	return 0
}

// appendReviewPools 写入某个交易日的冻结四池。返回状态与采集时点；不可用时不补其他日期。
// 行业只取归档原样：不用当前行业目录补空（pools.AsFetched）；补录档或采集时点不明时，
// 来源返回的行业可能是采集当天的归属，一律置空。
func appendReviewPools(ctx context.Context, db *sql.Conn, day string, seq int) (status, fetchedAt string, err error) {
	snap := poolSnapshotFn(pools.AsFetched(ctx), day)
	fetchedAt = snap.FetchedAt
	keepIndustry := fetchedAt != "" && !backfilled(day, fetchedAt)
	status = contract.StatusOK
	note := ""
	normalized := normalizedTime(snap.Date, "")
	if normalized == nil || *normalized != day || snap.Layer != resolve.LayerFrozen || snap.Status == contract.StatusUnavailable {
		status = contract.StatusUnavailable
		note = "无当日冻结四池"
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback()
	if status == contract.StatusOK {
		stmt, e := tx.PrepareContext(ctx, `insert into pool_rows values(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`)
		if e != nil {
			return "", "", e
		}
		defer stmt.Close()
		missing := []string{}
		for name, rows := range map[string][]market.PoolStock{"zt": snap.ZT, "zb": snap.ZB, "dt": snap.DT, "yzt": snap.YZT} {
			if rows == nil || snap.Errors[name] != "" {
				missing = append(missing, name)
				continue
			}
			for _, r := range rows {
				code, ok := contract.NormalizeCode(r.Code)
				if !ok {
					continue
				}
				var industry any
				if keepIndustry && strings.TrimSpace(r.Industry) != "" {
					industry = r.Industry
				}
				if _, e = stmt.ExecContext(ctx, seq, name, code, r.Name, nullInt(r.BoardCount), nullInt(r.PrevBoard), nullInt(r.Days), nullInt(r.Boards),
					r.FirstSeal, r.LastSeal, nullFloat(r.SealFund), nullInt(r.SealBreaks), nullFloat(r.Amount), nullFloat(r.FloatMV), nullFloat(r.Turnover),
					nullBool(r.Promoted), industry, r.Reason, r.BoardType); e != nil {
					return "", "", e
				}
			}
		}
		if len(missing) > 0 {
			status = contract.StatusPartial
			note = "缺池 " + strings.Join(missing, ",")
		}
	}
	if _, err = tx.ExecContext(ctx, "insert into pool_days values(?,?,?,?,?)", seq, day, status, fetchedAt, note); err != nil {
		return "", "", err
	}
	return status, fetchedAt, tx.Commit()
}

func materializeReviewFeedback(ctx context.Context, db *sql.Conn) error {
	if _, err := db.ExecContext(ctx, "delete from feedback_obs"); err != nil {
		return err
	}
	_, err := db.ExecContext(ctx, reviewFeedbackFill)
	return err
}

// reviewAnchorDigest 对固定日的成员（或全市场）收盘与成交额求摘要，用于结算时发现归档修订。
func reviewAnchorDigest(ctx context.Context, db *sql.Conn, scope string) (int, string, error) {
	q := "select code,c,yuan from latest where code in (select code from members) order by code"
	if scope == "market" {
		q = "select code,c,yuan from latest order by code"
	}
	rows, err := db.QueryContext(ctx, q)
	if err != nil {
		return 0, "", err
	}
	defer rows.Close()
	h := sha256.New()
	n := 0
	for rows.Next() {
		var code string
		var c, yuan sql.NullFloat64
		if err = rows.Scan(&code, &c, &yuan); err != nil {
			return 0, "", err
		}
		fmt.Fprintf(h, "%s|%.4f|%.0f|%v|%v\n", code, c.Float64, yuan.Float64, c.Valid, yuan.Valid)
		n++
	}
	return n, fmt.Sprintf("%x", h.Sum(nil))[:16], rows.Err()
}

// backfilled 判断四池采集日期是否晚于交易日（补录档，不能证明当晚可得）。
func backfilled(day, fetchedAt string) bool {
	return len(fetchedAt) >= 10 && fetchedAt[:10] > day
}
