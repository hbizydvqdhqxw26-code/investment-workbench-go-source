package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/tdx"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/resolve"

	"github.com/tidwall/gjson"
)

var recordReplay = flag.Bool("record", false, "query the live sources once and rewrite testdata/replay (needs network)")

// replayCase 一条代表性查询：命令行参数 + 对回包的逐域校验（日期、单位、覆盖、五态）。
type replayCase struct {
	name  string
	args  []string
	check func(t *testing.T, packet gjson.Result)
}

// tapeExchange 一次在线请求与它的原始返回（不含请求头，故不含任何 Key）。
type tapeExchange struct {
	Request string            `json:"request"` // METHOD URL [body sha256]
	Status  int               `json:"status,omitempty"`
	Header  map[string]string `json:"header,omitempty"`
	Body    string            `json:"body,omitempty"`
	BodyB64 string            `json:"body_b64,omitempty"`
	Err     string            `json:"error,omitempty"`
}

type tapeFile struct {
	Now       time.Time      `json:"now"` // 录制时刻；回放时生产时钟冻结在这里
	Exchanges []tapeExchange `json:"exchanges"`
}

// tape 录制时转发到真实网络并记下返回；回放时只按请求查表，查不到就报错并记进 misses，绝不联网。
type tape struct {
	mu       sync.Mutex
	upstream http.RoundTripper // nil = 回放
	byKey    map[string]tapeExchange
	misses   []string
	requests int
}

// tapeExcludedHosts 不进磁带的主机：录制与回放都按取不到处理，结果确定。
// 通达信盘后日线包每天约 3.7 MB 二进制、压不小，由它自己的数据集测试覆盖。
var tapeExcludedHosts = map[string]string{"www.tdx.com.cn": "通达信盘后日线包不进回放磁带"}

var secretParam = []string{"key", "token", "secret", "apikey", "api_key", "access_token", "sign"}

// cacheBuster 报价源拼在 URL 里防缓存的墙钟秒 / 毫秒（腾讯 ?_=、新浪路径式 /rn=）：不影响返回，不进键。
var cacheBuster = regexp.MustCompile(`([?&/])(_|rn)=\d{10,13}\b`)

func tapeKey(req *http.Request) (string, error) {
	u := *req.URL
	q := u.Query()
	for name := range q {
		for _, secret := range secretParam {
			if strings.Contains(strings.ToLower(name), secret) {
				q.Set(name, "REDACTED")
			}
		}
	}
	u.RawQuery = q.Encode()
	key := req.Method + " " + cacheBuster.ReplaceAllString(u.String(), "${1}${2}=<ts>")
	if req.Body != nil && req.Body != http.NoBody {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			return "", err
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
		sum := sha256.Sum256(body)
		key += " " + hex.EncodeToString(sum[:8])
	}
	return key, nil
}

func (tp *tape) RoundTrip(req *http.Request) (*http.Response, error) {
	tp.mu.Lock()
	tp.requests++
	tp.mu.Unlock()
	key, err := tapeKey(req)
	if err != nil {
		return nil, err
	}
	if reason, excluded := tapeExcludedHosts[req.URL.Hostname()]; excluded {
		return nil, errors.New("replay: " + reason)
	}
	tp.mu.Lock()
	ex, ok := tp.byKey[key]
	if !ok && tp.upstream == nil {
		tp.misses = append(tp.misses, key)
	}
	tp.mu.Unlock()
	if !ok {
		if tp.upstream == nil {
			return nil, fmt.Errorf("replay: request not recorded: %s", key)
		}
		ex = tp.fetch(req, key)
		tp.mu.Lock()
		if prior, seen := tp.byKey[key]; seen { // 并发的同一请求只留第一份，回放与录制给同样的内容
			ex = prior
		} else {
			tp.byKey[key] = ex
		}
		tp.mu.Unlock()
	}
	if ex.Err != "" {
		return nil, errors.New(ex.Err)
	}
	body := []byte(ex.Body)
	if ex.BodyB64 != "" {
		if body, err = base64.StdEncoding.DecodeString(ex.BodyB64); err != nil {
			return nil, err
		}
	}
	resp := &http.Response{StatusCode: ex.Status, Status: fmt.Sprintf("%d %s", ex.Status, http.StatusText(ex.Status)),
		Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Request: req,
		Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1}
	for name, value := range ex.Header {
		resp.Header.Set(name, value)
	}
	return resp, nil
}

