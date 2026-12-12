package data

import (
	"testing"
)

// TestNormalizeTradingDirection 方向字段归一化：
// 兼容「操作/买卖标志」的 买入、卖出 与东方财富交割单「业务名称」的 证券买入、证券卖出。
func TestNormalizeTradingDirection(t *testing.T) {
	cases := []struct{ in, want string }{
		{"买入", "买入"},
		{"卖出", "卖出"},
		{"证券买入", "买入"},
		{"证券卖出", "卖出"},
		{"融资买入", "买入"},
		{"融券卖出", "卖出"},
		{"红利入账", ""},
		{"利息归本", ""},
		{"银行转存", ""},
		{"申购中签", ""},
		{"新股入账", ""},
		{"", ""},
	}
	for _, c := range cases {
		if got := normalizeTradingDirection(c.in); got != c.want {
			t.Errorf("normalizeTradingDirection(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
