package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func nvram(field string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, nvramPath, "get", field).Output()
	if err != nil {
		log.Printf("nvram get %s: %v", field, err)
		return ""
	}
	return strings.TrimSuffix(string(b), "\n")
}

func routerUptime() (int64, error) {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, err
	}
	var up float64
	if _, err = fmt.Sscan(string(b), &up); err != nil {
		return 0, err
	}
	return int64(up), nil
}

func (s session) report(metrics *telemetry) (map[string]any, error) {
	bridge, err := net.InterfaceByName("br0")
	if err != nil {
		return nil, err
	}
	addrs, err := bridge.Addrs()
	if err != nil {
		return nil, err
	}
	var ip string
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			ip = n.IP.String()
			break
		}
	}
	if ip == "" {
		return nil, errors.New("no private IPv4 on br0")
	}
	up, err := routerUptime()
	if err != nil {
		return nil, err
	}
	adopted := s.Key != factoryKey
	state := 0
	if adopted {
		state = 2
	}
	report := map[string]any{
		"_type": "state", "default": !adopted, "state": state,
		"model": "U7HD", "platform": "U7HD", "version": "6.8.2.15592", "required_version": "6.0.0",
		"mac": s.MAC, "serial": strings.ReplaceAll(s.MAC, ":", ""), "hostname": "ASUS-RT-AC86U",
		"ip": ip, "uptime": up, "time": time.Now().Unix(), "inform_url": s.Controller,
		"cfgversion": s.Version,
	}
	if err := metrics.system(report); err != nil {
		log.Print(err)
	}
	netdev, err := os.ReadFile("/proc/net/dev")
	if err != nil {
		log.Print(err)
	}
	var overall scores
	var radios []map[string]any
	var stats, vaps []map[string]any
	uplink := nvram("wlc_band")
	for i, band := range []string{"ng", "na"} {
		iface := nvram(fmt.Sprintf("wl%d_ifname", i))
		dev, err := net.InterfaceByName(iface)
		if err != nil {
			return nil, err
		}
		radio := map[string]any{"name": fmt.Sprintf("wifi%d", i), "radio": band, "mac": dev.HardwareAddr.String(), "up": dev.Flags&net.FlagUp != 0}
		if i == 0 && uplink == "1" && iface == "eth5" {
			radio["min_txpower"], radio["max_txpower"] = minPower, maxPower
		}
		ch, err := wl(iface, "channel")
		if err != nil {
			return nil, err
		}
		rstat := map[string]any{"name": radio["name"]}
		if channel := currentChannel(ch); channel > 0 {
			radio["channel"] = channel
			rstat["channel"] = channel
			stats = append(stats, rstat)
		}
		metrics.radioMetrics(i, iface, radio, rstat)
		if band == "na" {
			if vht, err := wl(iface, "vhtmode"); err != nil {
				log.Print(err)
			} else if vht == "0" || vht == "1" {
				radio["is_11ac"] = vht == "1"
			}
		}
		if metrics.streams[i] == 0 {
			metrics.streams[i] = radioStreams(iface)
		}
		if n := metrics.streams[i]; n > 0 {
			radio["nss"], radio["radio_caps"] = n, mimoCaps[n]
		}
		if radio["spectrum_table"] != nil {
			report["wifi_caps"] = 0x10
		}
		status, err := wl(iface, "status")
		if err != nil {
			return nil, err
		}
		shared := map[string]any{"radio": band, "radio_name": radio["name"], "channel": radio["channel"], "state": "RUN", "up": true}
		if power, ok := radio["tx_power"]; ok {
			shared["tx_power"] = power
		}
		if width, center := channelWidth(status); width > 0 {
			shared["bw"] = width
			radio["ht"] = strconv.Itoa(width)
			if primary, ok := radio["channel"].(int); ok && width == 40 {
				shared["extchannel"] = (center - primary) / 2
			}
		}
		radios = append(radios, radio)
		if uplink == strconv.Itoa(i) && len(metrics.parents) > 0 {
			link, err := metrics.uplinkStats(iface, dev.HardwareAddr.String(), s.MAC, s.mesh, shared, interfaceStats(string(netdev), iface))
			if err != nil {
				log.Print(err)
			} else {
				report["uplink"] = iface
				report["uplink_bssid"] = link["uplink_bssid"]
				delete(link, "uplink_bssid")
				vaps = append(vaps, link)
			}
		}
		w := s.WLAN[i]
		if w.ID == "" {
			continue
		}
		prefix := fmt.Sprintf("wl%d", i)
		if uplink == strconv.Itoa(i) {
			prefix += ".1"
			iface = prefix
		}
		if w.SSID != nvram(prefix+"_ssid") {
			continue
		}
		ap, err := net.InterfaceByName(iface)
		if err != nil || ap.Flags&net.FlagUp == 0 {
			continue
		}
		vap := maps.Clone(shared)
		vap["name"], vap["essid"], vap["bssid"] = iface, w.SSID, ap.HardwareAddr.String()
		vap["id"], vap["wlanconf_id"], vap["usage"] = w.ID, w.ID, "user"
		clients, err := s.stations(iface, band, radio["channel"])
		if err != nil {
			return nil, err
		}
		traffic := interfaceStats(string(netdev), iface)
		air := metrics.bands[i].sample(clients)
		quality := metrics.bands[i].quality(up, clients)
		if quality.count > 0 {
			vap["satisfaction"] = quality.mean()
			ath, ok := radio["athstats"].(map[string]any)
			if !ok {
				ath = map[string]any{}
				radio["athstats"] = ath
			}
			ath["satisfaction"] = quality.mean()
			overall.sum += quality.sum
			overall.count += quality.count
		}
		for _, dst := range []map[string]any{vap, rstat} {
			maps.Copy(dst, traffic)
			maps.Copy(dst, air)
		}
		vap["sta_table"], vap["num_sta"] = clients, len(clients)
		vaps = append(vaps, vap)
	}
	if overall.count > 0 {
		report["satisfaction"] = overall.mean()
	}
	if s.mesh != nil {
		caps, _ := report["wifi_caps"].(int)
		report["wifi_caps"] = caps | 0x801
		if s.mesh.action != "" && s.mesh.profile == "" {
			report["cfgversion"] = ""
		}
	}
	report["radio_table"] = radios
	if len(stats) > 0 {
		report["radio_table_stats"] = stats
	}
	if len(vaps) > 0 {
		report["vap_table"] = vaps
	}
	return report, nil
}

