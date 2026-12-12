package data

import (
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/duke-git/lancet/v2/convertor"
)

const emF10BaseURL = market.EastmoneyStockF10URL

func (receiver StockDataApi) f10Request(url string, result any) error {
	resp, err := receiver.client.SetTimeout(time.Duration(receiver.config.CrawlTimeOut)*time.Second).R().
		SetHeader("Host", "datacenter.eastmoney.com").
		SetHeader("Referer", "https://emweb.securities.eastmoney.com/").
		SetHeader("Origin", "https://emweb.securities.eastmoney.com").
		SetHeader("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:148.0) Gecko/20100101 Firefox/148.0").
		Get(url)
	if err != nil {
		return fmt.Errorf("request failed: %v", err)
	}
	if resp.StatusCode() != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode())
	}
	if err := json.Unmarshal(resp.Body(), result); err != nil {
		return fmt.Errorf("parse failed: %v", err)
	}
	return nil
}

type F10GenericResp struct {
	Version string     `json:"version"`
	Result  *F10Result `json:"result"`
	Success bool       `json:"success"`
	Message string     `json:"message"`
	Code    int        `json:"code"`
}

type F10Result struct {
	Count int              `json:"count"`
	Data  []map[string]any `json:"data"`
}

var f10FieldCN = map[string]string{
	"SECUCODE":                   "证券代码",
	"SECURITY_CODE":              "股票代码",
	"SECURITY_NAME_ABBR":         "股票简称",
	"ORG_CODE":                   "机构代码",
	"REPORT_DATE":                "报告日期",
	"REPORT_TYPE":                "报告类型",
	"FORMERNAME":                 "曾用名",
	"MAKET_CODE":                 "市场代码",
	"SECURITY_TYPE_CODE":         "证券类型代码",
	"SECURITY_INNER_CODE":        "证券内部代码",
	"SECURITY_TYPE":              "证券类型",
	"SECURITY_TYPE_WEB":          "证券类型",
	"EPSJB":                      "基本每股收益",
	"EPSKCJB":                    "扣非每股收益",
	"EPSXS":                      "稀释每股收益",
	"EPSJB_PL":                   "摊薄每股收益",
	"BPS":                        "每股净资产",
	"BPS_PL":                     "摊薄每股净资产",
	"MGZBGJ":                     "每股资本公积",
	"MGWFPLR":                    "每股未分配利润",
	"MGJYXJJE":                   "每股经营现金流",
	"PER_CAPITAL_RESERVE":        "每股资本公积",
	"PER_UNASSIGN_PROFIT":        "每股未分配利润",
	"PER_NETCASH":                "每股经营现金流",
	"TOTAL_OPERATEINCOME":        "营业总收入",
	"TOTAL_OPERATEINCOME_LAST":   "营业总收入(上年)",
	"PARENT_NETPROFIT":           "归属净利润",
	"PARENT_NETPROFIT_LAST":      "归属净利润(上年)",
	"KCFJCXSYJLR":                "扣非净利润",
	"KCFJCXSYJLR_LAST":           "扣非净利润(上年)",
	"ROEJQ":                      "ROE(加权)",
	"ROEJQ_LAST":                 "ROE(加权)(上年)",
	"XSMLL":                      "销售毛利率",
	"XSMLL_LAST":                 "销售毛利率(上年)",
	"ZCFZL":                      "资产负债率",
	"ZCFZL_LAST":                 "资产负债率(上年)",
	"YYZSRGDHBZC":                "营收环比增长",
	"YYZSRGDHBZC_LAST":           "营收环比增长(上年)",
	"NETPROFITRPHBZC":            "净利润环比增长",
	"NETPROFITRPHBZC_LAST":       "净利润环比增长(上年)",
	"KFJLRGDHBZC":                "扣非净利环比增长",
	"KFJLRGDHBZC_LAST":           "扣非净利环比增长(上年)",
	"TOTALOPERATEREVETZ":         "营收同比增长",
	"TOTALOPERATEREVETZ_LAST":    "营收同比增长(上年)",
	"PARENTNETPROFITTZ":          "净利同比增长",
	"PARENTNETPROFITTZ_LAST":     "净利同比增长(上年)",
	"KCFJCXSYJLRTZ":              "扣非净利同比增长",
	"KCFJCXSYJLRTZ_LAST":         "扣非净利同比增长(上年)",
	"TOTAL_SHARE":                "总股本",
	"FREE_SHARE":                 "流通股",
	"TOTALOPERATEREVE":           "营业总收入",
	"GROSS_PROFIT":               "毛利润",
	"PARENTNETPROFIT":            "归属净利润",
	"DEDU_PARENT_PROFIT":         "扣非净利润",
	"DPNP_YOY_RATIO":             "扣非净利同比增长",
	"ROE_DILUTED":                "ROE(摊薄)",
	"JROA":                       "总资产净利率",
	"NET_PROFIT_RATIO":           "净利率",
	"GROSS_PROFIT_RATIO":         "毛利率",
	"SEASON_LABEL":               "报告期",
	"PUBLISH_DATE":               "发布日期",
	"ORG_NAME_ABBR":              "机构简称",
	"YEAR1":                      "预测年份1",
	"YEAR_MARK1":                 "标识1",
	"EPS1":                       "每股收益预测1",
	"PE1":                        "预测市盈率1",
	"YEAR2":                      "预测年份2",
	"YEAR_MARK2":                 "标识2",
	"EPS2":                       "每股收益预测2",
	"PE2":                        "预测市盈率2",
	"YEAR3":                      "预测年份3",
	"YEAR_MARK3":                 "标识3",
	"EPS3":                       "每股收益预测3",
	"PE3":                        "预测市盈率3",
	"YEAR4":                      "预测年份4",
	"YEAR_MARK4":                 "标识4",
	"EPS4":                       "每股收益预测4",
	"PE4":                        "预测市盈率4",
	"YEAR":                       "年份",
	"YEAR_MARK":                  "标识",
	"EPS":                        "每股收益",
	"EPS_RATIO":                  "EPS增长率",
	"PE":                         "市盈率",
	"ROE":                        "ROE",
	"RANK":                       "排名",
	"PARENT_NETPROFIT_RATIO":     "净利润增长率",
	"TOTAL_OPERATE_INCOME":       "营业总收入",
	"TOTAL_OPERATE_INCOME_RATIO": "营收增长率",
	"OPERATE_PROFIT":             "营业利润",
	"STATISTICS_CYCLE":           "统计周期",
	"INDEX_TYPE":                 "指标类型",
	"PERCENTILE_THIRTY":          "30%分位",
	"PERCENTILE_FIFTY":           "50%分位(中位数)",
	"PERCENTILE_SEVENTY":         "70%分位",
	"MARGIN_BALANCE":             "融资融券余额",
	"MARGIN_BALANCE_RATIO":       "两融余额占比",
	"FIN_BALANCE":                "融资余额",
	"FIN_BALANCE_RATIO":          "融资余额占比",
	"FIN_BUY_AMT":                "融资买入额",
	"FIN_REPAY_AMT":              "融资偿还额",
	"FIN_NETBUY_AMT":             "融资净买入",
	"FIN_TVAL_RATIO":             "融资净买占比",
	"LOAN_BALANCE":               "融券余额",
	"LOAN_BALANCE_RATIO":         "融券余额占比",
	"LOAN_SELL_VOL":              "融券卖出量",
	"LOAN_REPAY_VOL":             "融券偿还量",
	"LOAN_BALANCE_VOL":           "融券余量",
	"TRADE_DATE":                 "交易日期",
	"TRADE_YEAR":                 "交易年份",
	"CHANGE_RATE":                "涨跌幅",
	"CLOSE_PRICE":                "收盘价",
	"DEAL_PRICE":                 "成交价",
	"PREMIUM_RATIO":              "溢价率",
	"DEAL_VOLUME":                "成交量",
	"DEAL_AMT":                   "成交额",
	"BUYER_NAME":                 "买方营业部",
	"SELLER_NAME":                "卖方营业部",
	"BUYER_CODE":                 "买方代码",
	"SELLER_CODE":                "卖方代码",
	"DAILY_RANK":                 "当日排名",
	"TURNOVER_RATE":              "换手率",
	"CHANGE_RATE_1DAYS":          "1日涨跌幅",
	"CHANGE_RATE_5DAYS":          "5日涨跌幅",
	"CHANGE_RATE_10DAYS":         "10日涨跌幅",
	"CHANGE_RATE_20DAYS":         "20日涨跌幅",
	"PREMIUM_TURNOVER":           "溢价成交",
	"DISCOUNT_TURNOVER":          "折价成交",
	"UNLIMITED_A_SHARES":         "无限售A股",
	"TRADE_MARKET_OLD":           "交易市场",
	"INDICATORTYPE":              "指标类型",
	"INDICATOR_VALUE":            "指标值",
	"EXPLANATION":                "说明",
	"TOTAL_BUY":                  "买入额",
	"TOTAL_SELL":                 "卖出额",
	"TOTAL_BUYRIOTOP":            "买入占比",
	"TOTAL_SELLRIOTOP":           "卖出占比",
	"OPERATEDEPT_NAME":           "营业部名称",
	"BUY_AMT_REAL":               "买入额",
	"SELL_AMT_REAL":              "卖出额",
	"BUY_RATIO":                  "买入占比",
	"SELL_RATIO":                 "卖出占比",
	"DISCOUNT_RATIO":             "折价率",
	"ACCUM_AMOUNT":               "累计成交额",
	"ACCUM_VOLUME":               "累计成交量",
	// 公司基础资料 RPT_F10_ORG_BASICINFO 字段（chromedp 抓取 emweb.securities.eastmoney.com/pc_hsf10 公司概况页对照）
	"ORG_NAME":               "公司全称",
	"ORG_NAME_EN":            "公司英文名称",
	"ORG_FORM":               "经营性质",
	"ORG_PROFILE":            "公司简介(简短)",
	"ORG_PROFIE":             "公司简介",
	"MAIN_BUSINESS":          "主营业务",
	"BUSINESS_SCOPE":         "经营范围",
	"CHAIRMAN":               "董事长",
	"LEGAL_PERSON":           "法人代表",
	"PRESIDENT":              "总经理",
	"SECRETARY":              "董秘",
	"SECPRESENT":             "证券事务代表",
	"INDEDIRECTORS":          "独立董事",
	"CONTROL_HOLDER":         "控股股东",
	"CONTROL_DIRECT_RATIO":   "控股直接持股比例",
	"CONTROL_INDIRECT_RATIO": "控股间接持股比例",
	"REAL_CONTROLER":         "实际控制人",
	"REAL_DIRECT_RATIO":      "实控人直接持股比例",
	"REAL_INDIRECT_RATIO":    "实控人间接持股比例",
	"FOUND_DATE":             "成立日期",
	"LISTING_DATE":           "上市日期",
	"REG_CAPITAL":            "注册资本",
	"REG_ADDRESS":            "注册地址",
	"ADDRESS":                "办公地址",
	"ADDRESS_POSTCODE":       "邮政编码",
	"REG_NUM":                "工商登记号",
	"ORG_TEL":                "联系电话",
	"ORG_FAX":                "传真",
	"ORG_EMAIL":              "电子信箱",
	"ORG_WEB":                "公司网址",
	"TOTAL_NUM":              "雇员人数",
	"TATOLNUMBER":            "管理人员人数",
	"ACCOUNT_FIRM":           "会计师事务所",
	"LEGAL_ADVISER":          "律师事务所",
	"TRADE_MARKET":           "交易市场",
	"TRADE_MARKET_ZF":        "上市交易所",
	"CURRENCY":               "货币币种",
	"EM2016":                 "东财行业",
	"CSRC_INDUSTRY_NAME":     "证监会行业",
	"SWINDUSTRY_NAME2":       "申万行业",
	"BOARD_NAME_1LEVEL":      "一级行业",
	"BOARD_NAME_2LEVEL":      "二级行业",
	"BOARD_NAME_3LEVEL":      "三级行业",
	"AREA_BOARD_NAME":        "地域板块",
	"BLGAINIAN":              "概念板块",
	"REGIONBK":               "所属区域",
	"PROVINCE":               "省份",
	"ISSUE_PRICE":            "发行价",
	"MAXPROFIT_PRODUCT":      "最赚钱产品",
	"INCOME_STRU_NAME":       "收入构成",
	"INCOME_STRU_RATIO":      "收入构成占比",
	"INCOME_STRU_NAMENEW":    "收入构成(新)",
	"INCOME_STRU_RATIONEW":   "收入构成占比(新)",
	"PRODUCT_NAME":           "产品名称",
	"MAX_DATE":               "数据截止日期",
}

