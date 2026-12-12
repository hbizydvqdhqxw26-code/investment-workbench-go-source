package capability

import (
	"runtime"
	"testing"
)

func TestM4aDailyPreparationCommandQuotesArguments(t *testing.T) {
	args := []string{"screen", "scan", "--spec-file", "query's file[*].json", "--expr", "#literal", "--data-dir", `one\two`}
	want := `guanlan-data data prepare -- screen scan --spec-file 'query'\''s file[*].json' --expr '#literal' --data-dir 'one\two'`
	if runtime.GOOS == "windows" {
		want = `guanlan-data data prepare -- screen scan --spec-file 'query''s file[*].json' --expr '#literal' --data-dir 'one\two'`
	}
	if got := dailyPreparationCommand(args); got != want {
		t.Fatalf("prepare command = %q, want %q", got, want)
	}
}
