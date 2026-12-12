package data

import (
	"context"
	"fmt"
	"testing"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"go-stock/backend/testsupport"
)

// TestFetchNeaPolicyNews 验证能源局 datasource JSON 抓取器（需联网）
func TestFetchNeaPolicyNews(t *testing.T) {
	testsupport.RequireNetwork(t)
	items := market.FetchNeaPolicyNews(context.Background(), 10)
	if len(items) == 0 {
		t.Fatal("能源局抓取结果为空")
	}
	for i, item := range items {
		if i >= 5 {
			break
		}
		fmt.Printf("%s | %s | %s\n", item.Date, item.Title, item.Url)
	}
	if items[0].Source != "国家能源局" {
		t.Fatalf("来源错误: %s", items[0].Source)
	}
	for _, item := range items {
		if len(item.Title) > 0 && (item.Title[0] == '<' || containsAngleBracket(item.Title)) {
			t.Fatalf("标题残留 HTML 标签: %s", item.Title)
		}
	}
}

func containsAngleBracket(s string) bool {
	for _, c := range s {
		if c == '<' || c == '>' {
			return true
		}
	}
	return false
}
