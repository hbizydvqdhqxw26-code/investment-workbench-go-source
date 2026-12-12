"""Cross-language acceptance against current checkout's real Go entry point."""
import json
import os
from pathlib import Path
import subprocess
import sys

import numpy as np
import pandas as pd
from indicators import features
from test_study import bars
from data import digest,dump


def verify(out):
    here=Path(__file__).resolve().parent; repo=here.parents[3]
    f=bars(420); f['raw_close']=f.close/2; f['prev_close']=f.raw_close.shift(1)
    f.loc[50:52,['open','high','low','close']]=10.
    f.loc[67,'amount']=np.nan; f.loc[69,'volume']=np.nan
    env=os.environ.copy();env['GOCACHE']=str(out/'go-cache')
    p=subprocess.run(['go','run',str(here/'oracle.go')],cwd=repo/'src/marketdata',env=env,
                     input=f.to_json(orient='records',double_precision=15),text=True,capture_output=True)
    if p.returncode: raise RuntimeError(p.stderr)
    g=json.loads(p.stdout); computed=features(f); checks=[]
    for key in ['td_yellow','td_yellow_out','td_orange','td_bottom_confirm','boxz_breakout','boxz_resonance',
                'pvol_heap_wma5','pvol_is_heap','pvol_heap_wma5_up','fish_xys0','fish_xys1','fish_xys2','fish_cys13','fish_gold']:
        expected=np.array(g[key],dtype=float); actual=computed[key].to_numpy()
        np.testing.assert_allclose(actual,expected,atol=1e-8,rtol=1e-9,err_msg=key,equal_nan=True)
        checks.append(dict(field=key,bars=len(f),max_abs_error=float(np.nanmax(abs(actual-expected)))))
    record=dict(source_sha256=digest(repo/'src/marketdata/screener/source_indicators.go'),checks=checks,status='passed')
    dump(out/'parity.json',record); print(json.dumps(record),flush=True)
    return record


if __name__=='__main__': verify(Path(sys.argv[1]).resolve())
