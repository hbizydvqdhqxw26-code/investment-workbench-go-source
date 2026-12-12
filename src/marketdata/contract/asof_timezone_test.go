package contract

import "testing"

func TestNormalizeAsOfShanghaiOffset(t *testing.T) {
	for input, want := range map[string]string{
		"2026-11-26T10:05:29-05:00": "2026-11-26 23:05:29",
		"2026-11-26T23:05:29Z":      "2026-11-27 07:05:29",
	} {
		if got, _, ok := NormalizeAsOfDetail(input, "", ""); !ok || got != want {
			t.Errorf("%s: got %q (ok=%t), want %q", input, got, ok, want)
		}
	}
}
