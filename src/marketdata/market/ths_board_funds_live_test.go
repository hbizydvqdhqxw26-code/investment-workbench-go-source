//go:build live

package market

import (
	"testing"
)

func TestTHSBoardFundsPublicPagesLive(t *testing.T) {
	for _, kind := range []string{"industry", "concept"} {
		t.Run(kind, func(t *testing.T) {
			rows, err := FetchTHSBoardFundRanking(t.Context(), kind)
			if err != nil {
				t.Fatal(err)
			}
			if len(rows) <= thsBoardFundsPageSize || rows[len(rows)-1].Rank != len(rows) {
				t.Fatalf("incomplete ranking: %d entries", len(rows))
			}
			t.Logf("%s: %d distinct boards", kind, len(rows))
		})
	}
	ids, err := FetchTHSConceptBoardIDs(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := ids["309000"]; got != "886008.TI" {
		t.Fatalf("concept directory resolved 309000 to %q", got)
	}
	code, err := FetchTHSConceptBoardID(t.Context(), "307940")
	if err != nil || code != "886042.TI" {
		t.Fatalf("concept detail resolved 307940 to %q: %v", code, err)
	}
}