func (tp *tape) requestCount() int {
	tp.mu.Lock()
	defer tp.mu.Unlock()
	return tp.requests
}

func (tp *tape) fetch(req *http.Request, key string) tapeExchange {
	ex := tapeExchange{Request: key}
	resp, err := tp.upstream.RoundTrip(req)
	if err != nil {
		ex.Err = err.Error()
		return ex
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		ex.Err = err.Error()
		return ex
	}
	ex.Status = resp.StatusCode
	ex.Header = map[string]string{}
	for _, name := range []string{"Content-Type", "Content-Encoding", "Location"} {
		if v := resp.Header.Get(name); v != "" {
			ex.Header[name] = v
		}
	}
	if utf8.Valid(body) {
		ex.Body = string(body)
	} else {
		ex.BodyB64 = base64.StdEncoding.EncodeToString(body)
	}
	return ex
}

// useTape 把进程内所有在线出口接到 tp：行情出口、行情直连读取器、默认 HTTP 传输；通达信 TCP 指向已关闭的本机端口，
// 录制与回放都确定地失败，换到通达信可达的机器上结果也不变。
func useTape(t *testing.T, tp *tape) {
	t.Helper()
	t.Cleanup(egress.UseTransport(tp))
	t.Cleanup(market.UseSourceTransport(tp))
	oldDefault := http.DefaultTransport
	http.DefaultTransport = tp
	t.Cleanup(func() { http.DefaultTransport = oldDefault })
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := listener.Addr().String()
	_ = listener.Close()
	t.Cleanup(tdx.PresetAddresses([]string{closed}, "main", "mac", "macEx", "ex"))
	// 回放不依赖跨查询的失败计数：同一进程里先失败的来源不应让后面的查询跳过它。
	breaker := resolve.NewBreaker()
	breaker.Threshold = math.MaxInt
	oldBreaker := resolve.DefaultBreaker
	resolve.DefaultBreaker = breaker
	t.Cleanup(func() { resolve.DefaultBreaker = oldBreaker })
}

// normalizePacket 去掉每次运行或跨平台都会变的字段（采集时点、耗时、本机缺失文件路径与系统报错文案），其余逐字节比对。
func normalizePacket(t *testing.T, raw []byte, missingSnapshotErr string) []byte {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("packet is not JSON: %v\n%s", err, raw)
	}
	var walk func(any) any
	walk = func(node any) any {
		switch n := node.(type) {
		case map[string]any:
			for k, child := range n {
				switch k {
				case "fetched_at", "ms", "elapsed_ms", "duration_ms":
					n[k] = "<varies>"
				default:
					n[k] = walk(child)
				}
			}
		case []any:
			for i := range n {
				n[i] = walk(n[i])
			}
		case string:
			if missingSnapshotErr != "" && strings.Contains(n, missingSnapshotErr) {
				return strings.ReplaceAll(n, missingSnapshotErr, "open <missing-snapshot-config>: <not-exist>")
			}
		}
		return node
	}
	out, err := json.MarshalIndent(walk(v), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(out, '\n')
}

var fiveStates = map[string]bool{contract.StatusOK: true, contract.StatusPartial: true, contract.StatusEmpty: true,
	contract.StatusStale: true, contract.StatusUnavailable: true}

