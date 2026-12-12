package main

import (
	"context"
	_ "embed"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/exrights"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/index"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/kline"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/datasets/sources"
	log "github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/securitycatalog"
	"go-stock/backend/apppath"
	"go-stock/backend/data"
	"go-stock/backend/db"
	"go-stock/backend/mcpbridge"
	"go-stock/backend/models"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/duke-git/lancet/v2/convertor"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/logger"
	"github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"gorm.io/gorm"
)

// assets：打包进程序的 React 前端，见 assets_react.go（reactui 构建标签）。

//go:embed build/appicon.png
var icon []byte

//go:embed build/app.ico
var icon2 []byte

//go:generate cp -R ./data ./build/bin

var Version string
var VersionCommit string
var OFFICIAL_STATEMENT string

// serveMCPUI 外部 Agent 经 guanlan-mcp.cmd 以 mcpbridge.UIServerArg 调起本程序时，只在 stdio 上提供界面 MCP，
// 转给正在运行的观澜窗口，返回 true。必须在写日志文件、开库、起窗口之前分流；取数工具由独立的 guanlan-data mcp 提供。
func serveMCPUI(args []string) bool {
	if len(args) != 2 || args[1] != mcpbridge.UIServerArg {
		return false
	}
	if err := mcpbridge.ServeUI(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	return true
}

func main() {
	if serveMCPUI(os.Args) {
		return
	}
	// 应用日志写进观澜数据目录的 logs/（logger 本身不认任何应用目录，由入口指定）。
	log.WriteFilesTo(apppath.LogsDir())
	// 尽早把 Go 运行时致命错误（任意 goroutine 的 panic、并发 map 读写、栈溢出等）
	// 的完整堆栈转储到 logs/crash.log，便于定位进程“静默消失”的根因。
	setupCrashOutput()
	// 记录退出信号（仅类 Unix；Windows GUI 程序不接收控制台信号）
	installSignalLogger()
	// 便携包自带的固定版本 WebView2 运行时（exe 同级 WebView2Runtime/）；没有就返回空串
	webviewPath := portableWebView2Dir()
	// 上一轮的「活着」标记还在 = 它没走到正常退出（WB-SIDEBAR-STALL-INVESTIGATE-20261110-01）。
	// 日志文件此刻还没被本轮写过，最后一行是上一轮留下的。标记按 pid 归属，见标记一节的说明。
	checkPreviousRun()
	writeRunMarker()

	defer func() {
		if r := recover(); r != nil {
			log.SugaredLogger.Errorf("main panic: %v\nstack: %s", r, string(debug.Stack()))
			_ = log.SugaredLogger.Sync()
		}
		// wails.Run 返回即代表主流程结束：正常退出会走到这里；
		// 若进程消失却没有这条日志，则说明是崩溃或被外部结束。
		clearRunMarker()
		log.SugaredLogger.Infof("main 退出 pid=%d exitcode=0", os.Getpid())
		_ = log.SugaredLogger.Sync()
	}()

	// 数据目录不再依赖进程工作目录：macOS 双击 .app 启动时 cwd 为只读的 "/"
	checkDir(apppath.DataDir())
	data.SetAppIcon(icon)
	db.Init("")
	migrateAppTables()
	data.ConfigureMarketSnapshotCache()
	store := resolve.NewGormStore(func() *gorm.DB { return db.Dao })
	sources.Configure(store) // 在线原始返回的本地缓存（四池、广度、指数共用）
	index.ConfigureStore(store, true)
	clock := resolve.SystemClock()
	kline.UseUnadjusted(kline.NewUnadjustedResolver(clock, store))
	exrights.Use(exrights.NewResolver(clock, store))
	// 行情源缺名称、行业时用本地证券目录补（桌面库）。独立取数 CLI 不读桌面库，不做这项装配。
	market.ConfigureStockNameLookup(func() map[string]string { return securitycatalog.StockNameMap(db.Dao) })
	market.ConfigureStockIndustryLookup(func() map[string]string { return securitycatalog.StockIndustryMap(db.Dao) })
	if err := migrateReviewReports(db.Dao); err != nil {
		log.SugaredLogger.Errorf("迁移复盘报告失败：%v", err)
	}

	//db.Dao.Model(&data.Group{}).Where("id = ?", 0).FirstOrCreate(&data.Group{
	//	Name: "默认分组",
	//	Sort: 0,
	//})

	log.SugaredLogger.Infof("starting... pid=%d ppid=%d startTime=%s", os.Getpid(), os.Getppid(), time.Now().Format("2006-01-02 15:04:05"))
	log.SugaredLogger.Infof("version: %s  commit: %s", Version, VersionCommit)
	// 命令行原文（WB-SIDEBAR-STALL-INVESTIGATE-20261110-01）：事后能判断它是不是被某个
	// 带参数的启动脚本拉起的，配合 ppid 把「父进程没了 / 被任务管理器结束」分得开。
	log.SugaredLogger.Infof("command line: %s", strings.Join(os.Args, " "))

	// 程序启动时预缓存东财 Cookie
	//go func() {
	//	cacheCookies("https://push2his.eastmoney.com/api/qt/stock/kline/get")
	//}()

	// Create an instance of the app structure
	app := NewApp()
	AppMenu := menu.NewMenu()
	if IsMacOS() {
		AppMenu.Append(menu.EditMenu())
	}
	//FileMenu := AppMenu.AddSubmenu("设置")
	//FileMenu.AddText("窗口全屏", keys.CmdOrCtrl("f"), func(callback *menu.CallbackData) {
	//	runtime.WindowFullscreen(app.ctx)
	//})
	//FileMenu.AddText("窗口还原", keys.Key("Esc"), func(callback *menu.CallbackData) {
	//	runtime.WindowUnfullscreen(app.ctx)
	//})
	//FileMenu.AddText("显示搜索框", keys.CmdOrCtrl("s"), func(callbackData *menu.CallbackData) {
	//	wailsEmit(app.ctx, "showSearch", 1)
	//})
	//FileMenu.AddText("隐藏搜索框", keys.CmdOrCtrl("d"), func(callbackData *menu.CallbackData) {
	//	wailsEmit(app.ctx, "showSearch", 0)
	//})
	//FileMenu.AddText("刷新数据", keys.CmdOrCtrl("r"), func(callbackData *menu.CallbackData) {
	//	//wailsEmit(app.ctx, "refresh", "setting-"+time.Now().Format("2006-01-02 15:04:05"))
	//	wailsEmit(app.ctx, "refreshFollowList", "refresh-"+time.Now().Format("2006-01-02 15:04:05"))
	//})
	//FileMenu.AddSeparator()

	//if goruntime.GOOS == "windows" {
	//	FileMenu.AddText("隐藏到托盘区", keys.CmdOrCtrl("z"), func(_ *menu.CallbackData) {
	//		runtime.WindowHide(app.ctx)
	//	})
	//}

	//FileMenu.AddText("退出", keys.CmdOrCtrl("q"), func(_ *menu.CallbackData) {
	//	runtime.Quit(app.ctx)
	//})
	log.SugaredLogger.Info("version: " + Version)
	log.SugaredLogger.Info("commit: " + VersionCommit)
	// 根据屏幕分辨率自适应窗口尺寸
	width, height, _, _, err := getScreenResolution()
	if err != nil {
		log.SugaredLogger.Error("get screen resolution error")
		// 获取失败时给一个合理的默认值
		width = 1412
		height = 834
	}

	darkTheme := data.GetSettingConfig().DarkTheme
	backgroundColour := &options.RGBA{R: 255, G: 255, B: 255, A: 1}
	if darkTheme {
		backgroundColour = &options.RGBA{R: 27, G: 38, B: 54, A: 1}
	}

	//frameless := getFrameless()

	// 计算默认窗口大小：优先使用上次保存的用户尺寸，否则自适应
	config := data.GetSettingConfig()

	appWidth := config.WindowWidth
	appHeight := config.WindowHeight

	// 若用户尚未调整过窗口或记录为 0，则按屏幕比例给一个合适默认值
	if appWidth < windowChromeMinWidth || appHeight < windowChromeMinHeight {
		appWidth = width * 5 / 10
		appHeight = height * 5 / 10
	}
	log.SugaredLogger.Info("screen resolution: " + convertor.ToString(width) + "x" + convertor.ToString(height))
	log.SugaredLogger.Info("window size: " + convertor.ToString(appWidth) + "x" + convertor.ToString(appHeight))

	// 窗口外观与几何：观澜（reactui）开无边框并按状态文件恢复位置/起始态，
	// 复盘版（默认构建）拿到的就是原来的宽高与系统标题栏，见 window_chrome_*.go。
	currentWindowChrome = windowChromeBoot(appWidth, appHeight)

	// 同一份代码可以起多个互不冲突的实例（如 React 新前端开发版与现役复盘版同时开）：
	// GO_STOCK_INSTANCE 给单实例锁加后缀，GO_STOCK_TITLE 换窗口标题；都不设时与原来完全一致。
	// 实例 ID 沿用改名前的值：改名前后两个 exe 共用同一把单实例锁，升级过程中不会同时跑两份。
	// 用户可见的名字统一走 appDisplayName()（托盘、通知、对话框）：观澜实例显示「观澜」，
	// 复盘版逐字保持「go-stock」。
	instanceID := "go-stock-review-fork"
	if s := strings.TrimSpace(os.Getenv("GO_STOCK_INSTANCE")); s != "" {
		instanceID += "-" + s
	}
	windowTitle := appWindowTitle()

	// Create application with options
	err = wails.Run(&options.App{
		Title: windowTitle,
		// 默认窗口大小：自适应但保留明显边距
		Width:  currentWindowChrome.Width,
		Height: currentWindowChrome.Height,
		//MinWidth:  minWidth,
		//MinHeight: minHeight,
		// 限制最大尺寸不超过屏幕
		//MaxWidth:                 width,
		//MaxHeight:                height,
		DisableResize:            false,
		Fullscreen:               false,
		Frameless:                currentWindowChrome.Frameless,
		StartHidden:              currentWindowChrome.StartHidden,
		EnableDefaultContextMenu: true,
		BackgroundColour:         backgroundColour,
		Assets:                   assets,
		Menu:                     AppMenu,
		Logger:                   logger.NewFileLogger(filepath.Join(apppath.LogsDir(), "wails.log")),
		LogLevel:                 logger.DEBUG,
		LogLevelProduction:       logger.INFO,
		OnStartup:                app.startup,
		OnDomReady:               app.domReady,
		OnBeforeClose:            app.beforeClose,
		OnShutdown:               app.shutdown,
		WindowStartState:         currentWindowChrome.StartState,
		SingleInstanceLock: &options.SingleInstanceLock{
			// 实例 ID 按 GO_STOCK_INSTANCE 区分，不同实例可同时运行（见 instanceID）
			UniqueId:               instanceID,
			OnSecondInstanceLaunch: OnSecondInstanceLaunch,
		},
		Bind: []interface{}{
			app,
		},
		// Windows platform specific options
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisableWindowIcon:    false,
			// 随包的固定运行时目录（便携包）；空串＝按 Wails 默认走引导程序/系统运行时
			WebviewBrowserPath: webviewPath,
			// DisableFramelessWindowDecorations: false,
			// 官方版与 fork 的 exe 同名，默认都落到 %AppData%\go-stock.exe，会共用一份 localStorage；
			// fork 的浏览器存储（含工作台布局）放进自己的数据目录，与官方版彻底分开
			WebviewUserDataPath: filepath.Join(apppath.BaseDir(), "webview"),
		},
		// Mac platform specific options
		Mac: &mac.Options{
			TitleBar: &mac.TitleBar{
				TitlebarAppearsTransparent: false,
				HideTitle:                  false,
				HideTitleBar:               false,
				FullSizeContent:            false,
				UseToolbar:                 true,
			},
			Appearance:           mac.NSAppearanceNameDarkAqua,
			WebviewIsTransparent: true,
			WindowIsTranslucent:  true,
			About: &mac.AboutInfo{
				Title:   "go-stock",
				Message: "go-stock：AI赋能股票分析✨ ",
				Icon:    icon,
			},
		},
	})

	if err != nil {
		log.SugaredLogger.Fatal(err)
	}

}

