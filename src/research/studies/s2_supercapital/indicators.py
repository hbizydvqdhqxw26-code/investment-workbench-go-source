"""Pinned source_indicators.go replica; observed bars in, causal features out.

NaN is unknown. Call separately across unknown market gaps; verified non-trading
slots may be compacted by the caller, as in Go. Amount is yuan, volume is hands.
"""
import numpy as np
import pandas as pd


def shift(x, n=1):
    out=np.full(len(x),np.nan)
    if n<len(x):
        out[n:]=np.asarray(x)[:-n]
    return out


def mean(x, n):
    """Same left-to-right addition order as sourceSum, not partial windows."""
    x=np.asarray(x); out=np.full(len(x),np.nan)
    if len(x)>=n:
        total=np.zeros(len(x)-n+1)
        for k in range(n):
            total += x[k:k+len(total)]
        out[n-1:]=total/n
    return out


def ema(x,n):
    # sourceEMA(..., warmup=0): unavailable input emits NaN, retains accumulator.
    out=np.full(len(x),np.nan); a=2/(n+1); acc=np.nan
    for i,v in enumerate(x):
        if np.isfinite(v):
            acc=v if np.isnan(acc) else a*v+(1-a)*acc
            out[i]=acc
    return out


def round_js(x, scale=1e10):
    return np.floor(np.asarray(x)*scale+.5)/scale


def round_go(x, scale=1e10):
    x=np.asarray(x)*scale
    return np.sign(x)*np.floor(np.abs(x)+.5)/scale


def svip(f):
    o,h,l,c,v=(f[k].to_numpy(float) for k in ['open','high','low','close','volume'])
    den=2*(h-l)-np.abs(c-o)
    valid=(den>0)&(h>=np.maximum(o,c))&(l<=np.minimum(o,c))&(v>=0)
    x4=np.divide(v*(c-o),den,out=np.full(len(f),np.nan),where=valid)
    x6=(x4-shift(x4,60))/10000
    fast,slow=ema(x6,10),ema(x6,60)
    diff=fast-slow
    gold=np.where(np.isfinite(diff)&np.isfinite(shift(diff)),
                  ((diff>0)&(shift(diff)<=0)).astype(float),np.nan)
    return pd.DataFrame(dict(x4=x4,x6=x6,svip_ema10=fast,svip_ema60=slow,
        svip_diff=diff,svip_gold=gold,svip_norm=diff/mean(v,60)),index=f.index)


