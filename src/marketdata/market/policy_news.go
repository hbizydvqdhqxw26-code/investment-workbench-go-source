package market

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/PuerkitoBio/goquery"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/logger"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/market/egress"
	"golang.org/x/net/html/charset"
)

// 部委政策新闻抓取与解析：从中国政府网国务院部门网站列表页获取各部门官网链接，
// 按部门抓取其官网最新政策新闻（只保留本部门域名下发布的条目，过滤转载外链），
// 供桌面与独立 CLI 共用。

// GovDepartment 政府部门（含官网链接）。
type GovDepartment struct {
	Name string `json:"name"`
	Url  string `json:"url"`
}

// PolicyNewsItem 政策新闻条目。
type PolicyNewsItem struct {
	Title  string `json:"title"`
	Url    string `json:"url"`
	Date   string `json:"date"`   // YYYY-MM-DD
	Source string `json:"source"` // 部门名
}

const (
	govDeptListURL          = "https://www.gov.cn/home/2023-03/29/content_5748953.htm"
	policyUA                = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36 Edg/120.0.0.0"
	policyRequestTimeout    = DefaultJSONAttemptTimeout * 2
	policyTLS12Timeout      = DefaultJSONAttemptTimeout * 4
	policyRetryDelay        = DefaultJSONAttemptTimeout / 16
	govDeptCacheTTL         = 24 * time.Hour
	policyMaxRedirects      = 6
	policyDefaultDeptLimit  = 30
	policyDefaultAllLimit   = 100
	policyShallowMaxDisc    = 1
	policyFullMaxDisc       = 5
	policyAllDeptConcurrent = 10
)

// policyPageOverrides 部门 -> 政策/新闻列表页（人工核验过的重点部门，绕过首页通用解析）。
// 注：海关总署/公安部/人社部/卫健委四站为瑞数反爬（HTTP 客户端返回 JS 挑战页），
// 国合署为 Vue 渲染框架页——当前抓不到数据但保留正确入口，站点放开限制后即生效。
var policyPageOverrides = map[string]string{
	"国家发展和改革委员会":  "https://www.ndrc.gov.cn/",
	"中国人民银行":      "http://www.pbc.gov.cn/goutongjiaoliu/113456/113469/index.html",
	"中国证券监督管理委员会": "http://www.csrc.gov.cn/csrc/c100028/common_xq_list.shtml",
	"财政部":         "https://www.mof.gov.cn/zhengwuxinxi/caizhengxinwen/",
	"国家统计局":       "https://www.stats.gov.cn/sj/zxfb/",
	"国家外汇管理局":     "https://www.safe.gov.cn/safe/whxw/index.html",
	"海关总署":        "http://www.customs.gov.cn/customs/xwfb34/index.html",
	"公安部":         "https://www.mps.gov.cn/n2253534/n2253535/index.html",
	"人力资源和社会保障部":  "https://www.mohrss.gov.cn/SYrlzyhshbzb/dongtaixinwen/buneiyaowen/",
	"国家卫生健康委员会":   "https://www.nhc.gov.cn/wjw/wnsj/list.shtml",
	"国家航天局":       "https://www.cnsa.gov.cn/n6758823/n6758838/index.html",
	"国家原子能机构":     "https://www.caea.gov.cn/n6760338/n6760342/index.html",
	"国家国际发展合作署":   "http://www.cidca.gov.cn/hzdt2.htm",
	"国家国防科技工业局":   "http://www.sastind.gov.cn/n10086200/n10086319/index.html",
	"国家矿山安全监察局":   "https://www.chinamine-safety.gov.cn/zfxxgk/fdzdgknr/tzgg/",
	"全国人大":        "http://www.npc.gov.cn/c2/c10134/",
	"全国政协":        "http://www.cppcc.gov.cn/zxxw/yw/",
	"中国气象局":       "https://www.cma.gov.cn/2011xwzx/2011xqxxw/2011xqxyw/",
	"中国社会科学院":     "http://www.cass.cn/yaowen/",
	"国家疾病预防控制局":   "https://www.ndcpa.gov.cn/jbkzzx/c100014/common/list.html",
	"国家数据局":       "https://www.nda.gov.cn/sjj/swdt/list/index_pc_1.html",
	"国家能源局":       "https://www.nea.gov.cn/policy/zxwj.htm",
}

