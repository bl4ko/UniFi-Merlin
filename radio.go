package main

import (
	"errors"
	"fmt"
	"math/bits"
	"net"
	"strconv"
	"strings"
)

var mimoCaps = [...]int{0, 0x8, 0x10, 0x20, 0x4000000}

func radioStreams(iface string) int {
	n := 4
	for _, field := range []string{"hw_txchain", "hw_rxchain"} {
		out, err := wl(iface, field)
		if err != nil {
			return 0
		}
		first, _, _ := strings.Cut(out, " ")
		mask, err := strconv.ParseUint(first, 0, 4)
		if err != nil || mask == 0 {
			return 0
		}
		n = min(n, bits.OnesCount64(mask))
	}
	return n
}

func proxyFor(devices []net.Interface, address string) string {
	if address == "" {
		return ""
	}
	var matched string
	for _, dev := range devices {
		suffix, ok := strings.CutPrefix(dev.Name, "wl1.")
		if !ok || dev.Flags&net.FlagUp == 0 || dev.HardwareAddr.String() != address {
			continue
		}
		idx, err := strconv.ParseUint(suffix, 10, 8)
		if err != nil || idx < 2 || strconv.Itoa(int(idx)) != suffix {
			continue
		}
		if matched != "" {
			return ""
		}
		matched = dev.Name
	}
	return matched
}

func proxyInfo(devices []net.Interface, address, parent string) (map[string]any, error) {
	proxy := proxyFor(devices, address)
	if proxy == "" {
		return nil, nil
	}
	bssid, err := wl(proxy, "bssid")
	if err != nil {
		return nil, err
	}
	if !strings.EqualFold(bssid, parent) {
		return nil, errors.New("proxy parent mismatch")
	}
	data, err := wl(proxy, "sta_info", parent)
	if err != nil {
		return nil, err
	}
	return stationInfo(data), nil
}

func (s session) checkPairing(metrics *telemetry, report map[string]any) error {
	if !s.GCM || !validKey(s.Key) {
		return errors.New("expected a paired GCM session")
	}
	fmt.Println("Pairing matches this router and controller. No inform sent.")
	fmt.Println("Read-only radio comparison from the last saved controller configuration")
	for i, iface := range []string{"eth5", "wl1.1"} {
		if s.WLAN[i].ID == "" {
			continue
		}
		for _, line := range compareFeatures(iface, localFeatures(iface), s.WLAN[i].Review) {
			fmt.Println(line)
		}
	}
	plan, err := s.plan(s.PowerDBM, radioControls{bss: true, limits: true})
	if err != nil {
		return err
	}
	fmt.Printf("Pending supported settings with all controls enabled %d\n", len(plan))
	for _, c := range plan {
		fmt.Printf("%s %s %d -> %d\n", c.iface, c.field, c.before, c.target)
	}
	vaps, _ := report["vap_table"].([]map[string]any)
	var clients []string
	var bands, uplinkChannel int
	for _, vap := range vaps {
		stations, _ := vap["sta_table"].([]map[string]any)
		if vap["usage"] == "uplink" && len(stations) == 1 {
			uplinkChannel, _ = vap["channel"].(int)
			if n, ok := stations[0]["nss"].(int); ok {
				fmt.Printf("Uplink rate set supports %d spatial streams\n", n)
			}
			if tx, rx := stations[0]["tx_rate"], stations[0]["rx_rate"]; tx != nil && rx != nil {
				fmt.Printf("Mapped parent, last TX/RX rates %v/%v kbps\n", tx, rx)
			}
		} else if vap["usage"] == "user" {
			bands++
			for _, sta := range stations {
				clients = append(clients, sta["mac"].(string))
			}
		}
	}
	fmt.Printf("Matching broadcasts %d, associated clients %d, hardware streams %d/%d\n", bands, len(clients), metrics.streams[0], metrics.streams[1])
	if len(metrics.parents) > 0 && report["uplink"] != "eth6" {
		return errors.New("parent mapping unavailable")
	}
	if bands != 2 {
		return errors.New("expected two matching broadcasts")
	}
	mode, err := wl("eth6", "psta")
	if err != nil {
		return err
	}
	if mode == "0" {
		if s.mesh != nil {
			bssid, _ := report["uplink_bssid"].(string)
			if err := s.mesh.checkUplink(bssid, uplinkChannel); err != nil {
				return err
			}
			if s.mesh.matches(bssid) {
				return s.checkDiscovery()
			}
		}
		return nil
	}
	if mode != "1" {
		return errors.New("unknown proxy station mode")
	}
	parent, err := wl("eth6", "bssid")
	if err != nil {
		return err
	}
	devices, err := net.Interfaces()
	if err != nil {
		return err
	}
	authorized := 0
	for _, mac := range clients {
		sta, err := proxyInfo(devices, mac, parent)
		if err != nil {
			return err
		}
		if sta != nil {
			authorized++
		}
	}
	fmt.Printf("%d/%d client proxies authorized on the current parent\n", authorized, len(clients))
	if authorized != len(clients) {
		return errors.New("client proxy authorization incomplete, recheck after association")
	}
	return nil
}