// AutoMigrate 供测试（如 testsupport.TempDB）一次性同步建齐全部表（models + data + 守卫 + 默认任务）。
func AutoMigrate() {
	db.AutoMigrate()
	migrateAppTables()
}

// migrateAppTables 同步迁移位于 backend/data 的业务表（backend/models 表已由 db.Init() 内的 db.AutoMigrate() 单次迁移），
// 并建立判断冻结守卫与默认定时任务；不再起后台 goroutine 避免启动期 DDL 写锁竞态。
func migrateAppTables() {
	db.Dao.AutoMigrate(
		&data.StockInfo{},
		&data.StockBasic{},
		&data.FollowedStock{},
		&data.IndexBasic{},
		&data.Settings{},
		&data.FollowedFund{},
		&data.FundBasic{},
		&data.Group{},
		&data.GroupStock{},
		&data.AIConfig{},
		&data.TradingRecord{},
	)
	// 冻结账本的防改写触发器：库层拒绝 UPDATE/DELETE（更正只能追加新记录）。
	if err := data.EnsureJudgmentGuards(); err != nil {
		log.SugaredLogger.Errorf("建判断冻结守卫失败：%v", err)
	}

	// 初始化 global_stock_index_cache 定时任务
	initGlobalStockIndexCacheTask()
}

