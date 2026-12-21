package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type beacon struct {
	block
	mac, ssid     string
	signal, noise int
	seen          time.Time
}

func visibleSSID(s string) bool {
	return len(s) > 0 && len(s) <= 32 && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0 && !strings.HasPrefix(s, "vwire-")
}

// Broadcom impl51 wl_scan_results_t with variable-length wl_bss_info_t v109 records.
func parseBeacons(v visit, data []byte) ([]beacon, error) {
	const header, fixed = 12, 128
	const fromBeacon, cached, onChannel, invalidRSSI, inaccurateRSSI = 1, 2, 4, 16, 32
	invalid := errors.New("invalid Broadcom beacon measurements")
	if len(data) < header || !channelBand(v.iface, v.channel) {
		return nil, invalid
	}
	le := binary.LittleEndian
	size, count := int(le.Uint32(data)), int(le.Uint32(data[8:]))
	if size < header || size > len(data) || le.Uint32(data[4:]) != 109 || count > (size-header)/fixed {
		return nil, invalid
	}
	rows := data[header:size]
	var out []beacon
	for range count {
		if len(rows) < fixed || le.Uint32(rows) != 109 {
			return nil, invalid
		}
		length := int(le.Uint32(rows[4:]))
		if length < fixed || length > len(rows) {
			return nil, invalid
		}
		p := rows[:length]
		rows = rows[length:]
		if p[96]&(fromBeacon|cached|onChannel|invalidRSSI|inaccurateRSSI) != fromBeacon|onChannel || le.Uint16(p[16:])&3 != 1 {
			continue
		}
		b, ok := decodeChanspec(v.iface, le.Uint16(p[72:]))
		if !ok || b.channel != v.channel || (p[88] != 0 && int(p[88]) != v.channel) {
			continue
		}
		mac := net.HardwareAddr(p[8:14]).String()
		signal := int(int16(le.Uint16(p[78:])))
		n := int(p[18])
		if !validUnicast(mac) || signal >= 0 || signal <= -128 || n == 0 || n > 32 {
			continue
		}
		ssid := string(p[19 : 19+n])
		if !visibleSSID(ssid) {
			continue
		}
		out = append(out, beacon{block: b, mac: mac, ssid: ssid, signal: signal, noise: int(int8(p[80]))})
	}
	if len(rows) != 0 {
		return nil, invalid
	}
	return out, nil
}

type siteBroadcast struct {
	BSSID  string `json:"bssid"`
	Device string `json:"device"`
	SSID   string `json:"ssid"`
}

type environment struct {
	site    map[string]siteBroadcast
	pending map[string]beacon
}

func loadEnvironment(dir string, parents map[string]string) (*environment, error) {
	e := &environment{site: make(map[string]siteBroadcast)}
	data, err := os.ReadFile(filepath.Join(dir, "environment.json"))
	if errors.Is(err, os.ErrNotExist) {
		for bssid, device := range parents {
			if validUnicast(bssid) && validUnicast(device) {
				e.site[bssid] = siteBroadcast{BSSID: bssid, Device: device}
			}
		}
		return e, nil
	}
	if err != nil {
		return nil, err
	}
	invalid := errors.New("invalid or conflicting Environment broadcast inventory")
	var rows []siteBroadcast
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&rows) != nil || dec.Decode(new(any)) != io.EOF || len(rows) == 0 {
		return nil, invalid
	}
	for _, row := range rows {
		if !validUnicast(row.BSSID) || !validUnicast(row.Device) || !visibleSSID(row.SSID) {
			return nil, invalid
		}
		if old, known := parents[row.BSSID]; known && old != row.Device {
			return nil, invalid
		}
		if _, duplicate := e.site[row.BSSID]; duplicate {
			return nil, invalid
		}
		e.site[row.BSSID] = row
	}
	return e, nil
}

func (e *environment) collect(v visit, visited time.Time) {
	rows, err := readBeacons(v)
	if err != nil {
		log.Printf("%s channel %d beacon measurements: %v", v.iface, v.channel, err)
		return
	}
	if e.pending == nil {
		e.pending = make(map[string]beacon)
	}
	for _, b := range rows {
		b.seen = visited
		e.pending[b.mac] = b
	}
}

func (e *environment) publish(state map[string]any, now time.Time) {
	var bands [2][]map[string]any
	for _, b := range e.pending {
		age := now.Sub(b.seen)
		if age < 0 || age >= 30*time.Second {
			continue
		}
		i := 0
		if b.channel > 14 {
			i = 1
		}
		radio, name := []string{"ng", "na"}[i], []string{"wifi0", "wifi1"}[i]
		row := map[string]any{
			"mac": b.mac, "bssid": b.mac, "essid": b.ssid, "signal": b.signal, "age": int(age / time.Second),
			"channel": b.channel, "freq": channelFrequency(b.channel), "center_freq": b.center, "bw": b.width,
			"radio": radio, "radio_name": name, "band": radio,
		}
		if b.noise > -128 && b.noise < b.signal {
			row["noise"], row["rssi"] = b.noise, b.signal-b.noise
		}
		if peer, known := e.site[b.mac]; known && (peer.SSID == "" || peer.SSID == b.ssid) {
			row["is_unifi"], row["serialno"] = true, peer.Device
		}
		bands[i] = append(bands[i], row)
	}
	e.pending = nil
	var scans []map[string]any
	for _, rows := range bands {
		if len(rows) > 0 {
			scans = append(scans, map[string]any{"radio": rows[0]["radio"], "name": rows[0]["radio_name"], "scan_table": rows})
		}
	}
	if len(scans) > 0 {
		state["scan_radio_table"] = scans
	}
}