// policyAPIFetchers 部门 -> 专用 JSON API / 内嵌数据抓取器。
var policyAPIFetchers = map[string]func(ctx context.Context, limit int) []PolicyNewsItem{
	"国家金融监督管理总局":  FetchNfraPolicyNews,
	"中国证券监督管理委员会": FetchCsrcPolicyNews,
	"国家疾病预防控制局":   FetchNdcpaPolicyNews,
	"国家能源局":       FetchNeaPolicyNews,
}

var (
	govDeptCache      []GovDepartment
	govDeptCacheAt    time.Time
	govDeptCacheMutex sync.RWMutex
)

// ClearGovDepartmentsCache 清空部门目录内存缓存（供测试隔离使用）。
func ClearGovDepartmentsCache() {
	govDeptCacheMutex.Lock()
	govDeptCache = nil
	govDeptCacheAt = time.Time{}
	govDeptCacheMutex.Unlock()
}

// FetchGovDepartments 从中国政府网获取国务院各部门网站列表（按 now 缓存 24 小时）。
func FetchGovDepartments(ctx context.Context, now time.Time) []GovDepartment {
	govDeptCacheMutex.RLock()
	if len(govDeptCache) > 0 && now.Sub(govDeptCacheAt) < govDeptCacheTTL {
		out := append([]GovDepartment(nil), govDeptCache...)
		govDeptCacheMutex.RUnlock()
		return out
	}
	govDeptCacheMutex.RUnlock()

	doc, err := fetchGovPage(ctx, govDeptListURL)
	if err != nil {
		logger.SugaredLogger.Errorf("FetchGovDepartments 获取部门列表失败:%v", err)
		govDeptCacheMutex.RLock()
		out := append([]GovDepartment(nil), govDeptCache...)
		govDeptCacheMutex.RUnlock()
		return out
	}
	depts := parseGovDepartments(doc)
	if len(depts) > 0 {
		govDeptCacheMutex.Lock()
		govDeptCache = append([]GovDepartment(nil), depts...)
		govDeptCacheAt = now
		govDeptCacheMutex.Unlock()
	}
	return depts
}

func parseGovDepartments(doc *goquery.Document) []GovDepartment {
	var depts []GovDepartment
	seen := map[string]bool{}
	doc.Find("a").Each(func(_ int, a *goquery.Selection) {
		name := strings.TrimSpace(a.Text())
		href, exists := a.Attr("href")
		if !exists {
			return
		}
		href = strings.TrimSpace(href)
		if name == "" || href == "" || strings.HasPrefix(href, "javascript") {
			return
		}
		r := []rune(name)
		if len(r) < 3 || len(r) > 20 {
			return
		}
		for _, kw := range []string{"ICP", "备案", "公网安备", "标识码", "无障碍", "手机版"} {
			if strings.Contains(name, kw) {
				return
			}
		}
		u, err := url.Parse(href)
		if err != nil || u.Host == "" {
			return
		}
		if strings.Contains(u.Host, "www.gov.cn") || strings.Contains(u.Host, "beian.") {
			return
		}
		if seen[u.Host] {
			return
		}
		seen[u.Host] = true
		depts = append(depts, GovDepartment{Name: name, Url: u.String()})
	})
	return depts
}

// CrawlPolicyDepartment 抓取单个部门（完整深度：最多二次发现 5 个栏目页）。
func CrawlPolicyDepartment(ctx context.Context, now time.Time, depts []GovDepartment, department string, limit int) []PolicyNewsItem {
	return CrawlPolicyDepartmentDepth(ctx, now, depts, department, limit, policyFullMaxDisc)
}

// CrawlPolicyDepartmentShallow 浅抓取单个部门（最多二次发现 1 个栏目页，用于聚合视图）。
func CrawlPolicyDepartmentShallow(ctx context.Context, now time.Time, depts []GovDepartment, department string, limit int) []PolicyNewsItem {
	return CrawlPolicyDepartmentDepth(ctx, now, depts, department, limit, policyShallowMaxDisc)
}

