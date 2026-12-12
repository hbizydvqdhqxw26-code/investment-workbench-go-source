package pools

import "testing"

// 原始返回要是请求那天的才存：上游成功返回了前一交易日（东财 qdate、同花顺 date 不等于请求日）时不进缓存，
// 否则错的那天会被锁进本地；没有日期字段的接口照旧只看成功码。
func TestRawResponseIsCachedOnlyForTheRequestedDay(t *testing.T) {
	ok := okResponseFor("2026-11-20")
	for body, want := range map[string]bool{
		`{"rc":0,"data":{"qdate":20261120,"pool":[]}}`:           true,
		`{"rc":0,"data":{"qdate":20261119,"pool":[]}}`:           false,
		`{"status_code":0,"data":{"date":"20261120","info":[]}}`: true,
		`{"status_code":0,"data":{"date":"20261119","info":[]}}`: false,
		`{"status_code":0,"data":{"info":[]}}`:                   true,
		`{"status_code":-1}`:                                     false,
	} {
		if got := ok([]byte(body)); got != want {
			t.Fatalf("%s: got %v want %v", body, got, want)
		}
	}
}
