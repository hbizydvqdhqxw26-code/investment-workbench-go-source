package market

import "testing"

func TestTencentMinuteRejectsAnotherPeriodAndPreservesTimeAndLots(t *testing.T) {
	raw := []byte(`{"code":0,"data":{"sh600519":{"m5":[["202611130935","1430.10","1435.26","1435.27","1430.10","2521.00",{},"2.02"],["202611130940","1435.26","1436","1437","1434","0"]]}}}`)
	got, err := parseTencentMinuteRaw(raw, "sh600519", "m5")
	if err != nil || len(got) != 2 || got[0].Time != "2026-11-13 09:35" || got[0].VolumeHands == nil || *got[0].VolumeHands != 2521 || *got[1].VolumeHands != 0 {
		t.Fatalf("invalid native data: %+v (%v)", got, err)
	}
	if _, err = parseTencentMinuteRaw(raw, "sh600519", "m15"); err == nil {
		t.Fatal("accepted fallback to another series")
	}
	wrong := []byte(`{"code":0,"data":{"sh600519":{"m5":[["202611121500","1","2","3","1","100"],["202611131500","1","2","3","1","200"]]}}}`)
	if _, err = parseTencentMinuteRaw(wrong, "sh600519", "m5"); err == nil {
		t.Fatal("accepted a mislabeled daily series")
	}
	wrong = []byte(`{"code":0,"data":{"sh600519":{"m5":[["202611130935","1","2","3","1","100"],["202611130940","1","2","3","1","200"],["202611130946","1","2","3","1","200"]]}}}`)
	if _, err = parseTencentMinuteRaw(wrong, "sh600519", "m5"); err == nil {
		t.Fatal("accepted wrong cadence despite a matching m5 branch")
	}
	single := []byte(`{"code":0,"data":{"sh600519":{"m5":[["202611131500","1","2","3","1","100"]]}}}`)
	if got, err = parseTencentMinuteRaw(single, "sh600519", "m5"); err != nil || len(got) != 1 {
		t.Fatalf("an explicit native period can prove a single row: %+v, %v", got, err)
	}
}

func TestKLineMinuteIdentityHandlesLunchAndMissingBars(t *testing.T) {
	stamps := []string{"2026-11-13 10:30", "2026-11-13 11:30", "2026-11-13 14:00", "2026-11-13 15:00"}
	if !HasKLineMinuteIdentity(stamps, "60") || HasKLineMinuteIdentity(stamps, "30") || HasKLineMinuteIdentity(stamps, "101") {
		t.Fatal("wrong interval identity")
	}
	if HasKLineMinuteIdentity([]string{"2026-11-13 09:35", "2026-11-13 09:35"}, "5") || HasKLineMinuteIdentity([]string{"2026-11-13"}, "5") {
		t.Fatal("accepted duplicate or dateless minute")
	}
	if HasKLineMinuteIdentity([]string{"2026-11-13 15:00"}, "5") || HasKLineMinuteIdentity([]string{
		"2026-11-13 09:35", "2026-11-13 09:40", "2026-11-13 09:46", "2026-11-13 09:51",
	}, "5") {
		t.Fatal("accepted generic singleton or mixed minute cadence")
	}
	if !HasKLineMinuteIdentity([]string{
		"2026-11-12 14:55", "2026-11-12 15:00", "2026-11-13 09:35", "2026-11-13 09:45", "2026-11-13 13:05", "2026-11-13 13:10",
	}, "5") {
		t.Fatal("rejected valid lunch, overnight and missing-bar spacing")
	}
}
