package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/capability"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/anomaly"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/breadth"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"go-stock/backend/apppath"
	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/models"
	"os"
	"strings"
	"sync"
	"time"

	// 内嵌 IANA 时区数据库，避免发行版二进制因找不到 GOROOT/lib/time/zoneinfo.zip
	// 导致 time.LoadLocation("Asia/Shanghai") 失败（loc 为 nil 时 Time.In 会 panic）
	_ "time/tzdata"

	"github.com/coocood/freecache"
	"github.com/duke-git/lancet/v2/convertor"
	"github.com/duke-git/lancet/v2/mathutil"
	"github.com/duke-git/lancet/v2/slice"
	"github.com/duke-git/lancet/v2/strutil"
	"github.com/robfig/cron/v3"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sync/singleflight"
)

const (
	historicalDataCleanupCron   = "CRON_TZ=Asia/Shanghai 0 30 2 * * *"
	stockTransactionCleanupCron = "CRON_TZ=Asia/Shanghai 0 0 3 * * *"
)

// App struct
type App struct {
	reviewRuns           sync.Map // report kind and date → *reviewRun
	reviewMu             sync.Mutex
	reviewClosing        bool
	reviewWG             sync.WaitGroup
	reviewDrained        chan struct{}
	chatRuns             sync.Map // turn ID → *sidebarTurn
	ctx                  context.Context
	restoreDatasetCommit func()
	cache                *freecache.Cache
	cron                 *cron.Cron
	cronEntrys           map[string]cron.EntryID
	cronEntrysMu         sync.Mutex
	stockAlertMu         sync.Mutex
	stockAlertLastSent   map[string]time.Time
	priceAtAlertReset    map[string]float64
}

// NewApp creates a new App application struct
func NewApp() *App {
	// main has migrated the data-owned tables before constructing App. Existing
	// databases are migrated by db.Init; this also covers a newly created table.
	if db.Dao != nil {
		if err := db.MigrateWatchlistUnique(db.Dao); err != nil {
			panic(err)
		}
	}
	cacheSize := 512 * 1024
	cache := freecache.NewCache(cacheSize)
	c := cron.New(cron.WithSeconds(), cron.WithLocation(market.TradingLocation), cron.WithChain(cron.Recover(cron.DefaultLogger)))
	c.Start()
	return &App{
		cache:              cache,
		cron:               c,
		cronEntrys:         make(map[string]cron.EntryID),
		stockAlertLastSent: make(map[string]time.Time),
		priceAtAlertReset:  make(map[string]float64),
	}
}

func (a *App) setCronEntry(key string, id cron.EntryID) {
	a.cronEntrysMu.Lock()
	a.cronEntrys[key] = id
	a.cronEntrysMu.Unlock()
}

func (a *App) getCronEntry(key string) (cron.EntryID, bool) {
	a.cronEntrysMu.Lock()
	id, exists := a.cronEntrys[key]
	a.cronEntrysMu.Unlock()
	return id, exists
}

func (a *App) removeCronEntry(key string) {
	a.cronEntrysMu.Lock()
	delete(a.cronEntrys, key)
	a.cronEntrysMu.Unlock()
}

