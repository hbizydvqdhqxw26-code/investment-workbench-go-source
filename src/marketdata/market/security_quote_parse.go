package market

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"

	"github.com/duke-git/lancet/v2/strutil"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func DecodeGB18030(body []byte) string {
	decoded, _ := simplifiedchinese.GB18030.NewDecoder().Bytes(body)
	return string(decoded)
}

func parseSecurityQuote(code, provider, payload string) (SecurityQuote, error) {
	row := SecurityQuote{Code: code, Provider: provider}
	var err error
	if provider == QuoteProviderTencent {
		row.Fields, row.Currency, row.Index, err = parseTencentQuoteFields(code, payload)
		return row, err
	}
	legacy := []string{"hq_str_" + code, payload}
	switch {
	case strings.HasPrefix(code, "gb_"):
		row.Fields, err = parseUSQuoteFields(legacy)
		row.Currency = "USD"
	case strings.HasPrefix(code, "hk"):
		row.Fields, err = parseHKQuoteFields(legacy)
		row.Currency = "HKD"
	default:
		row.Fields, err = parseMainlandSinaQuoteFields(legacy)
		row.Currency = "CNY"
	}
	return row, err
}

func parseTencentQuoteFields(code, payload string) (map[string]string, string, bool, error) {
	parts := strings.Split(payload, "~")
	if len(parts) < 38 {
		return nil, "", false, fmt.Errorf("腾讯报价字段不足")
	}
	if parts[1] == "" || !strings.HasSuffix(code, parts[2]) || parts[2] == "" {
		return nil, "", false, fmt.Errorf("腾讯报价内的证券身份不匹配")
	}
	fields := map[string]string{
		"股票代码": code, "股票名称": parts[1], "当前价格": parts[3], "昨日收盘价": parts[4],
		"今日开盘价": parts[5], "今日最高价": parts[33], "今日最低价": parts[34],
	}
	isHK := strings.HasPrefix(code, "hk")
	if isHK {
		fields["成交的股票数"], fields["成交金额"] = parts[36], parts[37]
	} else {
		fields["成交的股票数"], fields["成交金额"] = scaleTencentQuote(parts[6], 100), scaleTencentQuote(parts[37], 10000)
		if strings.HasPrefix(code, "sh688") || strings.HasPrefix(code, "sh689") {
			fields["成交的股票数"] = strings.TrimSpace(parts[6]) // 腾讯科创板原值已为股。
		}
		for i, digit := range []string{"一", "二", "三", "四", "五"} {
			fields["买"+digit+"报价"], fields["买"+digit+"申报"] = parts[9+2*i], parts[10+2*i]
			fields["卖"+digit+"报价"], fields["卖"+digit+"申报"] = parts[19+2*i], parts[20+2*i]
		}
		if len(parts) > 38 {
			fields["换手率"] = strings.TrimSpace(parts[38])
		}
		if len(parts) > 39 {
			fields["市盈率TTM"] = strings.TrimSpace(parts[39])
		}
		if len(parts) > 40 {
			fields["交易状态"] = strings.TrimSpace(parts[40])
		}
		if len(parts) > 43 {
			fields["振幅"] = strings.TrimSpace(parts[43])
		}
		if len(parts) > 45 {
			fields["流通市值"] = scaleTencentQuote(parts[44], 1e8)
			fields["总市值"] = scaleTencentQuote(parts[45], 1e8)
		}
		if len(parts) > 46 {
			fields["市净率"] = strings.TrimSpace(parts[46])
		}
		if len(parts) > 47 {
			fields["涨停价"] = strings.TrimSpace(parts[47])
		}
		if len(parts) > 48 {
			fields["跌停价"] = strings.TrimSpace(parts[48])
		}
		if len(parts) > 49 {
			fields["量比"] = strings.TrimSpace(parts[49])
		}
		if len(parts) > 52 {
			fields["市盈率动"] = strings.TrimSpace(parts[52])
		}
		if len(parts) > 53 {
			fields["市盈率静"] = strings.TrimSpace(parts[53])
		}
		if len(parts) > 64 {
			fields["股息率TTM"] = strings.TrimSpace(parts[64])
		}
	}
	// Empty fields are significant: position 29 may be empty in mainland
	// packets but 30 is always the source clock for these endpoint layouts.
	rawTime := strings.Join(strings.Fields(strings.ReplaceAll(parts[30], "/", "-")), " ")
	timestamp, ok := contract.NormalizeAsOf(rawTime, "", "")
	if ok {
		fields["日期"] = timestamp[:len(contract.AsOfDateLayout)]
		if len(timestamp) > len(contract.AsOfDateLayout) {
			fields["时间"] = timestamp[len(contract.AsOfDateLayout)+1:]
		}
	} else {
		fields["时间"] = rawTime
	}
	var currency string
	var index bool
	for _, part := range parts[38:] {
		switch part {
		case "CNY", "HKD", "USD":
			currency = part
		case "ZS":
			index = true
		}
	}
	return fields, currency, index, nil
}

