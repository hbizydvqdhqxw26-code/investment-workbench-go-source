package market

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/go-resty/resty/v2"
)

const (
	QuoteProviderTencent    = "腾讯"
	QuoteProviderSina       = "新浪"
	TencentSecurityQuoteURL = "https://qt.gtimg.cn/"
	SinaSecurityQuoteURL    = "https://hq.sinajs.cn/"
)

var quoteWireCode = regexp.MustCompile(`^[a-z][a-z0-9_]{1,23}$`)
var tencentAssignment = regexp.MustCompile(`(?s)^v_(?:r_)?([a-z0-9_]+)\s*=\s*"([^"]*)"$`)
var sinaAssignment = regexp.MustCompile(`(?s)^var\s+hq_str_([a-z0-9_]+)\s*=\s*"([^"]*)"$`)

// NormalizeQuoteCode uses C02 for the mainland, then accepts the explicit Hong
// Kong or US symbols already understood by the desktop quote providers.
func QuoteProvider(code string) string {
	code = strings.ToLower(code)
	if strings.HasPrefix(code, "hk") || strings.HasPrefix(code, "sh") || strings.HasPrefix(code, "sz") ||
		strings.HasPrefix(code, "bj") || strings.HasPrefix(code, "92") {
		return QuoteProviderTencent
	}
	return QuoteProviderSina
}

func QuoteCodesByProvider(codes []string, provider string) []string {
	out := make([]string, 0, len(codes))
	for _, code := range codes {
		if QuoteProvider(code) == provider {
			out = append(out, code)
		}
	}
	return out
}

type SecurityQuote struct {
	Code      string
	Provider  string
	Currency  string
	Index     bool
	Fields    map[string]string
	FetchedAt time.Time
}

type SecurityQuoteBatch struct {
	Rows           []SecurityQuote
	Empty          map[string]time.Time
	EmptyProviders map[string]string
	Errors         map[string]error
	ProviderErrors map[string]error
}

type securityQuoteEgressKey struct{}

// ReadSecurityQuotes groups explicit wire symbols and reads each provider at
// most once. Empty is populated only from a provider's explicit empty marker.
func ReadSecurityQuotes(ctx context.Context, client *resty.Client, codes []string) SecurityQuoteBatch {
	out := SecurityQuoteBatch{
		Rows: []SecurityQuote{}, Empty: map[string]time.Time{}, EmptyProviders: map[string]string{},
		Errors: map[string]error{}, ProviderErrors: map[string]error{},
	}
	seen := map[string]bool{}
	valid := make([]string, 0, len(codes))
	for _, code := range codes {
		if seen[code] {
			continue
		}
		seen[code] = true
		if !quoteWireCode.MatchString(code) {
			out.Errors[code] = fmt.Errorf("证券报价代码不可识别")
			continue
		}
		valid = append(valid, code)
	}
	if len(valid) == 0 {
		return out
	}
	for _, provider := range []string{QuoteProviderTencent, QuoteProviderSina} {
		group := QuoteCodesByProvider(valid, provider)
		if len(group) == 0 {
			continue
		}
		raw, at, err := readSecurityQuoteBody(ctx, client, provider, group)
		if err != nil {
			out.ProviderErrors[provider] = err
			for _, code := range group {
				out.Errors[code] = err
			}
			continue
		}
		addSecurityQuoteRows(&out, provider, group, raw, at)
	}
	var fallback []string
	for _, code := range valid {
		if out.Errors[code] != nil && (strings.HasPrefix(code, "sh") || strings.HasPrefix(code, "sz") ||
			strings.HasPrefix(code, "bj") || strings.HasPrefix(code, "92")) {
			fallback = append(fallback, code)
		}
	}
	if len(fallback) > 0 {
		raw, at, err := readSecurityQuoteBody(ctx, client, QuoteProviderSina, fallback)
		if err != nil {
			out.ProviderErrors[QuoteProviderSina] = err
			for _, code := range fallback {
				out.Errors[code] = err
			}
		} else {
			for _, code := range fallback {
				delete(out.Errors, code)
			}
			addSecurityQuoteRows(&out, QuoteProviderSina, fallback, raw, at)
			for code := range out.Empty {
				delete(out.Errors, code)
			}
			for _, row := range out.Rows {
				delete(out.Errors, row.Code)
			}
		}
	}
	return out
}

