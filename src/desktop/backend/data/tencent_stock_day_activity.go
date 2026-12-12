package data

import (
	"encoding/json"
	"fmt"
	"time"
)

func (t *TencentKLineApi) decodeActivityDay(raw []byte, symbol string) (*KLineSourceResult, error) {
	var response struct {
		Code int
		Data map[string]struct {
			Day    tencentStockDayRows
			Qfqday tencentStockDayRows
		}
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return nil, err
	}
	if response.Code != 0 {
		return nil, fmt.Errorf("unexpected API code: %d", response.Code)
	}
	stock, ok := response.Data[symbol]
	if !ok {
		return nil, nil
	}
	result := t.selectKLineRows(stock.Qfqday, stock.Day)
	if result != nil {
		rows := stock.Qfqday
		if result.Adjustment == "none" {
			rows = stock.Day
		}
		for i := range *result.Data {
			bar := &(*result.Data)[i]
			bar.Amount = ""
			bar.Volume = rows[i][5]
		}
	}
	return result, nil
}

type tencentStockDayRows [][]string

func (rows *tencentStockDayRows) UnmarshalJSON(raw []byte) error {
	var series [][]json.RawMessage
	if err := json.Unmarshal(raw, &series); err != nil {
		return err
	}
	*rows = nil
	decoded := make(tencentStockDayRows, 0, len(series))
	for _, columns := range series {
		if len(columns) < 6 {
			continue
		}
		// 尾随字段可能是公司行动对象。只读取日期、OHLC 和成交量。
		row := make([]string, 6)
		if err := json.Unmarshal(columns[0], &row[0]); err != nil {
			continue
		}
		if _, err := time.Parse(time.DateOnly, row[0]); err != nil {
			continue
		}
		validPrices := true
		for i := 1; i < len(row); i++ {
			if err := json.Unmarshal(columns[i], &row[i]); err != nil {
				row[i] = string(columns[i])
			}
			row[i] = kLineActivityField(row[i])
			if i < 5 {
				if price, valid := kLineNonnegative(row[i]); !valid || price == 0 {
					validPrices = false
					break
				}
			}
		}
		if validPrices {
			decoded = append(decoded, row)
		}
	}
	if series != nil && (len(series) == 0 || len(decoded) > 0) {
		*rows = decoded
	}
	return nil
}
