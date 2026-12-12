package models

import (
	"encoding/json"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/securitycatalog"
	"time"

	"github.com/duke-git/lancet/v2/convertor"
	"gorm.io/gorm"
	"gorm.io/plugin/soft_delete"
)

// @Author spark
// @Date 2025/2/6 15:25
// @Desc
//-----------------------------------------------------------------------------------

type StockChangeHistory struct {
	ID         uint      `json:"id" gorm:"primarykey" md:"-"`
	ChangeTime string    `json:"changeTime" gorm:"uniqueIndex:idx_unique_change;size:10" md:"异动时间"`       // 异动时间 HH:MM:SS
	ChangeDate string    `json:"changeDate" gorm:"uniqueIndex:idx_unique_change;index;size:10" md:"异动日期"` // 异动日期 YYYY-MM-DD
	StockCode  string    `json:"stockCode" gorm:"uniqueIndex:idx_unique_change;index;size:20" md:"股票代码"`  // 股票代码
	StockName  string    `json:"stockName" gorm:"size:50" md:"股票名称"`                                      // 股票名称
	Market     int       `json:"market" md:"-"`                                                           // 市场
	ChangeType int       `json:"changeType" gorm:"uniqueIndex:idx_unique_change;index" md:"-"`            // 异动类型代码
	TypeName   string    `json:"typeName" gorm:"size:20" md:"异动类型名称"`                                     // 异动类型名称
	Volume     int64     `json:"volume" gorm:"uniqueIndex:idx_unique_change" md:"成交量(股)"`                 // 成交量(股)
	Price      float64   `json:"price" gorm:"uniqueIndex:idx_unique_change" md:"价格"`                      // 价格
	ChangeRate float64   `json:"changeRate" gorm:"uniqueIndex:idx_unique_change" md:" 涨跌幅(%)"`            // 涨跌幅(%)
	Amount     float64   `json:"amount" gorm:"uniqueIndex:idx_unique_change" md:"金额"`                     // 金额
	Industry   string    `json:"industry" gorm:"size:100" md:"所属行业"`                                      // 所属行业
	Concept    string    `json:"concept" gorm:"size:500" md:"所属概念"`                                       // 所属概念
	CreatedAt  time.Time `json:"createdAt" gorm:"autoCreateTime" md:"-"`
}

func (StockChangeHistory) TableName() string {
	return "stock_change_history"
}

type StockChangeHistoryQuery struct {
	StockCode     string  `json:"stockCode"`
	StockName     string  `json:"stockName"`
	ChangeType    int     `json:"changeType"`
	ChangeTypes   []int   `json:"changeTypes"`
	TypeName      string  `json:"typeName"`
	StartDate     string  `json:"startDate"`
	EndDate       string  `json:"endDate"`
	StartTime     string  `json:"startTime"`
	EndTime       string  `json:"endTime"`
	MinVolume     int64   `json:"minVolume"`
	MinAmount     float64 `json:"minAmount"`
	MinChangeRate float64 `json:"minChangeRate"`
	MaxChangeRate float64 `json:"maxChangeRate"`
	Industry      string  `json:"industry"`
	Concept       string  `json:"concept"`
	Page          int     `json:"page"`
	PageSize      int     `json:"pageSize"`
}

type StockChangeHistoryPageData struct {
	List       []StockChangeHistory `json:"list"`
	Total      int64                `json:"total"`
	Page       int                  `json:"page"`
	PageSize   int                  `json:"pageSize"`
	TotalPages int                  `json:"totalPages"`
}

type GitHubReleaseVersion struct {
	Url       string `json:"url"`
	AssetsUrl string `json:"assets_url"`
	UploadUrl string `json:"upload_url"`
	HtmlUrl   string `json:"html_url"`
	Id        int    `json:"id"`
	Author    struct {
		Login             string `json:"login"`
		Id                int    `json:"id"`
		NodeId            string `json:"node_id"`
		AvatarUrl         string `json:"avatar_url"`
		GravatarId        string `json:"gravatar_id"`
		Url               string `json:"url"`
		HtmlUrl           string `json:"html_url"`
		FollowersUrl      string `json:"followers_url"`
		FollowingUrl      string `json:"following_url"`
		GistsUrl          string `json:"gists_url"`
		StarredUrl        string `json:"starred_url"`
		SubscriptionsUrl  string `json:"subscriptions_url"`
		OrganizationsUrl  string `json:"organizations_url"`
		ReposUrl          string `json:"repos_url"`
		EventsUrl         string `json:"events_url"`
		ReceivedEventsUrl string `json:"received_events_url"`
		Type              string `json:"type"`
		UserViewType      string `json:"user_view_type"`
		SiteAdmin         bool   `json:"site_admin"`
	} `json:"author"`
	NodeId          string    `json:"node_id"`
	TagName         string    `json:"tag_name"`
	TargetCommitish string    `json:"target_commitish"`
	Name            string    `json:"name"`
	Draft           bool      `json:"draft"`
	Prerelease      bool      `json:"prerelease"`
	CreatedAt       time.Time `json:"created_at"`
	PublishedAt     time.Time `json:"published_at"`
	Assets          []struct {
		Url      string `json:"url"`
		Id       int    `json:"id"`
		NodeId   string `json:"node_id"`
		Name     string `json:"name"`
		Label    string `json:"label"`
		Uploader struct {
			Login             string `json:"login"`
			Id                int    `json:"id"`
			NodeId            string `json:"node_id"`
			AvatarUrl         string `json:"avatar_url"`
			GravatarId        string `json:"gravatar_id"`
			Url               string `json:"url"`
			HtmlUrl           string `json:"html_url"`
			FollowersUrl      string `json:"followers_url"`
			FollowingUrl      string `json:"following_url"`
			GistsUrl          string `json:"gists_url"`
			StarredUrl        string `json:"starred_url"`
			SubscriptionsUrl  string `json:"subscriptions_url"`
			OrganizationsUrl  string `json:"organizations_url"`
			ReposUrl          string `json:"repos_url"`
			EventsUrl         string `json:"events_url"`
			ReceivedEventsUrl string `json:"received_events_url"`
			Type              string `json:"type"`
			UserViewType      string `json:"user_view_type"`
			SiteAdmin         bool   `json:"site_admin"`
		} `json:"uploader"`
		ContentType        string    `json:"content_type"`
		State              string    `json:"state"`
		Size               int       `json:"size"`
		DownloadCount      int       `json:"download_count"`
		CreatedAt          time.Time `json:"created_at"`
		UpdatedAt          time.Time `json:"updated_at"`
		BrowserDownloadUrl string    `json:"browser_download_url"`
	} `json:"assets"`
	TarballUrl string `json:"tarball_url"`
	ZipballUrl string `json:"zipball_url"`
	Body       string `json:"body"`
	Tag        Tag    `json:"tag"`
	Commit     Commit `json:"commit"`
}

type Tag struct {
	Ref    string `json:"ref"`
	NodeId string `json:"node_id"`
	Url    string `json:"url"`
	Object struct {
		Sha  string `json:"sha"`
		Type string `json:"type"`
		Url  string `json:"url"`
	} `json:"object"`
}

type Commit struct {
	Sha     string `json:"sha"`
	NodeId  string `json:"node_id"`
	Url     string `json:"url"`
	HtmlUrl string `json:"html_url"`
	Author  struct {
		Name  string    `json:"name"`
		Email string    `json:"email"`
		Date  time.Time `json:"date"`
	} `json:"author"`
	Committer struct {
		Name  string    `json:"name"`
		Email string    `json:"email"`
		Date  time.Time `json:"date"`
	} `json:"committer"`
	Tree struct {
		Sha string `json:"sha"`
		Url string `json:"url"`
	} `json:"tree"`
	Message string `json:"message"`
	Parents []struct {
		Sha     string `json:"sha"`
		Url     string `json:"url"`
		HtmlUrl string `json:"html_url"`
	} `json:"parents"`
	Verification struct {
		Verified   bool        `json:"verified"`
		Reason     string      `json:"reason"`
		Signature  interface{} `json:"signature"`
		Payload    interface{} `json:"payload"`
		VerifiedAt interface{} `json:"verified_at"`
	} `json:"verification"`
}

type VersionInfo struct {
	gorm.Model
	Version           string                `json:"version"`
	Content           string                `json:"content"`
	Icon              string                `json:"icon"`
	BuildTimeStamp    int64                 `json:"buildTimeStamp"`
	OfficialStatement string                `json:"officialStatement"`
	CustomBuild       bool                  `json:"customBuild"` // 定制版本编译开关（wails build -tags custom）
	IsDel             soft_delete.DeletedAt `gorm:"softDelete:flag"`
}

func (receiver VersionInfo) TableName() string {
	return "version_info"
}

type StockInfoHK = securitycatalog.StockInfoHK
type StockInfoUS = securitycatalog.StockInfoUS

type Resp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Error   struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Param   string `json:"param"`
		Type    string `json:"type"`
	} `json:"error"`
}

type Prompt struct {
	ID      int    `json:"ID"`
	Name    string `json:"name"`
	Content string `json:"content"`
	Type    string `json:"type"`
}

type Telegraph struct {
	gorm.Model
	Time          string          `json:"time"`
	DataTime      *time.Time      `json:"dataTime" gorm:"index"`
	Title         string          `json:"title" gorm:"index"`
	Content       string          `json:"content"`
	SubjectTags   []string        `json:"subjects" gorm:"-:all"`
	StocksTags    []string        `json:"stocks" gorm:"-:all"`
	IsRed         bool            `json:"isRed" gorm:"index"`
	Url           string          `json:"url"`
	Source        string          `json:"source" gorm:"index;uniqueIndex:idx_telegraph_source_id,priority:1"`
	SourceId      *string         `json:"sourceId" gorm:"uniqueIndex:idx_telegraph_source_id,priority:2"` // 来源原始新闻 ID（C12）：与 Source 组成文章身份；空存 NULL，早期行不回填
	BodyStatus    string          `json:"bodyStatus" gorm:"index"`                                        // 正文取回状态（C12）：complete/pending/unavailable，由入库层维护
	TelegraphTags []TelegraphTags `json:"tags" gorm:"-:migration;foreignKey:TelegraphId"`
}
type TelegraphTags struct {
	gorm.Model
	TagId       uint `json:"tagId"`
	TelegraphId uint `json:"telegraphId"`
}

// PolicyNews 政策新闻（各部委官网抓取，按 URL 唯一去重持久化）
type PolicyNews struct {
	gorm.Model
	Title  string `json:"title" gorm:"index"`
	Url    string `json:"url" gorm:"uniqueIndex"`
	Date   string `json:"date" gorm:"index"`   // yyyy-MM-dd
	Source string `json:"source" gorm:"index"` // 部门名
}

func (t TelegraphTags) TableName() string {
	return "telegraph_tags"
}

type Tags struct {
	gorm.Model
	Name string `json:"name"`
	Type string `json:"type"`
}

