package data

import (
	"github.com/go-resty/resty/v2"
)

const (
	emEntityAPI             = "https://ai-saas.eastmoney.com/proxy/entity/dialogTagsV2"
	emReportListAPI         = "https://ai-saas.eastmoney.com/proxy/app-robo-advisor-api/assistant/write/choice/reportList"
	emPerformanceCommentAPI = "https://ai-saas.eastmoney.com/proxy/app-robo-advisor-api/assistant/write/performance/comment"
	emFinancialQAAPI        = "https://ai-saas.eastmoney.com/proxy/app-robo-advisor-api/assistant/ask"
	emIndustryResearchAPI   = "https://ai-saas.eastmoney.com/proxy/app-robo-advisor-api/assistant/write/industry/research"
	emTrackingReportAPI     = "https://ai-saas.eastmoney.com/proxy/app-robo-advisor-api/assistant/write/tracking/report"
	emSearchDataAPI         = "https://ai-saas.eastmoney.com/proxy/b/mcp/tool/searchData"
	emSearchNewsAPI         = "https://ai-saas.eastmoney.com/proxy/b/mcp/tool/searchNews"
	emComparableCompanyAPI  = "https://ai-saas.eastmoney.com/proxy/app-robo-advisor-api/assistant/comparable-company-analysis"
	emHotspotDiscoveryAPI   = "https://ai-saas.eastmoney.com/proxy/app-robo-advisor-api/assistant/hotspot-discovery"
)

type EmAPI struct {
	client *resty.Client
	config *SettingConfig
}

type EmEntityInfo struct {
	ClassCode  string `json:"classCode"`
	SecuCode   string `json:"secuCode"`
	MarketChar string `json:"marketChar"`
	SecuName   string `json:"secuName"`
	EmCode     string `json:"emCode"`
}

type EmReportOption struct {
	ReportDate  string `json:"reportDate"`
	PeriodLabel string `json:"periodLabel"`
}

type EmEarningsReviewResult struct {
	Title    string `json:"title"`
	Content  string `json:"content"`
	ShareUrl string `json:"shareUrl"`
}

type EmQAReference struct {
	RefId         int    `json:"refId"`
	Type          string `json:"type"`
	ReferenceType string `json:"referenceType"`
	Markdown      string `json:"markdown,omitempty"`
	Title         string `json:"title,omitempty"`
	JumpUrl       string `json:"jumpUrl,omitempty"`
	Source        string `json:"source,omitempty"`
}

type EmQAResult struct {
	Ok         bool            `json:"ok"`
	Answer     string          `json:"answer"`
	References []EmQAReference `json:"references"`
}

type EmIndustryResearchResult struct {
	Title    string `json:"title"`
	Content  string `json:"content"`
	ShareUrl string `json:"shareUrl"`
}

type EmTrackingReportResult struct {
	Title      string `json:"title"`
	Content    string `json:"content"`
	EntityType string `json:"entityType"`
	ShareUrl   string `json:"shareUrl"`
}

type EmDataTableDTO struct {
	Title          string         `json:"title"`
	EntityName     string         `json:"entityName"`
	NameMap        map[string]any `json:"nameMap"`
	IndicatorOrder []any          `json:"indicatorOrder"`
	Table          map[string]any `json:"table"`
	Condition      string         `json:"condition"`
}

type EmSearchDataResult struct {
	Tables    []EmDataTableDTO
	Condition string
	Message   string
}

type EmSearchNewsResult struct {
	Content string
}

type EmComparableCompanyResult struct {
	Header           map[string]any
	SectionFinance   map[string]any
	SectionValuation map[string]any
	Raw              []map[string]any
}
