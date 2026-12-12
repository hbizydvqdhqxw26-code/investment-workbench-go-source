// Research-only executable: call the pinned product engine without modifying it.
package main

import (
	"encoding/json"
	"fmt"
	"github.com/hbizydvqdhqxw26-code/investment-workbench-go/src/marketdata/screener"
	"math"
	"os"
)

func main() {
	var input []map[string]*float64
	if err := json.NewDecoder(os.Stdin).Decode(&input); err != nil {
		panic(err)
	}
	bars := make([]screener.BarInput, len(input))
	for i, r := range input {
		get := func(k string) float64 {
			if p := r[k]; p != nil {
				return *p
			}
			return math.NaN()
		}
		raw := get("raw_close")
		if math.IsNaN(raw) {
			raw = get("close")
		}
		bars[i] = screener.BarInput{Date: fmt.Sprintf("%06d", i), Open: get("open"), High: get("high"), Low: get("low"), Close: get("close"), RawClose: raw, RawOpen: get("open"), PrevClose: get("prev_close"), Volume: get("volume"), Amount: get("amount"), Turnover: math.NaN()}
	}
	calc := screener.NewSeriesFromBars("sh600000", bars).SourceIndicators()
	out := map[string][]*float64{}
	for k, values := range calc {
		out[k] = make([]*float64, len(values))
		for i, v := range values {
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				x := v
				out[k][i] = &x
			}
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		panic(err)
	}
}
