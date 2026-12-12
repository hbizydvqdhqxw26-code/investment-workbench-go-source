package securitycatalog

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/go-resty/resty/v2"
)

type fundTransport func(*http.Request) (*http.Response, error)

func (transport fundTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestOnlineFundsDistinguishesEmptyFromUnavailable(t *testing.T) {
	for _, tc := range []struct {
		name      string
		body      string
		status    int
		wantCount int
	}{
		{"confirmed_empty", `{"ErrCode":0,"Datas":[]}`, 200, 0},
		{"missing", `{"ErrCode":0}`, 200, -1},
		{"null", `{"ErrCode":0,"Datas":null}`, 200, -1},
		{"rate_limited", `{"ErrCode":0,"Datas":[]}`, 429, -1},
		{"success", `{"ErrCode":0,"Datas":[{"CODE":"513310","NAME":"ETF","CATEGORYDESC":"基金","FundBaseInfo":{"FTYPE":"指数型-海外股票"}}]}`, 200, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := resty.NewWithClient(&http.Client{Transport: fundTransport(func(req *http.Request) (*http.Response, error) {
				if req.URL.Query().Get("key") != "513310" || req.URL.Host != "fundsuggest.eastmoney.com" {
					t.Fatalf("unexpected request %s", req.URL)
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})})
			got, err := OnlineFunds(t.Context(), client, "513310")
			if tc.wantCount < 0 {
				if err == nil || got != nil {
					t.Fatalf("bad upstream accepted: %+v, %v", got, err)
				}
			} else if err != nil || got == nil || len(got) != tc.wantCount {
				t.Fatalf("funds = %+v, %v", got, err)
			} else if tc.name == "success" && got[0].Type != "指数型-海外股票" {
				t.Fatalf("expected FundBaseInfo.FTYPE, got Type=%q", got[0].Type)
			}
		})
	}
}
