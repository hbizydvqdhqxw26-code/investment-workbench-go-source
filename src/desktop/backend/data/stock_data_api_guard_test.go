package data

// WB-RESP-NIL-GUARD：GetAllStocks 的取数失败路径曾只注释不 return，
// 传输失败时 resty 的 resp 为 nil，下一行 resp.Body() 会空指针 panic。
// 这里用注入的 transport 走真实函数，确认不 panic、返回空结果；成功路径不受影响。

import (
	"errors"
	"go-stock/backend/models"
	"testing"
)

// 传输失败（连接被拒）：不 panic，返回空结果。
func TestGetAllStocksReturnsEmptyOnTransportError(t *testing.T) {
	api := newStubStockDataApi(stubTransport{err: errors.New("connection refused")})
	res := api.GetAllStocks(1, 3000, "", models.TechnicalIndicators{})
	if res == nil {
		t.Fatal("失败时也应返回非 nil 的空结果，调用方不必再判空")
	}
	if len(res.Result.Data) != 0 {
		t.Fatalf("失败时不该有数据，实际 %d 条", len(res.Result.Data))
	}
}

// 成功路径回归：解析结果与字段不受守卫影响。
func TestGetAllStocksParsesOnSuccess(t *testing.T) {
	body := `{"success":true,"code":0,"result":{"data":[
		{"SECUCODE":"000001.SZ","SECURITY_CODE":"000001","SECURITY_NAME_ABBR":"平安银行","CHANGE_RATE":"1.23"},
		{"SECUCODE":"600000.SH","SECURITY_CODE":"600000","SECURITY_NAME_ABBR":"浦发银行","CHANGE_RATE":"-0.45"}
	],"count":2,"currentpage":1}}`
	api := newStubStockDataApi(stubTransport{body: []byte(body)})
	res := api.GetAllStocks(1, 3000, "", models.TechnicalIndicators{})
	if len(res.Result.Data) != 2 {
		t.Fatalf("应解析出 2 条，实际 %d 条", len(res.Result.Data))
	}
	if res.Result.Data[0].SECUCODE != "000001.SZ" || res.Result.Data[1].SECURITYNAMEABBR != "浦发银行" {
		t.Fatalf("字段解析不对：%+v %+v", res.Result.Data[0], res.Result.Data[1])
	}
}