func (p Tags) TableName() string {
	return "tags"
}

func (p Telegraph) TableName() string {
	return "telegraph_list"
}

type SinaStockInfo struct {
	Symbol        string `json:"symbol"`
	Name          string `json:"name"`
	Engname       string `json:"engname"`
	Tradetype     string `json:"tradetype"`
	Lasttrade     string `json:"lasttrade"`
	Prevclose     string `json:"prevclose"`
	Open          string `json:"open"`
	High          string `json:"high"`
	Low           string `json:"low"`
	Volume        string `json:"volume"`
	Currentvolume string `json:"currentvolume"`
	Amount        string `json:"amount"`
	Ticktime      string `json:"ticktime"`
	Buy           string `json:"buy"`
	Sell          string `json:"sell"`
	High52Week    string `json:"high_52week"`
	Low52Week     string `json:"low_52week"`
	Eps           string `json:"eps"`
	Dividend      string `json:"dividend"`
	StocksSum     string `json:"stocks_sum"`
	Pricechange   string `json:"pricechange"`
	Changepercent string `json:"changepercent"`
	MarketValue   string `json:"market_value"`
	PeRatio       string `json:"pe_ratio"`
}

type XUEQIUHot struct {
	Data struct {
		Items     []HotItem `json:"items"`
		ItemsSize int       `json:"items_size"`
	} `json:"data"`
	ErrorCode        int    `json:"error_code"`
	ErrorDescription string `json:"error_description"`
}

type HotItem struct {
	//Type         int         `json:"type" md:"-"`
	Code       string  `json:"code" md:"股票代码"`
	Name       string  `json:"name" md:"股票名称"`
	Value      float64 `json:"value" md:"热度"`
	Increment  int     `json:"increment" md:"热度变化"`
	RankChange int     `json:"rank_change" md:"排名变化"`
	//HasExist     interface{} `json:"has_exist" md:"-"`
	//Symbol       string      `json:"symbol" md:"-"`
	Percent  float64 `json:"percent" md:"涨跌幅(%)"`
	Current  float64 `json:"current" md:"股价"`
	Chg      float64 `json:"chg" md:"股价变化"`
	Exchange string  `json:"exchange" md:"交易所代码"`
	//StockType    int         `json:"stock_type" md:"-"`
	//SubType      string      `json:"sub_type" md:"-"`
	//Ad           int         `json:"ad" md:"-"`
	//AdId         interface{} `json:"ad_id" md:"-"`
	//ContentId    interface{} `json:"content_id" md:"-"`
	//Page         interface{} `json:"page" md:"-"`
	//Model        interface{} `json:"model" md:"-"`
	//Location     interface{} `json:"location" md:"-"`
	//TradeSession interface{} `json:"trade_session" md:"-"`
	//CurrentExt   interface{} `json:"current_ext" md:"-"`
	//PercentExt   interface{} `json:"percent_ext" md:"-"`
}

type HotEvent struct {
	PicSize     interface{} `json:"pic_size"`
	Tag         string      `json:"tag"`
	Id          int         `json:"id"`
	Pic         string      `json:"pic"`
	Hot         int         `json:"hot"`
	StatusCount int         `json:"status_count"`
	Content     string      `json:"content"`
}

// ConceptEventDay 同花顺每日炒作题材接口按日分组的数据
type ConceptEventDay struct {
	Date      string         `json:"date" md:"日期"`
	EventList []ConceptEvent `json:"eventList" md:"事件列表"`
}

// ConceptEvent 炒作题材事件
type ConceptEvent struct {
	EventID             string            `json:"eventId" md:"-"`
	Title               string            `json:"title" md:"事件标题"`
	Heat                int64             `json:"heat" md:"热度"`
	Themes              []ConceptTheme    `json:"themes" md:"关联题材"`
	TopStocks           []ConceptTopStock `json:"topStocks" md:"龙头股"`
	CreateTime          int64             `json:"createTime" md:"创建时间"`
	HasTopped           bool              `json:"hasTopped" md:"-"`
	InvestmentDirection string            `json:"investmentDirection" md:"投资方向"`
}

// ConceptTheme 事件关联的题材/行业
type ConceptTheme struct {
	ID        string  `json:"id" md:"-"`
	Type      string  `json:"type" md:"类型"`
	ShowName  string  `json:"showName" md:"题材名称"`
	IndexCode string  `json:"indexCode" md:"指数代码"`
	MarketID  string  `json:"marketId" md:"-"`
	IndexName string  `json:"indexName" md:"指数名称"`
	BlockID   *string `json:"blockId" md:"-"`
}

// ConceptTopStock 事件龙头股
type ConceptTopStock struct {
	MarketID     string  `json:"marketId" md:"-"`
	StockCode    string  `json:"stockCode" md:"股票代码"`
	StockName    string  `json:"stockName" md:"股票名称"`
	RisePercent  float64 `json:"risePercent" md:"涨幅(%)"`
	LimitUpState *int    `json:"limitUpState" md:"涨停状态"`
	Reason       *string `json:"reason" md:"-"`
}

type GDP struct {
	REPORTDATE           string  `json:"REPORT_DATE" md:"报告时间"`
	TIME                 string  `json:"TIME" md:"报告期"`
	DOMESTICLPRODUCTBASE float64 `json:"DOMESTICL_PRODUCT_BASE" md:"国内生产总值(亿元)"`
	SUMSAME              float64 `json:"SUM_SAME" md:"国内生产总值同比增长(%)"`
	FIRSTPRODUCTBASE     float64 `json:"FIRST_PRODUCT_BASE" md:"第一产业(亿元)"`
	FIRSTSAME            float64 `json:"FIRST_SAME" md:"第一产业同比增长(%)"`
	SECONDPRODUCTBASE    float64 `json:"SECOND_PRODUCT_BASE" md:"第二产业(亿元)"`
	SECONDSAME           float64 `json:"SECOND_SAME" md:"第二产业同比增长(%)"`
	THIRDPRODUCTBASE     float64 `json:"THIRD_PRODUCT_BASE" md:"第三产业(亿元)"`
	THIRDSAME            float64 `json:"THIRD_SAME" md:"第三产业同比增长(%)"`
}
type CPI struct {
	REPORTDATE         string  `json:"REPORT_DATE" md:"报告时间"`
	TIME               string  `json:"TIME" md:"报告期"`
	NATIONALBASE       float64 `json:"NATIONAL_BASE" md:"全国当月"`
	NATIONALSAME       float64 `json:"NATIONAL_SAME" md:"全国当月同比增长(%)"`
	NATIONALSEQUENTIAL float64 `json:"NATIONAL_SEQUENTIAL" md:"全国当月环比增长(%)"`
	NATIONALACCUMULATE float64 `json:"NATIONAL_ACCUMULATE" md:"全国当月累计"`
	CITYBASE           float64 `json:"CITY_BASE" md:"城市当月"`
	CITYSAME           float64 `json:"CITY_SAME" md:"城市当月同比增长(%)"`
	CITYSEQUENTIAL     float64 `json:"CITY_SEQUENTIAL" md:"城市当月环比增长(%)"`
	CITYACCUMULATE     float64 `json:"CITY_ACCUMULATE" md:"城市当月累计"`
	RURALBASE          float64 `json:"RURAL_BASE" md:"农村当月"`
	RURALSAME          float64 `json:"RURAL_SAME" md:"农村当月同比增长(%)"`
	RURALSEQUENTIAL    float64 `json:"RURAL_SEQUENTIAL" md:"农村当月环比增长(%)"`
	RURALACCUMULATE    float64 `json:"RURAL_ACCUMULATE" md:"农村当月累计"`
}
type PPI struct {
	REPORTDATE     string  `json:"REPORT_DATE" md:"报告时间"`
	TIME           string  `json:"TIME" md:"报告期"`
	BASE           float64 `json:"BASE" md:"当月"`
	BASESAME       float64 `json:"BASE_SAME" md:"当月同比增长(%)"`
	BASEACCUMULATE float64 `json:"BASE_ACCUMULATE" md:"累计"`
}
type PMI struct {
	REPORTDATE string  `md:"报告时间" json:"REPORT_DATE"`
	TIME       string  `md:"报告期" json:"TIME"`
	MAKEINDEX  float64 `md:"制造业指数" json:"MAKE_INDEX"`
	MAKESAME   float64 `md:"制造业指数同比增长(%)" json:"MAKE_SAME"`
	NMAKEINDEX float64 `md:"非制造业" json:"NMAKE_INDEX"`
	NMAKESAME  float64 `md:"非制造业同比增长(%)" json:"NMAKE_SAME"`
}

type DCResp struct {
	Version string `json:"version"`
	Success bool   `json:"success"`
	Message string `json:"message"`
	Code    int    `json:"code"`
}

type GDPResult struct {
	Pages int   `json:"pages"`
	Data  []GDP `json:"data"`
	Count int   `json:"count"`
}
type CPIResult struct {
	Pages int   `json:"pages"`
	Data  []CPI `json:"data"`
	Count int   `json:"count"`
}

type PPIResult struct {
	Pages int   `json:"pages"`
	Data  []PPI `json:"data"`
	Count int   `json:"count"`
}
type PMIResult struct {
	Pages int   `json:"pages"`
	Data  []PMI `json:"data"`
	Count int   `json:"count"`
}
type GDPResp struct {
	DCResp
	GDPResult GDPResult `json:"result"`
}

type CPIResp struct {
	DCResp
	CPIResult CPIResult `json:"result"`
}

type PPIResp struct {
	DCResp
	PPIResult PPIResult `json:"result"`
}
type PMIResp struct {
	DCResp
	PMIResult PMIResult `json:"result"`
}

type OldSettings struct {
	gorm.Model
	TushareToken           string `json:"tushareToken"`
	LocalPushEnable        bool   `json:"localPushEnable"`
	DingPushEnable         bool   `json:"dingPushEnable"`
	DingRobot              string `json:"dingRobot"`
	UpdateBasicInfoOnStart bool   `json:"updateBasicInfoOnStart"`
	RefreshInterval        int64  `json:"refreshInterval"`

	OpenAiEnable      bool    `json:"openAiEnable"`
	OpenAiBaseUrl     string  `json:"openAiBaseUrl"`
	OpenAiApiKey      string  `json:"openAiApiKey"`
	OpenAiModelName   string  `json:"openAiModelName"`
	OpenAiMaxTokens   int     `json:"openAiMaxTokens"`
	OpenAiTemperature float64 `json:"openAiTemperature"`
	OpenAiApiTimeOut  int     `json:"openAiApiTimeOut"`
	Prompt            string  `json:"prompt"`
	QuestionTemplate  string  `json:"questionTemplate"`
	CrawlTimeOut      int64   `json:"crawlTimeOut"`
	KDays             int64   `json:"kDays"`
	EnableDanmu       bool    `json:"enableDanmu"`
	BrowserPath       string  `json:"browserPath"`
	EnableNews        bool    `json:"enableNews"`
	DarkTheme         bool    `json:"darkTheme"`
	BrowserPoolSize   int     `json:"browserPoolSize"`
	EnableFund        bool    `json:"enableFund"`
	EnablePushNews    bool    `json:"enablePushNews"`
}

