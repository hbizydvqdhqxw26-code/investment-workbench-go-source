"""Reconstruct dated facts from one raw-price source; observed summaries are never inputs."""
from __future__ import annotations

import argparse
from collections import Counter
from datetime import date, datetime, timedelta
from decimal import Decimal, ROUND_HALF_UP
import gzip
import hashlib
import json
import math
from pathlib import Path

import pandas as pd
import pyarrow as pa
import pyarrow.parquet as pq

from acquire import ROOT, TZ, CLOCKS, load, save, local_symbol, factor_issues
from bars import read_range, aggregate, path_metrics, cutoff_at, assert_time
from archive_inputs import load_archive, sampled_intervals

NAMES=['涨跌平家数','九档涨跌幅','上涨占比','成交额','涨跌停家数','连板高度与梯队',
       'MA5位置','MA10位置','MA20位置','MA30位置','MA60位置','量能分位','日量相对前5日均量',
       '盘中量比','常规振幅','换手率','分时路径','开盘半小时','尾盘走势','日高低精确时刻',
       '真实5分钟OHLC','真实15分钟OHLC','真实30分钟OHLC','真实60分钟OHLC','多周期区间量额与包络',
       '市场形状','收盘炸板率','赚钱效应','已记录日OHLC量额','高低值及首次命中区间']
BINS=['le_neg7','neg7_neg5','neg5_neg3','neg3_0','flat','0_3','3_5','5_7','ge7']


def numeric(v):
    return isinstance(v,(int,float)) and not isinstance(v,bool) and math.isfinite(v)


def observed_amount(item):
    """Return the selected amount and its source field, retaining a missing daily amount."""
    daily = item['daily']['value']
    if daily:
        return daily.get('amount'), 'daily', 'amount'
    path = item['path']['value']
    if path:
        return path.get('amount_through_cutoff'), 'path', 'amount_through_cutoff'
    return None, None, None


def missing(reason):
    return {'value':None,'reason':reason}


def value(v,reason='缺原料'):
    return {'value':v,'reason':None} if v is not None else missing(reason)


def clean(obj):
    if isinstance(obj,dict): return {k:clean(v) for k,v in obj.items()}
    if isinstance(obj,(list,tuple)): return [clean(v) for v in obj]
    if isinstance(obj,float) and not math.isfinite(obj): return None
    if isinstance(obj,(datetime,pd.Timestamp)): return obj.isoformat()
    return obj


def distribution(values):
    vals=[v for v in values if numeric(v)]
    if not vals: return None
    bins=dict.fromkeys(BINS,0)
    for v in vals:
        i=0 if v<=-7 else 1 if v<=-5 else 2 if v<=-3 else 3 if v<0 else 4 if v==0 else 5 if v<3 else 6 if v<5 else 7 if v<7 else 8
        bins[BINS[i]]+=1
    up=sum(v>0 for v in vals);down=sum(v<0 for v in vals)
    return {'sample':len(vals),'up':up,'down':down,'flat':len(vals)-up-down,'bins':bins,'up_fraction':up/len(vals)}


def factor_history(root,cutoff,strict=False):
    root=Path(root); manifest=load(root/'manifest.json'); records={};invalid=[]
    if manifest['status']!='acquired': raise ValueError('Factor source acquisition is incomplete')
    for r in manifest['requests']:
        if r['kind']!='factors': continue
        if strict and datetime.fromisoformat(r['fetched_at'])>cutoff: continue
        with gzip.open(root/r['files'][0]['path'],'rt',encoding='utf-8') as f: raw=json.load(f)
        for symbol,events in raw['data'].items():
            issues=factor_issues(events)
            invalid.extend({'symbol':local_symbol(symbol),'source_version':r['id'],**issue} for issue in issues)
            if any(v['reason']!='invalid_factor_value' for v in issues): continue
            # Event dates remain usable to detect an intervening event; no factor value is applied.
            records[local_symbol(symbol)]={'events':sorted({datetime.fromtimestamp(e['timestamp']/1000,TZ).date().isoformat() for e in events}),
                'source_version':r['id'],'fetched_at':r['fetched_at']}
    return records,{'revision':manifest.get('snapshot'),'covered_symbols':len(records),'invalid_factor_events':invalid,
                   'factor_value_usage':'values are never applied; valid event dates only detect changes between previous session and target',
                   'event_reference_policy':'event day reference unknown: division by ex_factor has unresolved counterexamples',
                   'availability':'captured revision, filtered by acquisition time in known_at mode'}