// initGlobalStockIndexCacheTask 创建「全球指数缓存」默认任务。
//
// 与其它默认任务走同一入口 CronTaskApi.Create（同一个类型校验、同一处落库），
// 之前这里自己写了一份「count == 0 就 db.Dao.Create」的判断。本函数在
// main 的 AutoMigrate 之后调用，DAO 与 cron_tasks 表此时已就绪。
func initGlobalStockIndexCacheTask() {
	var count int64
	if err := db.Dao.Model(&models.CronTask{}).Where("task_type = ?", "global_stock_index_cache").Count(&count).Error; err != nil {
		log.SugaredLogger.Errorf("读取全球指数缓存任务失败：%v", err)
		return
	}
	if count > 0 {
		return
	}
	task := &models.CronTask{
		Name:        "全球指数缓存",
		CronExpr:    "0 0/5 * * * *", // 每 5 分钟：秒=0、分钟=0/5
		TaskType:    "global_stock_index_cache",
		Target:      "",
		Params:      `{"crawlTimeOut": 30}`,
		Enable:      true,
		Status:      "active",
		Description: "自动缓存全球股票指数数据",
	}
	if err := db.Dao.Create(task).Error; err != nil {
		log.SugaredLogger.Errorf("创建 global_stock_index_cache 定时任务失败：%v", err)
		return
	}
	log.SugaredLogger.Info("创建 global_stock_index_cache 定时任务成功")
}

