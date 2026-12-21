package main

import "testing"

func TestChannelWidth(t *testing.T) {
	for _, tc := range []struct {
		line          string
		width, center int
	}{
		{"\tChanspec: 2.4GHz channel 6 20MHz (0x1006)", 20, 6},
		{"\tChanspec: 5GHz channel 38 40MHz (0xd826)", 40, 38},
		{"Primary channel: 36", 0, 0},
	} {
		if width, center := channelWidth(tc.line); width != tc.width || center != tc.center {
			t.Fatal(width, center)
		}
	}
}

func TestStationInfo(t *testing.T) {
	info := " in network 722 seconds\n tx total bytes: 5368709120\n rx data bytes: 123\n rate of last tx pkt: 243000 kbps - 81000 kbps\n"
	if stationInfo(info+"state: AUTHENTICATED ASSOCIATED") != nil {
		t.Fatal("reported unauthorised station")
	}
	row := stationInfo(info + "state: AUTHENTICATED ASSOCIATED AUTHORIZED")
	if row["tx_bytes"] != uint64(5368709120) || row["rx_bytes"] != uint64(123) || row["tx_rate"] != uint64(243000) || row["uptime"] != 722 {
		t.Fatal(row)
	}
}

func TestClientPHYAndUnicastRetryRate(t *testing.T) {
	const info = "state: AUTHENTICATED ASSOCIATED AUTHORIZED\n tx total pkts: 2402\n tx total pkts sent: 1167\n tx pkts retries: 190\n tx pkts retry exhausted: 1\n flags 0x11e13b: BRCM WME N_CAP"
	n := stationInfo(info)
	if n["is_11n"] != true || n["radio_proto"] != "n" || n["tx_packets"] != uint64(2402) || n["wifi_tx_attempts"] != uint64(1357) || n["wifi_tx_retries_percentage"] != float64(19000)/1358 {
		t.Fatal(n)
	}
	ac := stationInfo(info + " VHT_CAP AMPDU")
	if ac["is_11ac"] != true || ac["radio_proto"] != "ac" {
		t.Fatal(ac)
	}
}