var f10HiddenFields = map[string]bool{
	"SECUCODE":            true,
	"ORG_CODE":            true,
	"SECURITY_INNER_CODE": true,
	"SECURITY_TYPE_CODE":  true,
	"SECURITY_TYPE_WEB":   true,
	"BUYER_CODE":          true,
	"SELLER_CODE":         true,
	"MAKET_CODE":          true,
	"TRADE_UNIT":          true,
	"TRADE_MARKET_OLD":    true,
	"INDICATORTYPE":       true,
	"INDEX_TYPE":          true,
	"STATISTICS_CYCLE":    true,
	"TRADE_ID":            true,
	"OPERATEDEPT_CODE":    true,
	"TRADE_DIRECTION":     true,
	"STATISTICS_DAYS":     true,
	"CHANGE_TYPE":         true,
	"SECURITY_TYPE":       true,
	"PREMIUM_TURNOVER":    true,
	"DISCOUNT_TURNOVER":   true,
	"UNLIMITED_A_SHARES":  true,
	"DATETYPE":            true,
	// 公司基础资料内部字段（代码/拼音/跳转标记等，不展示）
	"STR_CODEA":            true,
	"STR_NAMEA":            true,
	"STR_CODEB":            true,
	"STR_NAMEB":            true,
	"STR_CODEH":            true,
	"STR_NAMEH":            true,
	"SECUCODE_N":           true,
	"CORRECODE":            true,
	"CORRECODE_INNER_CODE": true,
	"SECURITY_CODE_TYPE":   true,
	"IS_INNOVATION":        true,
	"SECURITY_PINYIN":      true,
	"TRADE_MARKET_CODE":    true,
	"LISTING_STATE":        true,
	"ORG_TYPE":             true,
	"CODE_TYPE":            true,
	"ORG_TYPE_CODE":        true,
	"EXPAND_NAME_PINYIN":   true,
	"EXPAND_NAME_ABBR":     true,
	"EXPAND_NAME_ABBRN":    true,
	"BOARD_CODE_BK_1LEVEL": true,
	"BOARD_CODE_BK_2LEVEL": true,
	"BOARD_CODE_BK_3LEVEL": true,
	"BLGAINIAN_CODE":       true,
	"AREA_BOARD_CODE":      true,
	"PRODUCT_CODE":         true,
	"IS_JUMP_CHAIRMAN":     true,
	"IS_JUMP_LEGALPERSON":  true,
	"IS_JUMP_PRESIDENT":    true,
	"IS_JUMP_SECRETARY":    true,
	"IS_JUMP_CONTROL":      true,
	"IS_JUMP_REAL":         true,
	"CONTROL_HOLDER_CODE":  true,
	"REAL_CONTROLER_CODE":  true,
	"IS_USE":               true,
	"SWINDUSTRY_CODE2":     true,
	"ADD_BUSINESS":         true,
	"ADD_BUSINESS_RATIO":   true,
	"HOST_BROKER":          true,
	"TRANSFER_WAY":         true,
	"MARKETING_START_DATE": true,
	"MARKET_MAKER":         true,
	"TRADE_MARKET_TYPE":    true,
	// 收入构成旧版字段（与 INCOME_STRU_NAMENEW/RATIONEW 重复，页面用新版）
	"INCOME_STRU_NAME":  true,
	"INCOME_STRU_RATIO": true,
}

