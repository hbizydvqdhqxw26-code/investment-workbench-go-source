package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestMarketHistoryCommandsRejectMissingAndUnrecognizedArguments(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"breadth-probe", "--source", "tdx-daily-package"}, "--date"},
		{[]string{"index-probe", "--date", "2026-11-20"}, "--symbol"},
		{[]string{"index-probe", "--date", "2026-11-20", "--symbol", "sh000001", "extra"}, "extra"},
	} {
		var stdout, stderr bytes.Buffer
		err := run(t.Context(), tc.args, &stdout, &stderr)
		if err == nil || !strings.Contains(err.Error(), tc.want) || stdout.Len() != 0 {
			t.Fatalf("run %v: err=%v output=%q, want error mentioning %q and no output", tc.args, err, stdout.String(), tc.want)
		}
	}
}