func (receiver OldSettings) TableName() string {
	return "settings"
}

type ReutersNews struct {
	StatusCode int    `json:"statusCode"`
	Message    string `json:"message"`
	Result     struct {
		ParentSectionName string `json:"parent_section_name"`
		Pagination        struct {
			Size         int    `json:"size"`
			ExpectedSize int    `json:"expected_size"`
			TotalSize    int    `json:"total_size"`
			Orderby      string `json:"orderby"`
		} `json:"pagination"`
		DateModified time.Time `json:"date_modified"`
		FetchType    string    `json:"fetch_type"`
		Articles     []struct {
			Id                          string    `json:"id"`
			CanonicalUrl                string    `json:"canonical_url"`
			Website                     string    `json:"website"`
			Web                         string    `json:"web"`
			Native                      string    `json:"native"`
			UpdatedTime                 time.Time `json:"updated_time"`
			PublishedTime               time.Time `json:"published_time"`
			ArticleType                 string    `json:"article_type"`
			DisplayMyNews               bool      `json:"display_my_news"`
			DisplayNewsletterSignup     bool      `json:"display_newsletter_signup"`
			DisplayNotifications        bool      `json:"display_notifications"`
			DisplayRelatedMedia         bool      `json:"display_related_media"`
			DisplayRelatedOrganizations bool      `json:"display_related_organizations"`
			ContentCode                 string    `json:"content_code"`
			Source                      struct {
				Name         string `json:"name"`
				OriginalName string `json:"original_name"`
			} `json:"source"`
			Title            string `json:"title"`
			BasicHeadline    string `json:"basic_headline"`
			Distributor      string `json:"distributor"`
			Description      string `json:"description"`
			PrimaryMediaType string `json:"primary_media_type,omitempty"`
			PrimaryTag       struct {
				ShortBio    string `json:"short_bio"`
				Description string `json:"description"`
				Slug        string `json:"slug"`
				Text        string `json:"text"`
				TopicUrl    string `json:"topic_url"`
				CanFollow   bool   `json:"can_follow,omitempty"`
				IsTopic     bool   `json:"is_topic,omitempty"`
			} `json:"primary_tag"`
			WordCount   int `json:"word_count"`
			ReadMinutes int `json:"read_minutes"`
			Kicker      struct {
				Path  string   `json:"path"`
				Names []string `json:"names"`
				Name  string   `json:"name,omitempty"`
			} `json:"kicker"`
			AdTopics  []string `json:"ad_topics"`
			Thumbnail struct {
				Url                   string    `json:"url"`
				Caption               string    `json:"caption,omitempty"`
				Type                  string    `json:"type"`
				ResizerUrl            string    `json:"resizer_url"`
				Location              string    `json:"location,omitempty"`
				Id                    string    `json:"id"`
				Authors               string    `json:"authors,omitempty"`
				AltText               string    `json:"alt_text"`
				Width                 int       `json:"width"`
				Height                int       `json:"height"`
				Subtitle              string    `json:"subtitle"`
				Slug                  string    `json:"slug,omitempty"`
				UpdatedAt             time.Time `json:"updated_at"`
				Company               string    `json:"company,omitempty"`
				PurchaseLicensingPath string    `json:"purchase_licensing_path,omitempty"`
			} `json:"thumbnail"`
			Authors []struct {
				Id        string `json:"id,omitempty"`
				Name      string `json:"name"`
				FirstName string `json:"first_name,omitempty"`
				LastName  string `json:"last_name,omitempty"`
				Company   string `json:"company"`
				Thumbnail struct {
					Url        string `json:"url"`
					Type       string `json:"type"`
					ResizerUrl string `json:"resizer_url"`
				} `json:"thumbnail"`
				SocialLinks []struct {
					Site string `json:"site"`
					Url  string `json:"url"`
				} `json:"social_links,omitempty"`
				Byline      string `json:"byline"`
				Description string `json:"description,omitempty"`
				TopicUrl    string `json:"topic_url,omitempty"`
				Role        string `json:"role,omitempty"`
			} `json:"authors"`
			DisplayTime   time.Time `json:"display_time"`
			ThumbnailDark struct {
				Url        string    `json:"url"`
				Type       string    `json:"type"`
				ResizerUrl string    `json:"resizer_url"`
				Id         string    `json:"id"`
				AltText    string    `json:"alt_text"`
				Width      int       `json:"width"`
				Height     int       `json:"height"`
				Subtitle   string    `json:"subtitle"`
				UpdatedAt  time.Time `json:"updated_at"`
			} `json:"thumbnail_dark,omitempty"`
		} `json:"articles"`
		Section struct {
			Id          string `json:"id"`
			AdUnitCode  string `json:"ad_unit_code"`
			Website     string `json:"website"`
			Name        string `json:"name"`
			PageTitle   string `json:"page_title"`
			CanFollow   bool   `json:"can_follow"`
			Language    string `json:"language"`
			Type        string `json:"type"`
			Advertising struct {
				Sponsored string `json:"sponsored"`
			} `json:"advertising"`
			VideoPlaylistId  string `json:"video_playlistId"`
			MobileAdUnitPath string `json:"mobile_ad_unit_path"`
			AdUnitPath       string `json:"ad_unit_path"`
			CollectionAlias  string `json:"collection_alias"`
			SectionAbout     string `json:"section_about"`
			Title            string `json:"title"`
			Personalization  struct {
				Id        string `json:"id"`
				Type      string `json:"type"`
				ShowTags  bool   `json:"show_tags"`
				CanFollow bool   `json:"can_follow"`
			} `json:"personalization"`
		} `json:"section"`
		AdUnitPath   string `json:"ad_unit_path"`
		ResponseTime int64  `json:"response_time"`
	} `json:"result"`
	Id string `json:"_id"`
}

type InteractiveAnswer struct {
	PageNo      int                        `json:"pageNo"`
	PageSize    int                        `json:"pageSize"`
	TotalRecord int                        `json:"totalRecord"`
	TotalPage   int                        `json:"totalPage"`
	Results     []InteractiveAnswerResults `json:"results"`
	Count       bool                       `json:"count"`
}

type InteractiveAnswerResults struct {
	EsId             string   `json:"esId" md:"-"`
	IndexId          string   `json:"indexId" md:"-"`
	ContentType      int      `json:"contentType" md:"-"`
	Trade            []string `json:"trade"  md:"行业名称"`
	MainContent      string   `json:"mainContent" md:"投资者提问"`
	StockCode        string   `json:"stockCode" md:"股票代码"`
	Secid            string   `json:"secid" md:"-"`
	CompanyShortName string   `json:"companyShortName" md:"股票名称"`
	CompanyLogo      string   `json:"companyLogo,omitempty" md:"-"`
	BoardType        []string `json:"boardType" md:"-"`
	PubDate          string   `json:"pubDate" md:"发布时间"`
	UpdateDate       string   `json:"updateDate" md:"-"`
	Author           string   `json:"author" md:"-"`
	AuthorName       string   `json:"authorName" md:"-"`
	PubClient        string   `json:"pubClient" md:"-"`
	AttachedId       string   `json:"attachedId" md:"-"`
	AttachedContent  string   `json:"attachedContent" md:"上市公司回复"`
	AttachedAuthor   string   `json:"attachedAuthor" md:"-"`
	AttachedPubDate  string   `json:"attachedPubDate" md:"回复时间"`
	Score            float64  `json:"score" md:"-"`
	TopStatus        int      `json:"topStatus" md:"-"`
	PraiseCount      int      `json:"praiseCount" md:"-"`
	PraiseStatus     bool     `json:"praiseStatus" md:"-"`
	FavoriteStatus   bool     `json:"favoriteStatus" md:"-"`
	AttentionCompany bool     `json:"attentionCompany" md:"-"`
	IsCheck          string   `json:"isCheck" md:"-"`
	QaStatus         int      `json:"qaStatus" md:"-"`
	PackageDate      string   `json:"packageDate" md:"-"`
	RemindStatus     bool     `json:"remindStatus" md:"-"`
	InterviewLive    bool     `json:"interviewLive" md:"-"`
}

type CailianpressWeb struct {
	Total int `json:"total"`
	List  []struct {
		Title   string `json:"title" md:"资讯标题"`
		Ctime   int    `json:"ctime" md:"资讯时间"`
		Content string `json:"content" md:"资讯内容"`
		Author  string `json:"author" md:"资讯发布者"`
	} `json:"list"`
}

type BKDict struct {
	gorm.Model  `md:"-"`
	BkCode      string `json:"bkCode" md:"行业/板块代码"`
	BkName      string `json:"bkName" md:"行业/板块名称"`
	FirstLetter string `json:"firstLetter" md:"first_letter"`
	FubkCode    string `json:"fubkCode" md:"fubk_code"`
	PublishCode string `json:"publishCode" md:"publish_code"`
}

func (b BKDict) TableName() string {
	return "bk_dict"
}

type HotStrategy struct {
	ChgEffect bool               `json:"chgEffect"`
	Code      int                `json:"code"`
	Data      []*HotStrategyData `json:"data"`
	Message   string             `json:"message"`
}

type HotStrategyData struct {
	Chg       float64 `json:"chg" md:"平均涨幅(%)"`
	Code      string  `json:"code" md:"-"`
	HeatValue int     `json:"heatValue" md:"热度值"`
	Market    string  `json:"market" md:"-"`
	Question  string  `json:"question" md:"选股策略"`
	Rank      int     `json:"rank" md:"-"`
}

type NtfyNews struct {
	Id      string   `json:"id"`
	Time    int      `json:"time"`
	Expires int      `json:"expires"`
	Event   string   `json:"event"`
	Topic   string   `json:"topic"`
	Title   string   `json:"title"`
	Message string   `json:"message"`
	Tags    []string `json:"tags"`
	Icon    string   `json:"icon"`
}

type THSHotStrategy struct {
	Result struct {
		Num  int `json:"num"`
		List []struct {
			Author struct {
				Avatar   string `json:"avatar"`
				UserName string `json:"userName"`
				UserId   int    `json:"userId"`
			} `json:"author"`
			Property struct {
				Id          int         `json:"id"`
				Name        string      `json:"name"`
				Query       string      `json:"query"`
				Logic       string      `json:"logic"`
				BuyPosition interface{} `json:"buyPosition"`
				Ctime       string      `json:"ctime"`
				Tags        []string    `json:"tags"`
				WinRate     string      `json:"winRate"`
				AnnualYield string      `json:"annualYield"`
				Type        int         `json:"type"`
			} `json:"property"`
			Interaction struct {
				CommentNum  int  `json:"commentNum"`
				CollectNum  int  `json:"collectNum"`
				IsCollected bool `json:"isCollected"`
				IsSubscribe int  `json:"isSubscribe"`
				IsPublish   int  `json:"isPublish"`
				Pid         int  `json:"pid"`
			} `json:"interaction"`
		} `json:"list"`
	} `json:"result"`
}

