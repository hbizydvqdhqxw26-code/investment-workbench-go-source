package market

import "regexp"

const MinuteSparkLimit = 40

type MinutePoint struct {
	Time   string   `json:"time"`
	Price  *float64 `json:"price"`
	Volume *float64 `json:"volume"` // 该分钟成交量（手），不是截至该分钟的累计量
}

type MinuteSpark struct {
	Code     string        `json:"code"`
	Date     string        `json:"date"`
	PreClose float64       `json:"pre_close"`
	Points   []MinutePoint `json:"points"`
	// Provider 这一只实际用的在线源（腾讯 / 东财），逐券保留来源。
	Provider  string `json:"provider,omitempty"`
	Stale     bool   `json:"stale,omitempty"`
	FetchedAt string `json:"fetched_at,omitempty"`
}

type MinuteSparks struct {
	Items      []MinuteSpark     `json:"items"`
	Errors     map[string]string `json:"errors,omitempty"`
	FetchedAt  string            `json:"fetched_at"`
	TradeDate  string            `json:"trade_date"`
	Stale      bool              `json:"stale,omitempty"`
	RetryError string            `json:"retry_error,omitempty"`
}

var minuteClock = regexp.MustCompile("^(0[0-9]|1[0-9]|2[0-3]):[0-5][0-9]$")
