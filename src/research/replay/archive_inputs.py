"""Read-only archive adapter. One selected snapshot per input family, no oracle values."""
from datetime import datetime, timedelta
import sys

import pandas as pd

from acquire import ROOT, TZ, readonly
from bars import cutoff_at, assert_time

if str(ROOT) not in sys.path:
    sys.path.insert(0,str(ROOT))
from tools.intraday_price_volume import describe_interval


def stamp(value):
    if not value or len(value)<=10:
        return None
    try:
        d=datetime.fromisoformat(value.replace('Z','+00:00'))
        return d.astimezone(TZ) if d.tzinfo else None
    except ValueError:
        return None


def choose(c,table,day,cutoff,strict,adjustment=None,history=False):
    extra=" AND b.adjustment=?" if adjustment else ''
    params=(day,adjustment) if adjustment else (day,)
    relation='<=' if history else '='
    rows=c.execute(f'SELECT s.*,count(DISTINCT b.symbol) AS symbols,max(b.date) AS latest_date FROM {table} b JOIN snapshots s ON s.id=b.snapshot WHERE b.date{relation}?'+extra+
                   ' GROUP BY s.id ORDER BY latest_date DESC,symbols DESC,s.observed_at DESC,s.imported_at DESC,s.id DESC',params).fetchall()
    for row in rows:
        r=dict(row); known=stamp(r['observed_at']); imported=stamp(r['imported_at'])
        available=max(known,imported) if known and imported else None
        if not strict or (available and available<=cutoff):
            r['available_at']=available.isoformat() if available else None
            return r
    return None


def load_archive(db,day,clock='15:00',strict=False,adjustment='none'):
    cutoff=cutoff_at(day,clock)
    columns=['symbol','date','time','open','high','low','close','volume','amount','pct','quality','volume_unit','source_version','fetched_at','event_end_at']
    with readonly(db) as c:
        completed_day=day if clock>='15:00' else (cutoff-timedelta(days=1)).date().isoformat()
        ds=choose(c,'daily_bars',completed_day,cutoff,strict,adjustment,history=True)
        ms=choose(c,'minutes',day,cutoff,strict)
        calendar=[r[0] for r in c.execute('SELECT DISTINCT date FROM daily_bars WHERE date<=? ORDER BY date',(day,))]
        daily=[];points=[]
        if ds:
            for row in c.execute('SELECT * FROM daily_bars WHERE snapshot=? AND adjustment=? AND date<=? ORDER BY symbol,date',
                                 (ds['id'],adjustment,day)):
                r=dict(row); event=cutoff_at(r['date'])
                if event>cutoff: continue
                daily.append({'symbol':r['symbol'],'date':r['date'],'time':'15:00',
                              **{k:r[k] for k in ('open','high','low','close','volume','pct','volume_unit')},
                              'amount':r['amount_yuan'],'source_version':ds['id'],'fetched_at':ds['available_at'],
                              'event_end_at':event,'quality':'ok' if all(r[k] is not None for k in ('open','high','low','close')) else 'missing'})
        if ms:
            observed=stamp(ms['observed_at'])
            for row in c.execute('SELECT * FROM minutes WHERE snapshot=? AND date=? ORDER BY symbol,time',(ms['id'],day)):
                r=dict(row)
                if r['time']=='1300': continue
                event=cutoff_at(day,r['time'][:2]+':'+r['time'][2:])
                if event>cutoff or (strict and observed and event>observed): continue
                r['event_end_at']=event;r['source_version']=ms['id'];r['fetched_at']=ms['available_at']
                points.append(r)
    d=pd.DataFrame(daily,columns=columns)
    if len(d):
        d['event_end_at']=pd.to_datetime(d.event_end_at,utc=True)
        assert_time(d,cutoff,False)
    return d,points,{'source':'archive','adjustment':adjustment,'mode':'known_at' if strict else 'retrospective',
                     'daily_snapshot':ds,'minute_snapshot':ms,'cutoff':cutoff.isoformat(),'calendar':calendar,
                     'capability':'sampled prices and cumulative quantities; not true minute OHLC'}


def sampled_intervals(points,day,period=5,clock='15:00'):
    """Reuse the project interval engine; retain auction and quantity gaps explicitly."""
    if period not in (5,15,30,60):
        raise ValueError('Supported sampled intervals are 5,15,30,60')
    result={}
    grouped={}
    for r in points:
        grouped.setdefault(r['symbol'],[]).append(r)
    for symbol,series in sorted(grouped.items()):
        records=[]; previous=None
        series=sorted(series,key=lambda p:p['event_end_at'])
        series=[p for p in series if p['time']!='1300' and p['event_end_at']<=cutoff_at(day,clock)]
        lookup={p['time']:p for p in series}
        for p in series:
            q={'at':p['event_end_at'].isoformat(),'price':p['price'],'quantity_basis':'incremental'}
            if symbol.startswith(('sh688','sh689')):
                q['volume_basis']='unknown'
            if previous is not None:
                q['interval_start_at']=previous['event_end_at'].isoformat()
                for source,target in [('cumulative_volume_hands','volume_lot'),('cumulative_amount_yuan','amount_yuan')]:
                    a,b=p[source],previous[source]
                    q[target]=a-b if a is not None and b is not None else None
            else:
                q['volume_lot']=None;q['amount_yuan']=None
            records.append(q);previous=p
        slots=[]
        for begin,end in [('09:30','11:30'),('13:00','15:00')]:
            t=cutoff_at(day,begin); end_at=min(cutoff_at(day,end),cutoff_at(day,clock))
            while t+timedelta(minutes=period)<=end_at:
                stop=t+timedelta(minutes=period)
                part=describe_interval(records,t.isoformat(),stop.isoformat(),interval_minutes=1)
                # Cumulative endpoints establish a window total even with internal sample gaps.
                start_key='1130' if t.strftime('%H%M')=='1300' else t.strftime('%H%M')
                left,right=lookup.get(start_key),lookup.get(stop.strftime('%H%M'))
                first=t.strftime('%H%M')=='0930'
                totals={}
                for field,key in [('cumulative_volume_hands','volume_hands'),('cumulative_amount_yuan','amount_yuan')]:
                    a=left.get(field) if left else None; b=right.get(field) if right else None
                    raw=b if first and a is not None else b-a if a is not None and b is not None else None
                    uncertain=key=='volume_hands' and symbol.startswith(('sh688','sh689'))
                    decreases=any(p.get(field) is not None and q.get(field) is not None and q[field]<p[field]
                                  for p,q in zip(series,series[1:]) if t<q['event_end_at']<=stop)
                    reason='口径未定：旧库科创板量单位需逐版本验证' if uncertain else '缺原料：累计值下降' if decreases else '缺原料：边界缺失' if raw is None else None
                    totals[key]={'value':raw if reason is None else None,'reason':reason,'raw_endpoint_difference':raw}
                slots.append({'start':t.isoformat(),'end':stop.isoformat(),'capability':'sampled_interval',
                              'description':part,'totals':totals,'auction_included':first,
                              'quantity_basis':'first bucket cumulative end; others end minus boundary (13:00 uses 11:30)',
                              'volume_unit_quality':'unverified' if symbol.startswith(('sh688','sh689')) else 'archive_declared_hands'})
                t=stop
        result[symbol]=slots
    return result
