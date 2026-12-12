"""Market states, event samples, blocked bootstrap and cash portfolio replay."""
from pathlib import Path
import json
import math

import numpy as np
import pandas as pd

from data import dump
from engine import causal_adjust,regimes,block_interval,bh_adjust,first_events,price_limit
from indicators import features

SOURCE_SIGNALS=['td_yellow_in','td_bottom_confirm','boxz_breakout','boxz_resonance','pvol_signal','fish_gold']
SIGNALS=SOURCE_SIGNALS+['a_union','a_filter','a_strict','svip_gold','b_svip_raw','b_svip','b_short5','b_short10',
                       'c_bottom','c_top','td_yellow_out','ma10_break']
FACTORS=['x4','x6','svip_ema10','svip_ema60','svip_gold','svip_norm','short5','short10']
CONTROLS=['pvol_heap_wma5','fish_xys0','fish_xys1','fish_xys2','fish_cys13']


def market_and_features(panel,dates,out):
    p=panel.copy(); code=p.symbol.astype(str)
    p['rate']=np.where(code.str.startswith('bj'),.3,np.where(code.str.startswith(('sh68','sz30')),.2,
                      np.where(p.is_st & (p.date<'2026-07-06'),.05,.1)))
    upper=price_limit(p.prev_close,p.rate,1)
    lower=price_limit(p.prev_close,p.rate,-1)
    p['limit_up']=p.valid&(p.close>=upper-.001)&~p.ipo_name
    p['limit_down']=p.valid&(p.close<=lower+.001)&~p.ipo_name
    p['open_blocked']=p.valid&(p.open>=upper-.001)
    p['open_down']=p.valid&(p.open<=lower+.001)
    p['pct']=(p.close/p.prev_close-1)*100
    p.loc[~p.valid,'pct']=np.nan
    g=p.groupby('symbol',observed=True,sort=False)
    consecutive=g.day.diff().eq(1)
    yesterday=(g.limit_up.shift().eq(True)&g.eligible.shift().eq(True)&consecutive)
    p['prior_open']=np.where(yesterday&p.valid,(p.open/p.prev_close-1)*100,np.nan)
    p['prior_close']=np.where(yesterday&p.valid,p.pct,np.nan)
    streak=np.zeros(len(p),dtype='int16'); days=p.day.to_numpy();zt=(p.limit_up&p.eligible).to_numpy()
    for _,idx in g.indices.items():
        last=0; prev=-2
        for i in idx:
            last=(last+1 if days[i]==prev+1 else 1) if zt[i] else 0
            streak[i]=last; prev=days[i]
    p['streak']=streak
    valid=p[p.valid]
    m=valid.groupby('day').agg(traded=('symbol','size'),median_pct=('pct','median'),
        up=('pct',lambda x:int((x>0).sum())),down=('pct',lambda x:int((x<0).sum())),
        prior_limit_open=('prior_open','mean'),prior_limit_close=('prior_close','mean'),height=('streak','max'))
    eligible=p[p.eligible]
    lim=eligible.groupby('day').agg(limit_up=('limit_up','sum'),limit_down=('limit_down','sum'),limit_scope=('symbol','size'))
    m=m.join(lim).reindex(range(len(dates)));m['date']=dates
    m['up_ratio']=m.up/(m.up+m.down);m['up_down_ratio']=m.up/m.down.replace(0,np.nan)
    m=regimes(m);m.to_csv(out/'market-daily.csv',index=False)
    records=[]; leakage=[]; total=0
    # Each unknown missing session interrupts the formula chain. No implicit suspension imputation.
    for number,(symbol,group) in enumerate(p.groupby('symbol',observed=True,sort=False)):
        rows=group[group.valid].copy()
        if rows.empty: continue
        adjusted=causal_adjust(rows)
        for segment,seg in adjusted.groupby((adjusted.day.diff().fillna(1)>1).cumsum(),sort=False):
            calculated=features(seg)
            if number%300==0 and len(seg)>260:
                end=len(seg)-17
                short=features(seg.iloc[:end])
                np.testing.assert_allclose(calculated.iloc[:end],short,atol=1e-8,equal_nan=True)
                leakage.append(dict(symbol=symbol,cutoff=str(seg.date.iloc[end-1]),rows=end,status='pass'))
            calculated['price_segment']=segment
            for k in ['open','high','low','close']: calculated['adj_'+k]=seg[k].to_numpy()
            calculated['factor']=seg.factor.to_numpy()
            excess=seg.pct.to_numpy()-m.median_pct.reindex(seg.day).to_numpy()
            for win in [5,10]:
                rs=pd.Series(excess).rolling(win,min_periods=win).sum().to_numpy()/100
                calculated[f'rs{win}']=rs
                calculated[f'short{win}']=np.maximum(calculated[f'clv{win}'],0)*np.maximum(rs,0)
            calculated['index']=seg.index
            records.append(calculated.reset_index(drop=True));total+=len(seg)
        if number%500==0: print('features',number,symbol,total,flush=True)
    calc=pd.concat(records,ignore_index=True).set_index('index');del records
    for col in calc:
        p[col]=calc[col].reindex(p.index).astype('float32')
    del calc
    p['regime']=pd.Categorical(m.regime.reindex(p.day).to_numpy(),categories=['unknown','advance','rotation','retreat'])
    p['split']=pd.Categorical(np.where(p.date<'2024-01-01','train',np.where(p.date<'2025-01-01','validation','test')),
                              categories=['train','validation','test'])
    # Same eligibility and controls-ready population for B comparisons.
    ready=p.eligible & p[CONTROLS+['svip_norm','short5','short10']].notna().all(axis=1)
    for col,signal in [('svip_diff','b_svip_raw'),('svip_norm','b_svip'),('short5','b_short5'),('short10','b_short10')]:
        candidate=p[col].where(ready)
        percentile=candidate.groupby(p.day).rank(method='average',pct=True)
        p[signal]=(ready & (percentile>.9) & (candidate>0)).astype('float32')
    union=p[SOURCE_SIGNALS].eq(1).any(axis=1)
    p['a_union']=union.astype('float32')
    p['a_filter']=(union&p.regime.ne('retreat')).astype('float32')
    p['a_strict']=(union&(p.regime.ne('retreat')|((p.pvol_heap_raw>3)&(p.rs5>0)))).astype('float32')
    cold=p.regime.eq('retreat')&(p.clv5>.25)&(p.rs5>0)
    was_hot=m.regime.eq('advance').rolling(5,min_periods=1).max().reindex(p.day).to_numpy()>0
    fading=m.score.diff().lt(0).reindex(p.day).to_numpy()
    top=was_hot & fading &(p.volume_ratio5>1.5)&((p.close<p.open)|(p.upper_wick>.4)|((p.yellow_run>=5)&(p.pct<1)))
    for name,condition in [('c_bottom',cold),('c_top',top)]:
        signal=np.zeros(len(p),dtype='float32')
        cond=np.asarray(condition)&p.eligible.to_numpy()
        for _,idx in p.groupby('symbol',observed=True,sort=False).indices.items():
            signal[idx]=first_events(cond[idx],days[idx])
        p[name]=signal
    p['ready_b']=ready
    dump(out/'leakage.json',dict(prefix_checks=leakage,thresholds='past 120 sessions shifted 1',
        adjustment='forward-only reference close chain',future_columns_used_as_features=False))
    return p,m


