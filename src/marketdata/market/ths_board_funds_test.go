package market

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
)

const thsFundColumnsFixture = `<tr><th>序号</th><th>行业</th><th>行业指数</th><th>涨跌幅</th><th>流入资金(亿)</th><th>流出资金(亿)</th><th>净额(亿)</th><th>公司家数</th><th>领涨股</th><th>涨跌幅</th><th>当前价(元)</th></tr>`

func thsFundFixture(route, title, pagination, rows string) string {
	return `<html><head><meta charset="gbk"><title>` + title + `资金流向排行-数据中心-同花顺财经</title></head>` +
		`<body><input id="baseUrl" value="funds/` + route + `"><table class="m-table J-ajax-table"><thead>` +
		thsFundColumnsFixture + `</thead><tbody>` + rows + `</tbody></table><span class="page_info">` + pagination + `</span></body></html>`
}

func thsFundRowFixture(rank int, href, name, net string) string {
	return fmt.Sprintf(`<tr><td>%d</td><td><a href="%s">%s</a></td><td>2921.19</td><td>-0.93%%</td>`+
		`<td>4.99</td><td>5.42</td><td>%s</td><td>29</td><td><a href="http://stockpage.10jqka.com.cn/300905/">宝丽迪</a></td><td>6.49%%</td><td>32.00</td></tr>`,
		rank, href, name, net)
}

func TestParseTHSBoardFundPage(t *testing.T) {
	const industryLink = "http://q.10jqka.com.cn/thshy/detail/code/881264/"
	industry := thsFundFixture("hyzjl", "行业", "2/2", thsFundRowFixture(51, industryLink, "化学纤维", "-0.43"))
	gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(industry))
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParseTHSBoardFundPage(gbk, "industry", 2)
	if want := []THSBoardFundRow{{Rank: 51, ID: "881264.TI", Name: "化学纤维", NetYuan: -43_000_000}}; err != nil ||
		p.Page != 2 || p.Pages != 2 || !slices.Equal(p.Rows, want) {
		t.Fatalf("industry page = %+v, %v; want rows %+v", p, err, want)
	}
	concept := thsFundFixture("gnzjl", "概念", "1/1",
		thsFundRowFixture(1, "http://q.10jqka.com.cn/gn/detail/code/309000/", "减速器", "6.02")+
			thsFundRowFixture(2, "http://q.10jqka.com.cn/gn/detail/code/307940/", "存储芯片", "0.00"))
	p, err = ParseTHSBoardFundPage([]byte(concept), "concept", 1)
	want := []THSBoardFundRow{
		{Rank: 1, ID: "309000", Name: "减速器", NetYuan: 602_000_000},
		{Rank: 2, ID: "307940", Name: "存储芯片", NetYuan: 0},
	}
	if err != nil || !slices.Equal(p.Rows, want) {
		t.Fatalf("concept page = %+v, %v; want rows %+v", p, err, want)
	}
}

func TestParseTHSBoardFundPageRejectsUnusableBatch(t *testing.T) {
	const link = "http://q.10jqka.com.cn/gn/detail/code/309000/"
	row := thsFundRowFixture(1, link, "减速器", "6.02")
	base := thsFundFixture("gnzjl", "概念", "1/1", row)
	cases := map[string]string{
		"wrong route":     strings.Replace(base, `value="funds/gnzjl"`, `value="funds/hyzjl"`, 1),
		"wrong page":      strings.Replace(base, "1/1", "2/2", 1),
		"wrong net label": strings.Replace(base, "净额(亿)", "主力净额(亿)", 1),
		"truncated page":  strings.Replace(base, "1/1", "1/2", 1),
		"rank gap":        strings.Replace(base, "<td>1</td>", "<td>2</td>", 1),
		"link host":       strings.Replace(base, "q.10jqka.com.cn", "q.10jqka.com.cn.invalid", 1),
		"link scope":      strings.Replace(base, "/gn/detail/code/", "/thshy/detail/code/", 1),
		"duplicate id":    thsFundFixture("gnzjl", "概念", "1/1", row+thsFundRowFixture(2, link, "减速器", "6.03")),
		"unknown net":     strings.Replace(base, ">6.02<", ">--<", 1),
		"fractional yuan": strings.Replace(base, ">6.02<", ">6.000000001<", 1),
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			if page, err := ParseTHSBoardFundPage([]byte(input), "concept", 1); err == nil {
				t.Fatalf("accepted unusable page %+v", page)
			}
		})
	}
}

func TestParseTHSConceptBoardIDs(t *testing.T) {
	const section = `<input type="hidden" id="gnSection" value='{"5":{"platecode":"886008","platename":"减速器","cid":"309000","zjjlr":12.57}}'>`
	ids, err := ParseTHSConceptBoardIDs([]byte(section))
	if err != nil || len(ids) != 1 || ids["309000"] != "886008.TI" {
		t.Fatalf("gnSection = %v, %v", ids, err)
	}
	duplicated := strings.Replace(section, `12.57}}`, `12.57},"6":{"platecode":"886008","cid":"309001"}}`, 1)
	if _, err := ParseTHSConceptBoardIDs([]byte(duplicated)); err == nil {
		t.Fatal("accepted repeated native board code")
	}
	const detail = `<input type="hidden" id="requestQuery" value='code/307940'/><input type="hidden" id="clid" value='886042'>`
	code, err := ParseTHSConceptBoardID([]byte(detail), "307940")
	if err != nil || code != "886042.TI" {
		t.Fatalf("detail board id = %q, %v", code, err)
	}
	if _, err := ParseTHSConceptBoardID([]byte(detail), "309000"); err == nil {
		t.Fatal("accepted different concept detail page")
	}
}