def reference(symbol,day,prior,calendar,factors):
    if not prior or not numeric(prior.get('close')) or prior['close']<=0:
        return missing('缺原料：前收缺失')
    if not calendar or prior['date']!=calendar[-1]:
        return missing('缺原料：前一共同交易日日线缺失，不能用更早收盘填充')
    evidence=factors.get(symbol)
    if evidence is None: return missing('缺原料：因子响应未覆盖')
    if any(prior['date']<d<=day for d in evidence['events']):
        return missing('口径未定：除权事件参考价公式尚未验证')
    return {**value(float(prior['close'])),'basis':'same-source previous-session unadjusted close; no factor event in intervening dates',
            'prior_date':prior['date'],'factor_version':evidence['source_version']}


def pct_from(price,ref):
    if not numeric(price) or ref is None or ref<=0: return None
    return float(((Decimal(str(price))/Decimal(str(ref))-1)*100).quantize(Decimal('.01'),rounding=ROUND_HALF_UP))


def window_rows(history,calendar,n):
    if len(calendar)<n: return None
    rows={r['date']:r for r in history}
    selected=[rows.get(d) for d in calendar[-n:]]
    return selected if all(r is not None for r in selected) else None


def sequence_metrics(history,current,price,calendar,day,clock,percentile_window,path):
    result={}; prior=[r for r in history if r['date']<day]; prior_days=[d for d in calendar if d<day]
    completed=prior+[current] if current is not None else prior
    completed_days=prior_days+([day] if clock>='15:00' else [])
    for n in (5,10,20,30,60):
        rows=window_rows(completed,completed_days,n)
        ok=rows and all(numeric(r.get('close')) and r['close']>0 for r in rows)
        avg=sum(r['close'] for r in rows)/n if ok else None
        if avg and not numeric(price):
            result['ma'+str(n)]=missing('缺原料：决策时点价格缺失，无法定位均线位置')
            result['ma'+str(n)]['known_daily_mean']={'mean':avg,'through':completed_days[-1],
                                                  'basis':'completed daily closes; unadjusted'}
            continue
        result['ma'+str(n)]=value({'mean':avg,'price_distance_pct':(price/avg-1)*100 if numeric(price) else None,
                                 'through':completed_days[-1],'basis':'completed daily closes; unadjusted'} if avg else None,
                                 '缺原料：同版连续交易日收盘窗口不足')
    def volumes(n):
        rows=window_rows(prior,prior_days,n)
        if not rows or any(not numeric(r.get('volume')) or r['volume']<0 for r in rows): return None
        if {r.get('volume_unit') for r in rows}!={'hands'}: return None
        return [r['volume'] for r in rows]
    previous5=volumes(5); mean5=sum(previous5)/5 if previous5 else None
    current_volume=current.get('volume') if current and current.get('volume_unit')=='hands' else None
    base=volumes(percentile_window)
    result['volume_percentile']=value(sum(v<=current_volume for v in base)/len(base) if base and numeric(current_volume) else None,
                                      '缺原料：当日或前N日同单位日量不足')
    result['daily_volume_ratio']=value(current_volume/mean5 if numeric(current_volume) and mean5 else None,
                                      '缺原料：当日日量或前5日均量缺失/为零')
    elapsed=5*sum(t<=clock for t in CLOCKS)
    intraday_volume=path.get('volume_through_cutoff') if path else None
    result['intraday_volume_ratio']=value(intraday_volume/elapsed/(mean5/240) if numeric(intraday_volume) and mean5 and elapsed else None,
                                         '缺原料：完整盘中量或前5日同单位均量缺失/为零')
    return result