func scaleTencentQuote(raw string, times float64) string {
	if value, ok := contract.Num(raw); ok {
		return strconv.FormatFloat(value*times, 'f', 0, 64)
	}
	return ""
}

func parseUSQuoteFields(datas []string) (map[string]string, error) {
	code := strings.Split(datas[0], "hq_str_")[1]
	result := make(map[string]string)
	parts := strutil.SplitAndTrim(datas[1], ",", "\"", ";")
	//parts := strings.Split(data, ",")
	//logger.SugaredLogger.Infof("股票数据解析完成: parts:%d", len(parts))
	if len(parts) < 35 {
		return nil, fmt.Errorf("invalid data format")
	}
	/*
		谷歌,   0
		170.2100, 1 现价
		-2.57, 2 涨跌幅
		2025-02-28 09:38:50, 3 时间
		-4.4900, 4 涨跌额
		175.9400, 5 今日开盘价
		176.5900, 6 区间
		169.7520, 7 区间
		208.7000, 8 52周区间
		130.9500, 9 52周区间
		25930485, 10 成交量
		17083496, 11 10日均量
		2074859900000, 12 市值
		8.13, 13 每股收益
		20.940000 , 14 市盈率
		0.00,  15
		0.00,  16
		0.20,  17
		0.00,	18
		12190000000, 19
		71, 20
		170.2000, 21 盘前盘后盘
		-0.01, 22  盘前盘后涨跌幅
		-0.01, 23
		Feb 27 07:59PM EST, 24
		Feb 27 04:00PM EST, 25
		174.7000, 26 前收盘
		2917444, 27
		1, 28
		2025, 29
		4456143849.0000, 30
		176.1200, 31
		163.7039, 32
		496605933.1411, 33
		170.2100, 34 现价
		174.7000 35 前收盘
	*/
	result["股票代码"] = code
	result["股票名称"] = parts[0]
	result["今日开盘价"] = parts[5]

	if len(parts) >= 36 {
		result["昨日收盘价"] = strutil.ReplaceWithMap(strutil.RemoveNonPrintable(parts[26]), map[string]string{"\"": "", ";": ""})
	} else {
		result["昨日收盘价"] = strutil.ReplaceWithMap(strutil.RemoveNonPrintable(parts[len(parts)-1]), map[string]string{"\"": "", ";": ""})
	}

	result["今日最高价"] = parts[6]
	result["今日最低价"] = parts[7]
	result["当前价格"] = parts[1]
	result["盘前盘后"] = parts[21]
	result["盘前盘后涨跌幅"] = parts[22]
	clock := strings.Fields(parts[3])
	if len(clock) == 2 {
		result["日期"], result["时间"] = clock[0], clock[1]
	} else {
		result["时间"] = parts[3]
	}
	//logger.SugaredLogger.Infof("美股股票数据解析完成: %v", result)
	return result, nil
}

