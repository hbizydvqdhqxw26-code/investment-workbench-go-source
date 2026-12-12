package market

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// 本文件守 C10 的两条：估值字段映射（f9 → 动态 PE、f23 → PB）与分页四态
// （ok / empty / partial / unavailable）。全部用假传输层喂回包，不打网络。

// bkWithFakePages 把单页抓取换成按页号返回的假实现，用例结束还原。
func bkWithFakePages(t *testing.T, pages map[int]func() (*bkConstituentsResponse, error)) {
	t.Helper()
	t.Cleanup(UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
		return nil, errors.New("offline getbkzj fixture")
	}))
	previous := bkConstituentsFetchPage
	previousFallback := bkConstituentsFallback
	previousSupplement := bkConstituentQuoteSupplement
	bkConstituentsFallback = nil
	bkConstituentQuoteSupplement = nil
	bkConstituentsFetchPage = func(_ context.Context, code string, page, pageSize int) (*bkConstituentsResponse, error) {
		fn, ok := pages[page]
		if !ok {
			return nil, fmt.Errorf("没有准备第 %d 页", page)
		}
		return fn()
	}
	t.Cleanup(func() {
		bkConstituentsFetchPage, bkConstituentsFallback = previous, previousFallback
		bkConstituentQuoteSupplement = previousSupplement
	})
}

func TestGetbkzjConstituentsNormalizesChinaMerchantsBank(t *testing.T) {
	const response = `{"rc":0,"data":{"total":2,"diff":[
		{"f12":"600036","f13":1,"f14":"招商银行","f2":4309,"f18":4352,"f4":-43,"f3":-99,"f8":32,"f9":700,"f10":72,
		 "f23":92,"f5":663567,"f6":2861398624,"f20":1086723146947,"f21":888901215446,"f62":-201158320,"f184":-703,
		 "f124":1795587607,"f152":2},
		{"f12":"600000","f13":1,"f14":"未知字段样例","f2":"-","f18":12000,"f4":"bad","f3":null,"f5":0,"f6":0,
		 "f62":"-","f184":0,"f124":1795587606,"f152":3}]}}`
	calls := 0
	t.Cleanup(UseSourceGetter(func(_ context.Context, raw, referer string) ([]byte, error) {
		calls++
		u, err := url.Parse(raw)
		if err != nil {
			return nil, err
		}
		q := u.Query()
		if u.Hostname() != "data.eastmoney.com" || u.Path != "/dataapi/bkzj/getbkzj" ||
			q.Get("code") != "b:BK0475" || q.Get("key") != "f2,f3,f4,f5,f6,f8,f9,f10,f18,f20,f21,f23,f62,f124,f152,f184" ||
			len(q) != 2 || referer != "https://data.eastmoney.com/" {
			t.Errorf("unexpected constituent route: %s referer=%s", u, referer)
		}
		return []byte(response), nil
	}))
	got, err := fetchBKConstituentsFromGetbkzj(t.Context(), "BK0475")
	if err != nil || calls != 1 || len(got.Rows) != 2 || got.Total != 2 ||
		got.AsOf != "2026-11-25 14:20:07" || got.OldestAsOf != "2026-11-25 14:20:06" {
		t.Fatalf("getbkzj result=%+v calls=%d err=%v", got, calls, err)
	}
	// The explicitly supplied f18=4352 drives the 47.87 limit price.
	want := BKConstituentStock{
		Code: "600036", Name: "招商银行", Price: 43.09, ChangePercent: -0.99, Change: -0.43,
		Volume: 663567, DealAmount: 2861398624, TurnoverRate: 0.32, VolumeRatio: 0.72,
		PERatio: 7, PBRatio: 0.92, TotalMarketCap: 1086723146947, FlowMarketCap: 888901215446,
		MainNetInflow: -201158320, MainNetInflowPct: -7.03, LimitPrice: 47.87,
	}
	if got.Rows[0] != want || len(got.UnknownFields[want.Code]) != 0 {
		t.Fatalf("招商银行 got=%+v want=%+v unknown=%v", got.Rows[0], want, got.UnknownFields[want.Code])
	}
	fields := got.UnknownFields["600000"]
	for _, field := range []string{"price", "change_pct", "change", "pe", "main_net"} {
		if !slices.Contains(fields, field) {
			t.Errorf("missing field %s recorded as known: %v", field, fields)
		}
	}
	for _, field := range []string{"pre_close", "volume", "amount", "main_net_pct", "as_of"} {
		if slices.Contains(fields, field) {
			t.Errorf("known field %s recorded as missing: %v", field, fields)
		}
	}
	if got.Rows[1].LimitPrice != 13.2 {
		t.Errorf("f18 with f152=3 gave limit price %v", got.Rows[1].LimitPrice)
	}
}