def archive_paths(points,day,clock):
    paths={}
    grouped={}
    for r in points: grouped.setdefault(r['symbol'],[]).append(r)
    for symbol,rows in sorted(grouped.items()):
        rows=sorted(rows,key=lambda r:r['time']); good=[r for r in rows if numeric(r['price']) and r['price']>0]
        if not good: continue
        by_time={r['time']:r for r in rows};last=good[-1]
        high=max(r['price'] for r in good);low=min(r['price'] for r in good)
        paths[symbol]={'capability':'sampled_prices','observed_bars':len(rows),'last_observed_close':last['price'],
            'last_observed_at':last['time'][:2]+':'+last['time'][2:],'observed_high':high,'observed_low':low,
            'first_high_interval_end':next(r['time'] for r in good if r['price']==high),
            'first_low_interval_end':next(r['time'] for r in good if r['price']==low),
            'volume_through_cutoff':None,'amount_through_cutoff':None,'exact_extrema_time':None,
            'exact_extrema_time_reason':'缺原料：采样点不提供真实极值时刻'}
        for key,a,b in [('opening_30m','0930','1000'),('closing_30m','1430','1500')]:
            start,end=by_time.get(a),by_time.get(b)
            ok=start and end and numeric(start['price']) and start['price']>0 and numeric(end['price'])
            paths[symbol][key]={'return_pct':(end['price']/start['price']-1)*100,'basis':'sampled endpoint return'} if ok else None
    return paths