def features(f):
    o,h,l,c,v,a=(f[k].to_numpy(float) for k in ['open','high','low','close','volume','amount'])
    n=len(f); out=svip(f)
    ma={k:mean(c,k) for k in [3,5,7,10,13,20,21]}
    m5,m10,m20=ma[5],ma[10],ma[20]
    diff=round_js(m5-m10); deathdiff=round_js(m10-m5)
    d5=round_js(m5-shift(m5)); d20=round_js(m20-shift(m20))
    yellow=np.full(n,np.nan); yellow_out=yellow.copy(); bottom=yellow.copy(); orange=yellow.copy()
    ly=lg=ld=lr=-1; py=po=False
    pc,pv=shift(c),shift(v)
    for i in range(n):
        gold=bool(i>0 and diff[i]>0 and diff[i-1]<=0)
        death=bool(i>0 and deathdiff[i]>0 and deathdiff[i-1]<=0)
        if gold or (c[i]>m5[i] and diff[i]>0 and d5[i]>0): ly=i
        if death or (c[i]<m5[i] and c[i]<o[i] and round_js(c[i]-pc[i]*.99)<0): lg=i
        if death: ld=i
        rebound=(d5[i]>0 and h[i]>m5[i] and c[i]>o[i] and
                 np.isfinite(v[i]) and np.isfinite(pv[i]) and v[i]>pv[i] and round_js(c[i]-pc[i]*1.01)>0)
        rec=gold or rebound
        if rec: lr=i
        gy=i-lg if lg>=0 else 99999; rr=i-lr if lr>=0 else 99999
        y=ly>=0 and i-ly<gy
        org=diff[i]<0 and ld>=0 and (i-ld<rr or (lr>ld and d5[i]<0))
        if np.isfinite(diff[i]): yellow[i],yellow_out[i],orange[i]=y,py and not y,org
        if all(np.isfinite(z) for z in [d20[i],o[i],h[i],v[i],pv[i]]):
            bottom[i]=po and not org and rec and c[i]>m20[i] and d20[i]>0
        py,po=y,org
    out['td_yellow']=yellow; out['td_yellow_out']=yellow_out
    out['td_orange']=orange; out['td_bottom_confirm']=bottom
    out['td_yellow_in']=np.where(np.isfinite(yellow)&np.isfinite(shift(yellow)),
                                ((yellow==1)&(shift(yellow)==0)).astype(float),np.nan)
    upper=pd.Series(shift(h)).rolling(15,min_periods=15).max().to_numpy()
    lower=pd.Series(shift(l)).rolling(15,min_periods=15).min().to_numpy()
    vol5=mean(shift(v),5)
    spread=np.max(np.vstack([ma[k] for k in [3,5,7,13,21]]),axis=0)/np.min(np.vstack([ma[k] for k in [3,5,7,13,21]]),axis=0)
    with np.errstate(divide='ignore',invalid='ignore'):
        width=(upper-lower)/lower
        breakout=(width<=.2)&(c>upper)&(v/vol5>2)
    boxvalid=np.isfinite(width)&np.isfinite(c)&np.isfinite(v)&(vol5>0)
    out['boxz_breakout']=np.where(boxvalid,breakout.astype(float),np.nan)
    out['boxz_resonance']=np.where(boxvalid&np.isfinite(spread),(breakout&(spread<1.03)).astype(float),np.nan)
    out['volume_ratio5']=v/vol5
    weighted=np.full(n,np.nan)
    if n>=5:
        total=np.zeros(n-4)
        for k in range(5): total+=a[k:k+n-4]*((k+1)/15)
        weighted[4:]=total
    heap=weighted/mean(a,250)
    out['pvol_heap_raw']=heap
    out['pvol_heap_wma5']=round_js(heap,100)
    out['pvol_is_heap']=np.where(np.isfinite(heap),(heap>2).astype(float),np.nan)
    out['pvol_heap_wma5_up']=np.where(np.isfinite(heap)&np.isfinite(shift(heap)),(heap>=shift(heap)).astype(float),np.nan)
    out['pvol_signal']=np.where(np.isfinite(out.pvol_heap_wma5_up),((heap>2)&(heap>=shift(heap))).astype(float),np.nan)
    wy1=(2*c+h+l)/3
    wy4=ema(ema(ema(wy1,3),3),3)
    x0=(wy4/shift(wy4)-1)*100
    x1,x2=mean(x0,2),mean(x0,3)
    fish=np.full(n,np.nan); armed=False
    for i in range(n):
        if not all(np.isfinite(x[i]) for x in [x0,x1,x2]):
            armed=False; continue
        df=round_go(x1[i]-x2[i]); gold=False
        ready=i>0 and all(np.isfinite(z) for z in [x0[i-1],x1[i-1],x2[i-1],c[i],c[i-1],o[i]])
        if df<=0: armed=True
        elif df>=.02:
            if armed and ready:
                gold=round_go(x1[i]-x1[i-1])>=.05 and round_go(x0[i]-x0[i-1])>=.10 and (c[i]>c[i-1] or c[i]>o[i])
            armed=False
        if ready: fish[i]=gold
    for name,x in [('fish_xys0',x0),('fish_xys1',x1),('fish_xys2',x2),('fish_gold',fish)]: out[name]=x
    raw=f['raw_close'].to_numpy(float) if 'raw_close' in f else c
    ok=(raw>0)&(c>0)&(v>0)&(a>0)
    costnum=np.where(ok,a/100*(c/raw),np.nan)
    costvol=np.where(ok,v,np.nan)
    cost=ema(costnum,13)/ema(costvol,13)
    out['fish_cys13']=np.where(ok,round_js((c/cost-1)*100,100),np.nan)
    span=h-l
    clv=np.divide(2*c-h-l,span,out=np.zeros(n),where=span>0)
    body=np.divide(c-o,span,out=np.zeros(n),where=span>0)
    # Flat bars carry zero geometric direction, unlike SVIP's undefined 0/0.
    for k in [5,10]:
        out[f'clv{k}']=mean(v*clv,k)/mean(v,k)
        out[f'body{k}']=mean(v*body,k)/mean(v,k)
    out['ma10_break']=np.where(np.isfinite(m10)&np.isfinite(shift(m10)),((c<m10)&(pc>=shift(m10))).astype(float),np.nan)
    out['upper_wick']=np.divide(h-np.maximum(o,c),span,out=np.zeros(n),where=span>0)
    out['yellow_run']=pd.Series(yellow==1).groupby(pd.Series(yellow!=1).cumsum()).cumsum().to_numpy()
    return out