def event_outcomes(p,dates,out,cost=.003):
    """One outcome per stock/date/horizon; signal bitmask avoids duplicating trades."""
    n=len(dates);records=[];lead=[];audit=[]
    years=np.array([int(d[:4]) for d in dates],dtype='int16')
    masks=np.zeros(len(p),dtype='int32')
    for bit,signal in enumerate(SIGNALS):
        masks |= (p[signal].eq(1)&p.eligible&p.regime.ne('unknown')).to_numpy(dtype='int32')<<bit
    for number,(symbol,g) in enumerate(p.groupby('symbol',observed=True,sort=False)):
        idx=g.index.to_numpy(); day=g.day.to_numpy(int)
        def aligned(col,dtype=float,fill=np.nan):
            a=np.full(n,fill,dtype=dtype);a[day]=g[col].to_numpy();return a
        close=aligned('adj_close');op=aligned('adj_open');lo=aligned('adj_low')
        valid=aligned('valid',bool,False)
        segment=aligned('price_segment') if 'price_segment' in g else np.where(valid,0,np.nan)
        down=aligned('limit_down',bool,False);op_block=aligned('open_blocked',bool,False)
        elig=aligned('eligible',bool,False);open_down=aligned('open_down',bool,False)
        # First sellable market close from each date, without consulting it when selecting the signal.
        next_exit=np.full(n,-1,int);next_good=-1
        for d in range(n-1,-1,-1):
            if valid[d] and not down[d] and np.isfinite(close[d]): next_good=d
            next_exit[d]=next_good
        next_sell_open=np.full(n,-1,int);next_good=-1
        for d in range(n-1,-1,-1):
            if valid[d] and not open_down[d] and np.isfinite(op[d]):next_good=d
            next_sell_open[d]=next_good
        selected=g.loc[masks[idx]!=0].copy()
        d=selected.day.to_numpy(int);row_idx=selected.index.to_numpy();entry=d+1
        reason=np.full(len(d),'filled',dtype=object)
        reason[entry>=n]='right_censored_entry';safe=np.minimum(entry,n-1)
        reason[(entry<n)&(~valid[safe]|~np.isfinite(op[safe]))]='missing_or_suspended_entry'
        reason[(entry<n)&valid[safe]&op_block[safe]]='opening_limit_up'
        reason[(entry<n)&valid[safe]&~op_block[safe]&~elig[safe]]='st_ipo_or_delisting_entry'
        for bit,signal in enumerate(SIGNALS):
            select=(masks[row_idx]&(1<<bit))!=0
            reasons=reason.copy()
            if signal in ['c_top','td_yellow_out','ma10_break']:
                reasons[(entry<n)&valid[safe]&np.isfinite(op[safe])]='sellable_open'
                reasons[(entry<n)&valid[safe]&open_down[safe]]='sell_delayed_limit_down'
            for label,count in zip(*np.unique(reasons[select],return_counts=True)):
                audit.append((signal,str(label),int(count)))
        warning_bits=sum(1<<SIGNALS.index(s) for s in ['c_top','td_yellow_out','ma10_break'])
        local_masks=masks[row_idx].copy()
        # A warning concerns already-owned shares: buy limit/next-day ST gates do not apply.
        local_masks[reason!='filled'] &= warning_bits
        local_masks[(entry>=n)|~valid[safe]|~np.isfinite(op[safe])] = 0
        filled=local_masks!=0;selected=selected.iloc[np.where(filled)[0]]
        d=d[filled];row_idx=row_idx[filled];entry=d+1;local_masks=local_masks[filled]
        for horizon in [1,2,3,5]:
            use=d+horizon<n;dd=d[use];rr=row_idx[use];ee=dd+1;target=dd+horizon
            if len(dd)==0:continue
            legal=dd+max(2,horizon);ex=next_exit[np.minimum(legal,n-1)].copy();ex[legal>=n]=-1
            same=segment[target]==segment[ee]
            mtm=np.where(same,close[target]/op[ee]-1,np.nan)
            mins=np.full(len(dd),np.inf);complete=np.ones(len(dd),bool)
            for step in range(1,horizon+1):
                mins=np.fmin(mins,lo[dd+step]);complete &= valid[dd+step]&(segment[dd+step]==segment[ee])
            ex_safe=np.maximum(ex,0);settled=(ex>=0)&(segment[ex_safe]==segment[ee])
            legal_split=settled&(years[ex_safe]==years[dd])
            sell=next_sell_open[ee];can_sell=(sell>=0)&(sell<=target)&(segment[np.maximum(sell,0)]==segment[ee])
            avoidance=np.where(can_sell,(op[np.maximum(sell,0)]-close[target])/op[ee]-.003,0.)
            avoidance[~same]=np.nan
            r=pd.DataFrame(dict(row=rr.astype('int32'),signal_mask=local_masks[use],day=dd.astype('int16'),
                year=years[dd],split=selected.split.to_numpy()[use],regime=selected.regime.to_numpy()[use],
                horizon=np.full(len(dd),horizon,dtype='int8'),entry_day=ee.astype('int16'),exit_day=ex.astype('int16'),
                delay=np.where(ex>=0,ex-legal,-1).astype('int16'),settled=settled,legal_split_safe=legal_split,split_safe=years[target]==years[dd],
                gross=mtm.astype('float32'),net=(mtm-cost).astype('float32'),
                ideal_close=(close[target]/close[dd]-1).astype('float32'),gap=(op[ee]/close[dd]-1).astype('float32'),
                legal_net=np.where(legal_split,close[ex_safe]/op[ee]-1-cost,np.nan).astype('float32'),
                warning_avoidance=avoidance.astype('float32'),warning_sellable=can_sell,
                mae=np.where(complete,mins/op[ee]-1,np.nan).astype('float32'),path_complete=complete))
            records.append(r)
        traditional={name:day[g[name].eq(1)] for name in ['td_yellow_out','ma10_break','svip_gold']}
        for signal in ['c_top','c_bottom','b_short5']:
            for row in selected[(local_masks&(1<<SIGNALS.index(signal)))!=0].itertuples():
                for trad,arr in traditional.items():
                    future=arr[(arr>=row.day)&(arr<=row.day+10)]
                    lead.append(dict(symbol=symbol,signal=signal,day=int(row.day),split=str(row.split),regime=str(row.regime),
                        comparator=trad,lead_days=int(future[0]-row.day) if len(future) else np.nan,
                        complete_window=row.day+10<n and years[min(row.day+10,n-1)]==years[row.day],matched=bool(len(future))))
        if number%1000==0: print('events',number,len(records),flush=True)
    e=pd.concat(records,ignore_index=True);del records
    e['split']=e.split.astype('category');e['regime']=e.regime.astype('category')
    # Equal-weight eligible market buy-and-hold from same next open, not contemporaneous index return.
    benchmark=market_benchmark(p,len(dates))
    for h in [1,2,3,5]:
        mask=e.horizon.eq(h);e.loc[mask,'benchmark']=e.loc[mask,'day'].map(benchmark[h])
    e['excess']=e.gross-e.benchmark
    e.to_parquet(out/'events.parquet',index=False)
    pd.DataFrame(lead).to_csv(out/'lead-times.csv',index=False)
    a=pd.DataFrame(audit,columns=['signal','reason','count']).groupby(['signal','reason'])['count'].sum().reset_index()
    a.to_csv(out/'execution-audit.csv',index=False)
    return e