func TestGetbkzjConstituentsRejectsIncompleteRosterAndUsesClist(t *testing.T) {
	for _, body := range []string{
		`{"data":{"total":2,"diff":[{"f12":"600036","f14":"招商银行"}]}}`,
		`{"data":{"total":2,"diff":[{"f12":"600036","f14":"招商银行"},{"f12":"600036","f14":"招商银行"}]}}`,
		`{"data":{"total":0}}`,
	} {
		t.Run(body, func(t *testing.T) {
			bkWithFakePages(t, map[int]func() (*bkConstituentsResponse, error){1: bkPage(1, bkRows(1)...)})
			t.Cleanup(UseSourceGetter(func(context.Context, string, string) ([]byte, error) {
				return []byte(body), nil
			}))
			got := NewBKConstituentsApi().FetchBKConstituentsContext(t.Context(), "BK0475")
			if got.Provider != "东财 push2 clist" || got.State != BKConstituentsOK || len(got.Rows) != 1 {
				t.Fatalf("invalid getbkzj should fall back to clist: %+v", got)
			}
		})
	}
}

// bkPage 一页成功回包：源报总数 + 行。
func bkPage(total int, rows ...bkConstituentsRow) func() (*bkConstituentsResponse, error) {
	return func() (*bkConstituentsResponse, error) {
		resp := &bkConstituentsResponse{}
		resp.Data.Total = total
		resp.Data.Diff = rows
		return resp, nil
	}
}

// bkFail 一页失败回包。
func bkFail(message string) func() (*bkConstituentsResponse, error) {
	return func() (*bkConstituentsResponse, error) { return nil, errors.New(message) }
}

func bkRows(count int) []bkConstituentsRow {
	rows := make([]bkConstituentsRow, 0, count)
	for i := 0; i < count; i++ {
		rows = append(rows, bkConstituentsRow{F12: fmt.Sprintf("sh%06d", 600000+i), F14: "行"})
	}
	return rows
}

// 板块成分出口：pe 取 f9、pb 取 f23。取 PE 与 PB 显著不同的值，取反了就对不上。
func TestBKConstituentsMapsPEFromF9AndPBFromF23(t *testing.T) {
	bkWithFakePages(t, map[int]func() (*bkConstituentsResponse, error){
		1: bkPage(1, bkConstituentsRow{F12: "sh601398", F14: "工商银行", F9: 6.8, F23: 0.7}),
	})
	got := NewBKConstituentsApi().FetchBKConstituents("BK0475")
	if got.State != BKConstituentsOK {
		t.Fatalf("state = %s，期望 ok：%+v", got.State, got.Errors)
	}
	if len(got.Rows) != 1 {
		t.Fatalf("行数 %d，期望 1", len(got.Rows))
	}
	row := got.Rows[0]
	if row.PERatio != 6.8 {
		t.Errorf("PERatio = %v，期望 f9 = 6.8", row.PERatio)
	}
	if row.PBRatio != 0.7 {
		t.Errorf("PBRatio = %v，期望 f23 = 0.7", row.PBRatio)
	}
	if row.Code != "sh601398" || row.Name != "工商银行" {
		t.Errorf("代码/名称解析错位：%+v", row)
	}
}

// 个股侧（online_metrics）与板块侧共用同一对字段号：这里按个股回包的形态取一遍。
func TestEastmoneyMetricPairReadsF9AndF23(t *testing.T) {
	if EastmoneyMetricFields != "f9,f23" {
		t.Fatalf("请求字段段 = %q，期望 f9,f23", EastmoneyMetricFields)
	}
	doc := `{"data":{"diff":[{"f9":31.2,"f23":2.4,"f2":10.0}]}}`
	row := gjson.Get(doc, "data.diff.0")
	pe, pb := EastmoneyMetricPair(func(field string) *float64 { return QuoteNumber(row.Get(field)) })
	if pe == nil || *pe != 31.2 {
		t.Fatalf("PE 没取到 f9：%v", pe)
	}
	if pb == nil || *pb != 2.4 {
		t.Fatalf("PB 没取到 f23：%v", pb)
	}
}