// domReady is called after front-end resources have been loaded
func (a *App) domReady(ctx context.Context) {
	defer PanicHandler()
	defer func() {
		// 增加延迟确保前端已准备好接收事件
		go func() {
			time.Sleep(2 * time.Second)
			wailsEmit(a.ctx, "loadingMsg", "done")
		}()
	}()

	// 观澜构建在这里才显示隐藏建出的窗口（默认构建是空操作）：导航已完成，首帧就在。
	a.applyWindowChromeOnDomReady(ctx)

	updateBasicInfo()

	// Add your action here
	//定时更新数据
	config := data.GetSettingConfig()

	go func() {
		go data.NewMarketNewsApi().TelegraphList(30)
		go data.NewMarketNewsApi().GetSinaNews(30)
		go data.NewMarketNewsApi().TradingViewNews()

		a.registerRefreshIntervalTasks(config.RefreshInterval)
	}()

	//刷新基金净值信息
	go func() {
		if config.EnableFund {
			id, err := a.cron.AddFunc(fmt.Sprintf("@every %ds", 60), func() {
				MonitorFundPrices(a)
			})
			if err != nil {
				logger.SugaredLogger.Errorf("AddFunc error:%s", err.Error())
			} else {
				a.setCronEntry(cronBuiltinKey(cronBuiltinMonitor, "MonitorFundPrices"), id)
			}
		}
	}()

	if config.EnableNews {
		//go func() {
		//	ticker := time.NewTicker(time.Second * time.Duration(60))
		//	defer ticker.Stop()
		//	for range ticker.C {
		//		telegraph := refreshTelegraphList()
		//		if telegraph != nil {
		//			go wailsEmit(a.ctx, "telegraph", telegraph)
		//		}
		//	}
		//
		//}()

		id, err := a.cron.AddFunc(fmt.Sprintf("@every %ds", 60), func() {
			telegraph := refreshTelegraphList()
			if telegraph != nil {
				go wailsEmit(a.ctx, "telegraph", telegraph)
			}
		})
		if err != nil {
			logger.SugaredLogger.Errorf("AddFunc error:%s", err.Error())
		} else {
			a.setCronEntry(cronBuiltinKey(cronBuiltinNews, "refreshTelegraphList"), id)
		}

		go wailsEmit(a.ctx, "telegraph", refreshTelegraphList())
	}
	go MonitorStockPrices(a)
	if config.EnableFund {
		go MonitorFundPrices(a)
		go data.NewFundApi().AllFund()
	}
	// 等通达信官网盘后包发布后再补数，启动时也补最近已定稿日。
	go breadth.Prefetch(ctx, "")
	breadthAt := market.TDXDailyReadyMinute
	breadthCron := fmt.Sprintf("CRON_TZ=Asia/Shanghai 0 %d %d * * 1-5", breadthAt%60, breadthAt/60)
	a.registerBuiltinTask(cronBuiltinQuote, "prefetchCloseBreadth", breadthCron, func() {
		breadth.Prefetch(ctx, resolve.SystemClock().Today())
	})
	// 板块资金流向数据采集（交易日每300秒）
	go func() {
		// 启动时也要过交易窗口：凌晨启动的「采集」会把盘前时间戳写进当天，分时和日汇总都会把它当成当天数据
		if a.IsTradingTime() {
			data.CollectBoardFundScheduled(data.FundFlowBoardIndustry)
		}
		idBKFundFlow, err := a.cron.AddFunc(market.BoardFundCollectionSchedule, func() {
			if a.IsTradingTime() {
				data.CollectBoardFundScheduled(data.FundFlowBoardIndustry)
			}
		})
		if err != nil {
			logger.SugaredLogger.Errorf("AddFunc BKFundFlowFetchAndSave error:%s", err.Error())
		} else {
			a.setCronEntry(cronBuiltinKey(cronBuiltinQuote, "BKFundFlowFetchAndSave"), idBKFundFlow)
		}
	}()
	// 概念资金流向数据采集（交易日每300秒）
	go func() {
		if a.IsTradingTime() {
			data.CollectBoardFundScheduled(data.FundFlowBoardConcept)
		}
		idConceptFundFlow, err := a.cron.AddFunc(market.BoardFundCollectionSchedule, func() {
			if a.IsTradingTime() {
				data.CollectBoardFundScheduled(data.FundFlowBoardConcept)
			}
		})
		if err != nil {
			logger.SugaredLogger.Errorf("AddFunc ConceptFundFlowFetchAndSave error:%s", err.Error())
		} else {
			a.setCronEntry(cronBuiltinKey(cronBuiltinQuote, "ConceptFundFlowFetchAndSave"), idConceptFundFlow)
		}
	}()
	// 收盘后先按行业、概念各补采一次收盘观测，再汇总进日度表（fund_flow_daily）；
	// 同一交易日盘后重启时也补跑一次，覆盖错过 15:10 cron 的场景。
	a.registerBuiltinTask(cronBuiltinMaintenance, "FundFlowDailyRollup", "CRON_TZ=Asia/Shanghai 0 10 15 * * 1-5", func() {
		rollupFundFlowDaily()
	})
	go func() {
		if data.ShouldCatchUpFundFlowDaily(resolve.SystemClock()) {
			rollupFundFlowDaily()
		}
	}()
	// 期指持仓与基差归档（futures_position_daily）：东财 T 日约 17:30–20:00 更新，晚间分三次取；
	// 桌面晚上常不开，启动后 2 分钟再补一次，每次回取 120 个交易日，漏掉的日子一并补上。
	a.registerBuiltinTask(cronBuiltinMaintenance, "FuturesPositionArchiveEarly", "CRON_TZ=Asia/Shanghai 0 30 16,17 * * 1-5", archiveFuturesPositions)
	a.registerBuiltinTask(cronBuiltinMaintenance, "FuturesPositionArchive", "CRON_TZ=Asia/Shanghai 0 10,40 18,20,22 * * 1-5", archiveFuturesPositions)
	a.registerBuiltinTask(cronBuiltinMaintenance, "DailyChartRefresh", "CRON_TZ=Asia/Shanghai 0 30 16 * * 1-5", a.refreshDailyCharts)
	a.registerPostCloseReviewArchive(ctx)
	go func() {
		time.Sleep(2 * time.Minute)
		archiveFuturesPositions()
	}()
	// 盘中广度与四池计数每 5 分钟留存一行（intraday_market_sample），指标带据此做「昨同期」对比。
	a.registerBuiltinTask(cronBuiltinQuote, "IntradayMarketSample", data.IntradaySampleCron, func() {
		defer PanicHandler()
		data.RunIntradaySample()
	})
	// 动态板块定时求值与入池/出池状态机：由交易时钟驱动，盘中增量推送、午休暂停、盘后定稿重算一次。
	a.registerBuiltinTask(cronBuiltinQuote, "DynamicBoardTick", data.DynamicBoardTickCron, func() {
		defer PanicHandler()
		if _, err := data.RunDynamicBoardTick(a.ctx); err != nil {
			logger.SugaredLogger.Warnf("动态板块调度执行失败：%v", err)
		}
	})
	// 部委政策新闻归档（policy_news，永久保留）：每天两轮；启动 3 分钟后若错过了最近一轮就补一轮。
	a.registerBuiltinTask(cronBuiltinNews, "PolicyNewsArchive", data.PolicyArchiveCron, archivePolicyNews)
	go func() {
		time.Sleep(3 * time.Minute)
		if data.PolicyArchiveDue(time.Now()) {
			archivePolicyNews()
		}
	}()
	// 历史数据清理（每日凌晨2:30低峰执行一次，启动后也会补跑一次，详见 cleanHistoricalData）
	go func() {
		idHistoryClean, err := a.cron.AddFunc(historicalDataCleanupCron, func() {
			cleanHistoricalData()
		})
		if err != nil {
			logger.SugaredLogger.Errorf("AddFunc HistoricalDataCleanup error:%s", err.Error())
		} else {
			a.setCronEntry(cronBuiltinKey(cronBuiltinMaintenance, "HistoricalDataCleanup"), idHistoryClean)
		}
	}()
	// 启动后补跑一次历史数据清理：桌面应用夜里通常没运行，只靠凌晨 cron 会导致清理长期不执行
	// （实测 concept_fund_flow 因此积累了 180 万行、跨 3 个月）。延迟 1 分钟避开启动时的加载高峰。
	go func() {
		time.Sleep(time.Minute)
		cleanHistoricalData()
	}()
	// 分笔成交缓存清理（每日凌晨3点，保留最近1天）：该表高频写入，仅在启动时清理一次会导致
	// 长时间运行（不重启）时无限膨胀，进而让大表查询/清理持锁变长阻塞其他读写。
	go func() {
		idTxClean, err := a.cron.AddFunc(stockTransactionCleanupCron, func() {
			if err := db.ClearExpiredStockTransactionCache(); err != nil {
				logger.SugaredLogger.Errorf("ClearExpiredStockTransactionCache error:%s", err.Error())
			} else {
				logger.SugaredLogger.Infof("stock_transaction_cache cleanup done (keep last 1 day)")
			}
		})
		if err != nil {
			logger.SugaredLogger.Errorf("AddFunc StockTransactionCacheClean error:%s", err.Error())
		} else {
			a.setCronEntry(cronBuiltinKey(cronBuiltinMaintenance, "StockTransactionCacheClean"), idTxClean)
		}
	}()
	// 基础信息同步（启动一次 + 定时）
	go func() {
		go a.CheckStockBaseInfo(a.ctx)
		go syncAllStockInfo(a.ctx)

		a.registerBuiltinTask(cronBuiltinMaintenance, "CheckStockBaseInfo", "CRON_TZ=Asia/Shanghai 0 0 2 * * *", func() {
			a.CheckStockBaseInfo(a.ctx)
		})
		a.registerBuiltinTask(cronBuiltinMaintenance, "syncAllStockInfo", "CRON_TZ=Asia/Shanghai 30 05 8,12,20 * * *", func() {
			syncAllStockInfo(a.ctx)
		})
	}()
}

// ===== 定时任务登记（R-WB-226）=====
//
// cron 实例里每条任务都按 cronBuiltinKey 派生的 key 登记，形状统一为
// <来源>:<类型>:<键>；移除一律走 removeCronTaskEntry，key 找不到只记日志，不 panic
// （换 key 格式之后，运行中实例里的旧 key 必然不存在）。

// removeCronTaskEntry 按 key 移除 cron 任务并清理登记。key 不存在时只记日志并返回 false。
func (a *App) removeCronTaskEntry(key string) bool {
	id, ok := a.getCronEntry(key)
	if !ok {
		logger.SugaredLogger.Warnf("定时任务 entry key 不存在，跳过移除：%s", key)
		return false
	}
	a.cron.Remove(id)
	a.removeCronEntry(key)
	return true
}

// registerBuiltinTask 注册一条内置任务：按表达式起周期并把 entry id 登记到 key 上。
func (a *App) registerBuiltinTask(kind, name, expr string, fn func()) {
	key := cronBuiltinKey(kind, name)
	if _, ok := a.getCronEntry(key); ok {
		a.removeCronTaskEntry(key)
	}
	id, err := a.cron.AddFunc(expr, fn)
	if err != nil {
		logger.SugaredLogger.Errorf("AddFunc %s error:%s", name, err.Error())
		return
	}
	a.setCronEntry(key, id)
}

// registerRefreshIntervalTasks 注册/重注册按「刷新间隔」设置起周期的那一组任务。
//
// 这一组共用 settings 的 refresh_interval：MonitorStockPrices 按间隔本身，三条资讯按「间隔 + 10 秒」
// 错开，避免同一秒里四条一起打外网。启动（domReady）与改设置（UpdateConfig）都走这里——
// 旧实现改设置只重注册 MonitorStockPrices，另外三条会一直按启动时的旧周期跑，直到重启。
func (a *App) registerRefreshIntervalTasks(refreshInterval int64) {
	interval := refreshInterval
	if interval <= 0 {
		interval = 1
	}
	a.registerBuiltinTask(cronBuiltinMonitor, "MonitorStockPrices", fmt.Sprintf("@every %ds", interval), func() {
		MonitorStockPrices(a)
	})
	a.registerBuiltinTask(cronBuiltinNews, "GetNewTelegraph", fmt.Sprintf("@every %ds", interval+10), func() {
		// TelegraphList 是聚合版快讯（含来源去重），GetNewTelegraph 只取单一源
		news := data.NewMarketNewsApi().TelegraphList(30)
		if data.GetSettingConfig().EnablePushNews {
			go a.NewsPush(news)
		}
		go wailsEmit(a.ctx, "newTelegraph", news)
	})
	a.registerBuiltinTask(cronBuiltinNews, "newSinaNews", fmt.Sprintf("@every %ds", interval+10), func() {
		news := data.NewMarketNewsApi().GetSinaNews(30)
		if data.GetSettingConfig().EnablePushNews {
			go a.NewsPush(news)
		}
		go wailsEmit(a.ctx, "newSinaNews", news)
	})
	a.registerBuiltinTask(cronBuiltinNews, "tradingViewNews", fmt.Sprintf("@every %ds", interval+10), func() {
		news := data.NewMarketNewsApi().TradingViewNews()
		if data.GetSettingConfig().EnablePushNews {
			go a.NewsPush(news)
		}
		go wailsEmit(a.ctx, "tradingViewNews", news)
	})
}