type StockMoneyDataResp struct {
	Rc     int            `json:"rc"`
	Rt     int            `json:"rt"`
	Svr    int            `json:"svr"`
	Lt     int            `json:"lt"`
	Full   int            `json:"full"`
	Dlmkts string         `json:"dlmkts"`
	Data   StockMoneyData `json:"data"`
}

type StockMoneyData struct {
	Total int                  `json:"total"`
	Diff  []StockMoneyDataDiff `json:"diff"`
}

type StockMoneyDataDiff struct {
	//F1   int     `json:"f1" md:"-"`
	F12 string `json:"f12" md:"股票代码"`
	//F13  int     `json:"f13" md:"-"`
	F14  string  `json:"f14" md:"股票名称"`
	F2   float64 `json:"f2" md:"最新价"`
	F3   float64 `json:"f3" md:"今日涨跌幅(%)"`
	F62  float64 `json:"f62" md:"今日主力净额(元)"`
	F184 float64 `json:"f184" md:"今日主力净占比(%)"`
	F66  float64 `json:"f66" md:"今日超大单净额(元)"`
	F69  float64 `json:"f69" md:"今日超大单净占比(%)"`
	F72  float64 `json:"f72" md:"今日大单净额(元)"`
	F75  float64 `json:"f75" md:"今日大单净占比(%)"`
	F78  float64 `json:"f78" md:"今日中单净额(元)"`
	F81  float64 `json:"f81" md:"今日中单净占比(%)"`
	F84  float64 `json:"f84" md:"今日小单净额(元)"`
	F87  float64 `json:"f87" md:"今日小单净占比(%)"`
	//F124 int     `json:"f124" md:"f124"`
	F100 string `json:"f100" md:"所属板块"`
	F265 string `json:"f265" md:"板块代码"`
}

// MutualTop10DealResp 沪深港通十大成交股响应
type MutualTop10DealResp struct {
	Code    int                 `json:"code"`
	Message string              `json:"message"`
	Result  MutualTop10DealData `json:"result"`
	Success bool                `json:"success"`
	Version string              `json:"version"`
}

// MutualTop10DealData 结果集
type MutualTop10DealData struct {
	Pages int                 `json:"pages"`
	Data  []MutualTop10Record `json:"data"`
	Count int                 `json:"count"`
}

// MutualTop10Record 单条互联互通十大成交股记录
// MUTUAL_TYPE 含义：001=沪股通十大成交股, 002=港股通(沪)十大成交股, 003=深股通十大成交股, 004=港股通(深)十大成交股
// 字段名参考东方财富 datacenter RPT_MUTUAL_TOP10DEAL 报表
type MutualTop10Record struct {
	MUTUALTYPE         string      `json:"MUTUAL_TYPE" md:"通道类型"`
	SECURITYCODE       string      `json:"SECURITY_CODE" md:"股票代码"`
	DERIVESECURITYCODE string      `json:"DERIVE_SECURITY_CODE" md:"完整股票代码"`
	SECURITYNAME       string      `json:"SECURITY_NAME" md:"股票名称"`
	TRADEDATE          string      `json:"TRADE_DATE" md:"交易日期"`
	CLOSEPRICE         float64     `json:"CLOSE_PRICE" md:"收盘价"`
	CHANGERATE         float64     `json:"CHANGE_RATE" md:"涨跌幅"`
	NETBUYAMT          interface{} `json:"NET_BUY_AMT" md:"净买入额"`
	RANK               int         `json:"RANK" md:"成交金额排名"`
	BUYAMT             interface{} `json:"BUY_AMT" md:"买入额"`
	SELLAMT            interface{} `json:"SELL_AMT" md:"卖出额"`
	DEALAMT            int64       `json:"DEAL_AMT" md:"成交金额"`
	DEALAMOUNT         float64     `json:"DEAL_AMOUNT" md:"总成交金额"`
	MUTUALRATIO        float64     `json:"MUTUAL_RATIO" md:"占比成交"`
	TURNOVERRATE       float64     `json:"TURNOVERRATE" md:"换手率"`
	CHANGE             float64     `json:"CHANGE" md:"涨跌额"`
}

type StockConceptInfoResp struct {
	Version string                 `json:"version"`
	Result  StockConceptInfoResult `json:"result"`
	Success bool                   `json:"success"`
	Message string                 `json:"message"`
	Code    int                    `json:"code"`
}

type StockConceptInfoResult struct {
	Pages int                `json:"pages"`
	Data  []StockConceptInfo `json:"data"`
	Count int                `json:"count"`
}

type StockConceptInfo struct {
	//SECUCODE string `json:"SECUCODE" md:"完整股票代码"`
	//SECURITYCODE        string  `json:"SECURITY_CODE" md:"股票代码"`
	//SECURITYNAMEABBR string `json:"SECURITY_NAME_ABBR" md:"股票名称"`
	//NEWBOARDCODE        string  `json:"NEW_BOARD_CODE" md:"板块/概念代码"`
	BOARDNAME           string `json:"BOARD_NAME" md:"板块/概念名称"`
	SELECTEDBOARDREASON string `json:"SELECTED_BOARD_REASON" md:"板块/概念描述"`
	//ISPRECISE           string  `json:"IS_PRECISE" md:"-"`
	//BOARDRANK           int     `json:"BOARD_RANK" md:"-"`
	BOARDYIELD float64 `json:"BOARD_YIELD" md:"板块/概念涨跌幅(%)"`
	//DERIVEBOARDCODE     string  `json:"DERIVE_BOARD_CODE" md:"-"`
}

type StockFinancialInfoResp struct {
	Version string `json:"version"`
	Result  struct {
		Pages int                            `json:"pages"`
		Data  []StockFinancialInfoRespResult `json:"data"`
		Count int                            `json:"count"`
	} `json:"result"`
	Success bool   `json:"success"`
	Message string `json:"message"`
	Code    int    `json:"code"`
}

// StockFinancialInfoRespResult
type StockFinancialInfoRespResult struct {
	//SECUCODE         string `json:"SECUCODE" md:"股票代码"`
	//SECURITYCODE     string `json:"SECURITY_CODE" md:"-"`
	//SECURITYNAMEABBR string `json:"SECURITY_NAME_ABBR" md:"股票名称"`
	//ORGCODE                string  `json:"ORG_CODE" md:"-"`
	//ORGTYPE                string  `json:"ORG_TYPE" md:"-"`
	REPORTDATE string `json:"REPORT_DATE" md:"报告日期"`
	//REPORTTYPE             string  `json:"REPORT_TYPE" md:"报告类型"`
	//REPORTDATENAME         string  `json:"REPORT_DATE_NAME" md:"报告类型"`
	//SECURITYTYPECODE       string  `json:"SECURITY_TYPE_CODE" md:"-"`
	//NOTICEDATE             string  `json:"NOTICE_DATE" md:"提醒日期"`
	//UPDATEDATE             string  `json:"UPDATE_DATE" md:"更新日期"`
	//CURRENCY               string  `json:"CURRENCY" md:"货币单位"`
	NETPROFIT             float64 `json:"NETPROFIT" md:"净利润(元)"`
	TOTALOPERATEINCOME    float64 `json:"TOTAL_OPERATE_INCOME" md:"营业总收入(元)"`
	TOTALASSETS           float64 `json:"TOTAL_ASSETS" md:"总资产(元)"`
	TOTALLIABILITIES      float64 `json:"TOTAL_LIABILITIES" md:"总负债(元)"`
	TOTALCURRENTASSETS    float64 `json:"TOTAL_CURRENT_ASSETS" md:"总流动资产(元)"`
	TOTALNONCURRENTASSETS float64 `json:"TOTAL_NONCURRENT_ASSETS" md:"总非流动资产(元)"`
	PARENTNETPROFIT       float64 `json:"PARENT_NETPROFIT" md:"归属于母公司股东的净利润(元)"`
	SALENPR               float64 `json:"SALE_NPR" md:"销售净利率(%)"`
	TOTALASSETSTR         float64 `json:"TOTAL_ASSETS_TR" md:"总资产周转率(%)"`
	JROA                  float64 `json:"JROA" md:"总资产收益率(加权)(%)"`
	PARENTNETPROFITRATIO  float64 `json:"PARENT_NETPROFIT_RATIO" md:"母公司净利润占比(%)"`
	//EQUITYMULTIPLIER      float64 `json:"EQUITY_MULTIPLIER" md:"权益乘数(%)"`
	ROE            float64 `json:"ROE" md:"ROE(%)"`
	DEBTASSETRATIO float64 `json:"DEBT_ASSET_RATIO" md:"负债资产比率(%)"`
	TOTALINCOME    float64 `json:"TOTAL_INCOME" md:"总收入(元)"`
	TOTALCOST      float64 `json:"TOTAL_COST" md:"总成本(元)"`
	TOTALEXPENSE   float64 `json:"TOTAL_EXPENSE" md:"总费用(元)"`
	MONETARYFUNDS  float64 `json:"MONETARYFUNDS" md:"货币资金(元)"`
	TRADEFINASSET  float64 `json:"TRADE_FINASSET" md:"交易性金融资产(元)"`
	NOTERECE       float64 `json:"NOTE_RECE" md:"应收票据(元)"`
	ACCOUNTSRECE   float64 `json:"ACCOUNTS_RECE" md:"应收账款(元)"`
	FINANCERECE    float64 `json:"FINANCE_RECE" md:"应收款项融资(元)"`
	OTHERRECE      float64 `json:"OTHER_RECE" md:"其他应收款项(元)"`
	INVENTORY      float64 `json:"INVENTORY" md:"存货(元)"`
	//CREDITORINVEST        float64 `json:"CREDITOR_INVEST" md:"CREDITORINVEST"`
	LONGEQUITYINVEST   float64 `json:"LONG_EQUITY_INVEST" md:"长期股权投资(元)"`
	INVESTREALESTATE   float64 `json:"INVEST_REALESTATE" md:"投资性房地产(元)"`
	FIXEDASSET         float64 `json:"FIXED_ASSET" md:"固定资产(元)"`
	CIP                float64 `json:"CIP" md:"在建工程(元)"`
	USERIGHTASSET      float64 `json:"USERIGHT_ASSET" md:"使用权资产(元)"`
	INTANGIBLEASSET    float64 `json:"INTANGIBLE_ASSET" md:"无形资产(元)"`
	DEVELOPEXPENSE     float64 `json:"DEVELOP_EXPENSE" md:"开发支出(元)"`
	GOODWILL           float64 `json:"GOODWILL" md:"商誉(元)"`
	LONGPREPAIDEXPENSE float64 `json:"LONG_PREPAID_EXPENSE" md:"长期待摊费用(元)"`
	DEFERTAXASSET      float64 `json:"DEFER_TAX_ASSET" md:"递延所得税资产(元)"`
	INVESTINCOME       float64 `json:"INVEST_INCOME" md:"投资收益(元)"`
	//EXCHANGEINCOME         float64 `json:"EXCHANGE_INCOME" md:"EXCHANGEINCOME"`
	FAIRVALUECHANGEINCOME float64 `json:"FAIRVALUE_CHANGE_INCOME" md:"公允价值变动收益(元)"`
	ASSETDISPOSALINCOME   float64 `json:"ASSET_DISPOSAL_INCOME" md:"资产处置收益(元)"`
	OPERATECOST           float64 `json:"OPERATE_COST" md:"经营成本(元)"`
	//SURRENDERVALUE         float64 `json:"SURRENDER_VALUE" md:"SURRENDERVALUE"`
	//NETCOMPENSATEEXPENSE   float64 `json:"NET_COMPENSATE_EXPENSE" md:"NETCOMPENSATEEXPENSE"`
	//NETCONTRACTRESERVE     float64 `json:"NET_CONTRACT_RESERVE" md:"NETCONTRACTRESERVE"`
	//POLICYBONUSEXPENSE     float64 `json:"POLICY_BONUS_EXPENSE" md:"POLICYBONUSEXPENSE"`
	OPERATETAXADD          float64 `json:"OPERATE_TAX_ADD" md:"营业税金及附加(元)"`
	INCOMETAX              float64 `json:"INCOME_TAX" md:"所得税(元)"`
	ASSETIMPAIRMENTINCOME  float64 `json:"ASSET_IMPAIRMENT_INCOME" md:"资产减值损失(新)"`
	CREDITIMPAIRMENTINCOME float64 `json:"CREDIT_IMPAIRMENT_INCOME" md:"信用减值损失(新)"`
	NONBUSINESSEXPENSE     float64 `json:"NONBUSINESS_EXPENSE" md:"营业外支出(元)"`
	FINANCEEXPENSE         float64 `json:"FINANCE_EXPENSE" md:"财务费用(元)"`
	SALEEXPENSE            float64 `json:"SALE_EXPENSE" md:"销售费用(元)"`
	MANAGEEXPENSE          float64 `json:"MANAGE_EXPENSE" md:"管理费用(元)"`
	RESEARCHEXPENSE        float64 `json:"RESEARCH_EXPENSE" md:"研发费用(元)"`
	//INTERESTNI             float64 `json:"INTEREST_NI" md:"INTERESTNI"`
	//FEECOMMISSIONNI        float64 `json:"FEE_COMMISSION_NI" md:"FEECOMMISSIONNI"`
	//EARNEDPREMIUM          float64 `json:"EARNED_PREMIUM" md:"EARNEDPREMIUM"`
	//BUSINESSMANAGEEXPENSE  float64 `json:"BUSINESS_MANAGE_EXPENSE" md:"BUSINESSMANAGEEXPENSE"`
	//OTHERCREDITORINVEST    float64 `json:"OTHER_CREDITOR_INVEST" md:"OTHERCREDITORINVEST"`
	//OTHEREQUITYINVEST     float64 `json:"OTHER_EQUITY_INVEST" md:"其他权益工具投资(元)"`
	//LONGRECE              float64 `json:"LONG_RECE" md:"长期应收款(元)"`
	//AVAILABLESALEFINASSET float64 `json:"AVAILABLE_SALE_FINASSET" md:"可售金融资产(元)"`
	//HOLDMATURITYINVEST     float64 `json:"HOLD_MATURITY_INVEST" md:"HOLDMATURITYINVEST"`
	//FEECOMMISSIONEXPENSE   float64 `json:"FEE_COMMISSION_EXPENSE" md:"FEECOMMISSIONEXPENSE"`
}

