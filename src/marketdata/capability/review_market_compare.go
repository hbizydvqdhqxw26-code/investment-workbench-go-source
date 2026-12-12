package capability

import (
	"fmt"
	"strings"
)

// Each stratum uses its pooled population weight on both sides. Changing the
// population and changing the weights are separate operations.
func reviewMatched(in MarketReviewInput) (string, error) {
	fields := map[string]string{"ret": "ret", "gap": "gap", "body": "body", "vwap_gap": "vwap_gap", "above": "100.0*(side=1)", "up": "100.0*(ret>0)", "over_high": "100.0*(c>prev_high)", "under_low": "100.0*(c<prev_low)", "amount_delta": "amount_delta"}
	metric, ok := fields[in.Metric]
	if !ok {
		return "", fmt.Errorf("metric: ret,gap,body,vwap_gap,above,up,over_high,under_low,amount_delta")
	}
	if in.MinCell < 1 {
		return "", fmt.Errorf("min-cell must be positive")
	}
	controls := map[string]string{"venue": "a.board", "ret5": "a.ret5", "vol20": "a.vol20", "amount20": "a.amount20"}
	seen := map[string]bool{}
	var bins, keys, valid []string
	for _, k := range strings.Split(in.Control, ",") {
		col, ok := controls[k]
		if !ok || seen[k] {
			return "", fmt.Errorf("control: unique combination of venue,ret5,vol20,amount20")
		}
		seen[k] = true
		name := "bin_" + k
		expr := col
		// Equal values stay together. Missing observations never enter a stratum.
		if k != "venue" {
			expr = "min(4,cast(5*percent_rank() over(partition by " + col + " is null order by " + col + ") as integer))"
		}
		bins = append(bins, expr+" as "+name)
		keys = append(keys, name)
		valid = append(valid, col+" is not null")
	}
	group := strings.Join(keys, ",")
	return fmt.Sprintf(`
 with labels as (
  select a.code,exists(select 1 from members m where m.code=a.code) f,%s,(%s) usable
  from daily a where a.date='%s'
 ), x as (
  select d.date,d.code,d.yuan,b.*, %s y from daily d join labels b on d.code=b.code where d.date>='%s'
 ), stats as (
  select date,%s,sum(f) nf,sum(1-f) no,avg(y) filter(where f) yf,avg(y) filter(where not f) yo
  from x where usable and y is not null group by date,%s
 ), kept as (
  select date,count(*) layers,sum(nf) kept_fixed,sum(no) kept_outside,
  sum(nf*yf)/sum(nf) common_fixed,sum(no*yo)/sum(no) common_outside,
  sum((nf+no)*yf)/sum(nf+no) adjusted_fixed,sum((nf+no)*yo)/sum(nf+no) adjusted_outside
  from stats where nf>=%d and no>=%d group by date
 ), scored as (
  select *,avg(y) over w center,count(*) over w n from x where y is not null
  window w as (partition by date,f)
 ), ranked as (
  select *,row_number() over(partition by date order by abs(y-center)/nullif(n-1,0) desc,yuan desc,code) influence from scored
 ), base as (
  select date,sum(f) fixed_n,sum(1-f) outside_n,avg(y) filter(where f) raw_fixed,avg(y) filter(where not f) raw_outside,
  avg(y) filter(where f and influence>10)-avg(y) filter(where not f and influence>10) drop10_diff,
  group_concat(code) filter(where influence<=10) drop10_codes
  from ranked group by date
 )
 select s.date,b.fixed_n,b.outside_n,b.raw_fixed,b.raw_outside,b.raw_fixed-b.raw_outside raw_diff,
 coalesce(k.layers,0) layers,coalesce(k.kept_fixed,0) kept_fixed,coalesce(k.kept_outside,0) kept_outside,
 k.common_fixed,k.common_outside,k.common_fixed-k.common_outside common_diff,
 k.adjusted_fixed,k.adjusted_outside,k.adjusted_fixed-k.adjusted_outside adjusted_diff,b.drop10_diff,b.drop10_codes
 from sessions s left join base b on b.date=s.date left join kept k on k.date=s.date where s.date>='%s' order by s.date`,
		strings.Join(bins, ","), strings.Join(valid, " and "), in.Anchor, metric, in.Anchor, group, group, in.MinCell, in.MinCell, in.Anchor), nil
}
