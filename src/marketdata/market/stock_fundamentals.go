package market

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Share the F10 endpoint and report IDs with the desktop adapters even though
// the compact research view requests only the columns it consumes.
const (
	EastmoneyStockF10URL  = "https://datacenter.eastmoney.com/securities/api/data/v1/get"
	EastmoneyF10Company   = "RPT_F10_ORG_BASICINFO"
	EastmoneyF10Financial = "RPT_PCF10_FINANCEMAINFINADATA"
)

func ReadStockF10(ctx context.Context, client *http.Client, rawCode, report string) (map[string]any, time.Time, error) {
	code, err := DisclosureCode(rawCode)
	if err != nil {
		return nil, time.Time{}, err
	}
	secucode := code[2:] + "." + strings.ToUpper(code[:2])
	columns, sortColumn := "", ""
	switch report {
	case EastmoneyF10Company:
		columns = "SECUCODE,SECURITY_NAME_ABBR,ORG_NAME,MAIN_BUSINESS,CSRC_INDUSTRY_NAME"
	case EastmoneyF10Financial:
		columns = "SECUCODE,REPORT_DATE,REPORT_TYPE,TOTAL_OPERATEINCOME,PARENT_NETPROFIT,KCFJCXSYJLR,TOTALOPERATEREVETZ,PARENTNETPROFITTZ"
		sortColumn = "REPORT_DATE"
	default:
		return nil, time.Time{}, fmt.Errorf("未知东财 F10 报表")
	}
	values := url.Values{
		"reportName": {report}, "columns": {columns}, "filter": {`(SECUCODE="` + secucode + `")`},
		"pageNumber": {"1"}, "pageSize": {"1"}, "source": {"HSF10"}, "client": {"PC"},
	}
	if sortColumn != "" {
		values.Set("sortColumns", sortColumn)
		values.Set("sortTypes", "-1")
	}
	var response struct {
		Success bool `json:"success"`
		Result  *struct {
			Count int              `json:"count"`
			Data  []map[string]any `json:"data"`
		} `json:"result"`
	}
	at, err := fetchDisclosure(ctx, client, http.MethodGet, EastmoneyStockF10URL+"?"+values.Encode(),
		"https://emweb.securities.eastmoney.com/", nil, &response)
	if err != nil {
		return nil, time.Time{}, err
	}
	if !response.Success || response.Result == nil {
		return nil, time.Time{}, fmt.Errorf("东财 F10 未确认查询成功")
	}
	if response.Result.Count < 0 || len(response.Result.Data) != min(1, response.Result.Count) {
		return nil, time.Time{}, fmt.Errorf("东财 F10 记录数与回包不符")
	}
	if response.Result.Count == 0 {
		return nil, at, nil
	}
	row := response.Result.Data[0]
	id, _ := row["SECUCODE"].(string)
	if !strings.EqualFold(id, secucode) {
		return nil, time.Time{}, fmt.Errorf("东财 F10 回包与所查证券不符")
	}
	return row, at, nil
}