func readSecurityQuoteBody(ctx context.Context, client *resty.Client, provider string, codes []string) (string, time.Time, error) {
	if client == nil {
		client = marketSourceClient
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	ctx = context.WithValue(ctx, securityQuoteEgressKey{}, true)
	ep, ref := SinaSecurityQuoteURL, "https://finance.sina.com.cn/"
	req := client.R().SetContext(ctx).SetResponseBodyLimit(8<<20).SetHeader("User-Agent", omUA)
	n := time.Now().Unix()
	if provider == QuoteProviderTencent {
		ep, ref = TencentSecurityQuoteURL, "https://gu.qq.com/"
		wireCodes := append([]string(nil), codes...)
		for i, code := range wireCodes {
			if strings.HasPrefix(code, "hk") {
				wireCodes[i] = "r_" + code
			}
		}
		req.SetQueryParams(map[string]string{"_": fmt.Sprint(n), "q": strings.Join(wireCodes, ",")})
	} else {
		// The path-style Sina request is the same route used by the desktop.
		ep += fmt.Sprintf("rn=%d&list=%s", n, strings.Join(codes, ","))
	}
	// 键用代码列表（URL 里带时间戳）；带原始返回记录钩子时（全市场行情收盘日）存进输入列。
	body, err := recordedFetch(ctx, "quotes."+provider, strings.Join(codes, ","), func(context.Context) ([]byte, error) {
		resp, err := req.SetHeader("Referer", ref).Get(ep)
		if err != nil {
			return nil, err
		}
		if !resp.IsSuccess() {
			return nil, fmt.Errorf("%s报价响应 HTTP %d", provider, resp.StatusCode())
		}
		if len(resp.Body()) == 0 {
			return nil, fmt.Errorf("%s报价响应长度异常", provider)
		}
		return resp.Body(), nil
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return DecodeGB18030(body), time.Now().In(TradingLocation), nil
}

func addSecurityQuoteRows(out *SecurityQuoteBatch, provider string, group []string, raw string, at time.Time) {
	if out.Empty == nil {
		out.Empty = map[string]time.Time{}
	}
	if out.EmptyProviders == nil {
		out.EmptyProviders = map[string]string{}
	}
	if out.Errors == nil {
		out.Errors = map[string]error{}
	}
	isTencent := provider == QuoteProviderTencent
	pattern := sinaAssignment
	if isTencent {
		pattern = tencentAssignment
	}
	expected := map[string]bool{}
	for _, code := range group {
		expected[code] = true
	}
	seen := map[string]bool{}
	for _, line := range strings.Split(raw, ";") {
		line = strings.TrimSpace(line)
		fields := pattern.FindStringSubmatch(line)
		if len(fields) == 0 || !expected[fields[1]] {
			continue
		}
		code, payload := fields[1], fields[2]
		if seen[code] {
			out.Errors[code] = fmt.Errorf("%s重复返回同一证券代码", provider)
			delete(out.Empty, code)
			delete(out.EmptyProviders, code)
			continue
		}
		seen[code] = true
		if payload == "" {
			out.Empty[code] = at
			out.EmptyProviders[code] = provider
			continue
		}
		row, err := parseSecurityQuote(code, provider, payload)
		if err != nil {
			out.Errors[code] = err
			continue
		}
		row.FetchedAt = at
		out.Rows = append(out.Rows, row)
	}
	for _, code := range group {
		if seen[code] {
			continue
		}
		if isTencent && strings.TrimSpace(raw) == `v_pv_none_match="1";` {
			out.Empty[code] = at
			out.EmptyProviders[code] = provider
			continue
		}
		out.Errors[code] = fmt.Errorf("%s响应未确认该证券的报价或空结果", provider)
	}
	// Duplicates invalidate only the affected symbol, including its first row.
	rows := out.Rows[:0]
	for _, row := range out.Rows {
		if out.Errors[row.Code] == nil {
			rows = append(rows, row)
		}
	}
	out.Rows = rows
}

// ParseTencentSecurityQuote and ParseSinaSecurityQuote also serve the former
// data package parser functions, whose callers expect a single legacy row.
func ParseTencentSecurityQuote(line string) (SecurityQuote, error) {
	return parseQuoteAssignment(tencentAssignment, QuoteProviderTencent, line)
}

func ParseSinaSecurityQuote(line string) (SecurityQuote, error) {
	return parseQuoteAssignment(sinaAssignment, QuoteProviderSina, line)
}

func parseQuoteAssignment(pattern *regexp.Regexp, provider, line string) (SecurityQuote, error) {
	fields := pattern.FindStringSubmatch(strings.TrimSuffix(strings.TrimSpace(line), ";"))
	if len(fields) == 0 || fields[2] == "" {
		return SecurityQuote{}, fmt.Errorf("%s报价行没有有效的证券代码或数据", provider)
	}
	return parseSecurityQuote(fields[1], provider, fields[2])
}

func SecurityQuoteEndpoint(provider string) string {
	if provider == QuoteProviderTencent {
		return TencentSecurityQuoteURL
	}
	return SinaSecurityQuoteURL
}

func SecurityLevelVolumeHands(volume float64, provider string) float64 {
	if provider == QuoteProviderTencent {
		return volume
	}
	return volume / 100
}
