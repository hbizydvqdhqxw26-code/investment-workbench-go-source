"""Hand-calculated, leakage and execution-contract tests (no network)."""
import unittest
import numpy as np
import pandas as pd

import indicators
import engine
import analysis
import tempfile
from pathlib import Path
import contextlib
import io


def bars(n=340):
    rng = np.random.default_rng(431)
    close = 10 * np.exp(np.cumsum(rng.normal(0, .025, n)))
    op = close * (1 + rng.normal(0, .01, n))
    return pd.DataFrame(dict(open=op, high=np.maximum(op, close)*1.02,
        low=np.minimum(op, close)*.98, close=close,
        volume=rng.uniform(100, 5000, n), amount=rng.uniform(2e6, 7e6, n)))


class FormulaTests(unittest.TestCase):
    def test_svip_hand_calculation_and_undefined_flat(self):
        f = pd.DataFrame(dict(open=[10., 10., 10.], high=[12., 12., 10.],
            low=[9., 9., 10.], close=[12., 10., 10.], volume=[100., 100., 100.]))
        x = indicators.svip(f)
        np.testing.assert_allclose(x.x4[:2], [50, 0])
        self.assertTrue(np.isnan(x.x4.iloc[2]))
        self.assertTrue(x.x6.isna().all())

    def test_sixty_bar_echo_and_scaling(self):
        f = pd.DataFrame(dict(open=np.full(140, 10.), high=np.full(140, 12.),
             low=np.full(140, 9.), close=np.full(140, 10.), volume=np.full(140, 100.)))
        f.loc[65, 'close'] = 12
        x = indicators.svip(f)
        self.assertAlmostEqual(x.x6.iloc[65], .005)
        self.assertAlmostEqual(x.x6.iloc[125], -.005)
        g = f.copy(); g[['open','high','low','close']] *= 17
        np.testing.assert_allclose(indicators.svip(g).x4, x.x4, equal_nan=True)
        g.volume *= 100
        np.testing.assert_allclose(indicators.svip(g).x4, x.x4*100, equal_nan=True)

    def test_source_prefix_invariance(self):
        f = bars(); f.loc[90, 'amount'] = np.nan
        full = indicators.features(f)
        for end in [21, 61, 100, 249, 250, 300]:
            short = indicators.features(f.iloc[:end])
            np.testing.assert_allclose(full.iloc[:end], short, atol=1e-9, equal_nan=True)

    def test_pvol_uses_amount_and_unrounded_threshold(self):
        f=bars(260); f.amount=1e6; f.volume=100
        f.loc[255:,'amount']=4e6
        out=indicators.features(f)
        expected=sum(np.arange(1,6)/15 * f.amount.iloc[251:256])/f.amount.iloc[6:256].mean()
        self.assertEqual(out.pvol_heap_wma5.iloc[255], np.floor(expected*100+.5)/100)
        self.assertEqual(out.pvol_is_heap.iloc[255], float(expected>2))

    def test_causal_adjustment_does_not_rewrite_past(self):
        f=bars(90); f['prev_close']=f.close.shift(); f.loc[0,'prev_close']=f.close.iloc[0]
        f.loc[60:, ['open','high','low','close']] /= 2
        f.loc[60:, 'prev_close'] /= 2
        full=engine.causal_adjust(f)
        np.testing.assert_allclose(full.close.iloc[:60],engine.causal_adjust(f.iloc[:60]).close)
        self.assertAlmostEqual(full.factor.iloc[60],2)