var f10PercentFields = map[string]bool{
	"TURNOVER_RATE": true, "CHANGE_RATE": true,
	"CHANGE_RATE_1DAYS": true, "CHANGE_RATE_5DAYS": true,
	"CHANGE_RATE_10DAYS": true, "CHANGE_RATE_20DAYS": true,
	"DISCOUNT_RATIO": true,
	"ROEJQ":          true, "ROEJQ_LAST": true,
	"ROE_DILUTED": true, "JROA": true,
	"XSMLL": true, "XSMLL_LAST": true,
	"NET_PROFIT_RATIO": true, "GROSS_PROFIT_RATIO": true,
	"ZCFZL": true, "ZCFZL_LAST": true,
	"FIN_BALANCE_RATIO": true, "MARGIN_BALANCE_RATIO": true,
	"LOAN_BALANCE_RATIO": true, "FIN_TVAL_RATIO": true,
	"LOAN_SHARE_RATIO": true, "BUY_RATIO": true,
	"SELL_RATIO": true, "BUY_RATIO_TOTAL": true,
	"SELL_RATIO_TOTAL": true, "EPS_RATIO": true,
	"PARENT_NETPROFIT_RATIO": true, "TOTAL_OPERATE_INCOME_RATIO": true,
	"DPNP_YOY_RATIO": true, "LOAN_TVAL_RATIO": true,
	"FIN_AMOUNT_RATIO": true, "FREE_SHARES_RATIO": true,
	"TOTAL_SHARES_RATIO": true, "FIN_DEGREE": true,
	"LOAN_DEGREE": true, "FINLOAN_DIFF_RATIO": true,
	"YYZSRGDHBZC": true, "YYZSRGDHBZC_LAST": true,
	"NETPROFITRPHBZC": true, "NETPROFITRPHBZC_LAST": true,
	"KFJLRGDHBZC": true, "KFJLRGDHBZC_LAST": true,
	"TOTALOPERATEREVETZ": true, "TOTALOPERATEREVETZ_LAST": true,
	"PARENTNETPROFITTZ": true, "PARENTNETPROFITTZ_LAST": true,
	"KCFJCXSYJLRTZ": true, "KCFJCXSYJLRTZ_LAST": true,
	// 公司基础资料百分比字段
	"CONTROL_DIRECT_RATIO":   true,
	"CONTROL_INDIRECT_RATIO": true,
	"REAL_DIRECT_RATIO":      true,
	"REAL_INDIRECT_RATIO":    true,
}