// cleanHistoricalData 保留资金快照1交易日、异动15交易日、分钟/行情与快讯30日、最新股本原包。
// 资金快照删除前先汇总进永久保留的日度表 fund_flow_daily，汇总失败则不删（见 data.CleanOldData）。
// 政策新闻不再清理：研究框架的事件表需要长期保留，且每天两轮归档的数据量很小。
//
// 清理只挂在凌晨 cron 上并不可靠：桌面应用夜里通常没有运行，cron 就不会执行，
// 表会一直膨胀（实测 concept_fund_flow 积累了 180 万行、跨 3 个月）。
// 因此启动后也会补跑一次，与凌晨低峰清理形成双保险。
func cleanHistoricalData() {
	defer PanicHandler()
	removed, err := data.MaintainStorage(db.Dao, resolve.SystemClock())
	if err != nil {
		logger.SugaredLogger.Errorf("历史数据清理失败，保留原始数据：%v", err)
	}
	telegraph, links := data.NewMarketNewsApi().CleanOldTelegraph(30)
	logger.SugaredLogger.Infof(
		"历史数据清理：removed=%v, telegraph=%d(标签%d)",
		removed, telegraph, links)
}

// archiveFuturesPositions 归档期指持仓与基差；各品种的结果与失败原因由 data 包记日志。
func archiveFuturesPositions() {
	defer PanicHandler()
	data.NewFuturesPositionApi().ArchiveFuturesPositions()
}

// archivePolicyNews 抓取全部部委的政策新闻并入库；结果由 data 包记日志。
func archivePolicyNews() {
	defer PanicHandler()
	data.NewPolicyNewsApi().ArchivePolicyNews()
}

// rollupFundFlowDaily 先采集行业、概念收盘观测，再汇总进日度表；两类互不阻塞，失败记诊断日志。
func rollupFundFlowDaily() {
	defer PanicHandler()
	data.RunFundFlowDailyRollup()
}

func syncAllStockInfo(ctx context.Context) {
	defer PanicHandler()
	defer func() {
		go wailsEmit(ctx, "loadingMsg", "done")
	}()
	// 先取完整两页再替换：某页失败/为空时不动表（WB-STOCK-BASIC-DB-REPLACE-GO）。
	const pageSize = 3000
	rows, meta, err := collectAllStocks(pageSize, func(page int) *models.AllStocksResp {
		return data.NewStockDataApi().GetAllStocks(page, pageSize, "", models.TechnicalIndicators{})
	})
	if err != nil {
		logger.SugaredLogger.Errorf("获取全市场股票列表失败（all_stock_info 表未改动）：%s", err)
		return
	}
	// all_stock_info 只有这一个写入方，整表事务替换（带 50% 骤降守卫）。
	if err := replaceStockTable("all_stock_info", meta, rows); err != nil {
		return
	}
}
func (a *App) CheckStockBaseInfo(ctx context.Context) {
	defer PanicHandler()
	defer func() {
		go wailsEmit(ctx, "loadingMsg", "done")
	}()
	// 观澜自主运行：切断旧 go-stock fork HTTP 拉取，直接由通达信增量 upsert 承接 A/港/美基础信息校准，
	// 不清空老用户已有数据表。
	go tdxSyncAStock(a)
	go tdxSyncHKUSStock(a)
}

// syncStockBasicFromTdx 用通达信即时数据对 A 股基础信息做增量校准。
// 在 CheckStockBaseInfo 全量覆盖之后调用：通达信本地证券列表新股上市当天即可见，
// 以 upsert 方式补充全量 JSON 未及时覆盖的新上市/改名/退市股票。
func (a *App) syncStockBasicFromTdx() {
	defer PanicHandler()
	added, updated, err := data.NewTdxKLineApi().SyncStockBasicToDB()
	if err != nil {
		logger.SugaredLogger.Warnf("通达信同步股票基础信息失败:%s", err.Error())
		return
	}
	logger.SugaredLogger.Infof("通达信同步股票基础信息完成：新增 %d 条，更新 %d 条", added, updated)
}

// syncHKUSStockBasicFromTdx 用通达信扩展行情即时数据对港股/美股基础信息做增量校准。
func (a *App) syncHKUSStockBasicFromTdx() {
	defer PanicHandler()
	hkAdded, hkUpdated, usAdded, usUpdated, err := data.NewTdxKLineApi().SyncHKUSStockBasicToDB()
	if err != nil {
		logger.SugaredLogger.Warnf("通达信同步港美股基础信息失败:%s", err.Error())
		return
	}
	logger.SugaredLogger.Infof("通达信同步港美股基础信息完成：港股新增 %d 更新 %d，美股新增 %d 更新 %d",
		hkAdded, hkUpdated, usAdded, usUpdated)
}
func (a *App) NewsPush(news *[]models.Telegraph) {
	if news == nil || len(*news) == 0 {
		return
	}

	// 配置只需查询一次：循环内重复查 DB 会拖慢推送
	onlyPushRed := a.GetConfig().EnableOnlyPushRedNews

	// 仅在过滤模式下才需要关注列表；空名需过滤掉，否则 strings.Contains(s, "")==true 会命中所有新闻
	var stockNames []string
	if onlyPushRed {
		follows, err := data.NewStockDataApi().GetFollowList(0)
		if err != nil {
			logger.SugaredLogger.Warnf("新闻推送读取关注列表失败：%v", err)
		} else {
			stockNames = slice.FilterMap(follows, func(index int, item data.FollowedStock) (string, bool) {
				return item.Name, item.Name != ""
			})
		}
	}

	for _, telegraph := range *news {
		if onlyPushRed {
			if telegraph.IsRed || strutil.ContainsAny(telegraph.Content, stockNames) {
				go wailsEmit(a.ctx, "newsPush", telegraph)
			}
		} else {
			go wailsEmit(a.ctx, "newsPush", telegraph)
		}
		//go data.NewAlertWindowsApi("go-stock", telegraph.Source+" "+telegraph.Time, telegraph.Content, string(icon)).SendNotification()
		//}
	}
}

func refreshTelegraphList() *[]string {
	clsURL := "https://www.cls.cn/api/cache?app=CailianpressWeb&name=telegraph&os=web&sv=8.7.9"
	response, err := data.SharedHTTPClient.R().
		SetHeader("Referer", "https://www.cls.cn/").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36 Edg/120.0.0.0").
		Get(clsURL)
	if err != nil {
		return &[]string{}
	}
	res := map[string]any{}
	if err := json.Unmarshal(response.Body(), &res); err != nil {
		return &[]string{}
	}
	var telegraph []string
	if v, _ := convertor.ToInt(res["errno"]); v == 0 {
		if res["data"] == nil {
			return &[]string{}
		}
		dataMap, ok := res["data"].(map[string]any)
		if !ok {
			return &[]string{}
		}
		rollData, ok := dataMap["roll_data"].([]any)
		if !ok {
			return &[]string{}
		}
		for _, v := range rollData {
			news, ok := v.(map[string]any)
			if !ok {
				continue
			}
			content, _ := news["content"].(string)
			if content != "" {
				telegraph = append(telegraph, content)
			}
		}
	}
	return &telegraph
}