func updateBasicInfo() {
	config := data.GetSettingConfig()
	if config.UpdateBasicInfoOnStart {
		//更新基本信息
		go data.NewStockDataApi().GetStockBaseInfo()
		go data.NewStockDataApi().GetIndexBasic()
	}
}

func checkDir(dir string) {
	if err := os.MkdirAll(dir, os.ModePerm); err != nil {
		log.SugaredLogger.Errorf("create dir %s failed: %v", dir, err)
	}

}

// crashOutputFile 持有崩溃转储文件句柄，避免被 GC 回收后关闭（运行时不会重新打开它）。
var crashOutputFile *os.File

// setupCrashOutput 把 Go 运行时致命错误的完整堆栈转储写入 logs/crash.log。
// 覆盖场景：任意 goroutine 中未捕获的 panic、并发 map 读写、栈溢出、fatal error 等。
// 这类错误默认只写 stderr，GUI 程序无控制台时表现为“进程静默消失”。
func setupCrashOutput() {
	dir := apppath.LogsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "crash.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	crashOutputFile = f
	_ = debug.SetCrashOutput(f, debug.CrashOptions{})
}

// —— 运行标记与「上次没正常退出」检测（WB-SIDEBAR-STALL-INVESTIGATE-20261110-01）——
//
// 背景：2026-11-10 10:13 那次进程消失，既没有 shutdown 回调，也没有 main 返回那行，
// crash.log 也没写——说明是被 os.Exit / TerminateProcess 一类「跳过 defer」的方式带走的。
// 事后追不回来，所以改成「下一次启动时查上一轮的标记」：标记还在就记一行 WARN，
// 连同 info.log 最后一行（进程最后一次处理请求的时刻）一起写出来。

