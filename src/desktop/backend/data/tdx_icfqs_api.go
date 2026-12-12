package data

import (
	"time"
)

// IcfqsApi 封装 ICFQS（通达信 TQLEX HTTP）接口，提供龙虎榜/游资与主题投资数据。
// ICFQS 为无状态 HTTP 接口，直接使用默认节点（121.37.193.4:7615 与 hot.icfqs.com:7615），
// 无需连接管理；失败时返回错误由上层提示，不做降级。
type IcfqsApi struct{}

const icfqsHTTPTimeout = 10 * time.Second

// ---------- 龙虎榜 / 游资 ----------

// IcfqsLHBLabels 龙虎榜类接口列名中文对照
var IcfqsLHBLabels = map[string]string{
	"sc":        "市场",
	"gpmc":      "股票名称",
	"gpdm":      "股票代码",
	"yzmc":      "游资名称",
	"yyb":       "营业部",
	"sblx":      "上榜类型码",
	"dealtype":  "买卖方向(B买/S卖)",
	"deallevel": "排名",
	"mrje":      "买入金额(元)",
	"mcje":      "卖出金额(元)",
	"mmbg":      "买卖净额(元)",
	"rq":        "上榜日期",
}

// ---------- 主题投资 / 轮动 ----------

// IcfqsTopicRotationLabels 主题轮动列名中文对照
var IcfqsTopicRotationLabels = map[string]string{
	"configType": "板块类别",
	"configCode": "主题代码",
	"topicName":  "主题名称",
	"topicType":  "主题类型",
	"dataType":   "涨跌幅",
	"dataDate":   "日期",
	"dataRank":   "排名",
}

// IcfqsHotTopicsLabels 热门主题列名中文对照
var IcfqsHotTopicsLabels = map[string]string{
	"N001": "排名",
	"N002": "类型代码",
	"N003": "主题代码",
	"N004": "主题名称",
	"N005": "事件日期",
	"N006": "备注",
	"N007": "事件描述",
	"N008": "详情链接",
}

// IcfqsTopTopicsLabels 领涨主题列名中文对照
var IcfqsTopTopicsLabels = map[string]string{
	"N001": "类型代码",
	"N002": "主题代码",
	"N003": "主题名称",
}

// IcfqsTopicStocksLabels 主题成分股列名中文对照
var IcfqsTopicStocksLabels = map[string]string{
	"N001": "类型代码",
	"N002": "主题代码",
	"N003": "分类代码",
	"N004": "股票代码",
	"N005": "股票名称",
	"N006": "标记",
	"N007": "关联度",
	"N008": "入选说明",
	"N009": "收录日期",
}

// IcfqsTopicKLineLabels 主题走势列名中文对照
var IcfqsTopicKLineLabels = map[string]string{
	"N001": "日期",
	"N002": "收盘/点位",
	"N003": "涨跌幅",
	"N004": "成交额",
	"N005": "上涨家数",
	"N006": "下跌家数",
}

// ---------- 工具处理函数 ----------