def has_signal(e,name):
    return (e.signal_mask.to_numpy() & (1<<SIGNALS.index(name)))!=0


def market_benchmark(p,n):
    values={h:[] for h in [1,2,3,5]}
    for _,g in p.groupby('symbol',observed=True,sort=False):
        day=g.day.to_numpy(int);op=np.full(n,np.nan);cl=op.copy();ok=np.zeros(n,bool)
        op[day]=g.adj_open;cl[day]=g.adj_close
        ok[day]=(g.eligible&~g.open_blocked).to_numpy()
        for h in values:
            ds0=day[(day+h<n)&g.eligible.to_numpy()]
            ds0=ds0[ok[ds0+1]]
            segment=np.full(n,np.nan);segment[day]=g.price_segment if 'price_segment' in g else 0
            ret=np.where(segment[ds0+h]==segment[ds0+1],cl[ds0+h]/op[ds0+1]-1,np.nan)
            values[h].append(pd.DataFrame({'day':ds0,'r':ret}))
    return {h:pd.concat(v).groupby('day').r.mean().to_dict() for h,v in values.items()}


def summaries(e,out):
    rows=[]
    # Required forward labels remain diagnostic; actual legal settlement tables are also emitted.
    for signal in SIGNALS:
      selected=e[e.split_safe&has_signal(e,signal)]
      for grouping in [['split','regime','horizon'],['year','regime','horizon'],['split','horizon']]:
        for keys,g in selected.groupby(grouping,observed=True,sort=True):
            r=g.net.dropna();wins=r[r>0];losses=r[r<0]
            if len(r)==0:continue
            # Equal-signal-date endpoint series: explicitly not a traded equity curve.
            daily=g.groupby('day').net.mean();interval=block_interval(daily,reps=999)
            rec=dict(zip(grouping,keys));rec['table']='signal_'+'_'.join(grouping);rec['signal']=signal
            rec.update(n=len(r),signal_days=len(daily),win=float((r>0).mean()),mean=float(r.mean()),
                median=float(r.median()),payoff=float(wins.mean()/-losses.mean()) if len(wins) and len(losses) else np.nan,
                profit_factor=float(wins.sum()/-losses.sum()) if len(losses) else np.nan,
                p10=float(r.quantile(.1)),worst=float(r.min()),mae_p10=float(g.mae.quantile(.1)),
                legal_mean=float(g.legal_net.mean()),legal_win=float((g.legal_net.dropna()>0).mean()),
                unresolved=int((~g.settled).sum()),delayed=int((g.delay>0).sum()),
                ideal_mean=float(g.ideal_close.mean()),gap_mean=float(g.gap.mean()),excess_mean=float(g.excess.mean()),
                stress60_mean=float(r.mean()-.003),stress100_mean=float(r.mean()-.007),
                day_mean=interval['mean'],ci_low=interval['low'],ci_high=interval['high'],p=interval['p'])
            rows.append(rec)
    result=pd.DataFrame(rows);result['q']=bh_adjust(result.p)
    result.to_csv(out/'stratified-results.csv',index=False)
    return result