type StockHolderNumResp struct {
	Version string `json:"version"`
	Result  struct {
		Pages int                        `json:"pages"`
		Data  []StockHolderNumRespResult `json:"data"`
		Count int                        `json:"count"`
	} `json:"result"`
	Success bool   `json:"success"`
	Message string `json:"message"`
	Code    int    `json:"code"`
}
type StockHolderNumRespResult struct {
	//SECUCODE           string  `json:"SECUCODE" md:"股票代码"`
	SECURITYCODE       string  `json:"SECURITY_CODE" md:"-"`
	ENDDATE            string  `json:"END_DATE" md:"报告结束日期"`
	HOLDERTOTALNUM     int     `json:"HOLDER_TOTAL_NUM" md:"股东人数(户)"`
	TOTALNUMRATIO      float64 `json:"TOTAL_NUM_RATIO" md:"较上期变化(%)"`
	AVGFREESHARES      int     `json:"AVG_FREE_SHARES" md:"人均流通股(股)"`
	AVGFREESHARESRATIO float64 `json:"AVG_FREESHARES_RATIO" md:"较上期变化(%)"`
	HOLDFOCUS          string  `json:"HOLD_FOCUS" md:"筹码集中度"`
	PRICE              float64 `json:"PRICE" md:"股价(元)"`
	AVGHOLDAMT         float64 `json:"AVG_HOLD_AMT" md:"人均持股金额(元)"`
	HOLDRATIOTOTAL     float64 `json:"HOLD_RATIO_TOTAL" md:"十大股东持股合计(%)"`
	FREEHOLDRATIOTOTAL float64 `json:"FREEHOLD_RATIO_TOTAL" md:"十大流通股东持股合计(%) "`
}

type StockHistoryMoneyDataResp struct {
	Rc     int    `json:"rc"`
	Rt     int    `json:"rt"`
	Svr    int    `json:"svr"`
	Lt     int    `json:"lt"`
	Full   int    `json:"full"`
	Dlmkts string `json:"dlmkts"`
	Data   struct {
		Code   string   `json:"code"`
		Market int      `json:"market"`
		Name   string   `json:"name"`
		Klines []string `json:"klines"`
	} `json:"data"`
}

type StockMoneyDataHis struct {
	Date string `json:"date" md:"日期"`
	F2   string `json:"f2" md:"最新价"`
	F3   string `json:"f3" md:"涨跌幅(%)"`
	F62  string `json:"f62" md:"主力净额(元)"`
	F184 string `json:"f184" md:"主力净占比(%)"`
	F66  string `json:"f66" md:"超大单净额(元)"`
	F69  string `json:"f69" md:"超大单净占比(%)"`
	F72  string `json:"f72" md:"大单净额(元)"`
	F75  string `json:"f75" md:"大单净占比(%)"`
	F78  string `json:"f78" md:"中单净额(元)"`
	F81  string `json:"f81" md:"中单净占比(%)"`
	F84  string `json:"f84" md:"小单净额(元)"`
	F87  string `json:"f87" md:"小单净占比(%)"`
}

type IndustryValuationResp struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Result  struct {
		Count int                     `json:"count"`
		Data  []IndustryValuationData `json:"data"`
		Pages int                     `json:"pages"`
	} `json:"result"`
	Success bool   `json:"success"`
	Version string `json:"version"`
}

type IndustryValuationData struct {
	BOARDCODE            string  `json:"BOARD_CODE" md:"行业/板块代码"`
	BOARDNAME            string  `json:"BOARD_NAME" md:"行业/板块名称"`
	INDUSTRYTYPE         string  `json:"INDUSTRY_TYPE" md:"估值类型"`
	MARKETCAPVAG         float64 `json:"MARKET_CAP_VAG" md:"总市值(元)"`
	NOMARKETCAPAVAG      float64 `json:"NOMARKETCAP_A_VAG" md:"流通市值(元)"`
	NOTLIMITEDMARKETCAPA float64 `json:"NOTLIMITED_MARKETCAP_A" md:"-"`
	PBMRQ                float64 `json:"PB_MRQ" md:"市净率"`
	PCFOCFTTM            float64 `json:"PCF_OCF_TTM" md:"市现率"`
	PEGCAR               float64 `json:"PEG_CAR" md:"PEG值"`
	PELAR                float64 `json:"PE_LAR" md:"PE(静)"`
	PETTM                float64 `json:"PE_TTM" md:"PE(TTM)"`
	TOTALMARKETCAP       float64 `json:"TOTAL_MARKET_CAP" md:"-"`
	TOTALSHARES          float64 `json:"TOTAL_SHARES" md:"-"`
	TOTALSHARESVAG       float64 `json:"TOTAL_SHARES_VAG" md:"总股本(股)"`
	TRADEDATE            string  `json:"TRADE_DATE" md:"日期"`
}

type AllStocksResp struct {
	Version interface{} `json:"version"`
	Result  struct {
		Nextpage    bool          `json:"nextpage"`
		Currentpage int           `json:"currentpage"`
		Data        []StockInfo   `json:"data"`
		Config      []interface{} `json:"config"`
		Count       int           `json:"count"`
	} `json:"result"`
	Success bool   `json:"success"`
	Message string `json:"message"`
	Code    int    `json:"code"`
	Url     string `json:"url"`
	// 下面是本次 HTTP 响应的传输信息，由取数方填，不来自响应体。
	// 条数骤降被拒绝时要靠它判断「是源站返回残缺还是取数出错」，所以不进 JSON。
	BodyBytes  int `json:"-"`
	HTTPStatus int `json:"-"`
}

type StockInfo struct {
	SECUCODE         string `json:"SECUCODE" md:"股票代码" gorm:"index;secucode"`
	SECURITYCODE     string `json:"SECURITY_CODE" md:"股票代码(精简)" gorm:"index;securitycode"`
	SECURITYNAMEABBR string `json:"SECURITY_NAME_ABBR" md:"股票名称" gorm:"index;securitynameabbr"`
	NEWPRICE         any    `json:"NEW_PRICE" md:"最新价" gorm:"newprice"`
	CHANGERATE       any    `json:"CHANGE_RATE" md:"涨跌幅(%)" gorm:"changerate"`
	VOLUMERATIO      any    `json:"VOLUME_RATIO" md:"量比" gorm:"volumeratio"`
	HIGHPRICE        any    `json:"HIGH_PRICE" md:"最高价" gorm:"highprice"`
	LOWPRICE         any    `json:"LOW_PRICE" md:"最低价" gorm:"lowprice"`
	PRECLOSEPRICE    any    `json:"PRE_CLOSE_PRICE" md:"前一交易日收盘价" gorm:"precloseprice"`
	VOLUME           any    `json:"VOLUME" md:"成交量" gorm:"volume"`
	DEALAMOUNT       any    `json:"DEAL_AMOUNT" md:"成交额（元）" gorm:"dealamount"`
	TURNOVERRATE     any    `json:"TURNOVERRATE" md:"换手率(%)" gorm:"turnoverrate"`
	MARKET           string `json:"MARKET" md:"交易所" gorm:"index;market"`
	CONCEPT          any    `json:"CONCEPT" md:"所属概念" gorm:"index;concept"`
	INDUSTRY         string `json:"INDUSTRY" md:"所属行业" gorm:"index;industry"`
	MAXTRADEDATE     string `json:"MAX_TRADE_DATE" md:"数据日期" gorm:"index;maxtradedate"`
}