// 标记按 pid 归属：同一份数据目录可能同时有多个进程——被单实例锁挡下的第二实例在锁之前就走到了
// 这段启动代码，更新重启时新旧进程也会短暂重叠。所以三个操作都先看标记里的 pid：
//   - 只在那个 pid 已经不存活时才按「上次没正常退出」WARN；
//   - 只删自己 pid 的标记；
//   - 不覆盖仍存活实例的标记。
// 存活判定见 processAlive（process_alive_*.go）。

// runMarkerPath 运行标记文件：启动时写，正常退出时删。
func runMarkerPath() string {
	return filepath.Join(apppath.LogsDir(), "run.pid")
}

// runMarkerPID 读标记里的 pid。返回 ok=false 时 line 是标记原文（空 = 没有标记文件）。
func runMarkerPID() (pid int, line string, ok bool) {
	b, err := os.ReadFile(runMarkerPath())
	if err != nil {
		return 0, "", false
	}
	line = strings.TrimSpace(string(b))
	for _, field := range strings.Fields(line) {
		if v, found := strings.CutPrefix(field, "pid="); found {
			if n, err := strconv.Atoi(v); err == nil && n > 0 {
				return n, line, true
			}
		}
	}
	return 0, line, false
}

// writeRunMarker 写本轮的「活着」标记：pid / ppid / 启动时间 / 版本 / 命令行。
// 标记属于仍在运行的另一个实例时不覆盖：谁还活着由它的 pid 说明，覆盖会让那次硬杀无处可查。
func writeRunMarker() {
	if pid, line, ok := runMarkerPID(); ok && pid != os.Getpid() && processAlive(pid) {
		log.SugaredLogger.Infof("运行标记由仍在运行的实例持有（pid=%d），本轮 pid=%d 不覆盖：%s",
			pid, os.Getpid(), line)
		return
	}
	line := fmt.Sprintf("pid=%d ppid=%d startTime=%s version=%s commit=%s cmdline=%s",
		os.Getpid(), os.Getppid(), time.Now().Format("2006-01-02 15:04:05"),
		Version, VersionCommit, strings.Join(os.Args, " "))
	if err := os.WriteFile(runMarkerPath(), []byte(line), 0o644); err != nil {
		log.SugaredLogger.Warnf("写运行标记失败（下次启动查不到本轮是否正常退出）：%v", err)
	}
}

// clearRunMarker 正常退出时删掉自己 pid 的标记；别人的标记不动（那是仍在运行的实例的痕迹）。
// 读不出 pid 的标记是上一轮写坏留下的，也不动：留给下次启动按「没正常退出」报出来。
// 删不掉只会让下次启动多一条 WARN，不影响运行。
func clearRunMarker() {
	pid, line, ok := runMarkerPID()
	if !ok || pid != os.Getpid() {
		if line != "" && !ok {
			log.SugaredLogger.Warnf("运行标记读不出 pid（内容：%s），本轮不做删除", line)
		}
		return
	}
	_ = os.Remove(runMarkerPath())
}

