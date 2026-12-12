"""Read only shared archives; freeze task inputs under the authorized output."""
import base64
import gzip
import hashlib
import json
import sqlite3
from pathlib import Path

import numpy as np
import pandas as pd
import pyarrow.dataset as ds


def digest(p):
    h=hashlib.sha256()
    with Path(p).open('rb') as f:
        for b in iter(lambda:f.read(1024*1024),b''): h.update(b)
    return h.hexdigest()


def dump(path,obj):
    Path(path).parent.mkdir(parents=True,exist_ok=True)
    Path(path).write_text(json.dumps(obj,ensure_ascii=False,indent=2,default=str,allow_nan=False),encoding='utf-8')


def stock_code(r):
    m=str(r['Market']).lower(); c=str(r['Code']).zfill(6)
    if (m=='sh' and c.startswith(('60','68'))) or (m=='sz' and c.startswith(('00','30'))) or (m=='bj' and c.startswith(('43','83','87','92'))):
        return m+c
    return None


def freeze_tdx(shared,out,end):
    """Freeze only market raw records, not user's settings/chat/credentials."""
    target=out/'data/tdx.parquet'
    if target.exists():
        return pd.read_parquet(target),json.loads((out/'data/tdx-manifest.json').read_text(encoding='utf-8'))
    uri=(shared/'output/desktop/data/stock.db').as_uri()+'?mode=ro'
    records=[]; evidence=[]; lhb=[]
    with sqlite3.connect(uri,uri=True) as c:
        c.execute('PRAGMA query_only=ON'); c.execute('BEGIN')
        query="""SELECT date,params,payload,as_of,fetched_at FROM resolve_records
                 WHERE dataset='raw.tdx.day' AND finalized=1 AND intraday_draft=0
                 AND date>='2022-01-01' AND date<=? ORDER BY date,params"""
        for i,(day,params,payload,as_of,fetched) in enumerate(c.execute(query,(end,))):
            rows=json.loads(gzip.decompress(base64.b64decode(payload)))
            count=0
            for r in rows:
                code=stock_code(r)
                if code is None: continue
                if r['Date']!=day: raise ValueError('Raw TDX payload date mismatch')
                name=r.get('Name',''); count+=1
                records.append((day,code,r['Open'],r['High'],r['Low'],r['Close'],
                    r['Volume']/100,r['AmountYuan'],r['PrevClose'],
                    'ST' in name.upper(), '退' in name, name.startswith(('N','C'))))
            evidence.append(dict(date=day,params=params,rows=count,as_of=as_of,fetched_at=fetched,
                                 sha256=hashlib.sha256(payload.encode()).hexdigest()))
            if i%200==0: print('freeze TDX',i,day,len(records),flush=True)
        # Use raw LHB records and only single-day reasons; do not treat absent listings as zero.
        for day,payload in c.execute("SELECT date,payload FROM resolve_records WHERE dataset='raw.eastmoney-lhb' AND finalized=1 AND date<=?",(end,)):
            j=json.loads(gzip.decompress(base64.b64decode(payload)))
            seen=set()
            for r in (j.get('result') or {}).get('data',[]):
                reason=r.get('EXPLANATION','')
                if '三' in reason or '连续' in reason: continue
                code=str(r.get('SECURITY_CODE',''))
                if not code: continue
                symbol=('sh' if code.startswith('6') else 'sz')+code
                net=r.get('BILLBOARD_NET_AMT'); key=(day,symbol,net)
                if net is None or key in seen: continue
                seen.add(key); lhb.append(dict(date=day,symbol=symbol,lhb_net=float(net),reason=reason))
        c.rollback()
    f=pd.DataFrame.from_records(records,columns=['date','symbol','open','high','low','close','volume','amount','prev_close','is_st','delisting','ipo_name'])
    if f.duplicated(['date','symbol']).any(): raise ValueError('Duplicate stock raw packages: resolve explicitly')
    f['symbol']=f.symbol.astype('category'); f.to_parquet(target,index=False)
    info=dict(source=str(shared/'output/desktop/data/stock.db'),read_only=True,
              input_end=end,records=evidence,rows=len(f),date_min=f.date.min(),date_max=f.date.max(),symbols=f.symbol.nunique())
    dump(out/'data/tdx-manifest.json',info)
    pd.DataFrame(lhb,columns=['date','symbol','lhb_net','reason']).to_csv(out/'data/lhb-local.csv',index=False)
    return f,info


