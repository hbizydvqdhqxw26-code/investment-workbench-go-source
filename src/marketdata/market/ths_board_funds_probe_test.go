package market

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/PuerkitoBio/goquery"
)

const thsBoardFundsPageSize = 50

var thsBoardFundsHeaders = []string{
	"序号", "行业", "行业指数", "涨跌幅", "流入资金(亿)", "流出资金(亿)",
	"净额(亿)", "公司家数", "领涨股", "涨跌幅", "当前价(元)",
}

type THSBoardFundPage struct {
	Page  int
	Pages int
	Rows  []THSBoardFundRow
}

type THSBoardFundRow struct {
	Rank    int
	ID      string // 原生行业 .TI 编号，或待解析的概念网页 CID。
	Name    string
	NetYuan int64
}

// ParseTHSBoardFundPage reads the named 净额(亿) column on the public 同花顺 funds page.
// The site does not declare this value to be 主力净额 or report an upstream timestamp.
func ParseTHSBoardFundPage(body []byte, kind string, page int) (THSBoardFundPage, error) {
	var title, route, detail string
	switch kind {
	case "industry":
		title, route, detail = "行业资金流向排行-数据中心-同花顺财经", "funds/hyzjl", "/thshy/detail/code/"
	case "concept":
		title, route, detail = "概念资金流向排行-数据中心-同花顺财经", "funds/gnzjl", "/gn/detail/code/"
	default:
		return THSBoardFundPage{}, fmt.Errorf("未知同花顺资金榜类别 %q", kind)
	}
	doc, err := thsBoardHTML(body)
	if err != nil {
		return THSBoardFundPage{}, err
	}
	if strings.TrimSpace(doc.Find("title").Text()) != title || doc.Find("input#baseUrl").AttrOr("value", "") != route {
		return THSBoardFundPage{}, fmt.Errorf("同花顺资金榜的标题或范围与 %s 不符", kind)
	}
	paging := doc.Find(".page_info")
	marker := strings.TrimSpace(paging.Text())
	current, total, ok := strings.Cut(marker, "/")
	pages, pagesErr := strconv.Atoi(total)
	if !ok || paging.Length() != 1 || current != strconv.Itoa(page) || pagesErr != nil ||
		page < 1 || page > pages || pages > math.MaxInt/thsBoardFundsPageSize {
		return THSBoardFundPage{}, fmt.Errorf("同花顺资金榜请求第 %d 页，返回页标 %q", page, marker)
	}
	table := doc.Find("table.J-ajax-table")
	var headers []string
	for _, column := range table.Find("thead tr th").EachIter() {
		headers = append(headers, strings.TrimSpace(column.Text()))
	}
	if table.Length() != 1 || !slices.Equal(headers, thsBoardFundsHeaders) {
		return THSBoardFundPage{}, fmt.Errorf("同花顺资金榜列与已核对的净额表头不符")
	}
	rows := table.Find("tbody tr")
	if rows.Length() > thsBoardFundsPageSize || rows.Length() == 0 ||
		(page < pages && rows.Length() != thsBoardFundsPageSize) {
		return THSBoardFundPage{}, fmt.Errorf("同花顺资金榜第 %d 页行数异常: %d", page, rows.Length())
	}
	result := THSBoardFundPage{Page: page, Pages: pages, Rows: make([]THSBoardFundRow, 0, rows.Length())}
	seen := make(map[string]bool, rows.Length())
	for i, row := range rows.EachIter() {
		cells := row.ChildrenFiltered("td")
		rank := (page-1)*thsBoardFundsPageSize + i + 1
		if cells.Length() != len(thsBoardFundsHeaders) || strings.TrimSpace(cells.Eq(0).Text()) != strconv.Itoa(rank) {
			return THSBoardFundPage{}, fmt.Errorf("同花顺资金榜序号 %d 的行不完整或断序", rank)
		}
		link := cells.Eq(1).Find("a")
		name := strings.TrimSpace(link.Text())
		id, ok := thsBoardFundLinkID(link.AttrOr("href", ""), detail)
		if link.Length() != 1 || name == "" || !ok || seen[id] {
			return THSBoardFundPage{}, fmt.Errorf("同花顺资金榜序号 %d 的板块编号无效或重复", rank)
		}
		net, err := thsBoardFundNetYuan(strings.TrimSpace(cells.Eq(6).Text()))
		if err != nil {
			return THSBoardFundPage{}, fmt.Errorf("同花顺资金榜序号 %d: %w", rank, err)
		}
		seen[id] = true
		if kind == "industry" {
			id += ".TI"
		}
		result.Rows = append(result.Rows, THSBoardFundRow{Rank: rank, ID: id, Name: name, NetYuan: net})
	}
	return result, nil
}