def paired_comparisons(e,out):
    rows=[]
    comparisons=[('A_filter','a_filter','a_union'),('A_strict','a_strict','a_union'),
                 ('B_short5','b_short5','b_svip'),('B_short10','b_short10','b_svip'),
                 ('C_bottom','c_bottom','svip_gold')]
    for name,new,old in comparisons:
        for split in ['train','validation','test','2025','2026']:
            for h in [1,2,3,5]:
                split_mask=e.year.eq(int(split)) if split.isdigit() else e.split.eq(split)
                subset=e[split_mask&e.horizon.eq(h)&e.split_safe]
                if subset.empty:continue
                # Absolute policy returns first, then a common benchmark cancels exactly.
                # Cash excess is -benchmark, never fabricated zero excess.
                for cost in [.003,.006]:
                    new_events=subset[has_signal(subset,new)];old_events=subset[has_signal(subset,old)]
                    a=new_events.groupby('day').gross.mean()-cost
                    b=old_events.groupby('day').gross.mean()-cost
                    days=np.arange(int(subset.day.min()),int(subset.day.max())+1)
                    difference=a.reindex(days,fill_value=0)-b.reindex(days,fill_value=0)
                    record=dict(comparison=name,split=split,horizon=h,cost=cost,new=new,old=old,metric='absolute_policy_difference',
                                **block_interval(difference))
                    rows.append(record)
    r=pd.DataFrame(rows);r['q']=r.groupby('split').p.transform(lambda p:bh_adjust(p))
    r.to_csv(out/'paired-comparisons.csv',index=False);return r


