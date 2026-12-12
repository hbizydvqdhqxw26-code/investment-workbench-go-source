"""One-command frozen-input research runner. No product writes and no online calls."""
import argparse
import json
import platform
from pathlib import Path
import subprocess
import sys
import time

import pandas as pd

from data import load_bars,dump,digest
import analysis
from parity import verify


def main():
    ap=argparse.ArgumentParser(description=__doc__)
    ap.add_argument('--shared-root',type=Path,default=Path('D:/workspace/projects/2026-11_guanlan'))
    ap.add_argument('--output',type=Path,default=Path('output/research/s2-supercapital-study'))
    ap.add_argument('--stage',choices=['all','features','events','statistics','correlations','portfolio','report'],default='all')
    args=ap.parse_args();out=args.output.resolve();out.mkdir(parents=True,exist_ok=True)
    started=time.perf_counter();here=Path(__file__).resolve().parent
    repo=here.parents[3]
    if args.stage in ['all','features']:
        verify(out)
        f,dates,info=load_bars(args.shared_root.resolve(),out)
        f.to_parquet(out/'data/panel.parquet',index=False)
        p,m=analysis.market_and_features(f,dates,out)
        p.to_parquet(out/'features.parquet',index=False)
        dump(out/'feature-build.json',dict(sources={name:digest(here/name) for name in ['analysis.py','indicators.py','engine.py','data.py']},rows=len(p)))
    elif args.stage!='report':
        p=pd.read_parquet(out/'features.parquet');dates=sorted(p.date.unique())
    if args.stage in ['all','events']:
        e=analysis.event_outcomes(p,dates,out)
    elif args.stage in ['statistics']:
        e=pd.read_parquet(out/'events.parquet')
    if args.stage in ['all','statistics']:
        analysis.summaries(e,out)
        analysis.paired_comparisons(e,out)
        analysis.residual_alpha(p,e,out)
        analysis.warning_diagnostics(e,out)
        analysis.environment_differences(e,out)
        analysis.external_flow_diagnostics(p,out)
    if args.stage in ['all','correlations']: analysis.correlations(p,out)
    if args.stage in ['all','portfolio']: analysis.portfolio(p,dates,out)
    if args.stage in ['all','report']:
        from report import render
        render(out)
    meta=dict(stage=args.stage,seconds=round(time.perf_counter()-started,3),python=sys.executable,
        version=platform.python_version(),pandas=pd.__version__,
        code_commit=subprocess.run(['git','rev-parse','HEAD'],cwd=repo,text=True,capture_output=True).stdout.strip(),
        code_sha256={p.name:digest(p) for p in here.glob('*.py')})
    dump(out/f'run-{args.stage}.json',meta)
    print(json.dumps(meta,ensure_ascii=False),flush=True)


if __name__=='__main__':main()
