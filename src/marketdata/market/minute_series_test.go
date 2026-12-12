package market

import (
	"github.com/tidwall/gjson"
	"testing"
)

func TestParseTencentMinutesSTARVolumeHands(t *testing.T) {
	// 腾讯 minute/query 累计量结构；量值复用日线单位回归样本，分钟分配为构造边界。
	stock := gjson.Parse(`{"data":[{"date":"20261130","data":["0930 100 60681900","0931 101 60681953"]}]}`)
	for _, tc := range []struct {
		code          string
		first, second float64
	}{
		{"sh688981", 606819, 0.53}, {"sh689009", 606819, 0.53}, {"sz000001", 60681900, 53},
	} {
		got, err := parseTencentMinutes(stock, tc.code, 1)
		if err != nil || len(got.Rows) != 2 || got.Rows[0].Volume == nil || *got.Rows[0].Volume != tc.first || got.Rows[1].Volume == nil || *got.Rows[1].Volume != tc.second {
			t.Fatalf("%s: %+v %v", tc.code, got, err)
		}
	}
}