var f10MoneyFields = map[string]bool{
	"TOTAL_OPERATEINCOME": true, "TOTAL_OPERATEINCOME_LAST": true,
	"PARENT_NETPROFIT": true, "PARENT_NETPROFIT_LAST": true,
	"KCFJCXSYJLR": true, "KCFJCXSYJLR_LAST": true,
	"TOTALOPERATEREVE": true, "GROSS_PROFIT": true,
	"PARENTNETPROFIT": true, "DEDU_PARENT_PROFIT": true,
	"TOTAL_OPERATE_INCOME": true, "OPERATE_PROFIT": true,
	"DEAL_AMT": true, "TOTAL_BUY": true, "TOTAL_SELL": true,
	"BUY_AMT_REAL": true, "SELL_AMT_REAL": true,
	"ACCUM_AMOUNT": true, "MARGIN_BALANCE": true,
	"FIN_BALANCE": true, "LOAN_BALANCE": true,
	"FIN_BUY_AMT": true, "FIN_REPAY_AMT": true, "FIN_NETBUY_AMT": true,
	"NET_BUY": true,
}

var f10VolumeFields = map[string]bool{
	"TOTAL_SHARE": true, "FREE_SHARE": true,
	"DEAL_VOLUME": true, "UNLIMITED_A_SHARES": true,
	"ACCUM_VOLUME": true, "LOAN_SELL_VOL": true,
	"LOAN_REPAY_VOL": true, "LOAN_BALANCE_VOL": true,
}

var f10PriceFields = map[string]bool{
	"DEAL_PRICE": true, "CLOSE_PRICE": true, "PRE_CLOSE_PRICE": true,
	"CLOSE_FORWARD_ADJPRICE": true, "CLOSE_ADJPRICE": true,
	"ISSUE_PRICE": true,
}

var f10DateFields = map[string]bool{
	"REPORT_DATE": true, "TRADE_DATE": true, "PUBLISH_DATE": true,
	"FOUND_DATE": true, "LISTING_DATE": true, "MAX_DATE": true,
}

var f10IntegerFields = map[string]bool{
	"YEAR1": true, "YEAR2": true, "YEAR3": true, "YEAR4": true,
	"YEAR": true, "RANK": true, "DAILY_RANK": true,
	"TOTAL_NUM": true, "TATOLNUMBER": true,
}

var f10LatestFinanceColOrder = []string{
	"SECURITY_CODE", "SECURITY_NAME_ABBR", "REPORT_DATE", "REPORT_TYPE",
	"EPSJB", "EPSKCJB", "EPSXS", "EPSJB_PL",
	"BPS", "BPS_PL", "MGZBGJ", "MGWFPLR", "MGJYXJJE",
	"TOTAL_OPERATEINCOME", "TOTAL_OPERATEINCOME_LAST",
	"PARENT_NETPROFIT", "PARENT_NETPROFIT_LAST",
	"KCFJCXSYJLR", "KCFJCXSYJLR_LAST",
	"ROEJQ", "ROEJQ_LAST",
	"XSMLL", "XSMLL_LAST",
	"ZCFZL", "ZCFZL_LAST",
	"TOTALOPERATEREVETZ", "TOTALOPERATEREVETZ_LAST",
	"PARENTNETPROFITTZ", "PARENTNETPROFITTZ_LAST",
	"KCFJCXSYJLRTZ", "KCFJCXSYJLRTZ_LAST",
	"YYZSRGDHBZC", "YYZSRGDHBZC_LAST",
	"NETPROFITRPHBZC", "NETPROFITRPHBZC_LAST",
	"KFJLRGDHBZC", "KFJLRGDHBZC_LAST",
	"TOTAL_SHARE", "FREE_SHARE",
	"FORMERNAME",
}

var f10QtrFinanceColOrder = []string{
	"SECURITY_CODE", "SECURITY_NAME_ABBR", "REPORT_DATE",
	"EPSJB", "BPS", "PER_CAPITAL_RESERVE", "PER_UNASSIGN_PROFIT", "PER_NETCASH",
	"TOTALOPERATEREVE", "GROSS_PROFIT", "PARENTNETPROFIT", "DEDU_PARENT_PROFIT",
	"TOTALOPERATEREVETZ", "PARENTNETPROFITTZ", "DPNP_YOY_RATIO",
	"YYZSRGDHBZC", "NETPROFITRPHBZC", "KFJLRGDHBZC",
	"ROE_DILUTED", "JROA", "NET_PROFIT_RATIO", "GROSS_PROFIT_RATIO",
}

var f10OrgPredictColOrder = []string{
	"SECURITY_CODE", "SECURITY_NAME_ABBR", "PUBLISH_DATE", "ORG_NAME_ABBR",
	"YEAR1", "YEAR_MARK1", "EPS1", "PE1",
	"YEAR2", "YEAR_MARK2", "EPS2", "PE2",
	"YEAR3", "YEAR_MARK3", "EPS3", "PE3",
	"YEAR4", "YEAR_MARK4", "EPS4", "PE4",
}

var f10PredictSummaryColOrder = []string{
	"SECURITY_CODE", "SECURITY_NAME_ABBR",
	"YEAR", "YEAR_MARK", "EPS", "EPS_RATIO", "PE", "RANK",
}

var f10MarginColOrder = []string{
	"SECURITY_CODE", "SECURITY_NAME_ABBR", "TRADE_DATE",
	"FIN_BUY_AMT", "FIN_REPAY_AMT", "FIN_BALANCE",
	"LOAN_SELL_VOL", "LOAN_REPAY_VOL", "LOAN_BALANCE",
}

var f10BlockTradeColOrder = []string{
	"SECURITY_CODE", "SECURITY_NAME_ABBR", "TRADE_DATE",
	"DEAL_PRICE", "PREMIUM_RATIO", "DEAL_VOLUME", "DEAL_AMT",
	"BUYER_NAME", "SELLER_NAME", "DAILY_RANK",
	"CLOSE_PRICE", "TURNOVER_RATE", "CHANGE_RATE",
	"CHANGE_RATE_1DAYS", "CHANGE_RATE_5DAYS",
}

var f10BillboardColOrder = []string{
	"SECURITY_CODE", "TRADE_DATE", "EXPLANATION",
	"TOTAL_BUY", "TOTAL_SELL", "TOTAL_BUYRIOTOP", "TOTAL_SELLRIOTOP",
}

var f10OperDeptColOrder = []string{
	"TRADE_DATE", "EXPLANATION", "OPERATEDEPT_NAME",
	"BUY_AMT_REAL", "BUY_RATIO", "SELL_AMT_REAL", "SELL_RATIO",
}