// tradingDayCache 港股/美股交易日判定的缓存（A 股交易日走 backend/data 的交易日历）。
var tradingDayCache = freecache.NewCache(64 * 1024)

func preCacheTradingDays() {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = ShanghaiTimezone
	}
	now := time.Now().In(loc)
	go func() {
		for i := -7; i <= 7; i++ {
			d := now.AddDate(0, 0, i)
			data.IsTradingDay(d)
		}
	}()
	go func() {
		for i := -7; i <= 7; i++ {
			d := now.AddDate(0, 0, i)
			isHKTradingDay(d)
		}
	}()
	go func() {
		est, _ := time.LoadLocation("America/New_York")
		for i := -7; i <= 7; i++ {
			d := now.AddDate(0, 0, i)
			if est != nil {
				d = d.In(est)
			}
			isUSTradingDay(d)
		}
	}()
}

// IsHKTradingTime 判断当前时间是否在港股交易时间内
func IsHKTradingTime(date time.Time) bool {
	date = date.In(market.TradingLocation)
	if !isHKTradingDay(date) {
		return false
	}

	hour, minute, _ := date.Clock()

	if (hour == 9 && minute >= 0) || (hour == 9 && minute <= 30) {
		return true
	}

	if (hour == 9 && minute > 30) || (hour >= 10 && hour < 12) || (hour == 12 && minute == 0) {
		return true
	}

	if (hour == 13 && minute >= 0) || (hour >= 14 && hour < 16) || (hour == 16 && minute == 0) {
		return true
	}

	if (hour == 16 && minute >= 0) || (hour == 16 && minute <= 10) {
		return true
	}
	return false
}

func isHKTradingDay(date time.Time) bool {
	date = date.In(market.TradingLocation)
	weekday := date.Weekday()
	dateStr := date.Format("2006-01-02")

	cacheKey := []byte("hk:" + dateStr)
	if cached, err := tradingDayCache.Get(cacheKey); err == nil {
		return string(cached) == "1"
	}

	if weekday == time.Saturday || weekday == time.Sunday {
		_ = tradingDayCache.Set(cacheKey, []byte("0"), 86400)
		return false
	}

	isHoliday, apiOk := checkHKHolidayAPI(dateStr)
	if apiOk {
		if isHoliday {
			_ = tradingDayCache.Set(cacheKey, []byte("0"), 86400)
			return false
		}
		_ = tradingDayCache.Set(cacheKey, []byte("1"), 86400)
		return true
	}

	_ = tradingDayCache.Set(cacheKey, []byte("1"), 600)
	return true
}

func checkHKHolidayAPI(date string) (isHoliday bool, apiOk bool) {
	type klineResp struct {
		Data struct {
			Klines []string `json:"klines"`
		} `json:"data"`
	}
	var result klineResp
	dateClean := strings.ReplaceAll(date, "-", "")
	apiURL := fmt.Sprintf("https://push2his.eastmoney.com/api/qt/stock/kline/get?secid=100.HSI&fields1=f1&fields2=f51&klt=101&fqt=0&beg=%s&end=%s", dateClean, dateClean)
	resp, err := data.SharedHTTPClient.R().SetResult(&result).Get(apiURL)
	if err != nil || resp.StatusCode() != 200 {
		return false, false
	}
	if result.Data.Klines != nil && len(result.Data.Klines) > 0 {
		return false, true
	}
	return true, true
}

// IsUSTradingTime 判断当前时间是否在美股交易时间内
func IsUSTradingTime(date time.Time) bool {
	est, err := time.LoadLocation("America/New_York")
	var estTime time.Time
	if err != nil {
		estTime = date.Add(time.Hour * -12)
	} else {
		estTime = date.In(est)
	}

	if !isUSTradingDay(estTime) {
		return false
	}

	hour, minute, _ := estTime.Clock()

	if (hour == 4) || (hour == 5) || (hour == 6) || (hour == 7) || (hour == 8) || (hour == 9 && minute < 30) {
		return true
	}

	if (hour == 9 && minute >= 30) || (hour >= 10 && hour < 16) || (hour == 16 && minute == 0) {
		return true
	}

	if (hour == 16 && minute > 0) || (hour >= 17 && hour < 20) || (hour == 20 && minute == 0) {
		return true
	}

	return false
}

func isUSTradingDay(estTime time.Time) bool {
	weekday := estTime.Weekday()
	dateStr := estTime.Format("2006-01-02")

	cacheKey := []byte("us:" + dateStr)
	if cached, err := tradingDayCache.Get(cacheKey); err == nil {
		return string(cached) == "1"
	}

	if weekday == time.Saturday || weekday == time.Sunday {
		_ = tradingDayCache.Set(cacheKey, []byte("0"), 86400)
		return false
	}

	isHoliday, apiOk := checkUSHolidayAPI(dateStr)
	if apiOk {
		if isHoliday {
			_ = tradingDayCache.Set(cacheKey, []byte("0"), 86400)
			return false
		}
		_ = tradingDayCache.Set(cacheKey, []byte("1"), 86400)
		return true
	}

	_ = tradingDayCache.Set(cacheKey, []byte("1"), 600)
	return true
}

func checkUSHolidayAPI(date string) (isHoliday bool, apiOk bool) {
	type usHolidayResp struct {
		IsHoliday    bool   `json:"is_holiday"`
		IsEarlyClose bool   `json:"is_early_close"`
		IsWeekend    bool   `json:"is_weekend"`
		Status       string `json:"status"`
	}
	var result usHolidayResp
	apiURL := fmt.Sprintf("https://fincalapi.com/v1/day_status?calendar=NYSE&date=%s", date)
	resp, err := data.SharedHTTPClient.R().SetResult(&result).Get(apiURL)
	if err != nil || resp.StatusCode() != 200 {
		return false, false
	}
	return result.IsHoliday, true
}
func MonitorFundPrices(a *App) {
	// 检查 A 股是否开市（基金交易时间与 A 股一致）
	if !data.InTradingWindow(time.Now()) {
		logger.SugaredLogger.Debugf("当前 A 股未开市，跳过基金价格监控")
		return
	}

	logger.SugaredLogger.Debugf("A 股市场已开市，开始基金价格监控")

	dest := &[]data.FollowedFund{}
	db.Dao.Model(&data.FollowedFund{}).Find(dest)
	for _, follow := range *dest {
		_, err := data.NewFundApi().CrawlFundBasic(follow.Code)
		if err != nil {
			logger.SugaredLogger.Errorf("获取基金基本信息失败，基金代码：%s，错误信息：%s", follow.Code, err.Error())
			continue
		}
		data.NewFundApi().CrawlFundNetEstimatedUnit(follow.Code)
		data.NewFundApi().CrawlFundNetUnitValue(follow.Code)
	}
}