func (receiver StockInfo) ToAllStockInfo() AllStockInfo {
	return AllStockInfo{
		SECUCODE:         receiver.SECUCODE,
		SECURITYCODE:     receiver.SECURITYCODE,
		SECURITYNAMEABBR: receiver.SECURITYNAMEABBR,
		NEWPRICE:         convertor.ToString(receiver.NEWPRICE),
		CHANGERATE:       convertor.ToString(receiver.CHANGERATE),
		VOLUMERATIO:      convertor.ToString(receiver.VOLUMERATIO),
		HIGHPRICE:        convertor.ToString(receiver.HIGHPRICE),
		LOWPRICE:         convertor.ToString(receiver.LOWPRICE),
		PRECLOSEPRICE:    convertor.ToString(receiver.PRECLOSEPRICE),
		VOLUME:           convertor.ToString(receiver.VOLUME),
		DEALAMOUNT:       convertor.ToString(receiver.DEALAMOUNT),
		TURNOVERRATE:     convertor.ToString(receiver.TURNOVERRATE),
		MARKET:           receiver.MARKET,
		CONCEPT:          convertor.ToString(receiver.CONCEPT),
		INDUSTRY:         receiver.INDUSTRY,
		MAXTRADEDATE:     receiver.MAXTRADEDATE,
	}

}

type AllStockInfo = securitycatalog.AllStockInfo

type TechnicalIndicators struct {
	MACDGOLDENFORK     bool `json:"MACD_GOLDEN_FORK" operator:"="`
	KDJGOLDENFORK      bool `json:"KDJ_GOLDEN_FORK" operator:"="`
	BREAKTHROUGH       bool `json:"BREAK_THROUGH" operator:"="`
	LOWFUNDSINFLOW     bool `json:"LOW_FUNDS_INFLOW" operator:"="`
	HIGHFUNDSOUTFLOW   bool `json:"HIGH_FUNDS_OUTFLOW" operator:"="`
	BREAKUPMA5DAYS     bool `json:"BREAKUP_MA_5DAYS" operator:"="`
	LONGAVGARRAY       bool `json:"LONG_AVG_ARRAY" operator:"="`
	SHORTAVGARRAY      bool `json:"SHORT_AVG_ARRAY" operator:"="`
	UPPERLARGEVOLUME   bool `json:"UPPER_LARGE_VOLUME" operator:"="`
	DOWNNARROWVOLUME   bool `json:"DOWN_NARROW_VOLUME" operator:"="`
	ONEDAYANGLINE      bool `json:"ONE_DAYANG_LINE" operator:"="`
	TWODAYANGLINES     bool `json:"TWO_DAYANG_LINES" operator:"="`
	RISESUN            bool `json:"RISE_SUN" operator:"="`
	POWERFULGUN        bool `json:"POWER_FULGUN" operator:"="`
	RESTOREJUSTICE     bool `json:"RESTORE_JUSTICE" operator:"="`
	DOWN7DAYS          bool `json:"DOWN_7DAYS" operator:"="`
	UPPER8DAYS         bool `json:"UPPER_8DAYS" operator:"="`
	UPPER9DAYS         bool `json:"UPPER_9DAYS" operator:"="`
	UPPER4DAYS         bool `json:"UPPER_4DAYS" operator:"="`
	HEAVENRULE         bool `json:"HEAVEN_RULE" operator:"="`
	UPSIDEVOLUME       bool `json:"UPSIDE_VOLUME" operator:"="`
	BEARISHENGULFING   bool `json:"BEARISH_ENGULFING" operator:"="`
	REVERSINGHAMMER    bool `json:"REVERSING_HAMMER" operator:"="`
	SHOOTINGSTAR       bool `json:"SHOOTING_STAR" operator:"="`
	EVENINGSTAR        bool `json:"EVENING_STAR" operator:"="`
	FIRSTDAWN          bool `json:"FIRST_DAWN" operator:"="`
	PREGNANT           bool `json:"PREGNANT" operator:"="`
	BLACKCLOUDTOPS     bool `json:"BLACK_CLOUD_TOPS" operator:"="`
	MORNINGSTAR        bool `json:"MORNING_STAR" operator:"="`
	NARROWFINISH       bool `json:"NARROW_FINISH" operator:"="`
	UPP_DAYS           int  `json:"UPP_DAYS" operator:">="`
	CONCERN_RANK_7DAYS int  `json:"CONCERN_RANK_7DAYS" operator:"<="`
	UPNDAY             int  `json:"UPNDAY" operator:">="`
	DOWNNDAY           int  `json:"DOWNNDAY" operator:">="`
}

type SecuritiesCompanyOpinionResp struct {
	Hits        int                             `json:"hits"`
	Size        int                             `json:"size"`
	Data        []*SecuritiesCompanyOpinionData `json:"data"`
	TotalPage   int                             `json:"TotalPage"`
	AuthorName  string                          `json:"authorName"`
	PageNo      int                             `json:"pageNo"`
	OrgSName    string                          `json:"orgSName"`
	CurrentYear int                             `json:"currentYear"`
}

type SecuritiesCompanyOpinionData struct {
	Id           int64       `json:"id"`
	Title        string      `json:"title"`
	Author       interface{} `json:"author"`
	OrgName      string      `json:"orgName"`
	OrgCode      string      `json:"orgCode"`
	OrgSName     string      `json:"orgSName"`
	PublishDate  string      `json:"publishDate"`
	EncodeUrl    string      `json:"encodeUrl"`
	Researcher   string      `json:"researcher"`
	Market       string      `json:"market"`
	IndustryCode string      `json:"industryCode"`
	IndustryName string      `json:"industryName"`
	AuthorID     interface{} `json:"authorID"`
	Count        int         `json:"count"`
	OrgType      string      `json:"orgType"`
	OpinionData  string      `json:"opinionData"`
}

type CronTask struct {
	ID            uint       `json:"id" gorm:"primarykey"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
	Name          string     `json:"name" gorm:"size:255;not null"`
	CronExpr      string     `json:"cronExpr" gorm:"size:100;not null"`
	TaskType      string     `json:"taskType" gorm:"size:50;not null"` // 取值见 backend/agent 的 cronTaskTypeSpecs（CronTaskTypes），不在模型层另列
	Target        string     `json:"target" gorm:"size:255"`           // 股票代码或其他目标
	Params        string     `json:"params" gorm:"type:text"`          // JSON 格式的任务参数
	Enable        bool       `json:"enable" gorm:"default:true"`
	LastRunAt     *time.Time `json:"lastRunAt"`
	NextRunAt     *time.Time `json:"nextRunAt"`
	RunCount      int64      `json:"runCount" gorm:"default:0"`
	Status        string     `json:"status" gorm:"size:20;default:active"` // active, paused, error
	Description   string     `json:"description" gorm:"size:500"`
	LastRunResult string     `json:"lastRunResult" gorm:"size:500"`
}

func (CronTask) TableName() string {
	return "cron_tasks"
}

type CronTaskQuery struct {
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
	Name     string `json:"name"`
	TaskType string `json:"taskType"`
	Status   string `json:"status"`
	Enable   *bool  `json:"enable"`
}

type CronTaskPageResp struct {
	Total int        `json:"total"`
	Data  []CronTask `json:"data"`
}

type CronTaskPageData struct {
	List       []CronTask `json:"list"`
	TotalCount int        `json:"totalCount"`
	Page       int        `json:"page"`
	PageSize   int        `json:"pageSize"`
}

// AiAssistantSession 悬浮 AI 助手会话表，保存最近一次对话
type AiAssistantSession struct {
	ID        uint      `json:"id" gorm:"primarykey"`
	SessionId string    `json:"sessionId" gorm:"index;size:64"` // 会话ID，时间戳格式
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	Title     string    `json:"title" gorm:"size:128"`     // 用户自定义标题；为空时前端/列表接口回退为正文派生标题
	Pinned    bool      `json:"pinned"`                    // 置顶标记：置顶会话在列表中排在最前
	Messages  string    `json:"messages" gorm:"type:text"` // JSON 数组，每项 { role, content, reasoning, time, modelName }
}

func (AiAssistantSession) TableName() string {
	return "ai_assistant_sessions"
}

// AiAssistantMessage 单条消息，供前后端 JSON 序列化
type AiAssistantMessage struct {
	Role         string          `json:"role"`
	Content      string          `json:"content"`
	Reasoning    string          `json:"reasoning"`
	Images       []string        `json:"images,omitempty"`    // 用户消息携带的图片（base64 data URL 或 http(s) 图片链接），仅视觉模型使用
	Time         string          `json:"time"`                // 消息时间，格式如 "2006-01-02 15:04:05"
	ModelName    string          `json:"modelName,omitempty"` // 助手回复所用模型展示名（如配置名称 + 模型名）
	ToolCalls    json.RawMessage `json:"toolCalls,omitempty"`
	ToolResults  json.RawMessage `json:"toolResults,omitempty"`
	Timeline     json.RawMessage `json:"timeline,omitempty"`     // 前端按时间序存储的正文/工具块
	Steps        []string        `json:"steps,omitempty"`        // 执行步骤（Agent 模式下逐步生成的步骤文本）
	JsonMarkdown string          `json:"jsonMarkdown,omitempty"` // 从 AI 输出中提取的 JSON 分析报告 Markdown
}

// AiAssistantSessionResp 会话查询响应
type AiAssistantSessionResp struct {
	Messages  []AiAssistantMessage `json:"messages"`
	SessionId string               `json:"sessionId"`
}

// AiAssistantSessionMeta 会话元信息（不含完整消息），供前端会话列表展示。
type AiAssistantSessionMeta struct {
	SessionId string `json:"sessionId"`
	Title     string `json:"title"`
	UpdatedAt string `json:"updatedAt"`
	Pinned    bool   `json:"pinned"`
}

type StockRZRQInfoResp struct {
	Version string `json:"version"`
	Result  struct {
		Pages int             `json:"pages"`
		Data  []StockRZRQInfo `json:"data"`
		Count int             `json:"count"`
	} `json:"result"`
	Success bool   `json:"success"`
	Message string `json:"message"`
	Code    int    `json:"code"`
}

type StockRZRQInfo struct {
	//MARKETNAME string `json:"MARKET_NAME" md:"交易所"`
	//MARKETCODE string `json:"MARKET_CODE" md:"交易所代码"`
	TRADEDATE string `json:"TRADE_DATE" md:"交易日期"`
	//SECURITYCODE     string  `json:"SECURITY_CODE" md:"股票代码"`
	//SECUCODE         string  `json:"SECUCODE" md:"股票代码"`
	//SECURITYNAMEABBR string  `json:"SECURITY_NAME_ABBR" md:"股票名称"`
	FINBALANCE     int64   `json:"FIN_BALANCE" md:"融资余额(元)"`
	FINBUYAMT      float64 `json:"FIN_BUY_AMT" md:"融资买入额(元)"`
	FINREPAYAMT    float64 `json:"FIN_REPAY_AMT" md:"融资还款额(元)"`
	LOANBALANCE    float64 `json:"LOAN_BALANCE" md:"融券余额(元)"`
	LOANSELLVOL    int     `json:"LOAN_SELL_VOL" md:"融券卖出量(股)"`
	LOANREPAYVOL   int     `json:"LOAN_REPAY_VOL" md:"融券还款量(股)"`
	MARGINBALANCE  float64 `json:"MARGIN_BALANCE" md:"两融余额(元)"`
	LOANBALANCEVOL int     `json:"LOAN_BALANCE_VOL" md:"融券余量(股)"`
	FINNETBUYAMT   float64 `json:"FIN_NETBUY_AMT" md:"融资净买入额(元)"`
}

// GlobalStockIndex 全球股市指数缓存表
type GlobalStockIndex struct {
	gorm.Model
	Code       string `json:"code" gorm:"index"`   // 指数代码，如 DJI, IXIC, 000001
	Name       string `json:"name" md:"指数名称"`      // 指数名称，如 道琼斯, 上证指数
	Location   string `json:"location" md:"地区"`    // 地区，如 纽约, 上海
	Qtcode     string `json:"qtcode" gorm:"index"` // 行情代码，如 s_usDJI, sh000001
	State      string `json:"state" md:"状态"`       // 状态：open(开盘), close(收盘), break(休市)
	Zdf        string `json:"zdf" md:"涨跌幅(%)"`     // 涨跌幅百分比
	Zxj        string `json:"zxj" md:"最新点位"`       // 最新点位/价格
	Img        string `json:"img" md:"图标URL"`      // 图标URL
	Region     string `json:"region" gorm:"index"` // 区域：america(美洲), asia(亚洲), europe(欧洲), common(重点关注), other(其他)
	RegionName string `json:"regionName" md:"区域名称"`
}

func (GlobalStockIndex) TableName() string {
	return "global_stock_index"
}

// ConceptFundFlowPoint 概念资金流向数据点（前端折线图用）
type ConceptFundFlowPoint struct {
	SnapTime  string `json:"snapTime"`
	NetInflow int64  `json:"netInflow"`
}

// FuturesPositionDaily 股指期货（IF/IH/IC/IM）单个合约单个交易日的前 20 会员持仓与基差，永久保留。
// 来源为东财 RPT_FUTU_NET_POSITION（按合约）。源缺的字段存 NULL，不拿 0 顶。
// FirstSeenAt 是本机第一次取到这一行的时刻，即这条数据「可知」的上界；数据本身在 T 日盘后发布。
// MainObserved 为真表示：取数当时东财把该合约标为主力，且这一行是那次返回里最新的交易日。
// 回补得到的旧日行不声称当日就是主力。
type FuturesPositionDaily struct {
	ID            uint      `json:"id" gorm:"primarykey"`
	Variety       string    `json:"variety" gorm:"size:4;index"` // IF / IH / IC / IM
	Contract      string    `json:"contract" gorm:"size:10;uniqueIndex:idx_futures_position_daily_key,priority:1"`
	TradeDate     string    `json:"tradeDate" gorm:"size:10;uniqueIndex:idx_futures_position_daily_key,priority:2;index"` // YYYY-MM-DD
	Source        string    `json:"source" gorm:"size:16"`
	SettlePrice   *float64  `json:"settlePrice"`
	LongPosition  *int64    `json:"longPosition"` // 前 20 会员多单合计（手）
	LongChange    *int64    `json:"longChange"`
	ShortPosition *int64    `json:"shortPosition"` // 前 20 会员空单合计（手）
	ShortChange   *int64    `json:"shortChange"`
	NetPosition   *int64    `json:"netPosition"` // 多单 − 空单（手）
	IndexClose    *float64  `json:"indexClose"`  // 对应现货指数收盘
	IndexChange   *float64  `json:"indexChange"`
	Basis         *float64  `json:"basis"` // 基差，按东财 BASIS 字段原样保存
	MainObserved  bool      `json:"mainObserved"`
	FirstSeenAt   time.Time `json:"firstSeenAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (FuturesPositionDaily) TableName() string {
	return "futures_position_daily"
}