var f10ValuationColOrder = []string{
	"PERCENTILE_THIRTY", "PERCENTILE_FIFTY", "PERCENTILE_SEVENTY",
}

var f10HolderTrendColOrder = []string{
	"SECURITY_CODE", "SECURITY_NAME_ABBR", "TRADE_DATE", "INDICATOR_VALUE",
}

var f10OrgBasicInfoColOrder = []string{
	"SECURITY_CODE", "SECURITY_NAME_ABBR", "ORG_NAME", "ORG_NAME_EN", "FORMERNAME",
	"SECURITY_TYPE", "ORG_FORM", "CURRENCY",
	"EM2016", "CSRC_INDUSTRY_NAME", "SWINDUSTRY_NAME2",
	"BOARD_NAME_1LEVEL", "BOARD_NAME_2LEVEL", "BOARD_NAME_3LEVEL",
	"AREA_BOARD_NAME", "BLGAINIAN", "REGIONBK", "PROVINCE",
	"TRADE_MARKET_ZF", "TRADE_MARKET",
	"LISTING_DATE", "FOUND_DATE", "ISSUE_PRICE",
	"CHAIRMAN", "LEGAL_PERSON", "PRESIDENT", "SECRETARY",
	"SECPRESENT", "INDEDIRECTORS",
	"CONTROL_HOLDER", "CONTROL_DIRECT_RATIO", "CONTROL_INDIRECT_RATIO",
	"REAL_CONTROLER", "REAL_DIRECT_RATIO", "REAL_INDIRECT_RATIO",
	"MAXPROFIT_PRODUCT", "GROSS_PROFIT_RATIO",
	"INCOME_STRU_NAMENEW", "INCOME_STRU_RATIONEW",
	"PRODUCT_NAME", "MAIN_BUSINESS", "ORG_PROFILE", "ORG_PROFIE", "BUSINESS_SCOPE",
	"TOTAL_NUM", "TATOLNUMBER",
	"ORG_TEL", "ORG_FAX", "ORG_EMAIL", "ORG_WEB",
	"ADDRESS", "REG_ADDRESS", "ADDRESS_POSTCODE",
	"REG_CAPITAL", "REG_NUM",
	"ACCOUNT_FIRM", "LEGAL_ADVISER",
	"MAX_DATE",
}

func f10FieldNameCN(name string) string {
	if cn, ok := f10FieldCN[name]; ok {
		return cn
	}
	return name
}

func f10FormatValue(key string, v any) string {
	if v == nil {
		return "-"
	}
	switch val := v.(type) {
	case float64:
		return f10FormatNumber(key, val)
	case string:
		return f10FormatString(key, val)
	default:
		return fmt.Sprintf("%v", v)
	}
}

func f10FormatMoney(val float64) string {
	abs := math.Abs(val)
	if abs >= 1e8 {
		return fmt.Sprintf("%.2f亿", val/1e8)
	}
	if abs >= 1e4 {
		return fmt.Sprintf("%.2f万", val/1e4)
	}
	return fmt.Sprintf("%.2f", val)
}

func f10FormatVolume(val float64) string {
	abs := math.Abs(val)
	if abs >= 1e8 {
		return fmt.Sprintf("%.2f亿股", val/1e8)
	}
	if abs >= 1e4 {
		return fmt.Sprintf("%.2f万股", val/1e4)
	}
	if val == float64(int64(val)) {
		return strconv.FormatInt(int64(val), 10) + "股"
	}
	return fmt.Sprintf("%.0f股", val)
}

// 东财数据中心以小数比例（而非百分数）返回的比率字段，格式化为百分比时需 ×100。
var f10DecimalPercentFields = map[string]bool{
	"PREMIUM_RATIO":    true,
	"TOTAL_BUYRIOTOP":  true,
	"TOTAL_SELLRIOTOP": true,
}

func f10FormatNumber(key string, val float64) string {
	if f10IntegerFields[key] {
		if val == float64(int64(val)) {
			return strconv.FormatInt(int64(val), 10)
		}
		return fmt.Sprintf("%.0f", val)
	}
	if f10DecimalPercentFields[key] {
		return fmt.Sprintf("%.2f%%", val*100)
	}
	if f10PercentFields[key] {
		return fmt.Sprintf("%.2f%%", val)
	}
	if f10PriceFields[key] {
		return fmt.Sprintf("%.2f", val)
	}
	if f10MoneyFields[key] {
		return f10FormatMoney(val)
	}
	if f10VolumeFields[key] {
		return f10FormatVolume(val)
	}
	switch key {
	case "EPSJB", "EPSKCJB", "EPSXS", "EPSJB_PL", "BPS", "BPS_PL",
		"MGZBGJ", "MGWFPLR", "MGJYXJJE",
		"PER_CAPITAL_RESERVE", "PER_UNASSIGN_PROFIT", "PER_NETCASH",
		"EPS1", "EPS2", "EPS3", "EPS4", "EPS",
		"PERCENTILE_THIRTY", "PERCENTILE_FIFTY", "PERCENTILE_SEVENTY":
		return fmt.Sprintf("%.2f", val)
	case "PE1", "PE2", "PE3", "PE4", "PE", "ROE":
		return fmt.Sprintf("%.2f", val)
	case "REG_CAPITAL":
		// 注册资本单位为万元，转为亿元显示
		return fmt.Sprintf("%.2f亿元", val/1e4)
	default:
		if val == float64(int64(val)) {
			return strconv.FormatInt(int64(val), 10)
		}
		return fmt.Sprintf("%.2f", val)
	}
}

func f10FormatString(key, val string) string {
	if f10DateFields[key] {
		return strings.Split(val, " ")[0]
	}
	return val
}

func f10SortedCols(data []map[string]any, ordered []string) []string {
	existing := make(map[string]bool)
	for _, row := range data {
		for k := range row {
			existing[k] = true
		}
	}
	orderedSet := make(map[string]bool)
	result := make([]string, 0, len(existing))
	for _, col := range ordered {
		if existing[col] && !f10HiddenFields[col] {
			result = append(result, col)
			orderedSet[col] = true
		}
	}
	for k := range existing {
		if !orderedSet[k] && !f10HiddenFields[k] {
			result = append(result, k)
		}
	}
	return result
}