def correlations(p,out):
    rows=[];sources=['x4','x6','svip_ema10','svip_ema60','svip_gold']
    # Per-security Pearson/Spearman, calendar-aligned lag; summarize correlations equally by stock.
    values={}
    for i,(symbol,g) in enumerate(p.groupby('symbol',observed=True,sort=False)):
        if len(g)<300:continue
        g=g.set_index('day').reindex(range(int(g.day.min()),int(g.day.max())+1))
        x=g[sources].where(g.eligible.eq(True),axis=0).to_numpy(float)
        for lag in range(-5,6):
            y=g[CONTROLS].shift(-lag).to_numpy(float)
            ok=np.isfinite(x).all(axis=1)&np.isfinite(y).all(axis=1);n=int(ok.sum())
            if n<60:continue
            both=np.column_stack([x[ok],y[ok]])
            with np.errstate(invalid='ignore',divide='ignore'):
                pear=np.corrcoef(both,rowvar=False)[:len(sources),len(sources):]
                spear=np.corrcoef(pd.DataFrame(both).rank().to_numpy(),rowvar=False)[:len(sources),len(sources):]
            for a,source in enumerate(sources):
                for b,target in enumerate(CONTROLS):
                    if np.isfinite(pear[a,b]):
                        values.setdefault((source,target,lag),[]).append((pear[a,b],spear[a,b],n))
        if i%1000==0:print('correlations',i,flush=True)
    for (source,target,lag),v in values.items():
        a=np.asarray(v)
        rows.append(dict(source=source,target=target,lag=lag,stocks=len(v),pairs=int(a[:,2].sum()),
            pearson_mean=float(a[:,0].mean()),pearson_median=float(np.median(a[:,0])),
            spearman_mean=float(a[:,1].mean()),spearman_median=float(np.median(a[:,1]))))
    result=pd.DataFrame(rows);result.to_csv(out/'correlation-matrix.csv',index=False)
    return result


def residual_alpha(p,e,out):
    """OLS trained once before 2025; no fitted OOS residualization or scaling."""
    rows=[];coefficients=[]
    for h in [1,3,5]:
        outcomes=e[e.horizon.eq(h)&e.split_safe].drop_duplicates('row').set_index('row')
        sample=p.loc[outcomes.index,CONTROLS+['svip_norm','short5','split','day']].copy()
        sample['y']=outcomes.excess
        sample=sample.dropna()
        train=sample.split.eq('train').to_numpy();test=sample.split.eq('test').to_numpy()
        if train.sum()<100:continue
        controls=sample[CONTROLS].to_numpy(float)
        mu=controls[train].mean(axis=0);sigma=controls[train].std(axis=0);sigma[sigma==0]=1
        z=np.column_stack([np.ones(len(sample)),np.clip((controls-mu)/sigma,-10,10)])
        y=sample.y.to_numpy(float)
        baseline=np.linalg.lstsq(z[train],y[train],rcond=None)[0]
        pred=z@baseline
        for factor in ['svip_norm','short5']:
            x=sample[factor].to_numpy(float);xm=x[train].mean();xs=x[train].std()
            standardized=np.clip((x-xm)/(xs if xs else 1),-10,10)
            nuisance=np.linalg.lstsq(z[train],standardized[train],rcond=None)[0]
            residual=standardized-z@nuisance
            design=np.column_stack([z,residual]);beta=np.linalg.lstsq(design[train],y[train],rcond=None)[0]
            predicted=design@beta
            for split in ['train','validation','test']:
                use=sample.split.eq(split).to_numpy()
                if use.sum()==0:continue
                daily=pd.DataFrame(dict(day=sample.day.to_numpy()[use],improvement=(y[use]-pred[use])**2-(y[use]-predicted[use])**2))
                stats=block_interval(daily.groupby('day').improvement.mean())
                rows.append(dict(factor=factor,horizon=h,split=split,n=int(use.sum()),
                    coefficient=float(beta[-1]),residual_ic=float(np.corrcoef(residual[use],y[use]-pred[use])[0,1]),
                    baseline_mse=float(np.mean((y[use]-pred[use])**2)),augmented_mse=float(np.mean((y[use]-predicted[use])**2)),**stats))
            coefficients.append(dict(factor=factor,horizon=h,control_mean=mu.tolist(),control_std=sigma.tolist(),
                factor_mean=float(xm),factor_std=float(xs),nuisance=nuisance.tolist(),baseline=baseline.tolist(),beta=beta.tolist()))
    r=pd.DataFrame(rows);r['q']=bh_adjust(r.p);r.to_csv(out/'residual-alpha.csv',index=False)
    dump(out/'frozen-regression.json',coefficients);return r