func GetStockInfos(follows ...data.FollowedStock) *[]data.StockInfo {
	stockInfos := make([]data.StockInfo, 0)
	stockCodes := make([]string, 0)
	for _, follow := range follows {
		if strutil.HasPrefixAny(follow.StockCode, []string{"SZ", "SH", "sh", "sz"}) && (!data.InTradingWindow(time.Now())) {
			continue
		}
		if strutil.HasPrefixAny(follow.StockCode, []string{"hk", "HK"}) && (!IsHKTradingTime(time.Now())) {
			continue
		}
		if strutil.HasPrefixAny(follow.StockCode, []string{"us", "US", "gb_"}) && (!IsUSTradingTime(time.Now())) {
			continue
		}
		stockCodes = append(stockCodes, follow.StockCode)
	}
	stockData, err := data.NewStockDataApi().GetStockCodeRealTimeData(stockCodes...)
	if err != nil || stockData == nil {
		return &stockInfos
	}
	for _, info := range *stockData {
		v, ok := slice.FindBy(follows, func(idx int, follow data.FollowedStock) bool {
			if strutil.HasPrefixAny(follow.StockCode, []string{"US", "us"}) {
				return strings.ToLower(strings.Replace(follow.StockCode, "us", "gb_", 1)) == info.Code
			}

			return follow.StockCode == info.Code
		})
		if ok {
			addStockFollowData(v, &info)
			stockInfos = append(stockInfos, info)
		}
	}
	return &stockInfos
}
func getStockInfo(follow data.FollowedStock) *data.StockInfo {
	stockCode := follow.StockCode
	stockDatas, err := data.NewStockDataApi().GetStockCodeRealTimeDataReadOnly(stockCode)
	if err != nil || stockDatas == nil || len(*stockDatas) == 0 {
		return &data.StockInfo{}
	}
	stockData := (*stockDatas)[0]
	addStockFollowData(follow, &stockData)
	return &stockData
}

func addStockFollowData(follow data.FollowedStock, stockData *data.StockInfo) {
	stockData.PrePrice = follow.Price //上次当前价格
	stockData.Sort = follow.Sort
	stockData.CostPrice = follow.CostPrice //成本价
	stockData.CostVolume = follow.Volume   //成本量
	stockData.AlarmChangePercent = follow.AlarmChangePercent
	stockData.AlarmPrice = follow.AlarmPrice
	stockData.Groups = follow.Groups

	//当前价格
	price, _ := convertor.ToFloat(stockData.Price)
	//当前价格为0 时 使用卖一价格作为当前价格
	if price == 0 {
		price, _ = convertor.ToFloat(stockData.A1P)
	}
	//当前价格依然为0 时 使用买一报价作为当前价格
	if price == 0 {
		price, _ = convertor.ToFloat(stockData.B1P)
	}

	//昨日收盘价
	preClosePrice, _ := convertor.ToFloat(stockData.PreClose)

	//当前价格依然为0 时 使用昨日收盘价为当前价格
	if price == 0 {
		price = preClosePrice
	}

	//今日最高价
	highPrice, _ := convertor.ToFloat(stockData.High)
	if highPrice == 0 {
		highPrice, _ = convertor.ToFloat(stockData.Open)
	}

	//今日最低价
	lowPrice, _ := convertor.ToFloat(stockData.Low)
	if lowPrice == 0 {
		lowPrice, _ = convertor.ToFloat(stockData.Open)
	}
	//开盘价
	//openPrice, _ := convertor.ToFloat(stockData.Open)

	if price > 0 && preClosePrice > 0 {
		stockData.ChangePrice = mathutil.RoundToFloat(price-preClosePrice, 2)
		stockData.ChangePercent = mathutil.RoundToFloat(mathutil.Div(price-preClosePrice, preClosePrice)*100, 3)
	}
	if highPrice > 0 && preClosePrice > 0 {
		stockData.HighRate = mathutil.RoundToFloat(mathutil.Div(highPrice-preClosePrice, preClosePrice)*100, 3)
	}
	if lowPrice > 0 && preClosePrice > 0 {
		stockData.LowRate = mathutil.RoundToFloat(mathutil.Div(lowPrice-preClosePrice, preClosePrice)*100, 3)
	}
	if follow.CostPrice > 0 && follow.Volume > 0 {
		if price > 0 {
			stockData.Profit = mathutil.RoundToFloat(mathutil.Div(price-follow.CostPrice, follow.CostPrice)*100, 3)
			stockData.ProfitAmount = mathutil.RoundToFloat((price-follow.CostPrice)*float64(follow.Volume), 2)
			stockData.ProfitAmountToday = mathutil.RoundToFloat((price-preClosePrice)*float64(follow.Volume), 2)
		} else {
			//未开盘时当前价格为昨日收盘价
			stockData.Profit = mathutil.RoundToFloat(mathutil.Div(preClosePrice-follow.CostPrice, follow.CostPrice)*100, 3)
			stockData.ProfitAmount = mathutil.RoundToFloat((preClosePrice-follow.CostPrice)*float64(follow.Volume), 2)
			// 未开盘时，今日盈亏为 0
			stockData.ProfitAmountToday = 0
		}

	}

	//logger.SugaredLogger.Debugf("stockData:%+v", stockData)
	if follow.Price != price && price > 0 {
		go db.Dao.Model(follow).Where("stock_code = ?", follow.StockCode).Updates(map[string]interface{}{
			"price": price,
		})
	}
}

func (a *App) subscribeDatasetCommits(ctx context.Context) {
	a.restoreDatasetCommit = resolve.SetOnCommit(func(ev resolve.CommitEvent) {
		data.EmitEvent(ctx, "dataset:changed", ev)
	})
}

// shutdown is called at application termination
func (a *App) shutdown(ctx context.Context) {
	defer PanicHandler()
	if !a.stopReviewRuns(5 * time.Second) {
		logger.SugaredLogger.Warn("等待复盘终态落盘超时")
	}
	a.stopDesktopMCPBridge()
	a.stopDesktopACPSessions()
	if a.restoreDatasetCommit != nil {
		a.restoreDatasetCommit()
	}
	// 触发来源与 pid 一起记：这一行出现才代表进程真的走到了 Wails 的收尾回调；
	// 只有 pid 没有这一行，事后就得按「被 os.Exit / TerminateProcess 带走」查
	// （WB-SIDEBAR-STALL-INVESTIGATE-20261110-01）。
	logger.SugaredLogger.Infof("application shutdown 回调触发（正常退出） pid=%d trigger=wails OnShutdown", os.Getpid())
	clearRunMarker()
	// 记录当前窗口大小，供下次启动时还原
	if a.ctx != nil {
		if w, h := runtime.WindowGetSize(a.ctx); w > 0 && h > 0 {
			cfg := data.GetSettingConfig()
			cfg.WindowWidth = w
			cfg.WindowHeight = h
			data.UpdateConfig(cfg)
			//logger.SugaredLogger.Infof("save window size: %dx%d", w, h)
		}
	}
	// 优雅关闭数据库：合并 WAL 并释放连接，避免下次启动时扫描恢复脏 WAL 而变慢
	db.Close(15 * time.Second)
	_ = logger.SugaredLogger.Sync()
	//logger.SugaredLogger.Infof("application shutdown Version:%s", Version)
}

// Greet returns a greeting for the given name
func (a *App) Greet(stockCode string) *data.StockInfo {
	//stockInfo, _ := data.NewStockDataApi().GetStockCodeRealTimeData(stockCode)

	follow := &data.FollowedStock{
		StockCode: stockCode,
	}
	db.Dao.Model(follow).Where("stock_code = ?", stockCode).Preload("Groups").Preload("Groups.GroupInfo").First(follow)
	stockInfo := getStockInfo(*follow)
	return stockInfo
}

// StockRealtimeQuote 轻量实时行情：只带列表展示所需的最新价、昨收与当日涨跌幅。
type StockRealtimeQuote struct {
	Code          string  `json:"code"`
	Price         float64 `json:"price"`
	PreClose      float64 `json:"preClose"`
	ChangePercent float64 `json:"changePercent"`
}

func (a *App) Follow(stockCode string) string {
	return data.NewStockDataApi().Follow(stockCode)
}

func (a *App) UnFollow(stockCode string) string {
	return data.NewStockDataApi().UnFollow(stockCode)
}

func (a *App) GetFollowList(groupId int) ([]data.FollowedStock, error) {
	return data.NewStockDataApi().GetFollowList(groupId)
}