func f10GenericToMarkdownOrdered(title string, resp *F10GenericResp, colOrder []string) string {
	if resp == nil || resp.Result == nil || len(resp.Result.Data) == 0 {
		return fmt.Sprintf("## %s\n\n暂无数据", title)
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## %s\n\n", title))

	data := resp.Result.Data
	if len(data) == 0 {
		sb.WriteString("暂无数据\n")
		return sb.String()
	}

	var cols []string
	if len(colOrder) > 0 {
		cols = f10SortedCols(data, colOrder)
	} else {
		colSet := make(map[string]bool)
		for _, row := range data {
			for k := range row {
				if !colSet[k] && !f10HiddenFields[k] {
					colSet[k] = true
					cols = append(cols, k)
				}
			}
		}
	}

	if len(data) == 1 {
		sb.WriteString("| 指标 | 数值 |\n| --- | --- |\n")
		row := data[0]
		for _, c := range cols {
			v := row[c]
			sb.WriteString(fmt.Sprintf("| %s | %s |\n", f10FieldNameCN(c), f10FormatValue(c, v)))
		}
	} else {
		sb.WriteString("| ")
		for _, c := range cols {
			sb.WriteString(f10FieldNameCN(c) + " | ")
		}
		sb.WriteString("\n| ")
		for range cols {
			sb.WriteString("--- | ")
		}
		sb.WriteString("\n")
		for _, row := range data {
			sb.WriteString("| ")
			for _, c := range cols {
				v := row[c]
				sb.WriteString(f10FormatValue(c, v) + " | ")
			}
			sb.WriteString("\n")
		}
	}

	return sb.String()
}

func (receiver StockDataApi) GetStockLatestFinance(stockCode string) (*F10GenericResp, error) {
	stockCode = contract.SuffixCode(stockCode)
	url := emF10BaseURL + "?reportName=" + market.EastmoneyF10Financial + "&columns=SECUCODE%2CSECURITY_CODE%2CSECURITY_NAME_ABBR%2CREPORT_DATE%2CREPORT_TYPE%2CEPSJB%2CEPSKCJB%2CEPSXS%2CBPS%2CMGZBGJ%2CMGWFPLR%2CMGJYXJJE%2CTOTAL_OPERATEINCOME%2CTOTAL_OPERATEINCOME_LAST%2CPARENT_NETPROFIT%2CPARENT_NETPROFIT_LAST%2CKCFJCXSYJLR%2CKCFJCXSYJLR_LAST%2CROEJQ%2CROEJQ_LAST%2CXSMLL%2CXSMLL_LAST%2CZCFZL%2CZCFZL_LAST%2CYYZSRGDHBZC_LAST%2CYYZSRGDHBZC%2CNETPROFITRPHBZC%2CNETPROFITRPHBZC_LAST%2CKFJLRGDHBZC%2CKFJLRGDHBZC_LAST%2CTOTALOPERATEREVETZ%2CTOTALOPERATEREVETZ_LAST%2CPARENTNETPROFITTZ%2CPARENTNETPROFITTZ_LAST%2CKCFJCXSYJLRTZ%2CKCFJCXSYJLRTZ_LAST%2CTOTAL_SHARE%2CFREE_SHARE%2CEPSJB_PL%2CBPS_PL%2CFORMERNAME&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)&sortTypes=-1&sortColumns=REPORT_DATE&pageNumber=1&pageSize=1&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	var data F10GenericResp
	err := receiver.f10Request(url, &data)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

func (receiver StockDataApi) GetStockQtrMainFinance(stockCode string) (*F10GenericResp, error) {
	stockCode = contract.SuffixCode(stockCode)
	url := emF10BaseURL + "?reportName=RPT_F10_QTR_MAINFINADATA&columns=SECUCODE%2CSECURITY_CODE%2CSECURITY_NAME_ABBR%2CORG_CODE%2CREPORT_DATE%2CEPSJB%2CBPS%2CPER_CAPITAL_RESERVE%2CPER_UNASSIGN_PROFIT%2CPER_NETCASH%2CTOTALOPERATEREVE%2CGROSS_PROFIT%2CPARENTNETPROFIT%2CDEDU_PARENT_PROFIT%2CTOTALOPERATEREVETZ%2CPARENTNETPROFITTZ%2CDPNP_YOY_RATIO%2CYYZSRGDHBZC%2CNETPROFITRPHBZC%2CKFJLRGDHBZC%2CROE_DILUTED%2CJROA%2CNET_PROFIT_RATIO%2CGROSS_PROFIT_RATIO&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)&pageNumber=1&pageSize=9&sortTypes=-1&sortColumns=REPORT_DATE&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	var data F10GenericResp
	err := receiver.f10Request(url, &data)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

func (receiver StockDataApi) GetStockOrgPredict(stockCode string) (*F10GenericResp, error) {
	stockCode = contract.SuffixCode(stockCode)
	url := emF10BaseURL + "?reportName=RPT_HSF10_RES_ORGPREDICT&columns=SECUCODE%2CSECURITY_CODE%2CSECURITY_NAME_ABBR%2CPUBLISH_DATE%2CORG_CODE%2CORG_NAME_ABBR%2CYEAR1%2CYEAR_MARK1%2CEPS1%2CPE1%2CYEAR2%2CYEAR_MARK2%2CEPS2%2CPE2%2CYEAR3%2CYEAR_MARK3%2CEPS3%2CPE3%2CYEAR4%2CYEAR_MARK4%2CEPS4%2CPE4&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)&pageNumber=1&pageSize=200&sortTypes=&sortColumns=&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	var data F10GenericResp
	err := receiver.f10Request(url, &data)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

func (receiver StockDataApi) GetStockPredictSummary(stockCode string) (*F10GenericResp, error) {
	stockCode = contract.SuffixCode(stockCode)
	url := emF10BaseURL + "?reportName=RPT_HSF10_RESPREDICT_STATISTICS&columns=SECUCODE%2CSECURITY_CODE%2CSECURITY_NAME_ABBR%2CYEAR%2CYEAR_MARK%2CEPS%2CEPS_RATIO%2CPE&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)&pageNumber=1&pageSize=200&sortTypes=1&sortColumns=RANK&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	var data F10GenericResp
	err := receiver.f10Request(url, &data)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

func (receiver StockDataApi) GetStockValuationPercentile(stockCode string) (*F10GenericResp, error) {
	stockCode = contract.SuffixCode(stockCode)
	url := emF10BaseURL + "?reportName=RPT_STOCKVALUATIONTANTILE&columns=SECUCODE%2CSTATISTICS_CYCLE%2CINDEX_TYPE%2CPERCENTILE_THIRTY%2CPERCENTILE_FIFTY%2CPERCENTILE_SEVENTY&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)(INDEX_TYPE%3D%221%22)(STATISTICS_CYCLE%3D%223%22)&pageNumber=1&pageSize=&sortTypes=&sortColumns=&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	var data F10GenericResp
	err := receiver.f10Request(url, &data)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

func (receiver StockDataApi) GetStockMarginTrading(stockCode string) (*F10GenericResp, error) {
	stockCode = contract.SuffixCode(stockCode)
	url := emF10BaseURL + "?reportName=RPT_MARGIN_STATISTICS_STOCKS&columns=SECUCODE%2CSECURITY_CODE%2CSECURITY_NAME_ABBR%2CTRADE_DATE%2CFIN_BUY_AMT%2CFIN_REPAY_AMT%2CFIN_BALANCE%2CLOAN_SELL_VOL%2CLOAN_REPAY_VOL%2CLOAN_BALANCE&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)&pageNumber=1&pageSize=10&sortTypes=-1&sortColumns=TRADE_DATE&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	var data F10GenericResp
	err := receiver.f10Request(url, &data)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

func (receiver StockDataApi) GetStockBlockTrade(stockCode string) (*F10GenericResp, error) {
	stockCode = contract.SuffixCode(stockCode)
	url := emF10BaseURL + "?reportName=RPT_DATA_BLOCKTRADE&columns=SECUCODE%2CSECURITY_INNER_CODE%2CSECURITY_CODE%2CSECURITY_NAME_ABBR%2CSECURITY_TYPE%2CSECURITY_TYPE_WEB%2CTRADE_DATE%2CDEAL_PRICE%2CPREMIUM_RATIO%2CDEAL_VOLUME%2CDEAL_AMT%2CBUYER_NAME%2CSELLER_NAME%2CDAILY_RANK%2CCLOSE_PRICE%2CTRADE_UNIT%2CTURNOVER_RATE%2CCHANGE_RATE%2CCHANGE_RATE_1DAYS%2CCHANGE_RATE_5DAYS%2CBUYER_CODE%2CSELLER_CODE%2CPREMIUM_TURNOVER%2CDISCOUNT_TURNOVER%2CUNLIMITED_A_SHARES%2CTRADE_MARKET_OLD&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)&pageNumber=1&pageSize=10&sortTypes=-1&sortColumns=TRADE_DATE&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	var data F10GenericResp
	err := receiver.f10Request(url, &data)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

func (receiver StockDataApi) GetStockHolderTrend(stockCode string) (*F10GenericResp, error) {
	stockCode = contract.SuffixCode(stockCode)
	url := emF10BaseURL + "?reportName=RPT_CUSTOM_DMSK_TREND&columns=ALL&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)(INDICATORTYPE%3D1)(DATETYPE%3D3)&pageNumber=1&pageSize=&sortTypes=1&sortColumns=TRADE_DATE&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	var data F10GenericResp
	err := receiver.f10Request(url, &data)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

func (receiver StockDataApi) GetStockBillboard(stockCode string) (*F10GenericResp, error) {
	stockCode = contract.SuffixCode(stockCode)
	url := emF10BaseURL + "?reportName=RPT_BILLBOARD_DAILYDETAILS&columns=SECURITY_CODE%2CSECUCODE%2CTRADE_DATE%2CEXPLANATION%2CTOTAL_BUY%2CTOTAL_SELL%2CTOTAL_BUYRIOTOP%2CTOTAL_SELLRIOTOP&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)&pageNumber=1&pageSize=5&sortTypes=-1%2C-1&sortColumns=TRADE_DATE%2CEXPLANATION&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	var data F10GenericResp
	err := receiver.f10Request(url, &data)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

func (receiver StockDataApi) GetStockOperationDeptTrade(stockCode string) (*F10GenericResp, error) {
	stockCode = contract.SuffixCode(stockCode)
	url := emF10BaseURL + "?reportName=RPT_OPERATEDEPT_TRADE&columns=TRADE_DATE%2CEXPLANATION%2COPERATEDEPT_NAME%2CBUY_AMT_REAL%2CBUY_RATIO%2CSELL_AMT_REAL%2CSELL_RATIO&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)(TRADE_DIRECTION%3D%220%22)&pageNumber=1&pageSize=15&sortTypes=-1%2C-1%2C1&sortColumns=TRADE_DATE%2CEXPLANATION%2CRANK&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	var data F10GenericResp
	err := receiver.f10Request(url, &data)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

// GetStockOrgBasicInfo 获取公司基础资料（东方财富F10 RPT_F10_ORG_BASICINFO），
// 包含公司全称/英文名、上市交易所、所属行业、高管、控股股东及实控人持股比例、
// 注册资本、主营业务、经营范围、联系方式、概念板块等。字段含义对照
// emweb.securities.eastmoney.com/pc_hsf10 公司概况页（chromedp 抓取 .jbzl_table）。
func (receiver StockDataApi) GetStockOrgBasicInfo(stockCode string) (*F10GenericResp, error) {
	stockCode = contract.SuffixCode(stockCode)
	url := emF10BaseURL + "?reportName=" + market.EastmoneyF10Company + "&columns=ALL&quoteColumns=&filter=(SECUCODE%3D%22" + stockCode + "%22)&pageNumber=1&pageSize=1&sortTypes=&sortColumns=&source=HSF10&client=PC&v=" + convertor.ToString(time.Now().Unix())
	var data F10GenericResp
	err := receiver.f10Request(url, &data)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

// GetStockOrgBasicInfoToMarkdown 将公司基础资料渲染为 Markdown 表格。
func (receiver StockDataApi) GetStockOrgBasicInfoToMarkdown(stockCode string) string {
	resp, err := receiver.GetStockOrgBasicInfo(stockCode)
	if err != nil {
		logger.SugaredLogger.Errorf("获取公司基础资料失败: %v", err)
		return fmt.Sprintf("获取公司基础资料失败: %v", err)
	}
	name := ""
	if resp != nil && resp.Result != nil && len(resp.Result.Data) > 0 {
		if n, ok := resp.Result.Data[0]["SECURITY_NAME_ABBR"].(string); ok {
			name = n
		}
	}
	return f10GenericToMarkdownOrdered(name+" 公司基础资料", resp, f10OrgBasicInfoColOrder)
}

func (receiver StockDataApi) GetStockLatestFinanceToMarkdown(stockCode string) string {
	resp, err := receiver.GetStockLatestFinance(stockCode)
	if err != nil {
		logger.SugaredLogger.Errorf("获取最新财务数据失败: %v", err)
		return fmt.Sprintf("获取最新财务数据失败: %v", err)
	}
	name := ""
	if len(resp.Result.Data) > 0 {
		if n, ok := resp.Result.Data[0]["SECURITY_NAME_ABBR"].(string); ok {
			name = n
		}
	}
	return f10GenericToMarkdownOrdered(name+" 最新财务主要数据", resp, f10LatestFinanceColOrder)
}

// HKF10MainIndicatorResp 东方财富港股F10主要指标接口响应。
// 数据结构为二维数组（rows × cols），每行第一项为日期/分组名，其余为指标值。
// 接口示例：http://emweb.securities.eastmoney.com/PC_HKF10/NewFinancialAnalysis/GetZYZB?code=00700
// 返回 data 含两个键：zyzb_an（年度，仅年报）和 zyzb_abgq（报告期，全部季度）。
// 每个二维数组首行为列头（含 "每股指标"/"成长能力指标"/"盈利能力指标"/"盈利质量指标"/"财务风险指标" 等分组列），
// 数据行的对应列重复出现同一日期，渲染时需折叠为单一日期列。
type HKF10MainIndicatorResp struct {
	Status int               `json:"status"`
	Msg    string            `json:"msg"`
	Data   *HKF10MainIndData `json:"data"`
}

type HKF10MainIndData struct {
	Abgq [][]string `json:"zyzb_abgq"` // 报告期（全部季度，最新在前）
	An   [][]string `json:"zyzb_an"`   // 年度（仅年报，最新在前）
}

// hkF10IndicatorRow HK F10 指标表的一行（指标名 + 各期数值）。
type hkF10IndicatorRow struct {
	Name string
	Vals []string
}

func (receiver StockDataApi) GetStockQtrMainFinanceToMarkdown(stockCode string) string {
	resp, err := receiver.GetStockQtrMainFinance(stockCode)
	if err != nil {
		logger.SugaredLogger.Errorf("获取季度财务指标失败: %v", err)
		return fmt.Sprintf("获取季度财务指标失败: %v", err)
	}
	return f10GenericToMarkdownOrdered("季度主要财务指标", resp, f10QtrFinanceColOrder)
}

func (receiver StockDataApi) GetStockOrgPredictToMarkdown(stockCode string) string {
	resp, err := receiver.GetStockOrgPredict(stockCode)
	if err != nil {
		logger.SugaredLogger.Errorf("获取机构预测失败: %v", err)
		return fmt.Sprintf("获取机构预测失败: %v", err)
	}
	return f10GenericToMarkdownOrdered("机构预测明细", resp, f10OrgPredictColOrder)
}

func (receiver StockDataApi) GetStockPredictSummaryToMarkdown(stockCode string) string {
	resp, err := receiver.GetStockPredictSummary(stockCode)
	if err != nil {
		logger.SugaredLogger.Errorf("获取机构预测汇总失败: %v", err)
		return fmt.Sprintf("获取机构预测汇总失败: %v", err)
	}
	return f10GenericToMarkdownOrdered("机构预测汇总", resp, f10PredictSummaryColOrder)
}

func (receiver StockDataApi) GetStockValuationPercentileToMarkdown(stockCode string) string {
	resp, err := receiver.GetStockValuationPercentile(stockCode)
	if err != nil {
		logger.SugaredLogger.Errorf("获取估值百分位失败: %v", err)
		return fmt.Sprintf("获取估值百分位失败: %v", err)
	}
	return f10GenericToMarkdownOrdered("估值百分位", resp, f10ValuationColOrder)
}

func (receiver StockDataApi) GetStockMarginTradingToMarkdown(stockCode string) string {
	resp, err := receiver.GetStockMarginTrading(stockCode)
	if err != nil {
		logger.SugaredLogger.Errorf("获取融资融券数据失败: %v", err)
		return fmt.Sprintf("获取融资融券数据失败: %v", err)
	}
	return f10GenericToMarkdownOrdered("融资融券数据", resp, f10MarginColOrder)
}

func (receiver StockDataApi) GetStockBlockTradeToMarkdown(stockCode string) string {
	resp, err := receiver.GetStockBlockTrade(stockCode)
	if err != nil {
		logger.SugaredLogger.Errorf("获取大宗交易数据失败: %v", err)
		return fmt.Sprintf("获取大宗交易数据失败: %v", err)
	}
	return f10GenericToMarkdownOrdered("大宗交易数据", resp, f10BlockTradeColOrder)
}

func (receiver StockDataApi) GetStockHolderTrendToMarkdown(stockCode string) string {
	resp, err := receiver.GetStockHolderTrend(stockCode)
	if err != nil {
		logger.SugaredLogger.Errorf("获取户均持股趋势失败: %v", err)
		return fmt.Sprintf("获取户均持股趋势失败: %v", err)
	}
	return f10GenericToMarkdownOrdered("户均持股趋势", resp, f10HolderTrendColOrder)
}

func (receiver StockDataApi) GetStockBillboardToMarkdown(stockCode string) string {
	resp, err := receiver.GetStockBillboard(stockCode)
	if err != nil {
		logger.SugaredLogger.Errorf("获取龙虎榜数据失败: %v", err)
		return fmt.Sprintf("获取龙虎榜数据失败: %v", err)
	}
	return f10GenericToMarkdownOrdered("龙虎榜数据", resp, f10BillboardColOrder)
}

func (receiver StockDataApi) GetStockOperationDeptTradeToMarkdown(stockCode string) string {
	resp, err := receiver.GetStockOperationDeptTrade(stockCode)
	if err != nil {
		logger.SugaredLogger.Errorf("获取营业部买卖明细失败: %v", err)
		return fmt.Sprintf("获取营业部买卖明细失败: %v", err)
	}
	return f10GenericToMarkdownOrdered("营业部买卖明细", resp, f10OperDeptColOrder)
}
