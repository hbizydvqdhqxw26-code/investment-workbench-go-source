package capability

import (
	"encoding/json"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

type Packet struct {
	Layer        string             `json:"layer"`
	Provider     *string            `json:"provider"`
	Projection   string             `json:"projection"`
	Params       map[string]any     `json:"params"`
	AsOf         *string            `json:"as_of"`
	FetchedAt    *string            `json:"fetched_at"`
	Status       string             `json:"status"`
	Issues       []contract.Issue   `json:"issues,omitempty"`
	Tried        []contract.Attempt `json:"tried,omitempty"`
	Errors       map[string]string  `json:"errors"`
	Note         *string            `json:"note"`
	Units        map[string]string  `json:"units,omitempty"`
	Truncated    *bool              `json:"truncated,omitempty"`
	HasMore      *bool              `json:"has_more,omitempty"`
	NextCursor   *string            `json:"next_cursor,omitempty"`
	TotalRows    *int               `json:"total_rows,omitempty"`
	ReturnedRows *int               `json:"returned_rows,omitempty"`
	Data         *Result            `json:"data"`
}
type Result struct {
	CurrentState any      `json:"current_state"`
	Process      any      `json:"process"`
	Evidence     any      `json:"evidence"`
	Gaps         []string `json:"gaps"`
}

func (p Packet) JSON() ([]byte, error) {
	raw, err := json.Marshal(p)
	if err == nil {
		err = contract.ValidatePacket(raw)
	}
	return raw, err
}
func text(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
func normalizedTime(raw, day string) *string {
	s, ok := contract.NormalizeAsOf(raw, day, "")
	if !ok {
		return nil
	}
	return &s
}
