package main

import (
	"fmt"
	"log"
	"maps"
	"math"
	"net"
	"os"
	"strconv"
	"strings"
)

type telemetry struct {
	parents map[string]string
	streams [2]int
	plans   [2][]block
	cpu     cpuTime
	bands   [2]airCounters
}

type cpuTime struct{ total, idle uint64 }

func cpuSample(data string) (cpuTime, error) {
	var user, nice, system, idle, wait, irq, soft, steal uint64
	if _, err := fmt.Sscanf(data, "cpu %d %d %d %d %d %d %d %d", &user, &nice, &system, &idle, &wait, &irq, &soft, &steal); err != nil {
		return cpuTime{}, err
	}
	return cpuTime{user + nice + system + idle + wait + irq + soft + steal, idle + wait}, nil
}

func (t *telemetry) system(report map[string]any) error {
	mem, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return err
	}
	var total, free, available, buffers uint64
	if _, err = fmt.Sscanf(string(mem), "MemTotal: %d kB\nMemFree: %d kB\nMemAvailable: %d kB\nBuffers: %d kB", &total, &free, &available, &buffers); err != nil {
		return err
	}
	if total == 0 || available > total {
		return fmt.Errorf("invalid memory totals")
	}
	load, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return err
	}
	avg := strings.Fields(string(load))
	if len(avg) < 3 {
		return fmt.Errorf("missing load averages")
	}
	report["mem_total"], report["mem_used"] = total*1024, (total-available)*1024
	report["sys_stats"] = map[string]any{"loadavg_1": avg[0], "loadavg_5": avg[1], "loadavg_15": avg[2],
		"mem_total": report["mem_total"], "mem_used": report["mem_used"], "mem_buffer": buffers * 1024}
	sys := map[string]any{"mem": fmt.Sprintf("%.1f", 100*float64(total-available)/float64(total)), "uptime": fmt.Sprint(report["uptime"])}
	report["system-stats"] = sys
	proc, err := os.ReadFile("/proc/stat")
	if err != nil {
		return err
	}
	now, err := cpuSample(string(proc))
	if err != nil {
		return err
	}
	old := t.cpu
	t.cpu = now
	if old.total > 0 && now.total > old.total && now.idle >= old.idle && now.idle-old.idle <= now.total-old.total {
		sys["cpu"] = fmt.Sprintf("%.1f", 100*(1-float64(now.idle-old.idle)/float64(now.total-old.total)))
	}
	return nil
}

func interfaceStats(data, iface string) map[string]any {
	for _, line := range strings.Split(data, "\n") {
		name, stats, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(name) != iface {
			continue
		}
		f := strings.Fields(stats)
		if len(f) < 16 {
			return nil
		}
		values := map[string]any{}
		for i, key := range []string{"rx_bytes", "rx_packets", "rx_errors", "rx_dropped", "", "", "", "rx_mcast", "tx_bytes", "tx_packets", "tx_errors", "tx_dropped"} {
			if key == "" {
				continue
			}
			n, err := strconv.ParseUint(f[i], 10, 64)
			if err != nil {
				return nil
			}
			values[key] = n
		}
		return values
	}
	return nil
}

type retries struct{ tx, rx, failed, packets uint64 }
type airCounters struct {
	windows  map[string]qualityWindow
	previous map[string]retries
	sum      retries
}

func (a *airCounters) sample(clients []map[string]any) map[string]any {
	current := make(map[string]retries, len(clients))
	var signals, count int
	for _, sta := range clients {
		if signal, ok := sta["signal"].(int); ok {
			signals += signal
			count++
		}
		mac, _ := sta["mac"].(string)
		tx, ok1 := sta["tx_retries"].(uint64)
		rx, ok2 := sta["rx_retries"].(uint64)
		fail, ok3 := sta["wifi_tx_dropped"].(uint64)
		packets, ok4 := sta["wifi_tx_success"].(uint64)
		if mac == "" || !ok1 || !ok2 || !ok3 || !ok4 {
			continue
		}
		current[mac] = retries{tx, rx, fail, packets}
		old := a.previous[mac]
		if tx < old.tx || rx < old.rx || fail < old.failed || packets < old.packets {
			old = retries{}
		}
		a.sum.tx += tx - old.tx
		a.sum.rx += rx - old.rx
		a.sum.failed += fail - old.failed
		a.sum.packets += packets - old.packets
	}
	a.previous = current
	c := a.sum
	stats := map[string]any{"tx_retries": c.tx, "tx_combined_retries": c.tx, "rx_retries": c.rx,
		"wifi_tx_attempts": c.packets + c.tx, "wifi_tx_dropped": c.failed, "tx_total": c.packets + c.failed, "tx_success": c.packets}
	if count > 0 {
		stats["avg_client_signal"] = int(math.Round(float64(signals) / float64(count)))
	}
	if tries := c.packets + c.tx + c.failed; tries > 0 {
		stats["tx_retries_pct"] = 100 * float64(c.tx) / float64(tries)
	}
	return stats
}

