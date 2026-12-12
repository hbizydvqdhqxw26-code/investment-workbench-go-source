package resolve

import (
	"bytes"
	"context"
	"fmt"
	"strings"
)

// Recompress rewrites historical TEXT/base64 and plaintext payloads to the same
// single gzip BLOB as Put. Call inside a transaction to roll back on corruption.
// Metadata (including UpdatedAt, finalized and formula basis) is left intact.
func (s *GormStore) Recompress(ctx context.Context) (int64, error) {
	if s.readOnly {
		return 0, ErrNoStore
	}
	dao, err := s.db()
	if err != nil {
		return 0, err
	}
	var changed, last int64
	for {
		var rows []struct {
			RowID   int64 `gorm:"column:rowid"`
			Dataset string
			Payload []byte
			Kind    string
		}
		if err := dao.WithContext(ctx).Raw("SELECT rowid, dataset, payload, typeof(payload) AS kind FROM resolve_records WHERE rowid > ? ORDER BY rowid LIMIT 64", last).Scan(&rows).Error; err != nil {
			return changed, err
		}
		if len(rows) == 0 {
			return changed, nil
		}
		for _, row := range rows {
			plain, err := decodeStoredPayload(row.Payload, strings.HasPrefix(row.Dataset, "raw."))
			if err != nil {
				return changed, fmt.Errorf("record rowid=%d: %w", row.RowID, err)
			}
			packed, err := compressPayload(plain)
			if err != nil {
				return changed, err
			}
			if row.Kind != "blob" || !bytes.Equal(packed, row.Payload) {
				res := dao.WithContext(ctx).Exec("UPDATE resolve_records SET payload=? WHERE rowid=?", packed, row.RowID)
				if res.Error != nil {
					return changed, res.Error
				}
				if res.RowsAffected != 1 {
					return changed, fmt.Errorf("record rowid=%d disappeared", row.RowID)
				}
				changed++
			}
			last = row.RowID
		}
	}
}