// DailyOperationPlan 每日操作计划
type DailyOperationPlan struct {
	ID              uint      `json:"id" gorm:"primarykey"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
	PlanDate        string    `json:"planDate" gorm:"size:10;index"`         // 计划开始日期 YYYY-MM-DD
	PlanEndDate     string    `json:"planEndDate" gorm:"size:10;index"`      // 计划结束日期 YYYY-MM-DD，空表示仅当天
	StockCode       string    `json:"stockCode" gorm:"size:20;index"`        // 股票代码
	StockName       string    `json:"stockName" gorm:"size:50"`              // 股票名称
	OverallJudgment string    `json:"overallJudgment" gorm:"type:text"`      // 总体判断
	Scenarios       string    `json:"scenarios" gorm:"type:text"`            // 情景方案 JSON 数组
	Discipline      string    `json:"discipline" gorm:"type:text"`           // 操作纪律 JSON 数组
	Summary         string    `json:"summary" gorm:"type:text"`              // 一句话总结
	RiskWarning     string    `json:"riskWarning" gorm:"type:text"`          // 风险提示
	Status          string    `json:"status" gorm:"size:20;default:pending"` // pending/executing/completed/expired
	Remarks         string    `json:"remarks" gorm:"type:text"`              // 备注
	EnableAlert     bool      `json:"enableAlert" gorm:"default:false"`      // 是否开启盘中预警监控
	NotifyChannels  string    `json:"notifyChannels" gorm:"size:100"`        // 通知渠道 JSON，如 ["app","feishu","dingding"]，空表示全部
}

func (DailyOperationPlan) TableName() string {
	return "daily_operation_plan"
}

// OperationScenario 操作情景
type OperationScenario struct {
	Title         string `json:"title"`         // 情景标题，如 "情景一：低开/平开在 460-475 区间（最理想）"
	Condition     string `json:"condition"`     // 触发条件描述
	ActionType    string `json:"actionType"`    // 动作类型: buy/wait/observe/stop_loss
	Action        string `json:"action"`        // 动作描述，如 "分批买入"
	Position      string `json:"position"`      // 仓位，如 "总仓位1/3"
	BuyPriceRange string `json:"buyPriceRange"` // 买入区间，如 "460-470元"
	StopLossPrice string `json:"stopLossPrice"` // 止损价，如 "400元"
	Target1       string `json:"target1"`       // 第一目标，如 "500-505元（减仓1/2）"
	Target2       string `json:"target2"`       // 第二目标，如 "550-560元（全部止盈）"
	Strategy      string `json:"strategy"`      // 策略说明/备注
	IsBest        bool   `json:"isBest"`        // 是否最理想情景
	// 量化字段（盘中预警监控用，0 表示不监控）
	TriggerPriceMin  float64 `json:"triggerPriceMin"`  // 情景触发价下限，实时价进入 [Min,Max] 区间时触发情景提醒
	TriggerPriceMax  float64 `json:"triggerPriceMax"`  // 情景触发价上限
	StopLossPriceNum float64 `json:"stopLossPriceNum"` // 止损价（数值），实时价 <= 此值触发止损预警
	Target1Min       float64 `json:"target1Min"`       // 第一目标价下限，实时价 >= 此值触发目标1达成
	Target1Max       float64 `json:"target1Max"`       // 第一目标价上限
	Target2Min       float64 `json:"target2Min"`       // 第二目标价下限，实时价 >= 此值触发目标2达成
	Target2Max       float64 `json:"target2Max"`       // 第二目标价上限
}

// OperationDiscipline 操作纪律
type OperationDiscipline struct {
	Principle string `json:"principle"` // 原则，如 "仓位控制"
	Detail    string `json:"detail"`    // 说明，如 "首次建仓不超过总计划资金的1/3"
}

type DailyOperationPlanQuery struct {
	Page      int    `form:"page" json:"page"`           // 页码
	PageSize  int    `form:"pageSize" json:"pageSize"`   // 每页大小
	StockCode string `form:"stockCode" json:"stockCode"` // 股票代码筛选
	StockName string `form:"stockName" json:"stockName"` // 股票名称筛选
	PlanDate  string `form:"planDate" json:"planDate"`   // 计划日期筛选
	Status    string `form:"status" json:"status"`       // 状态筛选
}

type DailyOperationPlanPageData struct {
	List       []DailyOperationPlan `json:"list"`
	Total      int64                `json:"total"`
	Page       int                  `json:"page"`
	PageSize   int                  `json:"pageSize"`
	TotalPages int                  `json:"totalPages"`
}

// DailyReview 每日复盘报告（AI 收盘后生成）
type DailyReview struct {
	ID           uint       `json:"id" gorm:"primarykey"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	ReviewDate   string     `json:"reviewDate" gorm:"size:10;uniqueIndex"` // 报告日期 YYYY-MM-DD，一天一条现行记录（重新生成升版本，旧正文归档到 report_versions）
	Status       string     `json:"status" gorm:"size:20;default:pending"` // pending/generating/success/failed
	Summary      string     `json:"summary" gorm:"size:500"`               // 摘要（列表展示用）
	Content      string     `json:"content" gorm:"type:text"`              // 复盘报告 Markdown 正文（现行版本）
	AiConfigId   int        `json:"aiConfigId"`                            // 生成所用 AI 配置
	SysPromptId  int        `json:"sysPromptId"`                           // 系统提示词 ID（0=内置默认）
	TriggerType  string     `json:"triggerType" gorm:"size:20"`            // cron/manual
	ErrorMessage string     `json:"errorMessage" gorm:"size:1000"`
	GeneratedAt  *time.Time `json:"generatedAt"`
	DurationMs   int64      `json:"durationMs"` // 生成耗时（毫秒）
	// Version 现行正文的版本号：每次成功生成 +1，首版为 1；失败重试不加版本（R-WB-269）。
	// 迁移前写入的老记录为 0，再次成功时按第 1 版归档旧正文、现行升到第 2 版。
	Version int `json:"version"`
	// InputAsOf 生成这条判断所用素材的最后时点，C01 合法形态（YYYY-MM-DD 或 YYYY-MM-DD HH:MM:SS）；
	// 认不出为 null，原因写 InputAsOfNote。
	InputAsOf *string `json:"inputAsOf" gorm:"size:19"`
	// InputAsOfNote InputAsOf 为 null 时的原因；认得出时为空。
	InputAsOfNote string `json:"inputAsOfNote" gorm:"size:200"`
	// InputDigest 冻结输入的 SHA-256 前 12 位。
	InputDigest       string `json:"inputDigest" gorm:"size:12"`
	InputContext      string `json:"inputContext" gorm:"type:text"`
	DraftInputContext string `json:"draftInputContext" gorm:"type:text"`
	// Draft 生成过程中按节流写入的半成品（原始正文，含报告起点之前的过程叙述）。
	// 中断/失败后保留，页面上那半篇从这里读；成功时清空（content 才是最终报告）。
	Draft string `json:"draft" gorm:"type:text"`
	// LastProgressAt 最后一次有内容的时刻，判「生成中断」看它，不看开始时间。
	LastProgressAt *time.Time `json:"lastProgressAt"`
	// DraftChars 草稿字数（不落库）；列表与按日取都算好，前端据此判断「有没有草稿」。
	DraftChars int `json:"draftChars" gorm:"-"`
}