func utilization(data string) map[string]any {
	lines := strings.Split(strings.TrimSpace(data), "\n")
	if len(lines) < 2 {
		return nil
	}
	columns, values := strings.Fields(lines[len(lines)-2]), strings.Fields(lines[len(lines)-1])
	if len(columns) != len(values) || len(columns) < 5 || strings.Join(columns[:5], " ") != "chanspec tx inbss obss nocat" {
		return nil
	}
	var total, tx, rx int
	for i := 1; i < len(columns); i++ {
		switch columns[i] {
		case "tx", "inbss", "obss", "nocat", "nopkt":
			value, err := strconv.Atoi(values[i])
			if err != nil || value < 0 || value > 100 {
				return nil
			}
			total += value
			if columns[i] == "tx" {
				tx = value
			}
			if columns[i] == "inbss" {
				rx = value
			}
		}
	}
	if tx+rx > 100 {
		return nil
	}
	total = min(total, 100)
	cu := map[string]any{"cu_total": total, "cu_self_tx": tx, "cu_self_rx": rx, "cu_interf": total - tx - rx}
	return cu
}

func (t *telemetry) radioMetrics(index int, iface string, radio, stats map[string]any) {
	if len(t.plans[index]) == 0 {
		plan, err := loadPlan(iface)
		if err != nil {
			log.Print(err)
		} else {
			t.plans[index] = plan
		}
	}
	home, _ := radio["channel"].(int)
	samples, err := readChannelStats(iface)
	var cu map[string]any
	if sample, ok := samples[home]; ok {
		cu = map[string]any{"cu_total": sample.tx + sample.rx + sample.other, "cu_self_tx": sample.tx, "cu_self_rx": sample.rx, "cu_interf": sample.other}
		if rows, age := spectrumRows(home, samples, t.plans[index]); len(rows) > 0 {
			for _, dst := range []map[string]any{radio, stats} {
				dst["spectrum_table"], dst["spectrum_table_time"] = rows, age
			}
		}
	} else {
		if err != nil {
			log.Print(err)
		}
		if data, err := wl(iface, "chanim_stats"); err != nil {
			log.Print(err)
		} else {
			cu = utilization(data)
		}
	}
	if cu != nil {
		radio["athstats"] = cu
		maps.Copy(stats, cu)
	}
	if power, err := wl(iface, "curpower"); err != nil {
		log.Print(err)
	} else {
		for _, line := range strings.Split(power, "\n") {
			if v, ok := strings.CutPrefix(line, "Maximum Power Target among all rates:"); ok {
				var dbm float64
				if _, err := fmt.Sscan(v, &dbm); err == nil && dbm > 0 && dbm <= 40 {
					radio["tx_power"] = int(math.Round(dbm))
				}
			}
		}
	}
}

func (t *telemetry) uplinkStats(iface, mac, lan string, mesh *meshPeer, radio, traffic map[string]any) (map[string]any, error) {
	addr, err := wl(iface, "bssid")
	if err != nil {
		return nil, err
	}
	parent, err := net.ParseMAC(addr)
	if err != nil || len(parent) != 6 || parent.String() == "00:00:00:00:00:00" {
		return nil, fmt.Errorf("no uplink BSSID")
	}
	info, err := wl(iface, "sta_info", parent.String())
	if err != nil {
		return nil, err
	}
	sta := stationInfo(info)
	if sta == nil {
		return nil, fmt.Errorf("uplink not authorized")
	}
	id, err := net.ParseMAC(t.parents[parent.String()])
	if err != nil || len(id) != 6 {
		return nil, fmt.Errorf("unknown wireless parent for %s", parent)
	}
	// The LAN proxy carries management data. The physical station often sees only basic-rate frames.
	if iface == "eth6" {
		devices, err := net.Interfaces()
		if err != nil {
			log.Print(err)
		} else if proxy, err := proxyInfo(devices, lan, parent.String()); err != nil {
			log.Print(err)
		} else if proxy != nil {
			for _, key := range []string{"tx_rate", "rx_rate"} {
				if rate, ok := proxy[key]; ok {
					sta[key] = rate
				}
			}
		}
	}
	sta["mac"] = parent.String()
	sta["serialno"] = id.String()
	sta["radio"], sta["channel"] = radio["radio"], radio["channel"]
	maps.Copy(sta, traffic)
	if text, err := wl(iface, "rssi"); err != nil {
		log.Print(err)
	} else if signal, err := strconv.Atoi(text); err == nil && signal < 0 {
		sta["signal"] = signal
		if text, err := wl(iface, "noise"); err != nil {
			log.Print(err)
		} else if noise, err := strconv.Atoi(text); err == nil && noise < signal {
			sta["noise"], sta["rssi"] = noise, signal-noise
		}
	}
	link := maps.Clone(radio)
	link["usage"], link["name"], link["bssid"] = "uplink", iface, mac
	ssid, err := nativeSSID(info)
	if err != nil {
		return nil, err
	}
	if mesh != nil && mesh.matches(parent.String()) != (ssid != "") {
		return nil, fmt.Errorf("mesh BSSID and four-address mode disagree")
	}
	if ssid == "" {
		ssid = nvram("wlc_ssid")
	}
	// UniFi retains the previous mesh peer when a repeater omits the BSSID.
	link["uplink_bssid"] = parent.String()
	link["essid"], link["sta_table"] = ssid, []map[string]any{sta}
	return link, nil
}
