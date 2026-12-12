"""Read pinned raw bars and aggregate completed exchange-session intervals."""
from __future__ import annotations

import argparse
from datetime import datetime, timedelta
import json
from pathlib import Path

import pandas as pd
import pyarrow as pa
import pyarrow.parquet as pq

from acquire import CLOCKS, TZ, load, save, tf_symbol, digest, read_manifest


class FutureDataError(ValueError):
    pass


def cutoff_at(day, clock='15:00'):
    return datetime.fromisoformat(day+'T'+clock).replace(tzinfo=TZ)


def assert_time(frame, cutoff, strict=False):
    if len(frame) and (frame.event_end_at > pd.Timestamp(cutoff)).any():
        raise FutureDataError('An input bar ends after the requested decision time')
    if strict and len(frame):
        acquired=pd.to_datetime(frame.fetched_at,utc=True,errors='coerce')
        if acquired.isna().any() or (acquired>pd.Timestamp(cutoff)).any():
            raise FutureDataError('An input revision is unavailable or acquired after the requested decision time')


def read_range(root, first, last, clock='15:00', strict=False, *, symbols=None, inputs=None, verify_parquet=False):
    root=Path(root); manifest, plan = inputs if inputs is not None else read_manifest(root)
    cutoff=cutoff_at(last,clock)
    source_symbols = {tf_symbol(symbol) for symbol in symbols} if symbols is not None else None
    parts=[]
    rejected=0
    requests=[]
    calendar=set(plan['universe'].get('calendar',[]))
    for rec in manifest['requests']:
        if rec['kind']!='bars' or rec['end']<first or rec['start']>last: continue
        calendar.update(rec.get('coverage', {}).get('trading_dates', []))
        if source_symbols is not None and source_symbols.isdisjoint(rec['symbols']): continue
        requests.append(rec)
        for entry in rec['files']:
            if not entry['path'].endswith('.parquet') or not any(first<=d<=last for d in entry['dates']): continue
            path=root/entry['path']
            if verify_parquet:
                if not path.resolve().is_relative_to(root.resolve()) or digest(path) != entry['sha256']:
                    raise ValueError(f'Changed Parquet shard: {path.name}')
            if symbols is None:
                f=pq.ParquetFile(path).read().to_pandas()
            else:
                f=pq.read_table(path, partitioning=None, filters=[
                    ('date', '>=', first), ('date', '<=', last), ('symbol', 'in', symbols),
                ]).to_pandas()
            f=f[f.date.between(first,last)].copy()
            label=f['date']+'T'+(f['time'] if plan['period']=='5m' else '15:00')+':00+08:00'
            f['event_end_at']=pd.to_datetime(label,utc=True).dt.tz_convert(TZ)
            f=f[f.event_end_at<=pd.Timestamp(cutoff)]
            if strict:
                admissible=pd.to_datetime(f.fetched_at,utc=True)<=pd.Timestamp(cutoff)
                rejected+=int((~admissible).sum()); f=f[admissible]
            parts.append(f)
    columns=['symbol','date','time','open','high','low','close','volume','amount','quality','source_version','fetched_at','event_end_at']
    frame=pd.concat(parts,ignore_index=True) if parts else pd.DataFrame(columns=columns)
    if len(frame):
        frame=frame.sort_values(['symbol','date','time'],kind='stable').reset_index(drop=True)
        if frame.duplicated(['symbol','date','time']).any(): raise ValueError('Duplicate active source bars')
    assert_time(frame,cutoff,strict)
    return frame,{'source':'tickflow','adjustment':'none','period':plan['period'],'source_revision':manifest.get('snapshot'),
                  'requested_symbols':len(plan['universe']['members']),'universe':plan['universe'],
                  'calendar': sorted(calendar if symbols is not None else calendar | {d for r in manifest['requests'] if r['kind']=='bars' for d in r.get('coverage',{}).get('trading_dates',[])}),
                  **({'request_bounds': (plan.get('start'), plan.get('end')), 'matched_requests': requests} if symbols is not None else {}),
                  'mode':'known_at' if strict else 'retrospective','future_revision_rows_rejected':rejected,
                  'cutoff':cutoff.isoformat(),'time_basis':'completed bars only; current factor/history revisions are retrospective'}


