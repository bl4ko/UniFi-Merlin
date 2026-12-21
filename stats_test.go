package main

import "testing"

func TestSeparateClientAndBackhaulCounters(t *testing.T) {
	const data = " eth6: 999 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16\n wl1.1: 5368709120 20 1 4 0 0 0 6 456 12 0 5 0 0 0 0"
	row := interfaceStats(data, "wl1.1")
	if row["rx_bytes"] != uint64(5368709120) || row["tx_packets"] != uint64(12) || row["tx_dropped"] != uint64(5) || row["rx_dropped"] != uint64(4) {
		t.Fatal(row)
	}
	if interfaceStats(data, "eth5") != nil || interfaceStats("eth5: 1 2", "eth5") != nil {
		t.Fatal("invented missing traffic")
	}
}

func TestRetryCounters(t *testing.T) {
	var a airCounters
	client := func(mac string, n uint64) map[string]any {
		return map[string]any{"mac": mac, "wifi_tx_success": 10 * n, "tx_retries": 2 * n, "rx_retries": 3 * n, "wifi_tx_dropped": n, "signal": -65}
	}
	first := client("a", 2)
	rows := []map[string]any{first, client("b", 1)}
	stats := a.sample(rows)
	if stats["tx_retries"] != uint64(6) || stats["wifi_tx_attempts"] != uint64(36) || stats["wifi_tx_dropped"] != uint64(3) || stats["avg_client_signal"] != -65 {
		t.Fatal(stats)
	}
	for _, step := range []struct {
		clients []map[string]any
		want    uint64
	}{
		{rows, 6}, {[]map[string]any{client("a", 3)}, 8}, {nil, 8}, {[]map[string]any{client("b", 4)}, 16}, {[]map[string]any{client("b", 1)}, 18},
	} {
		got := a.sample(step.clients)
		if got["tx_retries"] != step.want {
			t.Fatal(got)
		}
	}
}

func TestBroadcomAirtime(t *testing.T) {
	const head = "version: 2\nchanspec tx inbss obss nocat nopkt doze txop goodtx badtx glitch badplcp knoise idle timestamp\n"
	got := utilization(head + "0xd024 1 2 3 1 0 0 96 1 0 0 0 -89 100 31343993")
	if got["cu_total"] != 7 || got["cu_self_rx"] != 2 || got["cu_interf"] != 4 {
		t.Fatal(got)
	}
	if utilization("wl: Unsupported") != nil || utilization(head+"0xd024 1 2") != nil {
		t.Fatal("accepted incomplete observation")
	}
}

func TestCPU(t *testing.T) {
	got, err := cpuSample("cpu  8745 0 29626 879671 1 0 377 0 0 0\ncpu0 12")
	if err != nil || got.idle != 879672 || got.total != 918420 {
		t.Fatal(got, err)
	}
	if _, err := cpuSample("cpu0 0 0"); err == nil {
		t.Fatal("accepted malformed sample")
	}
}

func TestSpectrumSample(t *testing.T) {
	for _, tc := range []struct {
		spec     string
		ch, freq int
	}{{"0x1006", 6, 2437}, {"0xd024", 36, 5180}, {"0xd826", 0, 0}} {
		got := utilization("chanspec tx inbss obss nocat nopkt knoise\n" + tc.spec + " 2 3 4 0 1 -89")
		rows, ok := got["spectrum_table"].([]map[string]int)
		if tc.ch == 0 {
			if ok {
				t.Fatal("unsupported chanspec reported")
			}
			continue
		}
		if !ok || len(rows) != 1 || rows[0]["channel"] != tc.ch || rows[0]["center_freq"] != tc.freq || rows[0]["width"] != 20 || rows[0]["utilization"] != 10 || rows[0]["interference"] != -89 {
			t.Fatal(rows)
		}
	}
}
