package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// 交易时段边界字面量：钟点写法与 HHMM 写法。
// 1500 不作为 HHMM 检查——它在仓里被用作分页/K 线根数的上限（daily_review_api.go、
// binance_futures_api.go 等），按字面量收会把无关代码一起报进来；钟点写法的 15:00 已经覆盖判定场景。
var (
	tradingClockLiteralRe = regexp.MustCompile(`\b(?:09?:15|09?:30|11:30|13:00|15:00|14:57)\b`)
	tradingHHMMLiteralRe  = regexp.MustCompile(`\b(?:915|930|1130|1300)\b`)
)

// tradingWindowLiteralBaseline 唯一实现之外已有的边界字面量，只减不增。
// 每条都是别的语义，不是交易时段判定：改这些文件时顺手减掉，不要往上加。
var tradingWindowLiteralBaseline = map[string]int{
	// 历史 K 线参数说明与 CLI 帮助里的「默认截到 15:00」（给人看的说明文字；默认值本身取 MinuteAfternoonClose）
	"marketdata/capability/historical_bars.go": 1,
	// 分时数据的注释与样例时刻
	"marketdata/market/market_trend_api.go": 3,
	// 分时时间轴生成（分钟轴本身的语义，不是「现在是否在交易时段」）
	"desktop/backend/data/tdx_kline_api.go": 16,
}

const tradingWindowImplementationFile = "marketdata/market/trading_calendar.go"

// TestTradingWindowLiteralRatchet 扫描仓库的两个 Go 模块，交易时段只在唯一实现中定义。
func TestTradingWindowLiteralRatchet(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	err = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && !strings.Contains(rel, "/") && rel != "desktop" && rel != "marketdata" {
				return filepath.SkipDir
			}
			switch d.Name() {
			case ".git", "node_modules", "build", "vendor", "dist", "frontend", "frontend-react":
				return filepath.SkipDir
			}
			if strings.Contains(rel, "/") {
				if _, moduleErr := os.Stat(filepath.Join(path, "go.mod")); moduleErr == nil {
					return filepath.SkipDir
				} else if !os.IsNotExist(moduleErr) {
					return moduleErr
				}
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		if rel == tradingWindowImplementationFile {
			return nil
		}
		raw, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		text := string(raw)
		n := len(tradingClockLiteralRe.FindAllStringIndex(text, -1)) + len(tradingHHMMLiteralRe.FindAllStringIndex(text, -1))
		if n > 0 {
			counts[rel] = n
		}
		return nil
	})
	if err != nil {
		t.Fatalf("扫描源码失败：%v", err)
	}

	var problems []string
	for file, n := range counts {
		allowed, ok := tradingWindowLiteralBaseline[file]
		if !ok {
			problems = append(problems, file+": 新出现 "+strconv.Itoa(n)+" 处（基线里没有这个文件）")
			continue
		}
		if n > allowed {
			problems = append(problems, file+": "+strconv.Itoa(n)+" 处，超过基线 "+strconv.Itoa(allowed))
		}
	}
	for file, allowed := range tradingWindowLiteralBaseline {
		if n, ok := counts[file]; !ok || n < allowed {
			t.Logf("可以下调基线：%s 现在 %d 处，基线 %d——把 tradingWindowLiteralBaseline 里的数改成实际值", file, n, allowed)
		}
	}
	if len(problems) == 0 {
		return
	}
	sort.Strings(problems)
	t.Fatalf("交易时段边界字面量出现在唯一实现之外（%s 之外不许重写窗口；判定请调用 TradingPhaseAt / InTradingWindow）：\n  %s\n"+
		"若是既有语义（注释、分时轴、工具描述），把该文件的实际处数登记进 tradingWindowLiteralBaseline；"+
		"数值只能往下调，新增违规不算交付。", tradingWindowImplementationFile, strings.Join(problems, "\n  "))
}