// CrawlPolicyDepartmentDepth 抓取单个部门，maxDiscover 为栏目页二次发现上限（0 表示不二次发现）。
// 优先级：专用 JSON API -> curated 覆盖页/官网首页 HTML 解析 -> 栏目页二次发现。
func CrawlPolicyDepartmentDepth(ctx context.Context, now time.Time, depts []GovDepartment, department string, limit, maxDiscover int) []PolicyNewsItem {
	if err := ctx.Err(); err != nil {
		return []PolicyNewsItem{}
	}
	if limit <= 0 {
		limit = policyDefaultDeptLimit
	}
	if fetcher, ok := policyAPIFetchers[department]; ok {
		if items := fetcher(ctx, limit); len(items) > 0 {
			return items
		}
	}
	homeURL := ""
	for _, d := range depts {
		if d.Name == department {
			homeURL = d.Url
			break
		}
	}
	targetURL := homeURL
	if override, ok := policyPageOverrides[department]; ok {
		targetURL = override
	}
	if targetURL == "" {
		logger.SugaredLogger.Warnf("政策新闻：未找到部门[%s]的官网链接", department)
		return []PolicyNewsItem{}
	}
	base, err := url.Parse(targetURL)
	if err != nil {
		return []PolicyNewsItem{}
	}
	doc, err := fetchGovPageRobust(ctx, targetURL)
	if err != nil {
		logger.SugaredLogger.Warnf("政策新闻：抓取[%s]%s 失败:%v", department, targetURL, err)
		return []PolicyNewsItem{}
	}
	items := ExtractPolicyListItems(doc, base, now)

	if maxDiscover > 0 && len(items) < 5 && homeURL != "" {
		discovered := discoverGovListPages(doc, base)
		if len(discovered) > maxDiscover {
			discovered = discovered[:maxDiscover]
		}
		for _, subURL := range discovered {
			if ctx.Err() != nil {
				break
			}
			subBase, err := url.Parse(subURL)
			if err != nil {
				continue
			}
			doc2, err := fetchGovPageRobust(ctx, subURL)
			if err != nil {
				continue
			}
			items = append(items, ExtractPolicyListItems(doc2, subBase, now)...)
			if len(items) >= limit {
				break
			}
		}
	}
	for i := range items {
		items[i].Source = department
	}
	return DedupeAndSortPolicyNews(items, limit)
}

// FetchAllDeptPolicyNews 聚合全部部门最新政策新闻（浅抓取 + 10 并发），按日期倒序、跨部门去重。
func FetchAllDeptPolicyNews(ctx context.Context, now time.Time, limit int) []PolicyNewsItem {
	if limit <= 0 {
		limit = policyDefaultAllLimit
	}
	depts := FetchGovDepartments(ctx, now)
	var (
		mu      sync.Mutex
		wg      sync.WaitGroup
		all     []PolicyNewsItem
		sem     = make(chan struct{}, policyAllDeptConcurrent)
		perDept = 5
	)
	for _, dept := range depts {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(deptName string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-sem }()
			items := CrawlPolicyDepartmentShallow(ctx, now, depts, deptName, perDept)
			if len(items) == 0 {
				return
			}
			mu.Lock()
			all = append(all, items...)
			mu.Unlock()
		}(dept.Name)
	}
	wg.Wait()
	return DedupeAndSortPolicyNews(all, limit)
}

// ---- HTTP 抓取（复用共享出口与 TLS 1.2 传输，不新建 HTTP 客户端）----

func policyHTTPGet(ctx context.Context, rawurl, referer string, timeout time.Duration, acceptHTML bool) ([]byte, string, error) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req := egressJSONClient.R().
		SetContext(reqCtx).
		SetHeader("User-Agent", policyUA)
	if acceptHTML {
		req.SetHeader("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8").
			SetHeader("Accept-Language", "zh-CN,zh;q=0.9")
	}
	if referer != "" {
		req.SetHeader("Referer", referer)
	}
	resp, err := req.Get(rawurl)
	if err != nil {
		return nil, "", err
	}
	return resp.Body(), resp.Header().Get("Content-Type"), nil
}

