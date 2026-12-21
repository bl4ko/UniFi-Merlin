package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func beaconTable(ssid string) []byte {
	const record = 160
	data := make([]byte, 12+record)
	le := binary.LittleEndian
	le.PutUint32(data, uint32(len(data)))
	le.PutUint32(data[4:], 109)
	le.PutUint32(data[8:], 1)
	p := data[12:]
	le.PutUint32(p, 109)
	le.PutUint32(p[4:], record)
	copy(p[8:], []byte{2, 0, 0, 0, 0, 1})
	p[16], p[18] = 0x11, byte(len(ssid))
	copy(p[19:51], ssid)
	le.PutUint16(p[72:], 0xd82e)
	le.PutUint16(p[78:], 65536-68)
	p[80], p[88], p[96] = 256-92, 44, 5
	le.PutUint16(p[116:], 132)
	le.PutUint32(p[120:], 28)
	copy(p[132:], "vendor content")
	return data
}

func TestSurveyBeacons(t *testing.T) {
	v := visit{"eth6", 44}
	data := beaconTable("Café")
	rows, err := parseBeacons(v, data)
	if err != nil || len(rows) != 1 || rows[0].ssid != "Café" || rows[0].signal != -68 || rows[0].noise != -92 || rows[0].mac != "02:00:00:00:00:01" || rows[0].block != (block{44, 40, 5230}) {
		t.Fatal(rows, err)
	}
	for _, s := range []string{"", "\x00\x00", "\xff", "line\nbreak", meshNetwork, strings.Repeat("x", 33)} {
		if rows, err := parseBeacons(v, beaconTable(s)); err != nil || len(rows) != 0 {
			t.Fatal("unexpected SSID", rows, err)
		}
	}
	for _, bad := range []visit{{"eth6", 48}, {"eth5", 6}} {
		if rows, err := parseBeacons(bad, data); err != nil || len(rows) > 0 {
			t.Fatal(bad, rows, err)
		}
	}
	for _, change := range [][2]byte{{96, 1}, {96, 7}, {96, 21}, {96, 37}, {96, 4}, {8, 3}, {16, 2}, {88, 40}, {79, 0}} {
		b := beaconTable("Test")
		b[12+change[0]] = change[1]
		if rows, err := parseBeacons(v, b); err != nil || len(rows) != 0 {
			t.Fatal(change, rows, err)
		}
	}
	for _, change := range [][2]byte{{0, 1}, {4, 110}, {8, 2}, {12, 108}, {16, 0}, {16, 161}, {16, 128}} {
		b := beaconTable("Test")
		b[change[0]] = change[1]
		if rows, err := parseBeacons(v, b); err == nil || rows != nil {
			t.Fatal(change, rows, err)
		}
	}
}

func TestEnvironmentInform(t *testing.T) {
	now := time.Now()
	ng := beacon{block: block{6, 20, 2437}, mac: "02:00:00:00:00:01", ssid: "Lab", signal: -60, noise: -93, seen: now.Add(-4 * time.Second)}
	na := beacon{block: block{44, 40, 5230}, mac: "02:00:00:00:00:02", ssid: "Other", signal: -75, seen: now.Add(-29 * time.Second)}
	stale := ng
	stale.seen = now.Add(-30 * time.Second)
	stale.mac = "02:00:00:00:00:03"
	e, err := loadEnvironment(t.TempDir(), map[string]string{ng.mac: syntheticParent})
	if err != nil {
		t.Fatal(err)
	}
	e.pending = map[string]beacon{ng.mac: ng, na.mac: na, stale.mac: stale}
	s := surveyController{enabled: true}
	state := map[string]any{}
	if s.decorate(state) || state["scan_radio_table"] != nil {
		t.Fatal("unsolicited environment report")
	}
	s.environment = e
	s.notification = map[string]any{"event_string": "EVT_AP_QuickScanEvent"}
	if !s.decorate(map[string]any{}) || len(e.pending) != 3 {
		t.Fatal("consumed results in notification")
	}
	e.publish(state, now)
	tables := state["scan_radio_table"].([]map[string]any)
	if len(tables) != 2 || tables[0]["radio"] != "ng" || tables[1]["name"] != "wifi1" {
		t.Fatal(tables)
	}
	a := tables[0]["scan_table"].([]map[string]any)
	b := tables[1]["scan_table"].([]map[string]any)
	if len(a) != 1 || a[0]["serialno"] != syntheticParent || a[0]["is_unifi"] != true || a[0]["age"] != 4 || a[0]["rssi"] != 33 || a[0]["channel"] != 6 || a[0]["band"] != "ng" {
		t.Fatal(a)
	}
	if len(b) != 1 || b[0]["serialno"] != nil || b[0]["rssi"] != nil || b[0]["center_freq"] != 5230 || b[0]["age"] != 29 || b[0]["bssid"] != na.mac {
		t.Fatal(b)
	}
	state = map[string]any{}
	e.publish(state, now)
	if state["scan_radio_table"] != nil || e.pending != nil {
		t.Fatal("replayed beacon results")
	}
}

