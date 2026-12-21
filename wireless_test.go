package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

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

func TestUnicastAndIdle(t *testing.T) {
	row := stationInfo("state: AUTHENTICATED ASSOCIATED AUTHORIZED\nidle 3 seconds\ntx total bytes: 33550000\ntx ucast bytes: 320\ntx total pkts: 150000\ntx ucast pkts: 2\nrate of last tx pkt: 0 kbps\nrate of last rx pkt: 4294967295 kbps")
	if row["tx_bytes"] != uint64(320) || row["tx_packets"] != uint64(2) || row["tx_rate"] != nil || row["rx_rate"] != nil || row["idletime"] != 3 || row["ucast_bytes"] != nil {
		t.Fatal(row)
	}
}

func TestProxyMatch(t *testing.T) {
	lan := "02:00:00:01:02:03"
	mac, err := net.ParseMAC(lan)
	if err != nil {
		t.Fatal(err)
	}
	dev := net.Interface{Name: "wl1.2", HardwareAddr: mac, Flags: net.FlagUp}
	for _, name := range []string{"wl1.1", "wl1.0", "eth6", "wl0.2", "wl1.02", "wl1.2x"} {
		invalid := dev
		invalid.Name = name
		if proxyFor([]net.Interface{invalid}, lan) != "" {
			t.Fatal(name)
		}
	}
	if proxyFor([]net.Interface{dev, dev}, lan) != "" || proxyFor([]net.Interface{dev}, "02:00:00:01:02:04") != "" {
		t.Fatal("ambiguous or unrelated proxy")
	}
	dir := t.TempDir()
	mockTools(t, dir)
	const driver = `#!/bin/sh
case "$2 $3" in
"eth5 hw_txchain") echo "11 (0xb)";;
"eth5 hw_rxchain") echo "15 (0xf)";;
"wl1.2 bssid") echo "02:00:00:11:22:CC";;
"wl1.2 sta_info") echo "state: AUTHENTICATED ASSOCIATED $AUTH"; echo "rate of last tx pkt: 400000 kbps";;
*) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "wl"), []byte(driver), 0700); err != nil {
		t.Fatal(err)
	}
	if n := radioStreams("eth5"); n != 3 || mimoCaps[n] != 32 || radioStreams("eth6") != 0 {
		t.Fatal(n)
	}
	devices := []net.Interface{dev}
	const parent = "02:00:00:11:22:cc"
	t.Setenv("AUTH", "")
	if row, err := proxyInfo(devices, lan, parent); err != nil || row != nil {
		t.Fatal(row, err)
	}
	t.Setenv("AUTH", "AUTHORIZED")
	if row, err := proxyInfo(devices, lan, parent); err != nil || row["tx_rate"] != uint64(400000) {
		t.Fatal(row, err)
	}
	if row, err := proxyInfo(devices, lan, lan); err == nil || row != nil {
		t.Fatal("wrong parent")
	}
	devices[0].Flags = 0
	if proxyFor(devices, lan) != "" {
		t.Fatal("down interface")
	}
}

func TestStationStreamCounts(t *testing.T) {
	const authorized = "state: AUTHENTICATED ASSOCIATED AUTHORIZED\nflags 0x11: WME "
	const ht = "MCS SET : [ 0 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 32 ]"
	const a = "VHT SET : 0x1 1x1 2x1 3x1 4x1 5x1 6x1 7x1 8x1 9x1"
	const b = "\n        : 0x2 1x2 2x2 3x2 4x2 5x2 6x2 7x2 8x2 9x2"
	for _, tc := range []struct {
		flags, table string
		want         any
	}{
		{"N_CAP", ht, 2},
		{"N_CAP", "MCS SET : [ 0 1 2 3 4 5 6 7 ]", 1},
		{"N_CAP VHT_CAP", ht + "\n" + a, 1},
		{"VHT_CAP", a + b + "\nWNM: 0x1", 2},
		{"VHT_CAP", a + b + "\n: 0x3 1x3 2x3 3x3 4x3 5x3 6x3 7x3\n: 0x4 1x4 2x4 3x4 4x4 5x4 6x4 7x4", 4},
		{"VHT_CAP", ht, nil},
		{"VHT_CAP", a + "\n : 0x3 1x3 2x3 3x3 4x3 5x3 6x3 7x3", nil},
		{"VHT_CAP", a + "\n : 0x2", nil},
		{"VHT_CAP", a + "\n" + a, nil},
		{"N_CAP", "MCS SET : [ 0 1 2 3 5 6 7 8 ]", nil},
		{"N_CAP", "MCS SET : [ 0 1 2 3 4 5 6 7", nil},
		{"", ht, nil},
	} {
		row := stationInfo(authorized + tc.flags + "\n" + tc.table)
		if row["nss"] != tc.want {
			t.Fatal(tc, row)
		}
	}
}