func (a *App) GetStockList(key string) ([]data.StockBasic, error) {
	return data.NewStockDataApi().GetStockList(key)
}

//// checkChromeOnWindows 在 Windows 系统上检查谷歌浏览器是否安装
//func checkChromeOnWindows() bool {
//	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\chrome.exe`, registry.QUERY_VALUE)
//	if err != nil {
//		// 尝试在 WOW6432Node 中查找（适用于 64 位系统上的 32 位程序）
//		key, err = registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\App Paths\chrome.exe`, registry.QUERY_VALUE)
//		if err != nil {
//			return false
//		}
//		defer key.Close()
//	}
//	defer key.Close()
//	_, _, err = key.GetValue("Path", nil)
//	return err == nil
//}
//
//// checkEdgeOnWindows 在 Windows 系统上检查Edge浏览器是否安装，并返回安装路径
//func checkEdgeOnWindows() (string, bool) {
//	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\msedge.exe`, registry.QUERY_VALUE)
//	if err != nil {
//		// 尝试在 WOW6432Node 中查找（适用于 64 位系统上的 32 位程序）
//		key, err = registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\App Paths\msedge.exe`, registry.QUERY_VALUE)
//		if err != nil {
//			return "", false
//		}
//		defer key.Close()
//	}
//	defer key.Close()
//	path, _, err := key.GetStringValue("Path")
//	if err != nil {
//		return "", false
//	}
//	return path, true
//}

func GetImageBase(bytes []byte) string {
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(bytes)
}

func (a *App) UpdateConfig(settingConfig *data.SettingConfig) string {
	//s1, _ := json.Marshal(settingConfig)
	//logger.SugaredLogger.Infof("UpdateConfig:%s", s1)
	if settingConfig.RefreshInterval > 0 {
		// 四条按 RefreshInterval 起周期的任务一起重注册：只换 MonitorStockPrices，
		// 三条资讯任务会一直按启动时的旧周期跑，直到重启。
		a.registerRefreshIntervalTasks(settingConfig.RefreshInterval)
	}

	return data.UpdateConfig(settingConfig)
}

func (a *App) GetConfig() *data.SettingConfig {
	return data.GetSettingConfig()
}

// shareUploadTryTimeout 单次分享上传超时：与广场请求一致，主地址无响应时尽快回退备用地址。
const shareUploadTryTimeout = 15 * time.Second

func (a *App) FollowFund(fundCode string) string {
	return data.NewFundApi().FollowFund(fundCode)
}
func (a *App) UnFollowFund(fundCode string) string {
	return data.NewFundApi().UnFollowFund(fundCode)
}
func (a *App) GetFundKLine(fundCode string, klt string, limit int) *data.KLineSourceResult {
	return data.NewFundKLineApi().GetFundKLineWithFallback(fundCode, klt, limit)
}
func (a *App) GetFundHistoryNetValue(fundCode string, pageSize int, startDate string, endDate string) []data.FundHistoryNetValue {
	res, _ := data.NewFundApi().GetFundHistoryNetValue(fundCode, 1, pageSize, startDate, endDate)
	if res == nil {
		return []data.FundHistoryNetValue{}
	}
	return res
}
func (a *App) GetFundTop10Holdings(fundCode string) []data.FundHoldingStock {
	res, err := data.NewFundApi().GetFundTop10Holdings(fundCode)
	if err != nil || res == nil {
		return []data.FundHoldingStock{}
	}
	return res
}
func (a *App) GetFundRanking(marketType, fundType, sortField, sortOrder string, pageIndex, pageSize int) *data.FundRankingResult {
	res, err := data.NewFundApi().GetFundRanking(marketType, fundType, sortField, sortOrder, pageIndex, pageSize)
	if err != nil || res == nil {
		return &data.FundRankingResult{}
	}
	return res
}
func (a *App) SearchFundCodes(keyword string) []data.FundSearchItem {
	return data.NewFundApi().SearchFundCodes(keyword)
}
func (a *App) GetFollowedFundPaged(pageIndex, pageSize int, keyword string) *data.FollowedFundPagedResult {
	return data.NewFundApi().GetFollowedFundPaged(pageIndex, pageSize, keyword)
}

func (a *App) AddGroup(group data.Group) string {
	ok := data.NewStockGroupApi(db.Dao).AddGroup(group)
	if ok {
		return "添加成功"
	} else {
		return "添加失败"
	}
}
func (a *App) GetGroupList() ([]data.Group, error) {
	return data.NewStockGroupApi(db.Dao).GetGroupList()
}

// GetAllGroupStocks 返回全部分组-股票归属记录（含分组信息），供前端「全部」标签页表格渲染分组列。
func (a *App) GetAllGroupStocks() ([]data.GroupStock, error) {
	return data.NewStockGroupApi(db.Dao).GetAllGroupStocks()
}

func (a *App) AddStockGroup(groupId int, stockCode string) string {
	ok := data.NewStockGroupApi(db.Dao).AddStockGroup(groupId, stockCode)
	if ok {
		return "添加成功"
	} else {
		return "添加失败"
	}
}

func (a *App) RemoveStockGroup(code, name string, groupId int) string {
	ok := data.NewStockGroupApi(db.Dao).RemoveStockGroup(code, name, groupId)
	if ok {
		return "移除成功"
	} else {
		return "移除失败"
	}
}

func (a *App) RemoveGroup(groupId int) string {
	ok := data.NewStockGroupApi(db.Dao).RemoveGroup(groupId)
	if ok {
		return "移除成功"
	} else {
		return "移除失败"
	}
}

// GetTdxMinuteTimeData 通过 gotdx 获取当日分时图数据（A股走标准协议，港美股走 MAC MACTickCharts）。
// 返回分时点列表（时间/价格/均价/成交量）+ 当日行情概览（昨收/今开/最高/最低/收盘/总量/总额）。
func (a *App) GetTdxMinuteTimeData(stockCode string) *data.TdxMinuteTimeDataBundle {
	return data.NewTdxKLineApi().GetMinuteTimeDataAuto(stockCode)
}

// GetStockEastMoneyKLine 东方财富多周期 K 线（分钟：1/5/10/60/120；日 101、周 102、半年 105、年 106）。
// klt 与东方财富接口一致；10 分钟由 1 分钟数据聚合。limit 为根数上限（最大 5000）。
func (a *App) GetStockEastMoneyKLine(stockCode, stockName string, klt string, limit int) *[]data.KLineData {
	return a.GetStockEastMoneyKLinePage(stockCode, stockName, klt, limit, "")
}

// GetStockEastMoneyKLinePage 分页拉取 K 线：end 为东财 end 参数（YYYYMMDD 或 YYYYMMDDHHmmss），空字符串表示取最新一段（同 GetStockEastMoneyKLine）。
func (a *App) GetStockEastMoneyKLinePage(stockCode, stockName string, klt string, limit int, end string) *[]data.KLineData {
	if limit <= 0 {
		limit = 500
	}
	if limit > 5000 {
		limit = 5000
	}
	klt = strings.TrimSpace(klt)
	if klt == "" {
		klt = "1"
	}
	api := data.NewEastMoneyKLineApi(data.GetSettingConfig())
	end = strings.TrimSpace(end)
	//if klt == "10" {
	//	fetchN := limit * 10
	//	if fetchN > 5000 {
	//		fetchN = 5000
	//	}
	//	raw := api.GetKLineDataBefore(stockCode, "1", "", fetchN, end)
	//	return data.AggregateKLineEveryN(raw, 10)
	//}
	return api.GetKLineDataBefore(stockCode, klt, "", limit, end)
}