func fetchGovPage(ctx context.Context, rawurl string) (*goquery.Document, error) {
	body, contentType, err := policyHTTPGet(ctx, rawurl, "", policyRequestTimeout, true)
	if err != nil {
		return nil, err
	}
	return parseHTMLDocument(body, contentType)
}

// FetchGovPageTLS12 兼容仅支持 TLS 1.2 的部委站点（如国家航天局 cnsa.gov.cn），
// 直接走 egress.TLS12Transport()，不私建 http.Client。
func FetchGovPageTLS12(ctx context.Context, rawurl string) (*goquery.Document, error) {
	reqCtx, cancel := context.WithTimeout(ctx, policyTLS12Timeout)
	defer cancel()
	curURL := rawurl
	tr := egress.TLS12Transport()
	for range policyMaxRedirects {
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, curURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", policyUA)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9")
		resp, err := tr.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			loc := resp.Header.Get("Location")
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if loc == "" {
				return nil, fmt.Errorf("redirect without location (%d)", resp.StatusCode)
			}
			next, err := req.URL.Parse(loc)
			if err != nil {
				return nil, err
			}
			curURL = next.String()
			continue
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		return parseHTMLDocument(body, resp.Header.Get("Content-Type"))
	}
	return nil, fmt.Errorf("too many redirects for %s", rawurl)
}

func parseHTMLDocument(body []byte, contentType string) (*goquery.Document, error) {
	reader, err := charset.NewReader(bytes.NewReader(body), contentType)
	if err != nil {
		return goquery.NewDocumentFromReader(bytes.NewReader(body))
	}
	return goquery.NewDocumentFromReader(reader)
}

func fetchGovPageRobust(ctx context.Context, rawurl string) (*goquery.Document, error) {
	doc, err := fetchGovPage(ctx, rawurl)
	if err == nil || ctx.Err() != nil {
		return doc, err
	}
	if doc, err2 := FetchGovPageTLS12(ctx, rawurl); err2 == nil || ctx.Err() != nil {
		return doc, err2
	}
	timer := time.NewTimer(policyRetryDelay)
	select {
	case <-ctx.Done():
		timer.Stop()
		return nil, ctx.Err()
	case <-timer.C:
	}
	if doc, err2 := fetchGovPage(ctx, rawurl); err2 == nil || ctx.Err() != nil {
		return doc, err2
	}
	return FetchGovPageTLS12(ctx, rawurl)
}

// ---- 通用解析 ----

var (
	policyFullDateRe     = regexp.MustCompile(`(?:^|[^\d])(\d{4})([-/.年])(\d{1,2})([-/.月])(\d{1,2})[日]?(?:$|[^\d])`)
	policyShortDateRe    = regexp.MustCompile(`(?:^|[^\d])(\d{1,2})[-/](\d{1,2})(?:$|[^\d])`)
	policyTrailingDateRe = regexp.MustCompile(`[\s\x{00a0}\x{3000}]*20\d{2}[-/.年]\d{1,2}[-/.月]\d{1,2}日?[\s\x{00a0}\x{3000}]*$`)
	policyURLDateRe      = regexp.MustCompile(`(20\d{2})[-/]?(\d{2})[-/]?(\d{2})`)
	policyAttachRe       = regexp.MustCompile(`\.(xlsx?|docx?|pdf|zip|rar|wps)($|\?)`)
	policyHTMLTagRe      = regexp.MustCompile(`<[^>]+>`)
)