func parseHKQuoteFields(datas []string) (map[string]string, error) {
	code := strings.Split(datas[0], "hq_str_")[1]
	result := make(map[string]string)
	parts := strutil.SplitAndTrim(datas[1], ",", "\"", ";")
	//parts := strings.Split(data, ",")
	if len(parts) < 19 {
		return nil, fmt.Errorf("invalid data format")
	}
	/*
		XIAOMI-W,    0
		小米集团－Ｗ,  1 股票名称
		50.050,		 2 今日开盘价
		49.150,		 3 昨日收盘价
		51.950,      4 今日最高价
		49.700,      5 今日最低价
		51.700,      6 当前价格
		2.550,       7 涨跌额
		5.188,		 8 涨跌幅
		51.65000,    9
		51.70000,    10
		15770408249, 11 成交额
		308362585,   12 成交量
		0.000,       13
		0.000,       14
		51.950,		 15 52周最高
		12.560,		 16 52周最低
		2025/02/21,  17
		16:08        18
	*/
	result["股票代码"] = code
	result["股票名称"] = parts[1]
	result["今日开盘价"] = parts[2]
	result["昨日收盘价"] = parts[3]
	result["今日最高价"] = parts[4]
	result["今日最低价"] = parts[5]
	result["当前价格"] = parts[6]
	result["日期"] = strings.ReplaceAll(parts[17], "/", "-")
	result["时间"] = strings.ReplaceAll(parts[18], "\";", ":00")
	//logger.SugaredLogger.Infof("股票数据解析完成: %v", result)
	return result, nil
}

func parseMainlandSinaQuoteFields(datas []string) (map[string]string, error) {
	code := strings.Split(datas[0], "hq_str_")[1]
	result := make(map[string]string)
	parts := strutil.SplitAndTrim(datas[1], ",", "\"")
	//parts := strings.Split(data, ",")
	if len(parts) < 32 {
		return nil, fmt.Errorf("invalid data format")
	}
	/*
		0：”大秦铁路”，股票名字；
		1：”27.55″，今日开盘价；
		2：”27.25″，昨日收盘价；
		3：”26.91″，当前价格；
		4：”27.55″，今日最高价；
		5：”26.20″，今日最低价；
		6：”26.91″，竞买价，即“买一”报价；
		7：”26.92″，竞卖价，即“卖一”报价；
		8：”22114263″，成交的股票数，由于股票交易以一百股为基本单位，所以在使用时，通常把该值除以一百；
		9：”589824680″，成交金额，单位为“元”，为了一目了然，通常以“万元”为成交金额的单位，所以通常把该值除以一万；
		10：”4695″，“买一”申报4695股，即47手；
		11：”26.91″，“买一”报价；
		12：”57590″，“买二”
		13：”26.90″，“买二”
		14：”14700″，“买三”
		15：”26.89″，“买三”
		16：”14300″，“买四”
		17：”26.88″，“买四”
		18：”15100″，“买五”
		19：”26.87″，“买五”
		20：”3100″，“卖一”申报3100股，即31手；
		21：”26.92″，“卖一”报价
		(22, 23), (24, 25), (26,27), (28, 29)分别为“卖二”至“卖四的情况”
		30：”2008-01-11″，日期；
		31：”15:05:32″，时间；*/
	result["股票代码"] = code
	result["股票名称"] = parts[0]
	result["今日开盘价"] = parts[1]
	result["昨日收盘价"] = parts[2]
	result["当前价格"] = parts[3]
	result["今日最高价"] = parts[4]
	result["今日最低价"] = parts[5]
	result["竞买价"] = parts[6]
	result["竞卖价"] = parts[7]
	result["成交的股票数"] = parts[8]
	result["成交金额"] = parts[9]
	result["买一申报"] = parts[10]
	result["买一报价"] = parts[11]
	result["买二申报"] = parts[12]
	result["买二报价"] = parts[13]
	result["买三申报"] = parts[14]
	result["买三报价"] = parts[15]
	result["买四申报"] = parts[16]
	result["买四报价"] = parts[17]
	result["买五申报"] = parts[18]
	result["买五报价"] = parts[19]
	result["卖一申报"] = parts[20]
	result["卖一报价"] = parts[21]
	result["卖二申报"] = parts[22]
	result["卖二报价"] = parts[23]
	result["卖三申报"] = parts[24]
	result["卖三报价"] = parts[25]
	result["卖四申报"] = parts[26]
	result["卖四报价"] = parts[27]
	result["卖五申报"] = parts[28]
	result["卖五报价"] = parts[29]
	result["日期"] = parts[30]
	result["时间"] = parts[31]
	if len(parts) > 32 {
		result["交易状态"] = strings.TrimSpace(parts[32])
	}
	return result, nil
}