def aggregate(frame, period, day, clock='15:00'):
    if period not in (5,15,30,60): raise ValueError('Supported periods are 5,15,30,60')
    cutoff=cutoff_at(day,clock)
    assert_time(frame,cutoff)
    if len(frame) and set(frame.date)!={day}: raise ValueError('Aggregation requires exactly one trading date')
    scale=period//5; records=[]
    for symbol,group in frame.groupby('symbol',sort=True):
        lookup={r['time']:r for r in group.to_dict('records')}
        for i in range(0,48,scale):
            labels=CLOCKS[i:i+scale]
            end=labels[-1]
            if end>clock: continue
            values=[lookup[t] for t in labels if t in lookup]
            complete=len(values)==scale and all(r['quality']=='ok' for r in values)
            end_at=cutoff_at(day,end)
            begin=end_at-timedelta(minutes=period)
            r={'symbol':symbol,'date':day,'time':end,'period_minutes':period,
               'interval_start':begin.isoformat(),'event_end_at':end_at.isoformat(),
               'source':'tickflow','adjustment':'none','volume_unit':'hands','amount_unit':'yuan',
               'source_bar_count':len(values),'expected_bar_count':scale,
               'status':'complete' if complete else 'missing','reason':None if complete else '缺原料',
               'missing_times':','.join(t for t in labels if t not in lookup),
               'source_versions':','.join(sorted({v['source_version'] for v in values}))}
            if complete:
                r.update(open=values[0]['open'],high=max(v['high'] for v in values),low=min(v['low'] for v in values),
                         close=values[-1]['close'],volume=sum(v['volume'] for v in values),amount=sum(v['amount'] for v in values))
            else:
                r.update({k:None for k in ['open','high','low','close','volume','amount']})
            records.append(r)
    return pd.DataFrame(records)


def path_metrics(frame,day,clock='15:00'):
    assert_time(frame,cutoff_at(day,clock))
    result={}
    expected=[t for t in CLOCKS if t<=clock]
    for symbol,g in frame.groupby('symbol',sort=True):
        g=g.sort_values('time'); valid=g[g.quality=='ok']; times=set(valid.time)
        complete=times==set(expected)
        v={'observed_bars':len(g),'expected_bars':len(expected),'complete_through_cutoff':complete,
           'last_observed_close':float(valid.iloc[-1].close) if len(valid) else None,
           'last_observed_at':valid.iloc[-1].time if len(valid) else None,
           'volume_through_cutoff':float(valid.volume.sum()) if complete and len(valid) else None,
           'amount_through_cutoff':float(valid.amount.sum()) if complete and len(valid) else None,
           'observed_high':float(valid.high.max()) if len(valid) else None,
           'observed_low':float(valid.low.min()) if len(valid) else None,
           'exact_extrema_time':None,'exact_extrema_time_reason':'缺原料：5分钟OHLC只能定位成交所在区间'}
        if len(valid):
            v['first_high_interval_end']=valid[valid.high==valid.high.max()].iloc[0].time
            v['first_low_interval_end']=valid[valid.low==valid.low.min()].iloc[0].time
        first6=valid[valid.time.isin(CLOCKS[:6])]
        v['opening_30m']=None
        if len(first6)==6:
            v['opening_30m']={'return_pct':(float(first6.iloc[-1].close)/float(first6.iloc[0].open)-1)*100,
                             'volume':float(first6.volume.sum()),'amount':float(first6.amount.sum()),
                             'basis':'first 09:35 bar open to 10:00 close; auction belongs to first bar'}
        last6=valid[valid.time.isin(CLOCKS[-6:])]; boundary=valid[valid.time=='14:30']
        v['closing_30m']=None
        if len(last6)==6 and len(boundary)==1:
            v['closing_30m']={'return_pct':(float(last6.iloc[-1].close)/float(boundary.iloc[0].close)-1)*100,
                             'volume':float(last6.volume.sum()),'amount':float(last6.amount.sum()),
                             'basis':'14:30 close to 15:00 close; interval volume covers 14:35..15:00'}
        result[symbol]=v
    return result


def materialize(root,day,clock,output,strict=False):
    output=Path(output);output.mkdir(parents=True,exist_ok=True)
    frame,meta=read_range(root,day,day,clock,strict)
    results={}
    for period in (5,15,30,60):
        result=aggregate(frame,period,day,clock)
        path=output/f'bars-{period}m.parquet'
        pq.write_table(pa.Table.from_pandas(result,preserve_index=False),path,compression='zstd')
        results[str(period)]={'path':path.name,'rows':len(result),'complete_rows':int((result.status=='complete').sum()) if len(result) else 0}
    report={'date':day,'time':clock,'source':{k:v for k,v in meta.items() if k!='universe'},'periods':results,
            'symbols_with_bars':int(frame.symbol.nunique()),'path_metrics':path_metrics(frame,day,clock),
            'rules':{'auction':'09:30 auction volume included in first 09:35 bar','lunch':'no 13:00 bar; morning/afternoon separate',
                     'aggregate':'O first, H max, L min, C last, volume/amount sum; incomplete buckets are null',
                     'future':'only bars ending at or before cutoff; partial current bucket not synthesized'}}
    save(output/'bars.json',report)
    print(json.dumps({k:v for k,v in report.items() if k not in ('path_metrics','rules')},ensure_ascii=False),flush=True)
    return report


if __name__=='__main__':
    ap=argparse.ArgumentParser(description=__doc__);ap.add_argument('date');ap.add_argument('--time',default='15:00')
    ap.add_argument('--root',required=True);ap.add_argument('--output',required=True);ap.add_argument('--known-at',action='store_true')
    args=ap.parse_args();materialize(args.root,args.date,args.time,args.output,args.known_at)