// ExtractPolicyListItems 从页面提取"标题+链接+相邻日期"列表项（各部委 CMS 通用结构）。
// 仅保留发布在该部门自己域名（www 前缀忽略）下的条目，过滤转载外链。
func ExtractPolicyListItems(doc *goquery.Document, base *url.URL, now time.Time) []PolicyNewsItem {
	var items []PolicyNewsItem
	seen := map[string]bool{}
	doc.Find("a").Each(func(_ int, a *goquery.Selection) {
		href, exists := a.Attr("href")
		if !exists {
			return
		}
		href = strings.TrimSpace(href)
		if href == "" || strings.HasPrefix(href, "javascript") || strings.HasPrefix(href, "#") ||
			strings.HasPrefix(href, "mailto:") {
			return
		}
		title := strings.TrimSpace(a.Text())
		if t, ok := a.Attr("title"); ok {
			t = strings.TrimSpace(t)
			if t != "" {
				if len([]rune(title)) > 80 || len([]rune(t)) > len([]rune(title)) {
					title = t
				}
			}
		}
		title = trimTrailingPolicyDate(title)
		if !isPolicyTitle(title) {
			return
		}
		u, err := base.Parse(href)
		if err != nil || u.Host == "" {
			return
		}
		if normalizeGovHost(u.Host) != normalizeGovHost(base.Host) {
			return
		}
		if seen[u.String()] {
			return
		}
		dateStr := ""
		parent := a.Parent()
		for i := 0; i < 3 && parent.Length() > 0; i++ {
			txt := strings.TrimSpace(parent.Text())
			if len([]rune(txt)) > 300 {
				break
			}
			if d := findPolicyDateInText(txt, now); d != "" {
				dateStr = d
				break
			}
			parent = parent.Parent()
		}
		if dateStr == "" {
			dateStr = findPolicyDateInURL(u.Path, now)
		}
		if dateStr == "" {
			return
		}
		seen[u.String()] = true
		items = append(items, PolicyNewsItem{
			Title: title,
			Url:   u.String(),
			Date:  dateStr,
		})
	})
	return items
}

func normalizeGovHost(host string) string {
	return strings.TrimPrefix(strings.ToLower(strings.TrimSpace(host)), "www.")
}

func isPolicyTitle(t string) bool {
	r := []rune(t)
	if len(r) < 8 || len(r) > 80 {
		return false
	}
	chinese := 0
	for _, c := range r {
		if unicode.Is(unicode.Han, c) {
			chinese++
		}
	}
	if chinese < 4 {
		return false
	}
	navWords := []string{"更多", "详情", "点击", "登录", "注册", "搜索", "首页", "上一页", "下一页",
		"关于我们", "联系方式", "网站地图", "无障碍", "收藏本站", "主办单位", "承办单位",
		"常见问题", "使用帮助", "相关链接", "友情链接", "网站标识", "政府网站", "智能问答"}
	for _, w := range navWords {
		if strings.Contains(t, w) {
			return false
		}
	}
	return true
}

func trimTrailingPolicyDate(title string) string {
	return strings.TrimSpace(policyTrailingDateRe.ReplaceAllString(title, ""))
}

func findPolicyDateInURL(path string, now time.Time) string {
	local := now.In(TradingLocation)
	for _, m := range policyURLDateRe.FindAllStringSubmatch(path, -1) {
		date := fmt.Sprintf("%s-%s-%s", m[1], m[2], m[3])
		t, err := time.Parse("2006-01-02", date)
		if err != nil {
			continue
		}
		if t.After(local.AddDate(-2, 0, 0)) && !t.After(local.Add(24*time.Hour)) {
			return date
		}
	}
	return ""
}

func findPolicyDateInText(txt string, now time.Time) string {
	local := now.In(TradingLocation)
	for _, m := range policyFullDateRe.FindAllStringSubmatch(txt, -1) {
		date := fmt.Sprintf("%s-%s-%s", m[1], policyPad2(m[3]), policyPad2(m[5]))
		t, err := time.Parse("2006-01-02", date)
		if err != nil {
			continue
		}
		if t.After(local.Add(24 * time.Hour)) {
			continue
		}
		return date
	}
	for _, m := range policyShortDateRe.FindAllStringSubmatch(txt, -1) {
		date := fmt.Sprintf("%d-%s-%s", local.Year(), policyPad2(m[1]), policyPad2(m[2]))
		t, err := time.Parse("2006-01-02", date)
		if err != nil {
			continue
		}
		if t.After(local.Add(24 * time.Hour)) {
			date = fmt.Sprintf("%d-%s-%s", local.Year()-1, policyPad2(m[1]), policyPad2(m[2]))
		}
		return date
	}
	return ""
}

func policyPad2(s string) string {
	if len(s) == 1 {
		return "0" + s
	}
	return s
}