def load_bars(shared,out,end='2026-11-30'):
    out.mkdir(parents=True,exist_ok=True); (out/'data').mkdir(exist_ok=True)
    tdx,meta=freeze_tdx(shared,out,end)
    if meta['input_end']!=end: raise ValueError('Frozen end mismatch: use a fresh output directory')
    daily=shared/'assets/research/replay/data/daily'
    manifest=json.loads((daily/'manifest.json').read_text(encoding='utf-8'))
    source_paths=set()
    for request in manifest['requests']:
        if request.get('kind')!='bars' or request['end']<'2022-01-01' or request['start']>end: continue
        for item in request['files']:
            if item['path'].endswith('.parquet'): source_paths.add((daily/item['path']).resolve())
    updates=shared/'output/research/daily-updates-production'
    um=json.loads((updates/'manifest.json').read_text(encoding='utf-8'))
    published=[]
    for day,record in um.get('days',{}).items():
        if record.get('status')!='published' or not '2022-01-01'<=day<=end: continue
        root=updates/record['attempt']/'1d'
        for item in record['files']:
            if item['path'].endswith('/1d/manifest.json') and digest(updates/item['path'])!=item['sha256']:
                raise ValueError('Published daily manifest hash mismatch')
        published.extend(sorted(root.rglob('*.parquet')))
    # No current universe, no latest adjusted history, no recursive scan of staging.
    paths=sorted(source_paths)
    columns=['symbol','date','open','high','low','close','volume','amount','quality','adjustment','volume_unit','amount_unit']
    frames=[]; audits=[]; files=[]
    for year in range(2022,2027):
        lo=f'{year}-01-01'; hi=min(f'{year}-12-31',end)
        selected=[p for p in paths if f'year={year}' in str(p)]
        later=[p for p in published if f'year={year}' in str(p)]
        tick=[]
        for batch,replace in [(selected,False),(later,True)]:
            if not batch: continue
            f=ds.dataset([str(p) for p in batch],format='parquet').to_table(columns=columns,
                    filter=(ds.field('date')>=lo)&(ds.field('date')<=hi)).to_pandas()
            if f.duplicated(['date','symbol']).any(): raise ValueError('Duplicate active TickFlow shard')
            if not set(f.adjustment)=={'none'} or not set(f.volume_unit)=={'hands'} or not set(f.amount_unit)=={'yuan'}:
                raise ValueError('Unknown raw price/volume/amount units')
            if replace and tick:
                tick[0]=tick[0][~tick[0].date.isin(f.date.unique())]
            tick.append(f)
            files.extend(dict(path=str(p),sha256=digest(p),bytes=p.stat().st_size) for p in batch)
        f=pd.concat(tick,ignore_index=True) if tick else pd.DataFrame(columns=columns)
        g=tdx[tdx.date.between(lo,hi)].copy()
        merged=g.merge(f,on=['date','symbol'],how='left',suffixes=('','_tick'),validate='one_to_one')
        present=merged.close_tick.notna()
        same=present.copy()
        for k in ['open','high','low','close']:
            same &= (merged[k]-merged[k+'_tick']).abs()<=.011
        same &= merged.quality.eq('ok')
        audit=dict(year=year,tdx_rows=len(g),tick_rows=len(f),matched=int(present.sum()),
                   price_match=int(same.sum()),price_conflict=int((present&~same).sum()),
                   tdx_only=int((~present).sum()),tick_only=int(len(f)-present.sum()),
                   volume_median_ratio=float((merged.loc[same,'volume']/merged.loc[same,'volume_tick'].replace(0,np.nan)).median()))
        audits.append(audit)
        for k in ['open','high','low','close','volume','amount']:
            merged.loc[same,k]=merged.loc[same,k+'_tick']
        merged['tickflow_used']=same
        frames.append(merged[list(g.columns)+['tickflow_used']])
        print('reconciled',audit,flush=True)
    frame=pd.concat(frames,ignore_index=True).sort_values(['symbol','date'],kind='stable').reset_index(drop=True)
    frame['symbol']=frame.symbol.astype('category')
    dates=sorted(frame.date.unique()); frame['day']=pd.Categorical(frame.date,categories=dates,ordered=True).codes
    valid=(frame.volume>0)&(frame.amount>0)&(frame.open>0)&(frame.close>0)&(frame.high>=frame[['open','close']].max(axis=1))&(frame.low<=frame[['open','close']].min(axis=1))&(frame.low>0)&(frame.prev_close>0)
    frame['valid']=valid
    frame['age']=valid.groupby(frame.symbol,observed=True).cumsum().astype('int32')
    frame['eligible']=valid&(frame.age>=60)&~frame.is_st&~frame.delisting&~frame.ipo_name
    info=dict(tdx={k:v for k,v in meta.items() if k!='records'},reconciliation=audits,
              tickflow_manifest_sha256=digest(daily/'manifest.json'),files=files,
              rows=len(frame),symbols=int(frame.symbol.nunique()),days=len(dates),first=dates[0],last=dates[-1],
              valid=int(valid.sum()),st=int(frame.is_st.sum()),delisting=int(frame.delisting.sum()),
              young=int((frame.age<60).sum()),eligible=int(frame.eligible.sum()))
    dump(out/'input-manifest.json',info)
    pd.DataFrame(audits).to_csv(out/'reconciliation.csv',index=False)
    return frame,dates,info
