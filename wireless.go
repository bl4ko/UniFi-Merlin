package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// PATH lookups trigger a kernel trace for every faccessat2 on Merlin 4.1.
var wlPath = "/usr/sbin/wl"
var dhdPath = "/usr/sbin/dhd"
var nvramPath = "/bin/nvram"

func wl(iface string, args ...string) (string, error) {
	return driverCommand(wlPath, iface, args...)
}

func driverCommand(tool, iface string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, tool, append([]string{"-i", iface}, args...)...).Output()
	if err != nil {
		return "", fmt.Errorf("%s %s %s: %w", tool, iface, args[0], err)
	}
	return strings.TrimSpace(string(b)), nil
}

func channelWidth(status string) (width, center int) {
	for _, line := range strings.Split(status, "\n") {
		var band string
		if _, err := fmt.Sscanf(strings.TrimSpace(line), "Chanspec: %s channel %d %dMHz", &band, &center, &width); err == nil {
			return width, center
		}
	}
	return 0, 0
}

// Broadcom groups HT indices in sets of eight and prints a VHT row per stream.
func stationStreams(info string, vht bool) int {
	n := 0
	for _, line := range strings.Split(info, "\n") {
		name, raw, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !vht {
			if name != "MCS SET" || !ok {
				continue
			}
			set := strings.TrimSpace(raw)
			if !strings.HasPrefix(set, "[") || !strings.HasSuffix(set, "]") {
				return 0
			}
			mcs := strings.Fields(set[1 : len(set)-1])
			if len(mcs) > 0 && mcs[len(mcs)-1] == "32" {
				mcs = mcs[:len(mcs)-1]
			}
			if len(mcs) > 32 || len(mcs)%8 != 0 {
				return 0
			}
			for i, s := range mcs {
				if s != strconv.Itoa(i) {
					return 0
				}
			}
			return len(mcs) / 8
		}
		if n == 0 && name != "VHT SET" {
			continue
		}
		if n > 0 && name != "" {
			if name == "VHT SET" {
				return 0
			}
			break
		}
		if !ok {
			break
		}
		n++
		rates := strings.Fields(raw)
		if n > 4 || len(rates) < 8 || len(rates) > 12 {
			return 0
		}
		for i, s := range rates {
			if s != strconv.Itoa(i)+"x"+strconv.Itoa(n) {
				return 0
			}
		}
	}
	return n
}

func stationInfo(info string) map[string]any {
	s := map[string]any{}
	var authorized bool
	for _, line := range strings.Split(info, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "idle ") {
			var seconds int
			if _, err := fmt.Sscanf(line, "idle %d seconds", &seconds); err == nil && seconds >= 0 {
				s["idletime"] = seconds
			}
			continue
		}
		if strings.HasPrefix(line, "in network ") {
			var seconds int
			if _, err := fmt.Sscanf(line, "in network %d seconds", &seconds); err == nil {
				s["uptime"] = seconds
			}
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if strings.HasPrefix(k, "flags ") {
			flags := " " + strings.TrimSpace(v) + " "
			switch {
			case strings.Contains(flags, " VHT_CAP "):
				s["is_11ac"], s["radio_proto"] = true, "ac"
			case strings.Contains(flags, " N_CAP "):
				s["is_11n"], s["radio_proto"] = true, "n"
			}
			continue
		}
		if k == "state" {
			authorized = strings.TrimSpace(v) == "AUTHENTICATED ASSOCIATED AUTHORIZED"
			continue
		}
		key := stationFields[k]
		f := strings.Fields(v)
		if key != "" && len(f) > 0 {
			if value, err := strconv.ParseUint(f[0], 10, 64); err == nil {
				if (key == "tx_rate" || key == "rx_rate") && (value == 0 || value == 0xffffffff) {
					continue
				}
				s[key] = value
			}
		}
	}
	if !authorized {
		return nil
	}
	if s["is_11n"] == true || s["is_11ac"] == true {
		if n := stationStreams(info, s["is_11ac"] == true); n > 0 {
			s["nss"] = n
		}
	}
	// Broadcom includes every AP broadcast, even those before association, in each station's totals.
	for _, suffix := range []string{"bytes", "packets"} {
		if n, ok := s["ucast_"+suffix]; ok {
			s["tx_"+suffix] = n
			delete(s, "ucast_"+suffix)
		}
	}
	if sent, ok := s["wifi_tx_success"].(uint64); ok {
		retries, hasRetries := s["tx_retries"].(uint64)
		failed, hasFailed := s["wifi_tx_dropped"].(uint64)
		if hasRetries && hasFailed {
			s["tx_combined_retries"], s["tx_total"] = retries, sent+failed
			s["wifi_tx_attempts"] = sent + retries
			if tries := sent + retries + failed; tries > 0 {
				s["wifi_tx_retries_percentage"] = 100 * float64(retries) / float64(tries)
			}
		}
	}
	s["active"] = true
	s["authorized"] = true
	return s
}

var stationFields = map[string]string{
	"tx ucast bytes": "ucast_bytes", "tx ucast pkts": "ucast_packets",
	"tx total bytes": "tx_bytes", "rx data bytes": "rx_bytes",
	"tx total pkts": "tx_packets", "rx data pkts": "rx_packets",
	"rate of last tx pkt": "tx_rate", "rate of last rx pkt": "rx_rate",
	"tx total pkts sent": "wifi_tx_success", "tx pkts retry exhausted": "wifi_tx_dropped",
	"rx total pkts retried": "rx_retries", "tx pkts retries": "tx_retries", "tx failures": "tx_failed",
}

func (s session) stations(iface, band string, channel any) ([]map[string]any, error) {
	list, err := wl(iface, "autho_sta_list")
	if err != nil {
		return nil, err
	}
	rows := make([]map[string]any, 0)
	if list == "" {
		return rows, nil
	}
	noiseText, err := wl(iface, "noise")
	if err != nil {
		return nil, err
	}
	noise, err := strconv.Atoi(noiseText)
	if err != nil {
		return nil, err
	}
	for _, addr := range strings.Fields(list) {
		mac, err := net.ParseMAC(addr)
		if err != nil || len(mac) != 6 {
			return nil, fmt.Errorf("unexpected station list for %s", iface)
		}
		info, err := wl(iface, "sta_info", mac.String())
		if err != nil {
			log.Print(err)
			continue
		}
		row := stationInfo(info)
		if row == nil {
			continue
		}
		row["mac"], row["ap_mac"], row["channel"], row["radio"] = mac.String(), s.MAC, channel, band
		signalText, err := wl(iface, "rssi", mac.String())
		if err != nil {
			log.Print(err)
		} else if signal, err := strconv.Atoi(signalText); err == nil && signal < 0 && signal > noise {
			row["signal"], row["noise"], row["rssi"] = signal, noise, signal-noise
		}
		rows = append(rows, row)
	}
	return rows, nil
}