type wlan struct {
	SSID, ID, Transition, Hidden, Isolation, ProxyARP, QBSS string
	Review                                                  featureReview
	DTIM, ClientLimit                                       int
}

func currentChannel(output string) int {
	for _, line := range strings.Split(output, "\n") {
		f := strings.Fields(line)
		if len(f) == 4 && strings.Join(f[:3], " ") == "current mac channel" {
			n, err := strconv.Atoi(f[3])
			if err == nil && n > 0 && n <= 196 {
				return n
			}
		}
	}
	return 0
}

func parseSettings(cfg, ssidFilter string) ([2]wlan, int, int) {
	fields := map[string]string{}
	for _, line := range strings.Split(cfg, "\n") {
		name, v, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
		if !ok {
			continue
		}
		parts := strings.SplitN(name, ".", 3)
		if len(parts) != 3 {
			continue
		}
		if _, err := strconv.ParseUint(parts[1], 10, 16); err != nil {
			continue
		}
		switch parts[0] + "." + parts[2] {
		case "wireless.parent", "wireless.ssid", "wireless.hide_ssid", "wireless.l2_isolation", "wireless.dtim_period", "aaa.proxy_arp", "aaa.id", "aaa.bss_transition",
			"wireless.qbssload", "wireless.uapsd", "aaa.pmf.status", "aaa.pmf.mode", "aaa.11k.status", "aaa.ft.status",
			"stamgr.radio", "stamgr.loadbalance.status", "stamgr.loadbalance.maxsta",
			"radio.phyname", "radio.mode", "radio.channel", "radio.ieee_mode", "radio.txpower", "radio.txpower_mode":
			if _, duplicate := fields[name]; duplicate {
				return [2]wlan{}, 0, 0
			}
			fields[name] = v
		}
	}
	var out [2]wlan
	var ambiguous [2]bool
	for k, parent := range fields {
		if !strings.HasPrefix(k, "wireless.") || !strings.HasSuffix(k, ".parent") {
			continue
		}
		n := strings.TrimSuffix(strings.TrimPrefix(k, "wireless."), ".parent")
		id := fields["aaa."+n+".id"]
		ssid := fields["wireless."+n+".ssid"]
		_, hexErr := hex.DecodeString(id)
		_, numErr := strconv.ParseUint(id, 10, 32)
		if (numErr != nil && (hexErr != nil || len(id) != 24)) || ssid == "" || ssid != ssidFilter {
			continue
		}
		for i, radio := range []string{"wifi0", "wifi1"} {
			if parent != radio {
				continue
			}
			if out[i].ID != "" {
				ambiguous[i] = true
			}
			prefix := "wireless." + n + "."
			dtim, parseErr := strconv.ParseUint(fields[prefix+"dtim_period"], 10, 8)
			if parseErr != nil {
				dtim = 0
			}
			out[i] = wlan{
				Review: requestedFeatures(fields, n), QBSS: wireSwitch(fields[prefix+"qbssload"]),
				ClientLimit: controllerLimit(fields, i), DTIM: int(dtim), ProxyARP: wireSwitch(fields["aaa."+n+".proxy_arp"]),
				SSID: ssid, ID: id, Transition: wireSwitch(fields["aaa."+n+".bss_transition"]),
				Hidden: wireSwitch(fields[prefix+"hide_ssid"]), Isolation: wireSwitch(fields[prefix+"l2_isolation"]),
			}
		}
	}
	for i, dup := range ambiguous {
		if dup {
			out[i] = wlan{}
		}
	}
	channel, power := 0, 0
	var found bool
	for key, phy := range fields {
		if phy != "wifi0" || !strings.HasPrefix(key, "radio.") || !strings.HasSuffix(key, ".phyname") {
			continue
		}
		if found {
			return out, 0, 0
		}
		found = true
		prefix := strings.TrimSuffix(key, "phyname")
		if fields[prefix+"mode"] != "master" || fields[prefix+"ieee_mode"] != "11nght20" {
			continue
		}
		switch fields[prefix+"txpower_mode"] {
		case "custom":
			if n, err := strconv.Atoi(fields[prefix+"txpower"]); err == nil && n >= minPower && n <= maxPower {
				power = n
			}
		case "auto":
			power = autoPower
		}
		switch fields[prefix+"channel"] {
		case "1", "6", "11":
			channel, _ = strconv.Atoi(fields[prefix+"channel"])
		}
	}
	return out, channel, power
}