def portfolio(p,dates,out):
    """Cash-funded five sleeves; each stock held at most once; exits never invented."""
    n=len(dates);symbols=list(p.symbol.cat.categories);ns=len(symbols)
    si=p.symbol.cat.codes.to_numpy();di=p.day.to_numpy(int)
    def matrix(col,dtype=float,fill=np.nan):
        a=np.full((n,ns),fill,dtype=dtype);a[di,si]=p[col].to_numpy();return a
    op=matrix('adj_open');cl=matrix('adj_close');valid=matrix('valid',bool,False)
    eligible=matrix('eligible',bool,False);blocked=matrix('open_blocked',bool,False)
    down=matrix('limit_down',bool,False);odown=matrix('open_down',bool,False)
    segment=matrix('price_segment')
    masks={s:matrix(s,bool,False) for s in ['a_union','a_filter','a_strict','b_svip','b_short5','b_short10','c_bottom','c_top','td_yellow_out','ma10_break']}
    # float NaNs cast to True: explicitly require ==1 rather than bool cast.
    for s in masks: masks[s][:]=False;masks[s][di,si]=p[s].eq(1).to_numpy()
    known=matrix('regime',object,'unknown')!='unknown'
    traces=[];summ=[]
    variants=[('a_union','a_union',None),('a_filter','a_filter',None),('a_strict','a_strict',None),
              ('b_svip','b_svip',None),('b_short5','b_short5',None),('b_short10','b_short10',None),
              ('c_bottom','c_bottom',None),('a_c_top_exit','a_union','c_top'),
              ('a_yellow_exit','a_union','td_yellow_out'),('a_ma_exit','a_union','ma10_break')]
    for name,signal,warning in variants:
      for cost in [.003,.006,.010]:
        cash=np.full(5,.2);held={};last=np.full(ns,np.nan);turn=0.;fees=0.;buys=0;rejects=0;path=[]
        for d in range(n):
            preheld=set(held);available_cash=cash.copy()
            # Warning is observed yesterday; selling pre-existing shares at today's open.
            if d and warning:
                for stock,pos in list(held.items()):
                    pos['pending']=pos['pending'] or masks[warning][d-1,stock]
                    if pos['pending'] and d>pos['entry'] and valid[d,stock] and not odown[d,stock] and segment[d,stock]==pos['segment']:
                        value=pos['units']*op[d,stock];fee=value*cost/2
                        cash[pos['sleeve']]+=value-fee;turn+=value;fees+=fee;del held[stock]
            # One sleeve matures every five sessions. Delayed exits keep their capital occupied.
            if d:
                sleeve=d%5
                candidates=np.flatnonzero(masks[signal][d-1]&eligible[d-1]&known[d-1])
                candidates=np.array([s for s in candidates if s not in preheld],dtype=int)
                executable=candidates[eligible[d,candidates]&valid[d,candidates]&~blocked[d,candidates]&np.isfinite(op[d,candidates])]
                rejects+=len(candidates)-len(executable)
                selected=executable
                budget=available_cash[sleeve]
                if len(selected) and budget>1e-12:
                    each=budget/len(candidates)
                    for stock in selected:
                        value=each/(1+cost/2);fee=each-value
                        held[stock]=dict(units=value/op[d,stock],entry=d,due=d+4,sleeve=sleeve,
                                         segment=segment[d,stock],mark=op[d,stock],pending=False)
                        turn+=value;fees+=fee;buys+=1
                    cash[sleeve]-=each*len(selected)
            observed=valid[d]&np.isfinite(cl[d]);last[observed]=cl[d,observed]
            for stock,pos in list(held.items()):
                if valid[d,stock] and segment[d,stock]==pos['segment']:pos['mark']=cl[d,stock]
                if d>=pos['due'] and d>pos['entry'] and valid[d,stock] and not down[d,stock] and segment[d,stock]==pos['segment']:
                    value=pos['units']*cl[d,stock];fee=value*cost/2
                    cash[pos['sleeve']]+=value-fee;turn+=value;fees+=fee;del held[stock]
            marked=sum(pos['units']*pos['mark'] for stock,pos in held.items())
            overdue=[pos for pos in held.values() if d>=pos['due']]
            overdue_mark=sum(pos['units']*pos['mark'] for pos in overdue)
            value=float(cash.sum()+marked)
            path.append(dict(strategy=name,cost=cost,day=d,date=dates[d],equity=value,cash=float(cash.sum()),
                             holdings=len(held),turnover=turn,fees=fees,unresolved_mark=marked,
                             overdue=len(overdue),overdue_mark=overdue_mark))
        f=pd.DataFrame(path);traces.append(f)
        for split,left,right in [('train','2022-01-01','2023-12-31'),('validation','2024-01-01','2024-12-31'),('test','2025-01-01','2026-11-30'),('2025','2025-01-01','2025-12-31'),('2026','2026-01-01','2026-11-30'),('all',dates[0],dates[-1])]:
            selected=f[f.date.between(left,right)]
            if selected.empty:continue
            start=int(selected.day.iloc[0]);anchor=f.equity.iloc[start-1] if start else 1
            eq=np.r_[anchor,selected.equity.to_numpy()];ret=eq[-1]/eq[0]-1
            draw=eq/np.maximum.accumulate(eq)-1;dd=float(draw.min())
            years=len(selected)/242;annual=(eq[-1]/eq[0])**(1/years)-1
            summ.append(dict(strategy=name,cost=cost,split=split,return_=float(ret),annual=float(annual),maxdd=dd,
                calmar=float(annual/-dd) if dd<0 else np.nan,
                turnover=float(selected.turnover.iloc[-1]-(f.turnover.iloc[start-1] if start else 0)),
                fees=float(selected.fees.iloc[-1]-(f.fees.iloc[start-1] if start else 0)),
                end_holdings=int(selected.holdings.iloc[-1]),end_overdue=int(selected.overdue.iloc[-1]),
                overdue_equity_share=float(selected.overdue_mark.iloc[-1]/eq[-1]),
                terminal_zero_equity=float(selected.cash.iloc[-1]/anchor)))
        print('portfolio',name,cost,'equity',path[-1]['equity'],flush=True)
    pd.concat(traces,ignore_index=True).to_csv(out/'portfolio-daily.csv',index=False)
    r=pd.DataFrame(summ);r.to_csv(out/'portfolio-summary.csv',index=False);return r


