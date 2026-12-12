package market

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"strings"
	"sync"

	"github.com/tidwall/gjson"
)

const eastmoneyBoardRosterURL = "https://data.eastmoney.com/dataapi/bkzj/getbkzj"
const EastmoneyBoardQuoteSource = "东财板块名单及实时行情"
const eastmoneyBoardRosterSource = "东财板块名单"

func readEastmoneyGetbkzj(ctx context.Context, get JSONGetter, filter, fields string, dst any) error {
	query := url.Values{"code": {filter}, "key": {fields}}
	body, err := get(ctx, eastmoneyBoardRosterURL+"?"+query.Encode(), "https://data.eastmoney.com/")
	if err != nil {
		return err
	}
	if !gjson.GetBytes(body, "data.diff").IsArray() {
		return fmt.Errorf("东财 getbkzj 缺失 data.diff")
	}
	return decodeEastmoneyClist(body, dst)
}

// getbkzj prices use f152's decimal precision. Its percentages and ratios
// always use hundredths, while counts, amounts and Unix seconds are unscaled.
func getbkzjPriceDivisor(raw any) float64 {
	if digits := boardFptr(raw); digits != nil && *digits >= 0 && *digits <= 308 && *digits == math.Trunc(*digits) {
		return math.Pow10(int(*digits))
	}
	return 100
}

func boardScaledNumber(raw any, divisor float64) *float64 {
	if value := boardFptr(raw); value != nil {
		n := *value / divisor
		return &n
	}
	return nil
}

type eastmoneyBoardMember struct {
	Code    string `json:"f12"`
	Market  *int   `json:"f13"`
	Name    string `json:"f14"`
	Change  any    `json:"f3"`
	MainNet any    `json:"f62"`
}

func (m eastmoneyBoardMember) secid() string {
	if m.Market == nil || m.Code == "" {
		return ""
	}
	return fmt.Sprintf("%d.%s", *m.Market, m.Code)
}

func eastmoneyBoardRoster(ctx context.Context, filter, key string) ([]eastmoneyBoardMember, int, error) {
	query := url.Values{"code": {filter}, "key": {key}}
	ctx, cancel := context.WithTimeout(ctx, marketRequestTimeout)
	defer cancel()
	body, err := marketJSONGet(ctx, eastmoneyBoardRosterURL+"?"+query.Encode(), "https://data.eastmoney.com/")
	if err != nil {
		return nil, 0, err
	}
	var resp struct {
		Data struct {
			Total int                    `json:"total"`
			Diff  []eastmoneyBoardMember `json:"diff"`
		} `json:"data"`
	}
	if err := decodeEastmoneyClist(body, &resp); err != nil {
		return nil, 0, err
	}
	seen := make(map[string]bool, len(resp.Data.Diff))
	members := make([]eastmoneyBoardMember, 0, len(resp.Data.Diff))
	for _, member := range resp.Data.Diff {
		secid := member.secid()
		if secid != "" && !seen[secid] {
			members = append(members, member)
			seen[secid] = true
		}
	}
	if len(members) != resp.Data.Total {
		return members, resp.Data.Total, fmt.Errorf("东财名单报 %d 行，实际取得 %d 个唯一标的", resp.Data.Total, len(members))
	}
	return members, resp.Data.Total, nil
}

// eastmoneyBoardQuotes 按源市场号和代码联接实时行情。名单接口的数字比例不同，
// 仅用于确认成员身份和总数，实时字段由同一个 ulist 投影提供。
func eastmoneyBoardQuotes(ctx context.Context, members []eastmoneyBoardMember, fields string) ([]json.RawMessage, error) {
	const batchSize = 200
	n := (len(members) + batchSize - 1) / batchSize
	results := make([][]json.RawMessage, n)
	errs := make([]error, n)
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range n {
		chunk := members[i*batchSize:]
		if len(chunk) > batchSize {
			chunk = chunk[:batchSize]
		}
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				errs[i] = ctx.Err()
				return
			}
			results[i], errs[i] = eastmoneyBoardQuoteBatch(ctx, chunk, fields)
		})
	}
	wg.Wait()
	rows := make([]json.RawMessage, 0, len(members))
	var failures []string
	for i, part := range results {
		rows = append(rows, part...)
		if errs[i] != nil {
			failures = append(failures, fmt.Sprintf("行情第 %d 批：%v", i+1, errs[i]))
		}
	}
	if len(failures) > 0 {
		return rows, fmt.Errorf("%s", strings.Join(failures, "；"))
	}
	return rows, nil
}

func eastmoneyBoardQuoteBatch(ctx context.Context, members []eastmoneyBoardMember, fields string) ([]json.RawMessage, error) {
	ids := make([]string, 0, len(members))
	requested := make(map[string]bool, len(members))
	for _, member := range members {
		id := member.secid()
		ids = append(ids, id)
		requested[id] = true
	}
	u := "https://push2.eastmoney.com/api/qt/ulist.np/get?fltt=2&invt=2&fields=" + fields + "&secids=" + strings.Join(ids, ",")
	body, err := msOnlineGet(ctx, u)
	if err != nil {
		return nil, err
	}
	diff := gjson.GetBytes(body, "data.diff")
	if !diff.IsArray() {
		return nil, fmt.Errorf("东财行情返回没有 data.diff")
	}
	rows := make([]json.RawMessage, 0, len(members))
	for _, row := range diff.Array() {
		market := row.Get("f13")
		if market.Type != gjson.Number {
			continue
		}
		id := fmt.Sprintf("%d.%s", market.Int(), row.Get("f12").String())
		if requested[id] {
			rows = append(rows, json.RawMessage(row.Raw))
			delete(requested, id)
		}
	}
	if len(requested) > 0 {
		return rows, fmt.Errorf("东财行情回包缺 %d/%d 个标的", len(requested), len(members))
	}
	return rows, nil
}