func checkHardware(s session, metrics *telemetry) error {
	if nvram("productid") != "RT-AC86U" || nvram("wlc_band") != "1" || nvram("wl0_ifname") != "eth5" || nvram("wl1_ifname") != "eth6" || nvram("wl1_mode") != "wet" {
		return errors.New("expected an RT-AC86U repeater with 5 GHz uplink on eth6")
	}
	ssid := nvram("wlc_ssid")
	if ssid == "" || nvram("wl0_ssid") != ssid || nvram("wl1.1_ssid") != ssid {
		return errors.New("both radios must repeat the same SSID")
	}
	for _, iface := range []string{"eth5", "eth6", "wl1.1"} {
		if up, err := wl(iface, "bss"); err != nil || up != "up" {
			return fmt.Errorf("%s is unavailable", iface)
		}
		ch, err := wl(iface, "channel")
		if err != nil || currentChannel(ch) == 0 {
			return fmt.Errorf("no channel reported for %s", iface)
		}
		fmt.Printf("%s up on channel %d\n", iface, currentChannel(ch))
	}
	if _, err := net.ParseMAC(s.MAC); err != nil {
		return errors.New("invalid LAN address")
	}
	report, err := s.report(metrics)
	if err != nil {
		return err
	}
	for _, r := range report["radio_table"].([]map[string]any) {
		if rows, ok := r["spectrum_table"].([]map[string]int); ok {
			n := 0
			for _, row := range rows {
				if row["width"] == 20 {
					n++
				}
			}
			fmt.Printf("%s channel readings %d, width rows %d, oldest %v seconds\n", r["name"], n, len(rows), r["spectrum_table_time"])
		}
	}
	fmt.Println("Local telemetry ready.")
	if s.Key != factoryKey {
		return s.checkPairing(metrics, report)
	}
	return nil
}