// checkPreviousRun 上一轮的标记还在、且那个 pid 已经不存活，才说明它没走到 shutdown 回调
// 或 main 返回（正常退出会删标记）。pid 还活着就是同期在跑的另一个实例：记一行 INFO 后继续。
func checkPreviousRun() {
	pid, prev, ok := runMarkerPID()
	if prev == "" {
		return
	}
	infoLog := filepath.Join(apppath.LogsDir(), "info.log")
	if !ok {
		// 读不出 pid（写了一半或格式坏了）：按没正常退出报，原样带上标记内容。
		log.SugaredLogger.Warnf("上次运行的标记读不出 pid（内容：%s），按没正常退出处理；info.log 最后一行：%s",
			prev, lastLogLine(infoLog))
		return
	}
	if processAlive(pid) {
		log.SugaredLogger.Infof("另一个实例仍在运行（pid=%d），本轮启动不按「上次没正常退出」处理：%s", pid, prev)
		return
	}
	log.SugaredLogger.Warnf("上次运行没有正常退出（pid=%d 已不存活，没走到 shutdown 回调、也没走到 main 返回）：%s；info.log 最后一行：%s",
		pid, prev, lastLogLine(infoLog))
}

// lastLogLine 取 info.log 最后一行（只读末尾 8KB）。
func lastLogLine(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return "（读不到 info.log：" + err.Error() + "）"
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "（读不到 info.log：" + err.Error() + "）"
	}
	const tail = 8192
	off := st.Size() - tail
	if off < 0 {
		off = 0
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return "（读不到 info.log：" + err.Error() + "）"
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return "（读不到 info.log：" + err.Error() + "）"
	}
	lines := strings.Split(strings.TrimRight(string(b), "\r\n"), "\n")
	return strings.TrimRight(lines[len(lines)-1], "\r")
}

// installSignalLogger 在收到退出信号时记录一条日志，便于区分“信号终止”与“崩溃”。
// 仅类 Unix 生效：Windows GUI 程序不接收控制台信号，重发信号的语义也不一致。
func installSignalLogger() {
	if goruntime.GOOS == "windows" {
		return
	}
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	go func() {
		sig := <-ch
		log.SugaredLogger.Errorf("收到退出信号 %v，进程即将退出 pid=%d", sig, os.Getpid())
		_ = log.SugaredLogger.Sync()
		// 恢复默认处理并重新触发，保留原有退出行为
		signal.Stop(ch)
		if p, err := os.FindProcess(os.Getpid()); err == nil {
			_ = p.Signal(sig)
		}
		os.Exit(0)
	}()
}

// portableWebView2Dir 让便携包用它自带的固定版本 WebView2 运行时。
// exe 同级有 WebView2Runtime 目录就返回它，交给 Wails 的 Windows 选项 WebviewBrowserPath
// （wv2installer 认这个值：有它就不走引导程序、也不读注册表），目标机不必另装运行时；
// 没有这个目录返回空串，行为和普通安装包一致。
//
// 不能只设 WEBVIEW2_BROWSER_EXECUTABLE_FOLDER：-webview2 embed 那条路会先把该环境变量清空
// （go-webview2 的 preventEnvAndRegistryOverrides），实测 exe 仍然起的是系统里那份运行时。
func portableWebView2Dir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	dir := filepath.Join(filepath.Dir(exe), "WebView2Runtime")
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return ""
	}
	// 打一行日志：这个目录有没有真的被采用，靠它和浏览器进程的实际路径确认
	log.SugaredLogger.Infof("便携包 WebView2 固定运行时：%s", dir)
	return dir
}

// PanicHandler 捕获 panic 的包装函数
func PanicHandler() {
	if r := recover(); r != nil {
		fmt.Printf("Recovered from panic: %v\n", r)
		debug.PrintStack()
	}
}
