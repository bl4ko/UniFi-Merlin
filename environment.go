package main

import (
	"encoding/binary"
	"errors"
	"log"
	"net"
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
		if !utf8.ValidString(ssid) || strings.IndexFunc(ssid, unicode.IsControl) >= 0 || strings.HasPrefix(ssid, "vwire-") {
			continue
		}
		out = append(out, beacon{block: b, mac: mac, ssid: ssid, signal: signal, noise: int(int8(p[80]))})
	}
	if len(rows) != 0 {
		return nil, invalid
	}
	return out, nil
}

type environment struct {
	parents map[string]string
	pending map[string]beacon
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
		if parent := e.parents[b.mac]; validUnicast(parent) {
			row["is_unifi"], row["serialno"] = true, parent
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
