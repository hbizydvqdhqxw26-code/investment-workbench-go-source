package market

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

// 单个板块的实时行情（板块上下文看板的头部带）：与板块排行同一组东财字段，再加成交额 f6。
// 排行只给前 100 名，点开排在后面的板块时排行里找不到它，所以单独按 secid 取一次。

// BoardQuote 一个板块此刻的行情。字段口径与 BoardRankRow 相同；Amount 是板块成交额（元）。
type BoardQuote struct {
	Row      BoardRankRow `json:"row"`
	Amount   *float64     `json:"amount,omitempty"`
	AsOf     string       `json:"as_of,omitempty"` // 东财 f124 行情时点，没有就留空
	Provider string       `json:"provider,omitempty"`
}

const boardQuoteFields = boardRankFields + ",f6"

// GetBoardQuote 取一个板块（BK 代码，行业与概念通用）的实时行情。
func GetBoardQuote(code string) (BoardQuote, error) {
	code, ok := contract.NormalizeBoardCode(code)
	if !ok {
		return BoardQuote{}, fmt.Errorf("板块代码应为 BK 开头：%q", code)
	}
	ctx, cancel := context.WithTimeout(context.Background(), marketRequestTimeout)
	defer cancel()
	return localBoardQuote(ctx, code)
}

func localBoardQuote(ctx context.Context, code string) (BoardQuote, error) {
	m := 90
	rows, err := eastmoneyBoardQuoteBatch(ctx, []eastmoneyBoardMember{{Code: code, Market: &m}}, boardQuoteFields)
	if len(rows) == 0 {
		if err == nil {
			err = fmt.Errorf("东财没有返回 %s 的行情", code)
		}
		return BoardQuote{}, err
	}
	return ParseBoardQuote(rows[0])
}

// ParseBoardQuote 解析 ulist 的一行（单测直接喂样例）。
func ParseBoardQuote(raw json.RawMessage) (BoardQuote, error) {
	var row struct {
		boardRankRawRow
		F6 any `json:"f6"`
	}
	if err := json.Unmarshal(raw, &row); err != nil {
		return BoardQuote{}, fmt.Errorf("板块行情解析失败：%w", err)
	}
	if row.F12 == "" || row.F14 == "" {
		return BoardQuote{}, fmt.Errorf("板块行情缺少代码或名称")
	}
	res := BoardRankResult{Limit: 1}
	fillBoardRank(&res, []boardRankRawRow{row.boardRankRawRow})
	if len(res.Rows) == 0 {
		return BoardQuote{}, fmt.Errorf("板块行情没有有效行")
	}
	return BoardQuote{Row: res.Rows[0], Amount: boardFptr(row.F6), AsOf: res.AsOf, Provider: EastmoneyBoardQuoteSource}, nil
}