func thsBoardHTML(body []byte) (*goquery.Document, error) {
	if !utf8.Valid(body) {
		return goquery.NewDocumentFromReader(strings.NewReader(DecodeGB18030(body)))
	}
	return goquery.NewDocumentFromReader(strings.NewReader(string(body)))
}

func thsBoardFundLinkID(raw, detail string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host != "q.10jqka.com.cn" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "") {
		return "", false
	}
	path, ok := strings.CutPrefix(u.EscapedPath(), detail)
	id, ended := strings.CutSuffix(path, "/")
	return id, ok && ended && thsBoardSixDigits(id)
}

func thsBoardSixDigits(id string) bool {
	return len(id) == 6 && strings.Trim(id, "0123456789") == ""
}

func thsBoardFundNetYuan(raw string) (int64, error) {
	unsigned := strings.TrimPrefix(strings.TrimPrefix(raw, "-"), "+")
	whole, fraction, dot := strings.Cut(unsigned, ".")
	if whole == "" || strings.Trim(whole, "0123456789") != "" || len(fraction) > 8 ||
		(dot && fraction == "") || strings.Trim(fraction, "0123456789") != "" {
		return 0, fmt.Errorf("无效的净额(亿) %q", raw)
	}
	sign := raw[:len(raw)-len(unsigned)]
	return strconv.ParseInt(sign+whole+fraction+strings.Repeat("0", 8-len(fraction)), 10, 64)
}

// ParseTHSConceptBoardIDs reads the concept homepage's published CID-to-index mapping.
// gnSection is only the scatter chart's subset, so it is not a coverage claim for the funds list.
func ParseTHSConceptBoardIDs(body []byte) (map[string]string, error) {
	doc, err := thsBoardHTML(body)
	if err != nil {
		return nil, err
	}
	section := doc.Find("input#gnSection")
	var entries map[string]struct {
		CID   string `json:"cid"`
		Index string `json:"platecode"`
	}
	if section.Length() != 1 || json.Unmarshal([]byte(section.AttrOr("value", "")), &entries) != nil || len(entries) == 0 {
		return nil, fmt.Errorf("缺少同花顺概念目录映射")
	}
	ids := make(map[string]string, len(entries))
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if !thsBoardSixDigits(entry.CID) || !thsBoardSixDigits(entry.Index) || ids[entry.CID] != "" || seen[entry.Index] {
			return nil, fmt.Errorf("同花顺概念目录编号无效或重复")
		}
		ids[entry.CID] = entry.Index + ".TI"
		seen[entry.Index] = true
	}
	return ids, nil
}

// ParseTHSConceptBoardID obtains one native board code from the official detail
// page after checking the requested CID against the page's own identifier.
func ParseTHSConceptBoardID(body []byte, pageID string) (string, error) {
	doc, err := thsBoardHTML(body)
	if err != nil {
		return "", err
	}
	query := doc.Find("input#requestQuery")
	index := doc.Find("input#clid")
	code := index.AttrOr("value", "")
	if !thsBoardSixDigits(pageID) || query.Length() != 1 || query.AttrOr("value", "") != "code/"+pageID ||
		index.Length() != 1 || !thsBoardSixDigits(code) {
		return "", fmt.Errorf("同花顺概念详情编号与 %s 不符", pageID)
	}
	return code + ".TI", nil
}