// GetStockKLineWithFallback 多数据源自动切换 K 线：优先东方财富，不可用时自动切换新浪财经。
// 返回 KLineSourceResult，包含 data（K 线数组）和 source（实际使用的数据源标识：eastmoney / sina）。
// adjustFlag 控制复权类型："qfq"前复权、"hfq"后复权、"none"/"0"不复权、""沿用各数据源默认行为。
func (a *App) GetStockKLineWithFallback(stockCode, stockName string, klt string, limit int, adjustFlag string) *data.KLineSourceResult {
	if limit <= 0 {
		limit = 500
	}
	if limit > 5000 {
		limit = 5000
	}
	klt = strings.TrimSpace(klt)
	if klt == "" {
		klt = "101"
	}
	if result, handled := data.SharedDailyKLine(a.ctx, stockCode, klt, limit, adjustFlag, "", ""); handled {
		return result
	}
	return data.FetchKLineWithFallback(stockCode, stockName, klt, limit, "", adjustFlag)
}

// ===== 币安 USDT-M 永续合约 =====

// 快讯抓取节流：市场快讯页每 10 秒刷新一次，若每次刷新都重新抓取三个数据源，
// 会形成约 54 次/分钟的网络请求与大量写库操作（去重 COUNT + 插入 + 标签 FirstOrCreate），
// 在 SQLite 单写者模型下直接拖慢页面自身查询。这里限制最短抓取间隔，
// 期间页面刷新只重新读库返回；抓取本身由后台 cron（app.go 中的新闻推送任务）继续保证。
const telegraphRefetchInterval = 60 * time.Second

type telegraphRefreshStatus struct {
	started time.Time
	err     error
}

var (
	telegraphRefetchMu sync.Mutex
	telegraphRefetch   = map[string]telegraphRefreshStatus{}
	telegraphFlight    singleflight.Group
)

func (a *App) GetTelegraphList(source string) ([]*models.Telegraph, error) {
	return data.NewMarketNewsApi().GetTelegraphList(source)
}

func (a *App) ReFleshTelegraphList(source string) ([]*models.Telegraph, error) {
	api := data.NewMarketNewsApi()
	if source == "" {
		// An unfiltered view still refreshes all three sources independently.
		group := new(sync.WaitGroup)
		sources := []string{"财联社电报", "新浪财经", "外媒"}
		results := make([]error, len(sources))
		for i, name := range sources {
			group.Go(func() { results[i] = refreshTelegraphSource(api, name) })
		}
		group.Wait()
		if err := errors.Join(results...); err != nil {
			return nil, err
		}
	} else if err := refreshTelegraphSource(api, source); err != nil {
		return nil, err
	}
	return api.GetTelegraphList(source)
}

func refreshTelegraphSource(api *data.MarketNewsApi, source string) error {
	_, err, _ := telegraphFlight.Do(source, func() (any, error) {
		started := time.Now()
		telegraphRefetchMu.Lock()
		status := telegraphRefetch[source]
		telegraphRefetchMu.Unlock()
		if started.Sub(status.started) < telegraphRefetchInterval {
			return nil, status.err
		}
		err := api.RefreshTelegraphSource(source)
		if err == nil {
			telegraphRefetchMu.Lock()
			telegraphRefetch[source] = telegraphRefreshStatus{started: started}
			telegraphRefetchMu.Unlock()
		}
		return nil, err
	})
	if err != nil {
		return fmt.Errorf("%s快讯刷新失败：%w", source, err)
	}
	return nil
}

func (a *App) GlobalStockIndexes() map[string]any {
	return data.NewMarketNewsApi().GlobalStockIndexes(30)
}

// RenameAiAssistantSession 设置会话自定义标题；标题为空时清除自定义，回退为正文派生标题
func (a *App) RenameAiAssistantSession(sessionId string, title string) error {
	return data.RenameAiAssistantSession(sessionId, title)
}

// SetAiAssistantSessionPinned 设置会话置顶标记，置顶会话在列表中排在最前
func (a *App) SetAiAssistantSessionPinned(sessionId string, pinned bool) error {
	return data.SetAiAssistantSessionPinned(sessionId, pinned)
}

// DeleteAiAssistantSession 删除指定 AI 助手会话（含其对话记忆）：
// 先中断该会话正在进行的 Agent 运行，避免删除后后台仍在写入。
func (a *App) DeleteAiAssistantSession(sessionId string) error {
	return data.DeleteAiAssistantSession(sessionId)
}

type AiModelInfo struct {
	ModelName     string `json:"modelName"`
	MaxTokens     int    `json:"maxTokens"`     // 输出上限（max_tokens API 参数）
	ContextWindow int    `json:"contextWindow"` // 上下文窗口（输入+输出总容量）
	Source        string `json:"source"`
}

func (a *App) FetchAiModelInfo(baseUrl, apiKey, modelName, extraHeaders string) *AiModelInfo {
	baseUrl = strutil.Trim(baseUrl)
	modelName = strutil.Trim(modelName)
	if baseUrl == "" || modelName == "" {
		return nil
	}

	info := &AiModelInfo{
		ModelName:     modelName,
		MaxTokens:     0,
		ContextWindow: 0,
		Source:        "",
	}

	if apiKey != "" {
		type modelDetail struct {
			ID             string `json:"id"`
			MaxContextLen  int    `json:"max_context_length"`
			ContextLength  int    `json:"context_length"`
			MaxOutputTok   int    `json:"max_output_tokens"`
			MaxTokensField int    `json:"max_tokens"`
		}
		var detail modelDetail

		req := data.NewSharedRequest(15*time.Second).
			SetHeader("Authorization", "Bearer "+apiKey).
			SetHeader("Content-Type", "application/json").
			SetResult(&detail)
		if extra := data.BuildExtraHeaders(extraHeaders, ""); len(extra) > 0 {
			req = req.SetHeaders(extra)
		}
		resp, err := req.Get(strings.TrimRight(baseUrl, "/") + "/models/" + modelName)

		if err == nil && !resp.IsError() && detail.ID != "" {
			// 上下文窗口：优先 max_context_length，其次 context_length
			if detail.MaxContextLen > 0 {
				info.ContextWindow = detail.MaxContextLen
				info.Source = "api"
			} else if detail.ContextLength > 0 {
				info.ContextWindow = detail.ContextLength
				info.Source = "api"
			}
			// 输出上限：优先 max_output_tokens，其次 max_tokens
			if detail.MaxOutputTok > 0 {
				info.MaxTokens = detail.MaxOutputTok
				info.Source = "api"
			} else if detail.MaxTokensField > 0 {
				info.MaxTokens = detail.MaxTokensField
				info.Source = "api"
			}
		}
	}

	// 兜底：从内置模型表补全未获取到的字段
	if info.ContextWindow == 0 {
		if cw := data.GetBuiltinModelContextWindow(modelName); cw > 0 {
			info.ContextWindow = cw
			if info.Source == "" {
				info.Source = "builtin"
			}
		}
	}
	if info.MaxTokens == 0 {
		if mo := data.GetBuiltinModelMaxOutput(modelName); mo > 0 {
			info.MaxTokens = mo
			if info.Source == "" {
				info.Source = "builtin"
			}
		}
	}

	return info
}

// InitCronTasks 在应用启动时，自动为启用状态的定时任务创建调度
func (a *App) InitCronTasks() {
	var tasks []models.CronTask
	if err := db.Dao.Where("task_type = ?", "stock_change_save").Find(&tasks).Error; err != nil {
		logger.SugaredLogger.Errorf("读取异动采集任务失败：%v", err)
		return
	}
	if len(tasks) == 0 {
		task := models.CronTask{
			Name: "异动数据保存", CronExpr: "0 */1 * * * *", TaskType: "stock_change_save",
			Enable: true, Status: "active", Description: "交易时段每分钟保存 A 股异动数据",
		}
		if err := db.Dao.Create(&task).Error; err != nil {
			logger.SugaredLogger.Errorf("创建异动采集任务失败：%v", err)
			return
		}
		tasks = append(tasks, task)
	}
	for _, task := range tasks {
		if !task.Enable {
			continue
		}
		a.registerBuiltinTask(cronBuiltinQuote, fmt.Sprintf("stock_change_save_%d", task.ID), task.CronExpr, func() {
			if err := saveStockChangeTask(task); err != nil {
				logger.SugaredLogger.Errorf("保存异动数据失败：%v", err)
			}
		})
	}
}

