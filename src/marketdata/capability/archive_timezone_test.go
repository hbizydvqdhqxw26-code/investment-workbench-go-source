package capability

import "testing"

func TestPolicyNewsFetchedAtShanghai(t *testing.T) {
	for _, raw := range []string{"2026-11-26T10:05:29-05:00", "2026-11-26 10:05:29.123 -0500 EST m=+1.234"} {
		if got := policyNewsFetchedAt(raw); got == nil || *got != "2026-11-26 23:05:29" {
			t.Errorf("failed to normalize %q: %v", raw, got)
		}
	}
}