func TestBKConstituentsStates(t *testing.T) {
	cases := []struct {
		name        string
		pages       map[int]func() (*bkConstituentsResponse, error)
		wantState   string
		wantRows    int
		wantTotal   int
		wantFailed  []int
		wantErrKeys []string
	}{
		{
			name:        "首请求失败 → unavailable",
			pages:       map[int]func() (*bkConstituentsResponse, error){1: bkFail("EOF")},
			wantState:   BKConstituentsUnavailable,
			wantRows:    0,
			wantFailed:  []int{1},
			wantErrKeys: []string{"page_1"},
		},
		{
			name:        "第二页失败 → partial，保留已取行",
			pages:       map[int]func() (*bkConstituentsResponse, error){1: bkPage(150, bkRows(100)...), 2: bkFail("timeout")},
			wantState:   BKConstituentsPartial,
			wantRows:    100,
			wantTotal:   150,
			wantFailed:  []int{2},
			wantErrKeys: []string{"page_2"},
		},
		{
			name:      "源报零行 → empty",
			pages:     map[int]func() (*bkConstituentsResponse, error){1: bkPage(0)},
			wantState: BKConstituentsEmpty,
			wantRows:  0,
			wantTotal: 0,
		},
		{
			name:      "全部页成功 → ok",
			pages:     map[int]func() (*bkConstituentsResponse, error){1: bkPage(2, bkRows(2)...)},
			wantState: BKConstituentsOK,
			wantRows:  2,
			wantTotal: 2,
		},
		{
			name: "首两页短于请求上限，仍翻至源报总数",
			pages: map[int]func() (*bkConstituentsResponse, error){
				1: bkPage(3, bkRows(2)...),
				2: bkPage(3, bkRows(3)[1:]...),
			},
			wantState: BKConstituentsOK,
			wantRows:  3,
			wantTotal: 3,
		},
		{
			name:        "源报总数却没有行 → unavailable 并写明依据",
			pages:       map[int]func() (*bkConstituentsResponse, error){1: bkPage(12)},
			wantState:   BKConstituentsUnavailable,
			wantRows:    0,
			wantTotal:   12,
			wantErrKeys: []string{"rows"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			bkWithFakePages(t, c.pages)
			got := NewBKConstituentsApi().FetchBKConstituents("BK0475")
			if got.State != c.wantState {
				t.Fatalf("state = %s，期望 %s（errors=%v）", got.State, c.wantState, got.Errors)
			}
			if len(got.Rows) != c.wantRows {
				t.Errorf("已取得行 %d，期望 %d", len(got.Rows), c.wantRows)
			}
			if got.Total != c.wantTotal {
				t.Errorf("源报总数 %d，期望 %d", got.Total, c.wantTotal)
			}
			if len(got.FailedPages) != len(c.wantFailed) {
				t.Fatalf("失败页 %v，期望 %v", got.FailedPages, c.wantFailed)
			}
			for i, p := range c.wantFailed {
				if got.FailedPages[i] != p {
					t.Errorf("失败页[%d] = %d，期望 %d", i, got.FailedPages[i], p)
				}
			}
			for _, k := range c.wantErrKeys {
				if strings.TrimSpace(got.Errors[k]) == "" {
					t.Errorf("errors 缺 %s：%v", k, got.Errors)
				}
			}
			t.Logf("%s：state=%s rows=%d total=%d failed=%v errors=%v",
				c.name, got.State, len(got.Rows), got.Total, got.FailedPages, got.Errors)
		})
	}
}

// 旧签名只取行，状态由 FetchBKConstituents 单管：第二页失败时它仍返回已取到的 100 行。
func TestGetBKConstituentStocksKeepsRows(t *testing.T) {
	bkWithFakePages(t, map[int]func() (*bkConstituentsResponse, error){
		1: bkPage(150, bkRows(100)...), 2: bkFail("timeout"),
	})
	if got := NewBKConstituentsApi().GetBKConstituentStocks("BK0475"); len(got) != 100 {
		t.Fatalf("旧签名返回 %d 行，期望 100", len(got))
	}
}