func FuzzBeaconTable(f *testing.F) {
	f.Add(beaconTable("Meadow"))
	f.Add([]byte{})
	f.Fuzz(func(t *testing.T, data []byte) {
		rows, err := parseBeacons(visit{"eth6", 44}, data)
		if err != nil && len(rows) > 0 {
			t.Fatal("partial table")
		}
		for _, b := range rows {
			if b.channel != 44 || !validUnicast(b.mac) || b.signal >= 0 || b.ssid == "" || len(b.ssid) > 32 || meshSSID(b.ssid) {
				t.Fatal("invalid observation")
			}
		}
	})
}

func TestSeparateSiteInventory(t *testing.T) {
	dir := t.TempDir()
	const bssid = "02:10:20:30:40:53"
	const ordinary = "02:10:20:30:40:51"
	parents := map[string]string{ordinary: syntheticParent}
	const row = `{"bssid":"02:10:20:30:40:53","device":"02:10:20:30:40:50","ssid":"Workshop"}`
	load := func(data string) (*environment, error) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "environment.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return loadEnvironment(dir, parents)
	}
	for _, data := range []string{"[]", "null", "[" + row + "," + row + "]", "[" + row + "]{}", "[" + strings.Replace(row, bssid, "03:10:20:30:40:53", 1) + "]",
		"[" + strings.Replace(row, "Workshop", meshNetwork, 1) + "]", "[" + strings.Replace(row, "Workshop", "", 1) + "]",
		"[" + strings.Replace(strings.Replace(row, bssid, ordinary, 1), syntheticParent, bssid, 1) + "]",
		"[" + strings.Replace(row, `"ssid"`, `"other"`, 1) + "]"} {
		if env, err := load(data); err == nil || env != nil || strings.Contains(err.Error(), "Workshop") {
			t.Fatal("failed to reject invalid inventory")
		}
	}
	env, err := load("[" + row + "]")
	if err != nil || len(parents) != 1 || parents[ordinary] != syntheticParent || parents[bssid] != "" {
		t.Fatal("changed eligible parents", err)
	}
	for _, tc := range []struct {
		mac, ssid string
		known     bool
	}{{bssid, "Workshop", true}, {bssid, "Other", false}, {ordinary, "Workshop", false}} {
		b := beacon{block: block{44, 40, 5230}, mac: tc.mac, ssid: tc.ssid, signal: -67, seen: time.Now()}
		env.pending = map[string]beacon{tc.mac: b}
		state := map[string]any{}
		env.publish(state, time.Now())
		info := state["scan_radio_table"].([]map[string]any)[0]["scan_table"].([]map[string]any)[0]
		if (info["is_unifi"] == true) != tc.known || (info["serialno"] == syntheticParent) != tc.known {
			t.Fatal(tc, info)
		}
	}
}
