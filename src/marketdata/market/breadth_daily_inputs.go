package market

import "math"

// marketBreadthAmount sums the amounts of the same traded securities included in breadth.
func marketBreadthAmount(rows []MarketSnapshotRow) *float64 {
	var sum float64
	var any bool
	for i := range rows {
		row := &rows[i]
		if !msTraded(row) || row.ChangePct == nil {
			continue
		}
		if row.Amount == nil || *row.Amount < 0 || math.IsNaN(*row.Amount) || math.IsInf(*row.Amount, 0) {
			return nil
		}
		sum += *row.Amount
		any = true
	}
	if !any {
		return nil
	}
	return &sum
}