def reconstruct(day,clock='15:00',*,source='tickflow',daily_root=None,minute_root=None,db=None,strict=False,adjustment='none',percentile_window=20,output=None,updates_root=None):
    cutoff=cutoff_at(day,clock)
    if percentile_window<1: raise ValueError('Percentile window must be positive')
    if clock<'09:30' or clock>'15:00': raise ValueError('Time must be within 09:30..15:00')
    first=(date.fromisoformat(day)-timedelta(days=max(370,percentile_window*3))).isoformat()
    raw_points=[];factors={};factor_meta=None
    if source=='tickflow':
        if adjustment!='none': raise ValueError('TickFlow stored prices are unadjusted')
        daily,dm=read_range(daily_root,first,day,clock,strict)
        minute,mm=read_range(minute_root,day,day,clock,strict)
        from published_inputs import overlay, publication_index
        publication=publication_index(updates_root)
        daily,dm,day_factors=overlay(daily,dm,updates_root,first,day,clock,strict,publication)
        minute,mm,_=overlay(minute,mm,updates_root,day,day,clock,strict,publication)
        factors,factor_meta=factor_history(day_factors or minute_root,cutoff,strict)
        members=dm['universe']['members']
        # Listing evidence bounds retrospective inclusion, not historical availability.
        symbols=sorted(r['symbol'] for r in members if not r.get('listing_date') or r['listing_date']<=day)
        if strict: symbols=sorted(set(daily.symbol)|set(minute.symbol))
        calendar=dm['calendar']
        paths=path_metrics(minute,day,clock)
        source_meta={'daily':{k:v for k,v in dm.items() if k!='universe'},'minutes':{k:v for k,v in mm.items() if k!='universe'},'factors':factor_meta}
        periods={str(p):aggregate(minute,p,day,clock) for p in (5,15,30,60)}
    elif source=='archive':
        daily,raw_points,source_meta=load_archive(db,day,clock,strict,adjustment)
        daily=daily[daily.date>=first]
        calendar=source_meta['calendar']
        # Sampled prices are unadjusted; qfq outputs contain only qfq daily prices.
        if adjustment!='none': raw_points=[]
        minute=pd.DataFrame();periods={}
        from acquire import readonly
        with readonly(db) as c: stocks={r[0] for r in c.execute("SELECT symbol FROM instruments WHERE kind='stock'")}
        daily=daily[daily.symbol.isin(stocks)];raw_points=[r for r in raw_points if r['symbol'] in stocks]
        symbols=sorted(set(daily.symbol)|{r['symbol'] for r in raw_points})
        paths=archive_paths(raw_points,day,clock)
    else: raise ValueError('Source must be tickflow or archive')
    assert_time(daily,cutoff,strict)
    calendar=sorted({d for d in calendar if first<=d<=day}|set(daily.date)); prior_calendar=[d for d in calendar if d<day]
    groups={}
    for symbol,g in daily.groupby('symbol',sort=True):
        records=g.to_dict('records')
        for r in records:
            prices=[r.get(k) for k in ('open','high','low','close')]
            valid=all(numeric(v) and v>0 for v in prices)
            valid=valid and r['low']<=min(r['open'],r['close'])<=max(r['open'],r['close'])<=r['high']
            valid=valid and all(r.get(k) is None or pd.isna(r.get(k)) or (numeric(r[k]) and r[k]>=0) for k in ('volume','amount'))
            if not valid or r.get('quality')!='ok':
                r['quality']='invalid_input'
                for k in ('open','high','low','close','volume','amount','pct'): r[k]=None
        groups[symbol]=records
    items={}
    for symbol in symbols:
        history=groups.get(symbol,[]);today=next((r for r in history if r['date']==day),None)
        prior=[r for r in history if r['date']<day];path=paths.get(symbol)
        daily_valid=today is not None and today.get('quality')=='ok'
        endpoint=max((t for t in CLOCKS if t<=clock),default=None)
        endpoint_valid=path is not None and path.get('last_observed_at')==endpoint
        price=today.get('close') if daily_valid else path.get('last_observed_close') if endpoint_valid else None
        ref=reference(symbol,day,prior[-1] if prior else None,prior_calendar,factors)
        pct=pct_from(price,ref['value'])
        pct_basis='same-source previous close, no intervening captured factor event, half-up 2dp'
        if source=='archive' and today and numeric(today.get('pct')):
            pct=today['pct'];pct_basis='recorded daily_bars.pct in selected snapshot'
        if not daily_valid and not endpoint_valid:
            pct=None;ref=missing('缺原料：决策时点缺完整已结束价格端点')
        hi=today.get('high') if today else path.get('observed_high') if path and source=='tickflow' and path.get('complete_through_cutoff') else None
        lo=today.get('low') if today else path.get('observed_low') if path and source=='tickflow' and path.get('complete_through_cutoff') else None
        amplitude=(hi-lo)/ref['value']*100 if numeric(hi) and numeric(lo) and ref['value'] else None
        item={'price':value(price),'pct':value(pct,ref['reason'] or '缺原料'),'pct_basis':pct_basis,'reference':ref,
              'amplitude_pct':value(amplitude,ref['reason'] or '缺原料：完整高低价缺失'),
              'daily':value({k:today.get(k) for k in ('date','open','high','low','close','volume','amount','volume_unit','source_version','quality')} if daily_valid else None,
                            '前视：当日日线尚未结束' if clock<'15:00' else '缺原料：当日日线缺失或非法'),
              'path':value(path),'turnover':missing('缺原料：历史流通股本缺失')}
        item.update(sequence_metrics(history,today,price,calendar,day,clock,percentile_window,path))
        items[symbol]=item
    dist=distribution([r['pct']['value'] for r in items.values()])
    amounts=[observed_amount(r)[0] for r in items.values()]
    valid_amounts=[a for a in amounts if numeric(a)]
    fact_rows=[]
    def fact(i,v,formula,covered=None,total=None,reason=None,partial=False,granularity=None):
        status='不可' if v is None else '部分' if partial or (covered is not None and total is not None and covered<total) else '可还原'
        fact_rows.append({'id':i,'name':NAMES[i-1],'status':status,'value':v,'reason':reason if status!='可还原' else None,
                          'formula':formula,'covered_symbols':covered,'denominator':total,'granularity':granularity or ('日收盘' if clock>='15:00' else '已结束5分钟')})
    count=len(symbols);pct_count=dist['sample'] if dist else 0
    fact(1,{k:dist[k] for k in ('up','down','flat')} if dist else None,'count(pct >0 / <0 / =0)',pct_count,count,'宇宙不足：固定样本；未知参考价逐标的保留',True)
    fact(2,dist['bins'] if dist else None,'≤-7,(-7,-5],(-5,-3],(-3,0),=0,(0,3),[3,5),[5,7),≥7',pct_count,count,'宇宙不足：固定样本',True)
    fact(3,dist['up_fraction'] if dist else None,'up / valid pct sample',pct_count,count,'宇宙不足：有效样本占比',True)
    fact(4,sum(valid_amounts) if valid_amounts else None,'sum(known amount_yuan); unknowns excluded and counted',len(valid_amounts),count,'宇宙不足：样本额，不冒充历史全市场',True)
    for i in (5,6): fact(i,None,'historical exchange limits and reference price; consecutive verified limit sessions',0,count,'缺原料：历史ST/上市期/交易制度未具备')
    for i,key in enumerate(['ma5','ma10','ma20','ma30','ma60','volume_percentile','daily_volume_ratio','intraday_volume_ratio','amplitude_pct'],7):
        n=sum(r[key]['value'] is not None for r in items.values())
        formulas={'volume_percentile':f'count(previous {percentile_window} daily volumes <= today volume)/{percentile_window}',
                  'daily_volume_ratio':'today volume / mean(previous 5 daily volumes)',
                  'intraday_volume_ratio':'(completed cumulative volume / completed trading minutes)/(mean(previous 5 daily volumes)/240); auction included',
                  'amplitude_pct':'(true high-low)/validated reference *100'}
        fact(i,{'per_symbol_field':key} if n else None,formulas.get(key,'mean(last N completed daily closes); price/mean-1'),n,count,'缺原料：逐标的原因见items')
    fact(16,None,'traded shares / historical float shares *100',0,count,'缺原料：历史流通股本')
    complete_paths=sum(p.get('complete_through_cutoff',False) for p in paths.values())
    fact(17,{'per_symbol_field':'path','observed_symbols':len(paths)} if paths else None,'time-ordered true 5m OHLC' if source=='tickflow' else 'observed sampled prices',complete_paths,count,'缺原料：完整分钟覆盖不足；保留所见路径',source=='archive')
    for i,key in ((18,'opening_30m'),(19,'closing_30m')):
        n=sum(p.get(key) is not None for p in paths.values())
        fact(i,{'path_field':key} if n else None,'10:00 close / first bar open -1; auction in first bar' if i==18 else '15:00 close / 14:30 close -1',n,count,'缺原料：完整时间窗/端点缺失',source=='archive')
    fact(20,None,'first actual trade at true daily extrema',0,count,'缺原料：逐笔时刻不可由OHLC反推')
    period_coverage={}
    for i,p in enumerate((5,15,30,60),21):
        result=periods.get(str(p));scale=p//5
        expected=sum(CLOCKS[j+scale-1]<=clock for j in range(0,48,scale))
        counts=result[result.status=='complete'].groupby('symbol').size() if result is not None and len(result) else pd.Series(dtype=int)
        complete_rows=int(counts.sum());n=int((counts==expected).sum()) if expected else 0
        period_coverage[str(p)]={'complete_rows':complete_rows,'expected_rows':expected*count,'complete_symbols':n}
        fact(i,{'file':f'bars-{p}m.parquet','rows':len(result),'complete_rows':complete_rows,'expected_rows':expected*count} if complete_rows else None,
             'O first; H max; L min; C last; sum interval volume/amount; separate morning/afternoon',n,count,'缺原料：真实bar不足',granularity=f'{p}分钟')
    fact(25,{'period_coverage':period_coverage,'basis':'true_ohlc' if source=='tickflow' else 'sampled_intervals'} if paths else None,'quantity endpoints / true bar sums; missing boundaries yield null',complete_paths,count,'缺原料：分钟样本或完整bar缺失',source=='archive')
    fact(26,None,'requires target sequence, threshold and observation window',0,count,'口径未定：研究尚未定义市场形状')
    fact(27,None,'count(H reaches limit and C below limit)/(that count + close at limit)',0,count,'缺原料：历史涨停参考价与制度')
    fact(28,None,'requires ex ante cohort and entry/exit anchors',0,count,'口径未定：赚钱效应未定义')
    n=sum(r['daily']['value'] is not None for r in items.values())
    fact(29,{'per_symbol_field':'daily'} if n else None,'read one selected daily source/version',n,count,'前视' if clock<'15:00' else '缺原料：当日日线缺失')
    fact(30,{'per_symbol_field':'path','time_precision':'5m interval end' if source=='tickflow' else 'sample label'} if paths else None,'max/min observed true bar extremes; earliest matching interval; sampled sources remain sampled',complete_paths,count,'缺原料：完整分钟覆盖不足；高低仅指所见',source=='archive')
    report=clean({'schema_version':1,'date':day,'time':clock,'mode':'known_at' if strict else 'retrospective','source':source,
                 'adjustment':adjustment,'universe':{'requested_symbols':count,'historical_full_market_verified':False,
                 'scope':'fixed latest-observed stock identities with evidenced listing boundary' if source=='tickflow' else 'selected snapshot stock sample'},
                 'source_provenance':source_meta,'definitions':{'percentile_window':percentile_window,'threshold_origin':'工程自定：弱经验分位、前5日量比；研究标签未设定',
                 'lunch':'13:00 omitted; morning and afternoon never joined','auction':'09:30 volume belongs to first 09:35 bucket',
                 'source_selection':'one explicit source for price facts; no source stitching or oracle inputs',
                 'cutoff':'completed bars only; daily bar available at 15:00; known_at additionally filters acquired revisions'},
                 'full_market':missing('宇宙不足：历史在市/退市及完整交易名单尚未证明'),
                 'sample_distribution':dist,'facts':sorted(fact_rows,key=lambda r:r['id']),'items':items})
    if output:
        output=Path(output);output.mkdir(parents=True,exist_ok=True)
        for p,result in periods.items(): pq.write_table(pa.Table.from_pandas(result,preserve_index=False),output/f'bars-{p}m.parquet',compression='zstd')
        if raw_points:
            save(output/'sampled-intervals.json',clean({str(p):sampled_intervals(raw_points,day,p,clock) for p in (5,15,30,60)}))
            save(output/'sampled-points.json',clean(raw_points))
        save(output/'facts.json',report)
        lines=[f'# {day} {clock} 盘面事实还原','',f'来源：{source}；复权：{adjustment}；模式：{report["mode"]}。',
               f'明确样本 {count} 只；历史全市场完整性未证明；涨跌幅有效 {pct_count} 只。','',
               '| # | 事实 | 状态 | 覆盖/样本 | 公式 | 原因 |','|---:|---|---|---|---|---|']
        for f in report['facts']: lines.append(f'| {f["id"]} | {f["name"]} | {f["status"]} | {f["covered_symbols"]}/{f["denominator"]} | {f["formula"]} | {f["reason"] or ""} |')
        lines+=['','全量逐标的数值、缺失原因、输入版本与时点保存在 facts.json；此文件不含 oracle 对账结果。']
        (output/'report.md').write_text('\n'.join(lines)+'\n',encoding='utf-8')
    return report