// ---------------- 每日复盘 / 盘前策略 ----------------

// GenerateDailyReviewNow
//
//	@Description: 手动生成每日复盘报告（后台执行，完成后通过 dailyReviewGenerated 事件通知前端）
//	@param date 报告日期（空串=今天）
//	@param aiConfigId AI 配置 ID（0=使用第一个 AI 配置）
//	@param sysPromptId 系统提示词模板 ID（0=内置复盘提示词）
//	@param agentMode AI 分析模式（""=自动/react/plan_execute/deepagents）

// GetDailyReviewByDate 按日期查询复盘报告

// GetDailyReviewList 分页查询历史复盘报告

// DeleteDailyReview 删除复盘报告

// GenerateMorningStrategyNow
//
//	@Description: 手动生成盘前策略（后台执行，完成后通过 morningStrategyGenerated 事件通知前端）
//	@param date 策略日期（空串=今天）
//	@param aiConfigId AI 配置 ID（0=使用第一个 AI 配置）
//	@param sysPromptId 系统提示词模板 ID（0=内置盘前策略提示词）
//	@param agentMode AI 分析模式（""=自动/react/plan_execute/deepagents）

// GetMorningStrategyByDate 按日期查询盘前策略

// GetMorningStrategyList 分页查询历史盘前策略

// DeleteMorningStrategy 删除盘前策略

// GetTradingRecordList 获取交易记录列表（分页与筛选，返回结构与 AI 推荐列表一致）
func (a *App) GetTradingRecordList(query data.TradingRecordListQuery) *data.TradingRecordPageData {
	page, err := data.NewStockDataApi().GetTradingRecordList(query)
	if err != nil {
		return &data.TradingRecordPageData{}
	}
	return page
}

// GetTradingRecordStatistics 获取交易记录统计数据
// 统计始终基于全部历史记录，确保总盈亏与当日盈亏真实准确，不受列表筛选条件影响
//
// 返回值:
//   - *data.TradingRecordStatistics: 统计数据指针
func (a *App) GetTradingRecordStatistics() *data.TradingRecordStatistics {
	stats, err := data.NewStockDataApi().GetTradingRecordStatistics()
	if err != nil {
		return &data.TradingRecordStatistics{}
	}
	return stats
}

// GetSectorAnchors 获取板块异动时间点（财联社）
// date 格式: "2026-07-22" 或 "20260722"，空字符串取当日
func (a *App) GetSectorAnchors(date string) []data.SectorAnchor {
	res, err := data.NewClsMarketApi().GetSectorAnchors(date)
	if err != nil {
		logger.SugaredLogger.Errorf("GetSectorAnchors error: %v", err)
		return nil
	}
	return res
}

// GetBoardTaxonomy 行业板块目录（R-WB-128）：前端逐层取（"" → 一级 → 二级 → 三级），
// 进程内缓存一份；目录来自 Go embed，前端不另存 name→level 映射。
// 未命中 known=false/error=not_found；目录没构建好 error=catalog_unavailable（两者不能混）。
func (a *App) GetBoardTaxonomy(code string) data.BoardTaxonomyResult {
	return data.GetBoardTaxonomy(code)
}

func (a *App) GetMarketEmotion() *data.MarketEmotion {
	res, err := data.NewClsMarketApi().GetMarketEmotion()
	if err != nil {
		logger.SugaredLogger.Errorf("GetMarketEmotion error: %v", err)
		return nil
	}
	return res
}

func (a *App) GetIndexQuotes() []data.IndexQuoteItem {
	res, err := data.NewClsMarketApi().GetIndexQuotes()
	if err != nil {
		logger.SugaredLogger.Errorf("GetIndexQuotes error: %v", err)
		return nil
	}
	return res
}

// GetGlobalIndexTrend 获取海外指数/韩股当日实时分时走势
// 主源：东方财富 trends2（内置 3 次重试）；东财失败且为韩股个股时自动切换 Naver 分时兜底
// （Naver fchart 不支持 KOSPI 指数分时，KOSPI 仅东财源）
func (a *App) GetGlobalIndexTrend(stockCode string) *data.GlobalIndexTrendResult {
	res := data.NewEastMoneyKLineApi(data.GetSettingConfig()).GetGlobalIndexTrend(stockCode)
	if res == nil || len(res.Items) == 0 {
		if naver := data.GetKoreaMinuteTrend(stockCode); naver != nil && len(naver.Items) > 0 {
			return naver
		}
	}
	return res
}

// ==================== 自定义知识库向量管理 ====================
func saveStockChangeTask(task models.CronTask) error {
	logger.SugaredLogger.Infof("执行异动数据保存任务：%s", task.Name)

	if !data.InTradingWindow(time.Now()) {
		logger.SugaredLogger.Info("当前不在A股交易时间，跳过异动数据保存")
		return nil
	}

	var params struct {
		ChangeTypes []int `json:"changeTypes"`
		DeleteDays  int   `json:"deleteDays"`
	}

	if task.Params != "" {
		err := json.Unmarshal([]byte(task.Params), &params)
		if err != nil {
			logger.SugaredLogger.Errorf("解析任务参数失败：%v", err)
			return err
		}
	}

	if len(params.ChangeTypes) == 0 {
		params.ChangeTypes = anomaly.AllTypes
	}

	api := data.NewStockChangesApi()
	api.GetStockChanges(params.ChangeTypes, 0, 500)

	if params.DeleteDays > 0 {
		err := data.NewStockChangeHistoryService().DeleteOldData(params.DeleteDays)
		if err != nil {
			logger.SugaredLogger.Warnf("删除旧数据失败：%v", err)
		} else {
			logger.SugaredLogger.Infof("已删除 %d 天前的历史数据", params.DeleteDays)
		}
	}

	return nil
}

// GetBoardContext 板块上下文看板：头部行情、分时与资金、近 15 日、成分股与涨停原因、板块异动，一次取齐。
func (a *App) GetBoardContext(code, name string) capability.BoardContext {
	return capability.GetBoardContextWithOptions(context.Background(), code, name, apppath.File("stock.db"), true)
}

// GetMinuteSparks 一组股票的当日分时价（同组分时小图），一次最多 40 只。
func (a *App) GetMinuteSparks(codes []string) data.MinuteSparks {
	return data.GetMinuteSparks(codes)
}

func (a *App) GetBoardRank(boardType, sortBy string, asc bool, limit int) data.BoardRankResult {
	return data.NewBoardRankApi().GetBoardRank(boardType, sortBy, asc, limit)
}

func (a *App) GetIndustryMoneyRankSina(fenlei, sort string) ([]map[string]any, error) {
	return data.NewMarketNewsApi().FetchIndustryMoneyRankSina(fenlei, sort)
}

func (a *App) GetMoneyRankSina(sort string) ([]map[string]any, error) {
	return data.NewMarketNewsApi().FetchMoneyRankSina(sort)
}

func (a *App) GetVersionInfo() *models.VersionInfo {
	return &models.VersionInfo{
		Version:           Version,
		Icon:              GetImageBase(icon),
		Content:           VersionCommit,
		OfficialStatement: OFFICIAL_STATEMENT,
		CustomBuild:       CustomBuild,
	}
}

const (
	cronBuiltinQuote       = "quote"
	cronBuiltinNews        = "news"
	cronBuiltinMonitor     = "monitor"
	cronBuiltinMaintenance = "maintenance"
)

func cronBuiltinKey(kind, name string) string {
	return "builtin:" + kind + ":" + name
}
