package main

import "testing"

func TestExperience(t *testing.T) {
	for _, tc := range []struct {
		snr                             int
		rate                            uint64
		penalty, score, reason, anomaly int
	}{
		{30, 540000, 0, 100, 0, 0}, {10, 400000, 0, 65, 1, 0}, {4, 540000, 0, 0, 1, 1},
		{30, 12000, 0, 25, 2, 2}, {30, 400000, 60, 40, 16, 16}, {20, 0, 0, 95, 1, 0},
	} {
		sta := map[string]any{"rssi": tc.snr, "tx_rate": tc.rate}
		score, ok := experience(sta, tc.penalty)
		if !ok || score != tc.score || sta["satisfaction_reason"] != tc.reason || sta["anomalies"] != tc.anomaly {
			t.Fatal(tc, sta)
		}
	}
	if _, ok := experience(map[string]any{}, 0); ok {
		t.Fatal("score without SNR")
	}
}

func TestExperienceWindow(t *testing.T) {
	var a airCounters
	client := map[string]any{"mac": "a", "rssi": 30}
	sample := func(now int64, tx, packets, failed uint64) int {
		a.previous = map[string]retries{"a": {tx: tx, packets: packets, failed: failed}}
		return a.quality(now, []map[string]any{client}).mean()
	}
	if sample(1, 100, 100, 2) != 100 || sample(60, 150, 150, 3) != 100 || sample(61, 150, 150, 3) != 66 || sample(70, 151, 160, 3) != 66 {
		t.Fatal("bad retry window", a.windows)
	}
	if sample(71, 0, 0, 0) != 100 || sample(131, 25, 75, 0) != 100 {
		t.Fatal("bad reset or boundary", a.windows)
	}
	if a.quality(132, nil).mean() != -1 || len(a.windows) != 0 {
		t.Fatal("retained departed client")
	}
}