func discoverGovListPages(doc *goquery.Document, base *url.URL) []string {
	keywords := []string{"新闻", "要闻", "政策", "公告", "发布", "文件", "动态"}
	var urls []string
	seen := map[string]bool{}
	doc.Find("a").Each(func(_ int, a *goquery.Selection) {
		name := strings.TrimSpace(a.Text())
		if name == "" || len([]rune(name)) > 12 {
			return
		}
		matched := false
		for _, kw := range keywords {
			if strings.Contains(name, kw) {
				matched = true
				break
			}
		}
		if !matched {
			return
		}
		href, exists := a.Attr("href")
		if !exists {
			return
		}
		href = strings.TrimSpace(href)
		if href == "" || strings.HasPrefix(href, "javascript") || strings.HasPrefix(href, "#") {
			return
		}
		u, err := base.Parse(href)
		if err != nil || u.Host == "" {
			return
		}
		if normalizeGovHost(u.Host) != normalizeGovHost(base.Host) {
			return
		}
		if seen[u.String()] {
			return
		}
		seen[u.String()] = true
		urls = append(urls, u.String())
	})
	if len(urls) > 5 {
		urls = urls[:5]
	}
	return urls
}

// DedupeAndSortPolicyNews 按 URL+标题双维度去重、按日期倒序，截取前 limit 条。
func DedupeAndSortPolicyNews(items []PolicyNewsItem, limit int) []PolicyNewsItem {
	seenURL := map[string]bool{}
	seenTitle := map[string]bool{}
	result := make([]PolicyNewsItem, 0, len(items))
	for _, item := range items {
		if item.Url == "" {
			continue
		}
		normalizedTitle := NormalizePolicyTitle(item.Title)
		if seenURL[item.Url] || (normalizedTitle != "" && seenTitle[normalizedTitle]) {
			continue
		}
		seenURL[item.Url] = true
		if normalizedTitle != "" {
			seenTitle[normalizedTitle] = true
		}
		result = append(result, item)
	}
	sort.SliceStable(result, func(i, j int) bool {
		return result[i].Date > result[j].Date
	})
	if limit > 0 && len(result) > limit {
		result = result[:limit]
	}
	return result
}

// NormalizePolicyTitle 标题归一化（去空白/书名号/标点），用于跨来源重复识别。
func NormalizePolicyTitle(t string) string {
	puncts := " \t\n\r\u300a\u300b\u3008\u3009\u201c\u201d\u2018\u2019\u3010\u3011[]\uff08\uff09()\uff0c,\u3002.\u3001\uff1a:\uff01!\uff1f?\u2014-\uff0d\u00b7"
	var sb strings.Builder
	for _, c := range t {
		if strings.ContainsRune(puncts, c) {
			continue
		}
		sb.WriteRune(c)
	}
	return sb.String()
}

// HasPolicyFullDate 判断字符串是否包含完整的年月日格式。
func HasPolicyFullDate(s string) bool {
	return policyFullDateRe.MatchString(s)
}

// StripPolicyHTMLTags 去掉字符串中的 HTML 标签并压缩空白。
func StripPolicyHTMLTags(s string) string {
	s = policyHTMLTagRe.ReplaceAllString(s, "")
	return strings.Join(strings.Fields(s), " ")
}

// ---- 专用 JSON API / 内嵌数据抓取器 ----

type nfraDoc struct {
	DocId       int    `json:"docId"`
	DocTitle    string `json:"docTitle"`
	PublishDate string `json:"publishDate"`
	IsTitleLink string `json:"isTitleLink"`
	TitleLink   string `json:"titleLink"`
}

type nfraResp struct {
	RptCode int `json:"rptCode"`
	Data    []struct {
		ItemName string    `json:"itemName"`
		ItemUrl  string    `json:"itemUrl"`
		ItemId   int       `json:"itemId"`
		Docs     []nfraDoc `json:"docInfoVOList"`
	} `json:"data"`
}

