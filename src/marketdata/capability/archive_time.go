package capability

import (
	"strings"
	"time"

	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/contract"
)

// normalizeArchiveTimestamp accepts persisted timestamps whose offset identifies
// an instant. Older GORM rows can contain time.Time.String's monotonic suffix.
func normalizeArchiveTimestamp(raw string, location *time.Location) (string, bool) {
	value, _, _ := strings.Cut(strings.TrimSpace(raw), " m=")
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05Z07:00", "2006-01-02 15:04:05 -0700 MST"} {
		if parsed, err := time.Parse(layout, value); err == nil {
			if parsed.IsZero() {
				return "", false
			}
			return parsed.In(location).Format(contract.AsOfDateTimeLayout), true
		}
	}
	return "", false
}