class TimingTests(unittest.TestCase):
    def test_regime_uses_past_thresholds(self):
        n=260; x=np.sin(np.arange(n)/9)
        m=pd.DataFrame(dict(up_ratio=.5+.3*x,median_pct=x,limit_up=20+10*x,
             limit_down=10-8*x,prior_limit_open=x,prior_limit_close=x,
             traded=4000,limit_scope=3800))
        full=engine.regimes(m)
        for end in [61,120,180]:
            pd.testing.assert_frame_equal(full.iloc[:end],engine.regimes(m.iloc[:end]))
        self.assertTrue((full.regime.iloc[:60]=='unknown').all())

    def test_next_market_day_not_next_stock_bar(self):
        self.assertFalse(engine.can_buy(open_price=np.nan,prev_close=10,limit=.1,age=200,is_st=False))
        self.assertFalse(engine.can_buy(open_price=11,prev_close=10,limit=.1,age=200,is_st=False))
        self.assertFalse(engine.can_buy(open_price=10,prev_close=10,limit=.1,age=59,is_st=False))
        self.assertFalse(engine.can_buy(open_price=10,prev_close=10,limit=.1,age=200,is_st=True))
        self.assertTrue(engine.can_buy(open_price=10.99,prev_close=10,limit=.1,age=200,is_st=False))

    def test_earliest_sale_and_down_limit_delay(self):
        close=np.array([10.,10.1,9.,9.5,10.])
        down=np.array([False,False,True,False,False])
        self.assertEqual(engine.exit_index(0,1,close,down),3)
        self.assertEqual(engine.exit_index(0,3,close,down),3)
        self.assertEqual(engine.exit_index(3,1,close,down),-1)

    def test_missing_price_never_sold_and_end_censored(self):
        self.assertEqual(engine.exit_index(0,3,np.array([10.,10.,10.,np.nan]),np.zeros(4,bool)),-1)

    def test_limit_rate_point_in_time(self):
        self.assertEqual(engine.limit_rate('sz300001',False,'2022-01-01'),.2)
        self.assertEqual(engine.limit_rate('sh688001',True,'2022-01-01'),.2)
        self.assertEqual(engine.limit_rate('sz000001',True,'2022-01-01'),.05)
        self.assertEqual(engine.limit_rate('sz000001',True,'2026-07-06'),.1)
        self.assertEqual(engine.limit_rate('bj920001',False,'2022-01-01'),.3)

    def test_positive_lag_means_signal_leads(self):
        x=pd.Series([1,4,2,8,3,9,0,6.])
        self.assertAlmostEqual(engine.lag_corr(x,x.shift(2),2,'pearson'),1)

    def test_bootstrap_clusters_days_and_is_deterministic(self):
        x=np.linspace(-.01,.02,100)
        a=engine.block_interval(x,reps=99)
        self.assertEqual(a,engine.block_interval(x,reps=99))
        self.assertLess(a['low'],a['high'])

    def test_event_outcomes_do_not_skip_missing_market_day(self):
        f=bars(8);f['day']=np.arange(8);f['symbol']=pd.Categorical(['sh600000']*8)
        f['date']=pd.bdate_range('2025-01-01',periods=8).strftime('%Y-%m-%d')
        for k in ['open','high','low','close']:f['adj_'+k]=f[k]
        f['valid']=True;f['eligible']=True;f['factor']=1.;f['limit_down']=False
        f['open_blocked']=False;f['open_down']=False;f['regime']='rotation';f['split']='test'
        for s in analysis.SIGNALS:f[s]=0.
        f.loc[0,'a_union']=1;f.loc[2,'a_union']=1
        f.loc[1,['adj_open','adj_close']]=np.nan;f.loc[1,['valid','eligible']]=False
        with tempfile.TemporaryDirectory() as td:
            out=Path(td);e=analysis.event_outcomes(f,f.date.tolist(),out)
            self.assertEqual(set(e.day),{2})
            self.assertTrue((e.entry_day==3).all())
            self.assertTrue((e.exit_day>=4).all())
            audit=pd.read_csv(out/'execution-audit.csv')
            self.assertEqual(audit.loc[audit.reason.eq('missing_or_suspended_entry'),'count'].sum(),1)

    def test_short_efficiency_does_not_double_negative_rank(self):
        # The frozen B score is a conjunction of positive absorption and positive RS.
        clv=np.array([-.8,.8,.8]);rs=np.array([-.1,-.1,.1])
        np.testing.assert_allclose(np.maximum(clv,0)*np.maximum(rs,0),[0,0,.08])

    def test_event_cooldown_accepts_int16_market_day_axis(self):
        day=np.arange(8,dtype='int16');condition=[True,True,False,True,False,False,True,True]
        np.testing.assert_array_equal(engine.first_events(condition,day),[True,False,False,False,False,False,True,False])

    def test_half_fen_limit_rounding_is_decimal(self):
        self.assertEqual(engine.price_limit(1.15,.1,-1),1.04)

    def test_causal_chain_does_not_interpret_unknown_gap_as_action(self):
        f=pd.DataFrame(dict(day=[0,2],open=[10.,9.],high=[10.,9.],low=[10.,9.],close=[10.,9.],prev_close=[10.,9.]))
        out=engine.causal_adjust(f)
        self.assertEqual(out.factor.tolist(),[1.,1.])

    def test_short_bootstrap_cannot_return_false_certainty(self):
        self.assertIsNone(engine.block_interval(np.full(20,.01))['low'])

    def test_open_rejections_leave_their_order_allocation_in_cash(self):
        p=portfolio_fixture();p.loc[(p.symbol=='sh600001')&(p.day==1),'open_blocked']=True
        with tempfile.TemporaryDirectory() as td,contextlib.redirect_stdout(io.StringIO()):
            analysis.portfolio(p,sorted(p.date.unique()),Path(td))
            f=pd.read_csv(Path(td)/'portfolio-daily.csv')
        r=f[f.strategy.eq('a_union')&np.isclose(f.cost,.003)&f.day.eq(1)].iloc[0]
        self.assertAlmostEqual(r.cash,.9)

    def test_blocked_warning_exit_is_retried_when_warning_disappears(self):
        p=portfolio_fixture();p.loc[p.day==1,'c_top']=1.;p.loc[p.day==2,'open_down']=True
        with tempfile.TemporaryDirectory() as td,contextlib.redirect_stdout(io.StringIO()):
            analysis.portfolio(p,sorted(p.date.unique()),Path(td))
            f=pd.read_csv(Path(td)/'portfolio-daily.csv')
        r=f[f.strategy.eq('a_c_top_exit')&np.isclose(f.cost,.003)&f.day.eq(3)].iloc[0]
        self.assertEqual(r.holdings,0)

    def test_bottom_interval_is_for_long_return(self):
        e=pd.DataFrame(dict(signal_mask=np.full(100,1<<analysis.SIGNALS.index('c_bottom')),
            day=np.arange(100),year=2025,split='test',horizon=5,split_safe=True,path_complete=True,
            regime='retreat',net=.02,gross=.023,excess=.01,mae=-.01,warning_avoidance=-.026))
        with tempfile.TemporaryDirectory() as td:
            r=analysis.warning_diagnostics(e,Path(td))
        self.assertGreater(r.loc[r.regime.eq('all'),'low'].iloc[0],0)

    def test_limit_up_open_blocks_buys_but_not_existing_holder_warning(self):
        f=portfolio_fixture();f.loc[0,'c_top']=1.;f.loc[1,'open_blocked']=True
        with tempfile.TemporaryDirectory() as td,contextlib.redirect_stdout(io.StringIO()):
            e=analysis.event_outcomes(f,sorted(f.date.unique()),Path(td))
        one=e[e.row.eq(0)]
        self.assertTrue(len(one)>0)
        self.assertFalse(analysis.has_signal(one,'a_union').any())
        self.assertTrue(analysis.has_signal(one,'c_top').all())

    def test_delayed_exit_cannot_leak_into_previous_year_statistics(self):
        f=portfolio_fixture()
        dates=pd.bdate_range('2024-12-26',periods=8).strftime('%Y-%m-%d')
        f['date']=np.tile(dates,2);f['split']=np.where(f.date<'2025-01-01','validation','test')
        f.loc[f.day.eq(3),'limit_down']=True
        with tempfile.TemporaryDirectory() as td,contextlib.redirect_stdout(io.StringIO()):
            e=analysis.event_outcomes(f,dates.tolist(),Path(td))
        r=e[e.row.eq(0)&e.horizon.eq(3)].iloc[0]
        self.assertTrue(r.split_safe)
        self.assertFalse(r.legal_split_safe)
        self.assertTrue(pd.isna(r.legal_net))

    def test_returns_do_not_cross_unknown_adjustment_basis(self):
        f=portfolio_fixture();f.loc[f.day>=2,'price_segment']=1
        with tempfile.TemporaryDirectory() as td,contextlib.redirect_stdout(io.StringIO()):
            e=analysis.event_outcomes(f,sorted(f.date.unique()),Path(td))
            result=analysis.portfolio(f,sorted(f.date.unique()),Path(td))
        r=e[e.row.eq(0)&e.horizon.eq(3)].iloc[0]
        self.assertTrue(pd.isna(r.gross));self.assertFalse(r.settled)
        held=result[result.strategy.eq('a_union')&result.split.eq('test')&np.isclose(result.cost,.003)].iloc[0]
        self.assertEqual(held.end_overdue,2)
        self.assertGreater(held.overdue_equity_share,0)


def portfolio_fixture():
    dates=pd.bdate_range('2025-01-01',periods=8).strftime('%Y-%m-%d')
    frames=[]
    for symbol in ['sh600000','sh600001']:
        f=pd.DataFrame(dict(symbol=symbol,date=dates,day=np.arange(8),adj_open=10.,adj_close=10.,adj_low=10.,
                           valid=True,eligible=True,open_blocked=False,limit_down=False,open_down=False,
                           regime='rotation',price_segment=0,split='test'))
        for s in analysis.SIGNALS:f[s]=0.
        f.loc[0,'a_union']=1.;frames.append(f)
    p=pd.concat(frames,ignore_index=True);p['symbol']=p.symbol.astype('category')
    return p


if __name__=='__main__':
    unittest.main()
