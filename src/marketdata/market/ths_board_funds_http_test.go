//go:build live

package market

import (
	"context"
	"fmt"
)

const (
	thsFundsSite   = "https://data.10jqka.com.cn/funds/"
	thsConceptSite = "https://q.10jqka.com.cn/gn/"
)

// FetchTHSBoardFundRanking reads one whole instantaneous ranking. A page from
// a different edition of the table cannot silently replace a page in the batch.
func FetchTHSBoardFundRanking(ctx context.Context, kind string) ([]THSBoardFundRow, error) {
	first, err := fetchTHSBoardFundPage(ctx, kind, 1)
	if err != nil {
		return nil, err
	}
	rows := first.Rows
	for number := 2; number <= first.Pages; number++ {
		page, err := fetchTHSBoardFundPage(ctx, kind, number)
		if err != nil {
			return nil, err
		}
		if page.Pages != first.Pages {
			return nil, fmt.Errorf("同花顺 %s 资金榜页数从 %d 变为 %d", kind, first.Pages, page.Pages)
		}
		rows = append(rows, page.Rows...)
	}
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		if seen[row.ID] {
			return nil, fmt.Errorf("同花顺 %s 资金榜跨页重复板块 %s", kind, row.ID)
		}
		seen[row.ID] = true
	}
	return rows, nil
}

func fetchTHSBoardFundPage(ctx context.Context, kind string, page int) (THSBoardFundPage, error) {
	var section string
	switch kind {
	case "industry":
		section = "hyzjl/"
	case "concept":
		section = "gnzjl/"
	default:
		return THSBoardFundPage{}, fmt.Errorf("未知同花顺资金榜分类 %q", kind)
	}
	if page < 1 {
		return THSBoardFundPage{}, fmt.Errorf("无效同花顺资金榜页码 %d", page)
	}
	home := thsFundsSite + section
	// Sort by name so a change in intraday prices cannot move boards between
	// two pages fetched in the same collection round.
	body, err := readTHSBoardHTML(ctx, fmt.Sprintf("%sfield/tradename/order/desc/page/%d/", home, page), home)
	if err != nil {
		return THSBoardFundPage{}, err
	}
	return ParseTHSBoardFundPage(body, kind, page)
}

// FetchTHSConceptBoardIDs reads the website's concept ID to native board code map.
func FetchTHSConceptBoardIDs(ctx context.Context) (map[string]string, error) {
	body, err := readTHSBoardHTML(ctx, thsConceptSite, thsConceptSite)
	if err != nil {
		return nil, err
	}
	return ParseTHSConceptBoardIDs(body)
}

// FetchTHSConceptBoardID checks a concept rank link against its official detail page.
func FetchTHSConceptBoardID(ctx context.Context, pageID string) (string, error) {
	if !thsBoardSixDigits(pageID) {
		return "", fmt.Errorf("无效同花顺概念网页编号 %q", pageID)
	}
	body, err := readTHSBoardHTML(ctx, thsConceptSite+"detail/code/"+pageID+"/", thsConceptSite)
	if err != nil {
		return "", err
	}
	return ParseTHSConceptBoardID(body, pageID)
}

func readTHSBoardHTML(ctx context.Context, endpoint, referer string) ([]byte, error) {
	response, err := marketSourceClient.R().SetContext(ctx).
		SetHeader("User-Agent", omUA).
		SetHeader("Referer", referer).
		SetHeader("Accept", "text/html").
		SetResponseBodyLimit(2 << 20).
		Get(endpoint)
	if err != nil {
		return nil, err
	}
	if !response.IsSuccess() {
		return nil, fmt.Errorf("%s: HTTP %d", endpoint, response.StatusCode())
	}
	return response.Body(), nil
}
