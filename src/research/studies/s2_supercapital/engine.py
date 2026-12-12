"""Causal state and execution contracts."""
import numpy as np
import pandas as pd


def causal_adjust(f):
    """Forward ratio chain from raw official reference closes, never back-adjust."""
    f=f.copy(); c=f.close.to_numpy(float); p=f.prev_close.to_numpy(float)
    factor=np.ones(len(f))
    days=f.day.to_numpy() if 'day' in f else np.arange(len(f))
    for i in range(1,len(f)):
        if int(days[i])-int(days[i-1])!=1:
            factor[i]=1.  # New basis; callers must never compare returns across this gap.
        elif not (np.isfinite(p[i]) and p[i]>0 and c[i-1]>0):
            factor[i]=np.nan
        else:
            ratio=c[i-1]/p[i] if abs(c[i-1]-p[i])/c[i-1]>1e-4 else 1.
            factor[i]=factor[i-1]*ratio
    f['raw_close']=c; f['factor']=factor
    for k in ['open','high','low','close']: f[k]=f[k]*factor
    return f


def regimes(m):
    m=m.copy(); old=m.shift(1).rolling(120,min_periods=60)
    up_hi=old.up_ratio.quantile(.7); up_lo=old.up_ratio.quantile(.3)
    # Normalize limit counts against the known daily pool, never today's universe size.
    down_rate=m.limit_down/m.limit_scope.replace(0,np.nan)
    down_hi=down_rate.shift(1).rolling(120,min_periods=60).quantile(.8)
    ready=up_hi.notna()&m.prior_limit_close.notna()&(m.traded>=1000)
    hot=(m.up_ratio>=up_hi)&(m.median_pct>0)&(m.prior_limit_close>0)
    cold=((m.up_ratio<=up_lo)&(m.median_pct<0)) | ((down_rate>down_hi)&(m.prior_limit_close<0))
    m['regime']=np.where(~ready,'unknown',np.where(cold,'retreat',np.where(hot,'advance','rotation')))
    m['score']=m.up_ratio+(m.prior_limit_close.clip(-10,10)/100)-down_rate
    m['up_threshold']=up_hi; m['down_threshold']=up_lo
    m['down_limit_threshold']=down_hi
    return m


def limit_rate(code,is_st,day):
    if code.startswith(('bj','sh68')): return .3 if code.startswith('bj') else .2
    if code.startswith('sz30') and day>='2020-08-24': return .2
    if is_st and day<'2026-07-06': return .05
    return .1


def can_buy(open_price,prev_close,limit,age,is_st):
    upper=price_limit(prev_close,limit,1)
    return bool(np.isfinite(open_price) and open_price>0 and prev_close>0 and
                open_price<upper-.001 and age>=60 and not is_st)


def exit_index(signal_index,horizon,closes,down_limit):
    # A-share T+1 settlement: purchased on s+1, earliest sale s+2.
    for j in range(signal_index+max(2,horizon),len(closes)):
        if np.isfinite(closes[j]) and closes[j]>0 and not down_limit[j]: return j
    return -1


def lag_corr(x,y,lag,method):
    a=pd.concat([pd.Series(x).reset_index(drop=True),pd.Series(y).reset_index(drop=True).shift(-lag)],axis=1).dropna()
    if len(a)<3 or (a.nunique()<2).any(): return np.nan
    if method=='spearman': a=a.rank(method='average')
    return float(a.iloc[:,0].corr(a.iloc[:,1]))


def block_interval(x,reps=999,block=20,seed=20261201):
    x=np.asarray(x,float); x=x[np.isfinite(x)]; n=len(x)
    if n<3*block: return dict(n_days=n,mean=float(np.mean(x)) if n else None,low=None,high=None,p=None)
    rng=np.random.default_rng(seed)
    idx=(rng.integers(0,n,size=(reps,int(np.ceil(n/block)),1))+np.arange(block))%n
    samples=x[idx.reshape(reps,-1)[:,:n]].mean(axis=1)
    centered=samples-x.mean()
    p=(1+np.sum(np.abs(centered)>=abs(x.mean())))/(reps+1)
    return dict(n_days=n,mean=float(x.mean()),low=float(np.quantile(samples,.025)),high=float(np.quantile(samples,.975)),p=float(p))


def bh_adjust(p):
    p=np.asarray(p,float); result=np.full(len(p),np.nan); idx=np.where(np.isfinite(p))[0]
    order=idx[np.argsort(p[idx])]
    if len(order):
        q=p[order]*len(order)/np.arange(1,len(order)+1)
        result[order]=np.minimum.accumulate(q[::-1])[::-1].clip(0,1)
    return result


def first_events(condition,days,gap=5):
    result=np.zeros(len(days),bool);last=None;prior=False
    for i,(hit,day) in enumerate(zip(condition,days)):
        d=int(day)  # NumPy 2 refuses sentinel arithmetic outside int16's range.
        if hit and not prior and (last is None or d-last>=gap):
            result[i]=True;last=d
        prior=bool(hit)
    return result


def price_limit(prev_close,rate,direction):
    """Integer fen arithmetic, exact half-up at the exchange tick boundary."""
    fen=np.rint(np.asarray(prev_close)*100).astype('int64')
    percent=np.rint(np.asarray(rate)*100).astype('int64')
    return ((fen*(100+direction*percent)+50)//100)/100