func (DailyReview) TableName() string {
	return "daily_reviews"
}

type ReportVersion struct {
	ID            uint   `gorm:"primarykey"`
	Kind          string `gorm:"uniqueIndex:report_version_key"`
	ReportDate    string `gorm:"uniqueIndex:report_version_key"`
	Version       int    `gorm:"uniqueIndex:report_version_key"`
	Content       string
	Summary       string
	InputAsOf     *string
	InputAsOfNote string
	InputDigest   string
	InputContext  string
	AiConfigId    int
	GeneratedAt   *time.Time
}

type DailyReviewPageData struct {
	List       []DailyReview `json:"list"`
	Total      int64         `json:"total"`
	Page       int           `json:"page"`
	PageSize   int           `json:"pageSize"`
	TotalPages int           `json:"totalPages"`
}

// MorningStrategy 盘前策略（AI 盘前生成）
type MorningStrategy struct {
	ID           uint       `json:"id" gorm:"primarykey"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	StrategyDate string     `json:"strategyDate" gorm:"size:10;uniqueIndex"` // 策略日期 YYYY-MM-DD，一天一条现行记录（重新生成升版本，旧正文归档到 report_versions）
	Status       string     `json:"status" gorm:"size:20;default:pending"`   // pending/generating/success/failed
	Summary      string     `json:"summary" gorm:"size:500"`                 // 摘要（列表展示用）
	Content      string     `json:"content" gorm:"type:text"`                // 策略 Markdown 正文（现行版本）
	AiConfigId   int        `json:"aiConfigId"`                              // 生成所用 AI 配置
	SysPromptId  int        `json:"sysPromptId"`                             // 系统提示词 ID（0=内置默认）
	TriggerType  string     `json:"triggerType" gorm:"size:20"`              // cron/manual
	ErrorMessage string     `json:"errorMessage" gorm:"size:1000"`
	GeneratedAt  *time.Time `json:"generatedAt"`
	DurationMs   int64      `json:"durationMs"` // 生成耗时（毫秒）
	// Version 现行正文的版本号：每次成功生成 +1，首版为 1；失败重试不加版本（R-WB-269）。
	// 迁移前写入的老记录为 0，再次成功时按第 1 版归档旧正文、现行升到第 2 版。
	Version int `json:"version"`
	// InputAsOf 生成这条判断所用素材的最后时点，C01 合法形态（YYYY-MM-DD 或 YYYY-MM-DD HH:MM:SS）；
	// 认不出为 null，原因写 InputAsOfNote。
	InputAsOf *string `json:"inputAsOf" gorm:"size:19"`
	// InputAsOfNote InputAsOf 为 null 时的原因；认得出时为空。
	InputAsOfNote string `json:"inputAsOfNote" gorm:"size:200"`
	// InputDigest 冻结输入的 SHA-256 前 12 位。
	InputDigest       string `json:"inputDigest" gorm:"size:12"`
	InputContext      string `json:"inputContext" gorm:"type:text"`
	DraftInputContext string `json:"draftInputContext" gorm:"type:text"`
	// Draft 生成过程中按节流写入的半成品（原始正文，含报告起点之前的过程叙述）。
	// 中断/失败后保留，页面上那半篇从这里读；成功时清空（content 才是最终策略）。
	Draft string `json:"draft" gorm:"type:text"`
	// LastProgressAt 最后一次有内容的时刻，判「生成中断」看它，不看开始时间。
	LastProgressAt *time.Time `json:"lastProgressAt"`
	// DraftChars 草稿字数（不落库）；列表与按日取都算好，前端据此判断「有没有草稿」。
	DraftChars int `json:"draftChars" gorm:"-"`
}

func (MorningStrategy) TableName() string {
	return "morning_strategies"
}

type MorningStrategyPageData struct {
	List       []MorningStrategy `json:"list"`
	Total      int64             `json:"total"`
	Page       int               `json:"page"`
	PageSize   int               `json:"pageSize"`
	TotalPages int               `json:"totalPages"`
}

type ConceptDetailInfo struct {
	ConceptCode string         `json:"conceptCode"` // 概念代码（URL 中的 code，如 309269）
	PlateCode   string         `json:"plateCode"`   // 板块代码（用于 K 线接口，如 886112）
	Name        string         `json:"name"`        // 概念名称，如 MLCC概念
	Definition  string         `json:"definition"`  // 板块简介
	Market      ConceptMarket  `json:"market"`      // 板块行情数据
	Stocks      []ConceptStock `json:"stocks"`      // 成分股列表
}

// ConceptMarket 概念板块行情数据
type ConceptMarket struct {
	Open          string `json:"open"`          // 今开
	PreClose      string `json:"preClose"`      // 昨收
	Low           string `json:"low"`           // 最低
	High          string `json:"high"`          // 最高
	Volume        string `json:"volume"`        // 成交量
	ChangePercent string `json:"changePercent"` // 板块涨幅(%)
	ChangeRank    string `json:"changeRank"`    // 涨幅排名
	UpDownCount   string `json:"upDownCount"`   // 涨跌家数
	NetInflow     string `json:"netInflow"`     // 资金净流入
	DealAmount    string `json:"dealAmount"`    // 成交额
}

// ConceptStock 概念成分股
type ConceptStock struct {
	Code          string `json:"code"`          // 代码
	Name          string `json:"name"`          // 名称
	Price         string `json:"price"`         // 现价
	ChangePercent string `json:"changePercent"` // 涨跌幅(%)
	Change        string `json:"change"`        // 涨跌
	Speed         string `json:"speed"`         // 涨速(%)
	Turnover      string `json:"turnover"`      // 换手(%)
	VolumeRatio   string `json:"volumeRatio"`   // 量比
	Amplitude     string `json:"amplitude"`     // 振幅(%)
	DealAmount    string `json:"dealAmount"`    // 成交额
	FlowShares    string `json:"flowShares"`    // 流通股
	FlowMarketCap string `json:"flowMarketCap"` // 流通市值
	PERatio       string `json:"peRatio"`       // 市盈率
}

// ConceptKLineData 同花顺概念板块 K 线数据
type ConceptKLineData struct {
	Name       string             `json:"name"`       // 板块名称
	Total      int                `json:"total"`      // K 线总数
	Start      string             `json:"start"`      // 起始日期 YYYYMMDD
	Factor     float64            `json:"factor"`     // 价格缩放因子（如 1000）
	IssuePrice float64            `json:"issuePrice"` // 基准价
	KLines     []ConceptKLineItem `json:"kLines"`     // K 线列表
}

// ConceptKLineItem 单根 K 线
type ConceptKLineItem struct {
	Date   string  `json:"date"`   // 日期 YYYYMMDD
	Open   float64 `json:"open"`   // 开盘价
	Close  float64 `json:"close"`  // 收盘价
	Low    float64 `json:"low"`    // 最低价
	High   float64 `json:"high"`   // 最高价
	Volume float64 `json:"volume"` // 成交量
}

// RzrqRankItem 融资融券排名项
type RzrqRankItem struct {
	StockCode   string `json:"stockCode" md:"代码"`
	StockName   string `json:"stockName" md:"名称"`
	Date        int64  `json:"date" md:"-"` // 日期(Unix时间戳)，由调用方在标题中展示
	Lrye        string `json:"lrye" md:"两融余额"`
	LryeRate    string `json:"lryeRate" md:"两融余额占比"`
	Rzye        string `json:"rzye" md:"融资余额"`
	RzyeRate    string `json:"rzyeRate" md:"融资余额占比"`
	Rqye        string `json:"rqye" md:"融券余额"`
	RqyeRate    string `json:"rqyeRate" md:"融券余额占比"`
	Jmr         string `json:"jmr" md:"净买入额"`
	JmrRate     string `json:"jmrRate" md:"净买入占比"`
	Rzmre       string `json:"rzmre" md:"融资买入额"`
	Rzche       string `json:"rzche" md:"融资偿还额"`
	Rzjmce      string `json:"rzjmce" md:"融资净买入"`
	Yezf        string `json:"yezf" md:"余额增幅"`
	ClosePrice  string `json:"close_price" md:"收盘价"`
	CloseProfit string `json:"close_profit" md:"涨跌幅"`
	MarketId    string `json:"marketId" md:"-"` // 市场ID，内部字段不展示
}

// RzrqRankData 融资融券排名数据
type RzrqRankData struct {
	Type string         `json:"type"` // hyList/gnList/ggList
	List []RzrqRankItem `json:"list"`
}

// RzrqTrendItem 融资融券走势数据点
type RzrqTrendItem struct {
	Date  string `json:"date" md:"日期"`
	Rzye  string `json:"rzye" md:"融资余额"`
	Rzjlr string `json:"rzjlr" md:"融资净买入"`
	Spj   string `json:"spj" md:"上证收盘价"`
	Spzf  string `json:"spzf" md:"上证涨幅"`
}

// RzrqTrendData 融资融券走势数据
type RzrqTrendData struct {
	Type       string          `json:"type"`       // hyList/gnList/ggList
	Code       string          `json:"code"`       // 板块/股票代码，空字符串表示全市场汇总
	Items      []RzrqTrendItem `json:"items"`      // 走势数据点列表
	RzyeUnit   string          `json:"rzyeUnit"`   // 融资余额单位
	RzjlrUnit  string          `json:"rzjlrUnit"`  // 融资净买入单位
	SpjUnit    string          `json:"spjUnit"`    // 收盘价单位
	SpzfUnit   string          `json:"spzfUnit"`   // 涨幅单位
	UpdateTime string          `json:"updateTime"` // 数据更新日期
}

// AgentFeedback 用户对 Agent 单次回答的显式反馈（👍/👎）。
// 用于驱动"懂用户"的双向学习：正向反馈沉淀用户认可的分析风格，负向反馈用于纠偏。
// UserKey 为用户标识（当前无账号体系，用 machineID+sessionID 组合），见方案文档 6.1。
