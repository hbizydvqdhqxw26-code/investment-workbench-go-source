package data

import "testing"

// 腾讯港股行情变量名带 r_ 前缀（v_r_hk09660）。取代码时曾经用 ReplaceWithMap，
// 它按 map 遍历顺序替换，"v_r_" 和 "v_" 谁先谁后每次都可能不同：
// 先替 "v_" 就留下 "r_hk09660"，于是港股被当成新浪源（provider 写错）、
// 成交量额两条按 "hk" 前缀取值的分支也取不到（WB-036 真实接口里遇到，约每四次一次）。
// 这里循环多次，逼出「同一输入每次结果都可能不同」这类问题。
func TestParseTxStockDataHKCodeStable(t *testing.T) {
	const line = `v_r_hk09660="100~地平线机器人-W~09660~6.340~5.690~5.800~210980204.0~0~0~6.340~0~0~0~0~0~0~0~0~0~6.340~0~0~0~0~0~0~0~0~0~210980204.0~2025/04/29
14:14:52~0.650~11.42~6.450~5.710~6.340~210980204.0~1295585259.040~0~33.03~~0~0~13.01~702.2123~836.8986~HORIZONROBOT-W~0.00~10.380~3.320~1.00~-53.74~0~0~0~0~0~33.03~6.50~1.90~600~76.11~19.85~GP~19.70~11.51~0.63~-17.23~46.76~13200293682.00~11075904412.00~33.03~0.000~6.141~58.90~HKD~1~30";`

	for i := 0; i < 50; i++ {
		info, err := ParseTxStockData(line)
		if err != nil {
			t.Fatalf("第 %d 次解析失败：%v", i, err)
		}
		if info == nil {
			t.Fatalf("第 %d 次解析为空", i)
		}
		if info.Code != "hk09660" {
			t.Fatalf("第 %d 次得到代码 %q，期望 hk09660（r_ 前缀必须剥干净）", i, info.Code)
		}
		// 代码对了，港股的成交量额才走得到 "hk" 分支；取不到会写 0
		if info.Volume == "" || info.Volume == "0" {
			t.Fatalf("第 %d 次成交量为 %q，港股分支没取到", i, info.Volume)
		}
		if info.Amount == "" || info.Amount == "0" || info.Amount == "0.000" {
			t.Fatalf("第 %d 次成交额为 %q，港股分支没取到", i, info.Amount)
		}
		if got := QuoteProvider(info.Code); got != QuoteProviderTencent {
			t.Fatalf("第 %d 次 provider = %q，港股应走腾讯", i, got)
		}
	}
}
