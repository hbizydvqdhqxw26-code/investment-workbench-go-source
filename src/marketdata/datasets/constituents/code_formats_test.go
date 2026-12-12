package constituents

import (
	"reflect"
	"testing"
)

func TestIndexMembersUseStockClassification(t *testing.T) {
	body := buildMinimalXLSX(t, [][]string{
		{"样本代码"}, {"430047"}, {"830799"}, {"872808"}, {"920001"}, {"600519"}, {"1"},
		{"004001"}, {"900901"}, {"200002"}, {"510300"}, {"159915"}, {"113050"}, {"123001"}, {"399001"}, {"600519"},
	})
	got, err := parseIndexMembers(IndexDef{Code: "000300", Label: "测试指数"}, body)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"bj430047", "bj830799", "bj872808", "bj920001", "sh600519", "sz000001"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("members=%v, want %v", got, want)
	}
}