def warning_diagnostics(e,out):
    rows=[]
    for name in ['c_top','c_bottom','td_yellow_out','ma10_break']:
      for split in ['train','validation','test','2025','2026']:
       for regime in ['advance','rotation','retreat','all']:
        split_mask=e.year.eq(int(split)) if split.isdigit() else e.split.eq(split)
        g=e[has_signal(e,name)&split_mask&e.horizon.eq(5)&e.split_safe&e.path_complete]
        if regime!='all':g=g[g.regime.eq(regime)]
        if len(g)==0:continue
        if name=='c_bottom':hit=(g.excess>0)&(g.net>0)
        else:hit=(g.mae<=-.05)
        # Top warning: existing-holder avoidance vs holding to T+5, not a short sale.
        avoid=g.warning_avoidance
        outcome=g.net if name=='c_bottom' else avoid
        ci=block_interval(pd.DataFrame({'day':g.day,'r':outcome}).groupby('day').r.mean())
        rows.append(dict(signal=name,split=split,regime=regime,n=len(g),false_positive=float((~hit).mean()),
            hit_rate=float(hit.mean()),mean_net=float(g.net.mean()),mean_excess=float(g.excess.mean()),
            avoidance_mean=float(avoid.mean()) if name!='c_bottom' else np.nan,**ci))
    result=pd.DataFrame(rows);result['q']=result.groupby('split').p.transform(lambda p:bh_adjust(p))
    result.to_csv(out/'warning-diagnostics.csv',index=False);return result


