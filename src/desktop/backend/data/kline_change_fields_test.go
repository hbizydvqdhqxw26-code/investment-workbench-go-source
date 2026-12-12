package data

import "testing"

func TestPopulateKLineChangeFieldsFillsMissingWithoutMutatingPreCloseOrUpstream(t *testing.T) {
	rows := []KLineData{
		{Day: "2026-11-27", Open: "19.02", High: "20.9", Low: "19", Close: "20.9"},
		{Day: "2026-11-30", Open: "22.99", High: "22.99", Low: "22.99", Close: "22.99"},
		{Day: "2026-12-01", Open: "24", High: "25.29", Low: "23.68", Close: "23.8"},
		{Day: "2026-12-02", Open: "24", High: "24.5", Low: "23.5", Close: "24.2", ChangePercent: "1.69", ChangeValue: "0.40"},
	}

	PopulateKLineChangeFields(rows, 19.0, "qfq")

	if rows[0].ChangePercent != "10.00" || rows[0].ChangeValue != "1.90" {
		t.Fatalf("bar[0] from priorClose = %q / %q, want 10.00 / 1.90", rows[0].ChangePercent, rows[0].ChangeValue)
	}
	if rows[1].ChangePercent != "10.00" || rows[1].ChangeValue != "2.09" {
		t.Fatalf("bar[1] = %q / %q, want 10.00 / 2.09", rows[1].ChangePercent, rows[1].ChangeValue)
	}
	if rows[2].ChangePercent != "3.52" || rows[2].ChangeValue != "0.81" {
		t.Fatalf("bar[2] sh600410 = %q / %q, want 3.52 / 0.81", rows[2].ChangePercent, rows[2].ChangeValue)
	}
	if rows[3].ChangePercent != "1.69" || rows[3].ChangeValue != "0.40" {
		t.Fatalf("upstream values overwritten: %q / %q", rows[3].ChangePercent, rows[3].ChangeValue)
	}
	for i, bar := range rows {
		if bar.PreClose != "" {
			t.Fatalf("bar[%d] PreClose unexpectedly mutated to %q", i, bar.PreClose)
		}
	}
}

func TestPopulateKLineChangeFieldsSkipsNonPositiveQFQPrevClose(t *testing.T) {
	rows := []KLineData{
		{Day: "2010-01-04", Open: "-0.50", High: "-0.40", Low: "-0.60", Close: "-0.45"},
		{Day: "2010-01-05", Open: "-0.45", High: "0.10", Low: "-0.50", Close: "0.05"},
		{Day: "2010-01-06", Open: "0.05", High: "0.06", Low: "0.05", Close: "0.055"},
	}

	PopulateKLineChangeFields(rows, 0, "qfq")

	if rows[0].ChangePercent != "" || rows[1].ChangePercent != "" {
		t.Fatalf("negative/zero prevClose should leave ChangePercent empty: bar0=%q bar1=%q", rows[0].ChangePercent, rows[1].ChangePercent)
	}
	if rows[2].ChangePercent != "10.00" {
		t.Fatalf("bar[2] = %q, want 10.00", rows[2].ChangePercent)
	}
}

func TestPopulateKLineChangeFieldsDoesNotMixRawPreCloseWithAdjustedClose(t *testing.T) {
	rows := []KLineData{
		{Day: "2026-11-30", Open: "10.00", High: "10.50", Low: "9.80", Close: "10.20", RawClose: "20.40", PreClose: "20.00"},
		{Day: "2026-12-01", Open: "10.20", High: "11.22", Low: "10.10", Close: "11.22", RawClose: "22.44", PreClose: "20.40"},
	}

	PopulateKLineChangeFields(rows, 0, "qfq")

	if rows[0].ChangePercent != "" {
		t.Fatalf("adjusted bar[0] must not compare adjusted close against raw PreClose: got %q", rows[0].ChangePercent)
	}
	if rows[1].ChangePercent != "10.00" {
		t.Fatalf("adjusted bar[1] should use previous adjusted close: got %q, want 10.00", rows[1].ChangePercent)
	}
}