// TestRepresentativeQueriesReplay：M1c / M2a 的对照基准。一组代表性查询的在线返回录在 testdata/replay/tape.json，
// 回放时冻结生产时钟在录制时刻、拦截全部出口，CLI 输出（去掉采集时点与耗时）须与快照逐字节一致，并逐域校验
// 日期、单位、覆盖与五态。重新录制：go test -run TestRepresentativeQueriesReplay -record（需要网络）。
func TestRepresentativeQueriesReplay(t *testing.T) {
	dir := filepath.Join("testdata", "replay")
	tapePath := filepath.Join(dir, "tape.json.gz")
	tp := &tape{byKey: map[string]tapeExchange{}}
	var now time.Time
	if *recordReplay {
		tp.upstream = http.DefaultTransport.(*http.Transport).Clone()
		now = time.Now().Truncate(time.Second)
	} else {
		f, err := os.Open(tapePath)
		if err != nil {
			t.Fatalf("read tape (record with -record): %v", err)
		}
		defer f.Close()
		zr, err := gzip.NewReader(f)
		if err != nil {
			t.Fatal(err)
		}
		var file tapeFile
		if err := json.NewDecoder(zr).Decode(&file); err != nil {
			t.Fatal(err)
		}
		now = file.Now
		for _, ex := range file.Exchanges {
			tp.byKey[ex.Request] = ex
		}
	}
	useProductConfigDir(t) // 空的 CLI 配置目录：不读本机任何出口或 Key 配置
	missingSnapshotCfg := filepath.Join(dir, "no-snapshot-link.json")
	t.Setenv("WB_SNAPSHOT_CONFIG", missingSnapshotCfg) // 冻结快照未登记，缺口文字稳定
	absMissingSnapshotCfg, err := filepath.Abs(missingSnapshotCfg)
	if err != nil {
		t.Fatal(err)
	}
	_, openErr := os.Open(absMissingSnapshotCfg)
	if openErr == nil {
		t.Fatalf("unexpected existing snapshot link: %s", absMissingSnapshotCfg)
	}
	missingSnapshotErr := openErr.Error()
	// 扶摇 Key 由环境的网络代理按主机注入请求头；进程里只放占位值让扶摇来源参与（录制带头、磁带不存请求头）。
	t.Setenv("FUYAO_API_KEY", "placeholder-injected-by-proxy")
	t.Setenv("TICKFLOW_API_KEY", "")
	useTape(t, tp)
	t.Cleanup(resolve.FreezeSystemNow(now))
	t.Logf("clock frozen at %s", now.In(market.TradingLocation).Format(time.DateTime))

	for _, tc := range representativeQueries() {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			err := run(t.Context(), append([]string{"--no-store"}, tc.args...), &out, &stderr)
			if err != nil && exitCodeFor(err) == exitUsage {
				t.Fatalf("usage error: %v\n%s", err, stderr.String())
			}
			raw := bytes.TrimSpace(out.Bytes())
			if verr := contract.ValidatePacket(raw); verr != nil {
				t.Fatalf("stdout is not one C06 packet: %v\n%s", verr, raw)
			}
			packet := gjson.ParseBytes(raw)
			if !fiveStates[packet.Get("status").String()] {
				t.Fatalf("status outside the five states: %s", packet.Get("status").Raw)
			}
			tc.check(t, packet)
			golden := filepath.Join(dir, tc.name+".packet.json")
			got := normalizePacket(t, raw, missingSnapshotErr)
			if *updateSnapshots || *recordReplay {
				if err := os.WriteFile(golden, got, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
			if !bytes.Equal(got, want) {
				t.Fatalf("%s 与快照不一致（审阅后用 -update 重写）:\n%s", golden, got)
			}
			t.Logf("status=%s as_of=%s provider=%s", packet.Get("status"), packet.Get("as_of"), packet.Get("provider"))
		})
	}
	if *recordReplay {
		file := tapeFile{Now: now}
		for _, ex := range tp.byKey {
			file.Exchanges = append(file.Exchanges, ex)
		}
		sort.Slice(file.Exchanges, func(i, j int) bool { return file.Exchanges[i].Request < file.Exchanges[j].Request })
		raw, err := json.MarshalIndent(file, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		var packed bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&packed, gzip.BestCompression)
		zw.ModTime = time.Time{} // 同样的内容压出同样的字节
		if _, err := zw.Write(append(raw, '\n')); err != nil || zw.Close() != nil {
			t.Fatalf("compress tape: %v", err)
		}
		if err := os.WriteFile(tapePath, packed.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Logf("recorded %d exchanges (%d bytes, %d gzipped)", len(file.Exchanges), len(raw), packed.Len())
	}
	if len(tp.misses) > 0 {
		t.Errorf("replay saw %d unrecorded requests (re-record with -record):\n%s", len(tp.misses), strings.Join(tp.misses, "\n"))
	}
}

// assertDate 结果所属交易日须等于查询的日期（不许悄悄换成别的交易日）。
func assertDate(t *testing.T, packet gjson.Result, want string) {
	t.Helper()
	if got := packet.Get("as_of").String(); !strings.HasPrefix(got, want) {
		t.Errorf("as_of=%q, want %s", got, want)
	}
}

func assertStatus(t *testing.T, packet gjson.Result, want ...string) {
	t.Helper()
	got := packet.Get("status").String()
	for _, w := range want {
		if got == w {
			return
		}
	}
	t.Errorf("status=%s, want one of %v; errors=%s", got, want, packet.Get("errors").Raw)
}

// inRange 数值在合理区间内，用来守单位（元 / 万元 / 亿元、百分数 / 小数之类的错位会落到区间外）。
func inRange(t *testing.T, what string, v gjson.Result, lo, hi float64) {
	t.Helper()
	if !v.Exists() {
		t.Errorf("%s missing", what)
		return
	}
	if f := v.Float(); f < lo || f > hi {
		t.Errorf("%s=%v outside [%v, %v]", what, f, lo, hi)
	}
}

// representativeQueries 覆盖本容器能实网取到的各域，外加取不到的（展示 unavailable 的结构化缺口）。
// 日期都写死在录制前最近的交易日；相对日期（--days、最新报价、公告研报窗口）靠冻结的生产时钟固定。
func representativeQueries() []replayCase {
	const day = "2026-12-04"
	var poolZT int64 // 四池与市场历史的涨停数须一致（跨域核对）
	return []replayCase{
		{"stock_bars", []string{"stock", "bars", "--code", "sh600519", "--from", "2026-11-02", "--to", "2026-11-06"}, func(t *testing.T, p gjson.Result) {
			assertStatus(t, p, contract.StatusOK)
			assertDate(t, p, "2026-11-06")
			rows := p.Get("data.current_state.rows").Array()
			if len(rows) != 5 || rows[0].Get("date").String() != "2026-11-02" || p.Get("data.current_state.adjustment").String() != "none" {
				t.Fatalf("要 5 根不复权日线，首根 2026-11-02: %s", p.Get("data.current_state").Raw)
			}
			for _, r := range rows {
				assertBar(t, r)
			}
		}},
		{"history_bars", []string{"history", "bars", "--code", "sh600519", "--period", "1d", "--from", "2026-11-02", "--to", "2026-11-06"}, func(t *testing.T, p gjson.Result) {
			// 冻结快照要外部研究工具登记（snapshot-link.json），CLI 没配置时给结构化缺口。
			assertStatus(t, p, contract.StatusUnavailable)
			if !p.Get("errors.configuration").Exists() {
				t.Errorf("缺少 configuration 缺口: %s", p.Get("errors").Raw)
			}
		}},
		{"stock_quote", []string{"stock", "quote", "--code", "sh600519"}, func(t *testing.T, p gjson.Result) {
			assertStatus(t, p, contract.StatusOK)
			assertDate(t, p, day) // 周六录制：最新报价是周五收盘
			q := p.Get("data.current_state")
			if q.Get("name").String() != "贵州茅台" {
				t.Errorf("name=%s", q.Get("name"))
			}
			assertBar(t, q)
			inRange(t, "change_pct", q.Get("change_pct"), -10.5, 10.5)
			if got := (q.Get("price").Float()/q.Get("pre_close").Float() - 1) * 100; math.Abs(got-q.Get("change_pct").Float()) > 0.01 {
				t.Errorf("change_pct=%v，按价格算 %v（百分数口径）", q.Get("change_pct"), got)
			}
		}},
		{"lhb_summary", []string{"lhb", "summary", "--date", day}, func(t *testing.T, p gjson.Result) {
			assertStatus(t, p, contract.StatusOK)
			assertDate(t, p, day)
			n := 0
			for _, hm := range p.Get("data.current_state.hotMoneyActivities").Array() {
				for _, st := range hm.Get("stocks").Array() {
					n++
					if d := st.Get("buy").Float() - st.Get("sell").Float() - st.Get("net").Float(); math.Abs(d) > 1 {
						t.Errorf("%s 净额≠买−卖（元）: %s", st.Get("stockCode"), st.Raw)
					}
					inRange(t, "changeRate", st.Get("changeRate"), -31, 31)
				}
			}
			if n == 0 {
				t.Fatal("游资个股为空")
			}
		}},
		{"pool_summary", []string{"pool", "snapshot", "--date", day, "--view", "summary"}, func(t *testing.T, p gjson.Result) {
			// 一字涨停（YZT）要通达信盘后包，不进磁带：partial 且只缺 YZT。
			assertStatus(t, p, contract.StatusPartial)
			assertDate(t, p, day)
			if errs := p.Get("errors").Map(); len(errs) != 1 || !errs["YZT"].Exists() {
				t.Errorf("只应缺 YZT: %s", p.Get("errors").Raw)
			}
			c := p.Get("data.current_state.counts")
			zt, zb := c.Get("zt").Int(), c.Get("zb").Int()
			var ladder int64
			for _, step := range p.Get("data.current_state.ladder").Array() {
				ladder += step.Get("count").Int()
			}
			if zt == 0 || ladder != zt {
				t.Errorf("连板梯队人数 %d ≠ 涨停数 %d", ladder, zt)
			}
			if want := float64(zt) / float64(zt+zb) * 100; math.Abs(c.Get("seal_rate").Float()-want) > 1e-6 {
				t.Errorf("封板率 %v ≠ 涨停/(涨停+炸板) %v（百分数）", c.Get("seal_rate"), want)
			}
			poolZT = zt
		}},
		{"pool_zt", []string{"pool", "snapshot", "--date", day, "--pool", "ZT"}, func(t *testing.T, p gjson.Result) {
			assertStatus(t, p, contract.StatusPartial)
			rows := p.Get("data.current_state.zt").Array()
			if int64(len(rows)) != p.Get("data.current_state.counts.zt").Int() {
				t.Errorf("涨停名单 %d 行与计数 %s 不符", len(rows), p.Get("data.current_state.counts.zt"))
			}
			for _, r := range rows {
				inRange(t, r.Get("code").String()+" change_pct", r.Get("change_pct"), 4.5, 30.5) // 主板 5%/10%，创业板科创板 20%，北交所 30%
				if r.Get("boards").Int() < 1 {
					t.Errorf("%s boards=%s", r.Get("code"), r.Get("boards"))
				}
			}
		}},
		{"market_history", []string{"market", "state", "--view", "history", "--days", "3"}, func(t *testing.T, p gjson.Result) {
			// 广度历史在本容器取不到（东财 push2 等），其余齐全：partial。
			assertStatus(t, p, contract.StatusPartial)
			assertDate(t, p, day)
			series := p.Get("data.current_state.series").Array()
			if len(series) != 3 || series[2].Get("date").String() != day {
				t.Fatalf("要截至 %s 的 3 个交易日: %s", day, p.Get("data.current_state.series").Raw)
			}
			if poolZT != 0 && series[2].Get("zt_count").Int() != poolZT {
				t.Errorf("市场历史 %s 涨停 %s，四池 %d", day, series[2].Get("zt_count"), poolZT)
			}
			for _, s := range series {
				for _, idx := range []string{"hs300", "sz50", "zz500", "zz1000"} {
					inRange(t, idx, s.Get("style_pct."+idx), -11, 11)
				}
			}
		}},
		{"fundamentals", []string{"stock", "fundamentals", "--code", "sh600519"}, func(t *testing.T, p gjson.Result) {
			// 东财 F10（datacenter.eastmoney.com）不在本环境网络白名单：公司与财务缺口、研报与公告在。
			assertStatus(t, p, contract.StatusPartial)
			if !p.Get("errors.company").Exists() || len(p.Get("data.current_state.broker_research").Array()) == 0 {
				t.Errorf("errors=%s", p.Get("errors").Raw)
			}
		}},
		{"notices", []string{"stock", "notices", "--code", "sh600519"}, func(t *testing.T, p gjson.Result) {
			assertStatus(t, p, contract.StatusOK)
			assertDisclosures(t, p, "AN")
		}},
		{"reports", []string{"stock", "reports", "--code", "sh600519", "--days", "60"}, func(t *testing.T, p gjson.Result) {
			assertStatus(t, p, contract.StatusOK)
			assertDisclosures(t, p, "AP")
		}},
		{"board_rank", []string{"board", "rank", "--type", "industry", "--limit", "5"}, func(t *testing.T, p gjson.Result) {
			assertStatus(t, p, contract.StatusOK)
			assertDate(t, p, day)
			rows := p.Get("data.current_state.rows").Array()
			if len(rows) != 5 {
				t.Fatalf("要 5 行: %d", len(rows))
			}
			for _, r := range rows {
				parts := r.Get("super_large_net").Float() + r.Get("large_net").Float()
				if math.Abs(parts-r.Get("main_net").Float()) > 1 {
					t.Errorf("%s 主力净额≠超大单+大单（元）: %s", r.Get("code"), r.Raw)
				}
				inRange(t, "change_pct", r.Get("change_pct"), -11, 11)
			}
		}},
		{"security_search_name", []string{"stock", "search", "--query", "茅台"}, func(t *testing.T, p gjson.Result) {
			// 扶摇快照只有代码没有名称：按名称查给缺口，不报 empty。
			assertStatus(t, p, contract.StatusUnavailable)
			if !strings.Contains(p.Get("errors.证券名单").String(), "不含证券名称") {
				t.Errorf("errors=%s", p.Get("errors").Raw)
			}
		}},
		{"security_search_code", []string{"stock", "search", "--query", "600519"}, func(t *testing.T, p gjson.Result) {
			assertStatus(t, p, contract.StatusOK)
			if p.Get("data.current_state.0.code").String() != "sh600519" {
				t.Errorf("首行应是 sh600519: %s", p.Get("data.current_state").Raw)
			}
		}},
	}
}

// assertBar 一根日线或一笔报价：价格关系自洽，成交量以「手」计（成交额 ÷ (成交量 × 100) 落在最低与最高价之间）。
func assertBar(t *testing.T, r gjson.Result) {
	t.Helper()
	high, low := r.Get("high").Float(), r.Get("low").Float()
	if !(low > 0 && low <= high) {
		t.Errorf("high/low: %s", r.Raw)
		return
	}
	for _, k := range []string{"open", "close", "price"} {
		if v := r.Get(k); v.Exists() && (v.Float() < low || v.Float() > high) {
			t.Errorf("%s=%v 不在 [%v, %v]", k, v, low, high)
		}
	}
	if vol, amount := r.Get("volume").Float(), r.Get("amount").Float(); vol > 0 {
		if avg := amount / (vol * 100); avg < low*0.99 || avg > high*1.01 {
			t.Errorf("成交额/成交量 = %v，不在 [%v, %v]：成交量单位应为手、成交额为元", avg, low, high)
		}
	}
}

// assertDisclosures 公告 / 研报列表：按发布日倒序、日期在 as_of 之前、编号前缀对应来源。
func assertDisclosures(t *testing.T, p gjson.Result, idPrefix string) {
	t.Helper()
	rows := p.Get("data.current_state").Array()
	if len(rows) == 0 {
		t.Fatal("列表为空")
	}
	asOf, prev := p.Get("as_of").String(), "9999-12-31"
	if rows[0].Get("published_date").String() != asOf {
		t.Errorf("as_of=%s 应等于最新一条的发布日 %s", asOf, rows[0].Get("published_date"))
	}
	for _, r := range rows {
		d := r.Get("published_date").String()
		if d > prev || !strings.HasPrefix(r.Get("id").String(), idPrefix) || r.Get("code").String() != "sh600519" {
			t.Errorf("顺序或编号不对: %s", r.Raw)
		}
		prev = d
	}
}