def external_flow_diagnostics(p,out):
    """Explicit unavailable cells + separately labeled single-day LHB cross section."""
    sources=['x4','x6','svip_ema10','svip_ema60','svip_gold']
    rows=[]
    for source in sources:
      for target in ['eastmoney_main_net','eastmoney_main_pct','margin_net','lhb_net']:
       for lag in range(-5,6):
        rows.append(dict(source=source,target=target,lag=lag,pearson=None,spearman=None,
            status='unavailable_longitudinal',stock_days=0,reason='network WinError 10013; local main_net missing; LHB only one date'))
    pd.DataFrame(rows).to_csv(out/'external-correlation-matrix.csv',index=False)
    lhb=pd.read_csv(out/'data/lhb-local.csv',dtype={'symbol':str})
    details=[]
    if len(lhb):
        # Conflicting single-day reason totals are not added: retain only unique amounts.
        counts=lhb.groupby(['date','symbol']).lhb_net.nunique()
        usable=counts[counts==1].index
        lhb=lhb.set_index(['date','symbol']).loc[usable].reset_index().drop_duplicates(['date','symbol'])
        joined=lhb.merge(p[['date','symbol']+sources],on=['date','symbol'],how='inner')
        for source in sources:
            a=joined[[source,'lhb_net']].dropna()
            if len(a)>=3 and (a.nunique()>1).all():
                details.append(dict(source=source,dates=int(joined.date.nunique()),stocks=len(a),
                    pearson=float(a[source].corr(a.lhb_net)),spearman=float(a[source].rank().corr(a.lhb_net.rank())),
                    interpretation='single-day selected LHB cross-section, not longitudinal validation or leading evidence'))
        joined.to_csv(out/'lhb-cross-section-input.csv',index=False)
    dump(out/'external-flow-coverage.json',dict(planned_stocks=40,online_attempted_stocks=1,
        observed_main_net_stock_days=0,observed_margin_net_stock_days=0,
        local_lhb_rows=len(lhb),local_lhb_dates=int(lhb.date.nunique()) if len(lhb) else 0,
        local_lhb_cross_section=details,probes=[
          dict(endpoint='stock_fund_flow_120d',code='600519',status='permission_denied',error='WinError 10013 (endpoint swallowed error into empty list)'),
          dict(endpoint='margin_trading',code='600519',status='permission_denied',error='WinError 10013'),
          dict(endpoint='fund_flow_backup',code='600519',status='permission_denied',error='WinError 10013'),
          dict(endpoint='daily_dragon_tiger',date='2026-11-27',status='permission_denied',error='WinError 10013')],
        missing=['30-50 stock longitudinal real fund flow sample','financing repayments to compute net purchases',
                 'historical float shares and turnover for C turnover variant','historical industry stratification'],
        reason='Do not multiply known socket denial into 40 redundant requests or fabricate zero data.'))


def environment_differences(e,out):
    """Regime differences use independent day clusters, not pseudo-independent stocks."""
    rows=[];rng=np.random.default_rng(20261201)
    for signal in SOURCE_SIGNALS+['a_union']:
      for split in ['train','validation','test']:
       for h in [1,3,5]:
        g=e[has_signal(e,signal)&e.split.eq(split)&e.horizon.eq(h)&e.split_safe]
        a=g[g.regime.eq('advance')].groupby('day').net.mean()
        b=g[g.regime.eq('retreat')].groupby('day').net.mean()
        # Block-resample the full date-indexed regime sums/counts, keeping gaps and clustering.
        if len(a)<20 or len(b)<20:continue
        lo=int(g.day.min());hi=int(g.day.max());idx=np.arange(lo,hi+1)
        av=a.reindex(idx).to_numpy();bv=b.reindex(idx).to_numpy();n=len(idx)
        sampled=(rng.integers(0,n,size=(999,int(np.ceil(n/20)),1))+np.arange(20))%n
        sampled=sampled.reshape(999,-1)[:,:n]
        with np.errstate(invalid='ignore'):
            boot=np.nanmean(av[sampled],axis=1)-np.nanmean(bv[sampled],axis=1)
        boot=boot[np.isfinite(boot)];delta=float(a.mean()-b.mean())
        rows.append(dict(signal=signal,split=split,horizon=h,advance_days=len(a),retreat_days=len(b),
            difference=delta,low=float(np.quantile(boot,.025)),high=float(np.quantile(boot,.975)),
            p=float((1+np.sum(abs(boot-delta)>=abs(delta)))/(len(boot)+1))))
    result=pd.DataFrame(rows);result['q']=result.groupby('split').p.transform(lambda p:bh_adjust(p))
    result.to_csv(out/'environment-differences.csv',index=False);return result