// FetchNfraPolicyNews 国家金融监督管理总局新闻（后端 JSON API 直连）。
func FetchNfraPolicyNews(ctx context.Context, limit int) []PolicyNewsItem {
	apiURL := "https://www.nfra.gov.cn/cbircweb/DocInfo/SelectItemAndDocByItemPId?itemId=914&pageSize=20"
	body, _, err := policyHTTPGet(ctx, apiURL, "https://www.nfra.gov.cn/cn/view/pages/xinwenzixun/xinwenzixun.html", policyRequestTimeout, false)
	if err != nil {
		logger.SugaredLogger.Warnf("政策新闻：金监总局 API 请求失败:%v", err)
		return nil
	}
	var nr nfraResp
	if err := json.Unmarshal(body, &nr); err != nil || nr.RptCode != 200 {
		logger.SugaredLogger.Warnf("政策新闻：金监总局 API 解析失败:%v", err)
		return nil
	}
	var items []PolicyNewsItem
	for _, sub := range nr.Data {
		for _, doc := range sub.Docs {
			if doc.DocTitle == "" || (doc.IsTitleLink == "1" && doc.TitleLink != "") {
				continue
			}
			link := fmt.Sprintf("https://www.nfra.gov.cn/cn/view/pages/ItemDetail.html?docId=%d&itemId=%d", doc.DocId, sub.ItemId)
			date := ""
			if t, err := time.Parse("2006-01-02 15:04:05", doc.PublishDate); err == nil {
				date = t.Format("2006-01-02")
			}
			items = append(items, PolicyNewsItem{
				Title:  doc.DocTitle,
				Url:    link,
				Date:   date,
				Source: "国家金融监督管理总局",
			})
		}
	}
	return DedupeAndSortPolicyNews(items, limit)
}

type csrcResp struct {
	Data struct {
		Total   int `json:"total"`
		Results []struct {
			Title         string `json:"title"`
			Url           string `json:"url"`
			PublishedTime int64  `json:"publishedTime"`
			ChannelName   string `json:"channelName"`
		} `json:"results"`
	} `json:"data"`
}

// FetchCsrcPolicyNews 中国证监会（合并证监会要闻与主动公开/行政许可批复两个栏目）。
func FetchCsrcPolicyNews(ctx context.Context, limit int) []PolicyNewsItem {
	if limit <= 0 {
		limit = 20
	}
	channels := []struct{ id, referer string }{
		{"a1a078ee0bc54721ab6b148884c784a8", "https://www.csrc.gov.cn/csrc/c100028/common_xq_list.shtml"},
		{"8d1c236a98924e38a854bbb9f215efb9", "https://www.csrc.gov.cn/csrc/c101955/zfxxgk_zdgk.shtml"},
	}
	var items []PolicyNewsItem
	for _, ch := range channels {
		if ctx.Err() != nil {
			break
		}
		apiURL := fmt.Sprintf("https://www.csrc.gov.cn/searchList/%s?_isAgg=true&_isJson=true&_pageSize=%d&_template=index&_rangeTimeGte=&_channelName=&page=1", ch.id, limit)
		body, _, err := policyHTTPGet(ctx, apiURL, ch.referer, policyRequestTimeout, false)
		if err != nil {
			logger.SugaredLogger.Warnf("政策新闻：证监会 API 请求失败:%v", err)
			continue
		}
		var cr csrcResp
		if err := json.Unmarshal(body, &cr); err != nil {
			logger.SugaredLogger.Warnf("政策新闻：证监会 API 解析失败:%v", err)
			continue
		}
		for _, r := range cr.Data.Results {
			if r.Title == "" || r.Url == "" {
				continue
			}
			link := r.Url
			if strings.HasPrefix(link, "//") {
				link = "https:" + link
			}
			if policyAttachRe.MatchString(strings.ToLower(link)) {
				continue
			}
			date := ""
			if r.PublishedTime > 0 {
				date = time.Unix(r.PublishedTime/1000, 0).In(TradingLocation).Format("2006-01-02")
			}
			items = append(items, PolicyNewsItem{
				Title:  r.Title,
				Url:    link,
				Date:   date,
				Source: "中国证券监督管理委员会",
			})
		}
	}
	return DedupeAndSortPolicyNews(items, limit)
}

var (
	ndcpaTitleRe = regexp.MustCompile(`"aT":"((?:[^"\\]|\\.)*)"`)
	ndcpaDateRe  = regexp.MustCompile(`"aPd":"(\d{4}-\d{2}-\d{2})[ ]?[\d:]*"`)
	ndcpaURLRe   = regexp.MustCompile(`"aU":"\{\\"common\\":\\"([^"\\]+)`)
)