def main():
    ap=argparse.ArgumentParser(description=__doc__);ap.add_argument('date');ap.add_argument('--time',default='15:00')
    ap.add_argument('--source',choices=['tickflow','archive'],default='tickflow')
    ap.add_argument('--daily-root',default=str(ROOT/'replay/data/daily'));ap.add_argument('--minute-root',default=str(ROOT/'replay/data/minutes5m'))
    ap.add_argument('--db',default=str(ROOT/'market_archive/market.sqlite'));ap.add_argument('--known-at',action='store_true')
    ap.add_argument('--adjustment',choices=['none','qfq'],default='none');ap.add_argument('--percentile-window',type=int,default=20)
    ap.add_argument('--updates-root',help='Optional published daily-update root; whole published dates supersede base history')
    ap.add_argument('--output');args=ap.parse_args()
    out=args.output or str(ROOT/'replay/out'/args.date)
    report=reconstruct(args.date,args.time,source=args.source,daily_root=args.daily_root,minute_root=args.minute_root,
                       db=args.db,strict=args.known_at,adjustment=args.adjustment,percentile_window=args.percentile_window,output=out,updates_root=args.updates_root)
    print(json.dumps({'date':args.date,'output':out,'facts':dict(Counter(r['status'] for r in report['facts'])),
                      'sha256':hashlib.sha256((Path(out)/'facts.json').read_bytes()).hexdigest()},ensure_ascii=False))


if __name__=='__main__': main()