// FetchNdcpaPolicyNews 国家疾病预防控制局（解析 Vue 集约化平台内嵌转义 JSON）。
func FetchNdcpaPolicyNews(ctx context.Context, limit int) []PolicyNewsItem {
	body, _, err := policyHTTPGet(ctx, "https://www.ndcpa.gov.cn/jbkzzx/c100014/common/list.html", "", policyRequestTimeout, true)
	if err != nil {
		logger.SugaredLogger.Warnf("政策新闻：疾控局列表页请求失败:%v", err)
		return nil
	}
	html := string(body)
	var items []PolicyNewsItem
	matches := ndcpaTitleRe.FindAllStringSubmatchIndex(html, -1)
	for i, loc := range matches {
		title := strings.ReplaceAll(html[loc[2]:loc[3]], `\"`, `"`)
		if !isPolicyTitle(title) {
			continue
		}
		end := len(html)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		block := html[loc[0]:end]
		date := ""
		if m := ndcpaDateRe.FindStringSubmatch(block); m != nil {
			date = m[1]
		}
		link := ""
		if m := ndcpaURLRe.FindStringSubmatch(block); m != nil {
			link = "https://www.ndcpa.gov.cn" + m[1]
		}
		if date == "" || link == "" {
			continue
		}
		items = append(items, PolicyNewsItem{
			Title:  title,
			Url:    link,
			Date:   date,
			Source: "国家疾病预防控制局",
		})
	}
	return DedupeAndSortPolicyNews(items, limit)
}

type neaDoc struct {
	Title       string `json:"title"`
	ShowTitle   string `json:"showTitle"`
	PublishUrl  string `json:"publishUrl"`
	PublishTime string `json:"publishTime"`
	ContentType string `json:"contentType"`
}

type neaResp struct {
	CategoryName string   `json:"categoryName"`
	Datasource   []neaDoc `json:"datasource"`
}

// FetchNeaPolicyNews 国家能源局（集约化平台 datasource JSON 接口，合并最新文件与能源要闻）。
func FetchNeaPolicyNews(ctx context.Context, limit int) []PolicyNewsItem {
	if limit <= 0 {
		limit = 20
	}
	channels := []struct{ jsonURL, referer string }{
		{"https://www.nea.gov.cn/policy/ds_40d365c13659452aa06cdb7268d6192e.json", "https://www.nea.gov.cn/policy/zxwj.htm"},
		{"https://www.nea.gov.cn/xwzx/ds_8839d76f7cb542ca8cbaab7122cc9b83.json", "https://www.nea.gov.cn/xwzx/nyyw.htm"},
	}
	var items []PolicyNewsItem
	for _, ch := range channels {
		if ctx.Err() != nil {
			break
		}
		base, err := url.Parse(ch.jsonURL)
		if err != nil {
			continue
		}
		body, _, err := policyHTTPGet(ctx, ch.jsonURL, ch.referer, policyRequestTimeout, false)
		if err != nil {
			logger.SugaredLogger.Warnf("政策新闻：能源局 API 请求失败:%v", err)
			continue
		}
		var nr neaResp
		if err := json.Unmarshal(body, &nr); err != nil {
			logger.SugaredLogger.Warnf("政策新闻：能源局 API 解析失败:%v", err)
			continue
		}
		for _, doc := range nr.Datasource {
			title := StripPolicyHTMLTags(doc.Title)
			if title == "" {
				title = StripPolicyHTMLTags(doc.ShowTitle)
			}
			if !isPolicyTitle(title) {
				continue
			}
			link := strings.TrimSpace(doc.PublishUrl)
			if link == "" {
				continue
			}
			if !strings.HasPrefix(link, "http") {
				if abs, err := base.Parse(link); err == nil {
					link = abs.String()
				}
			}
			if !strings.Contains(link, "nea.gov.cn") {
				continue
			}
			date := ""
			if len(doc.PublishTime) >= 10 {
				date = doc.PublishTime[:10]
			}
			items = append(items, PolicyNewsItem{
				Title:  title,
				Url:    link,
				Date:   date,
				Source: "国家能源局",
			})
		}
	}
	return DedupeAndSortPolicyNews(items, limit)
}
