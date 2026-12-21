package main

type qualityWindow struct {
	start   int64
	base    retries
	penalty int
}

func (w qualityWindow) update(now int64, c retries) qualityWindow {
	if w.start == 0 || now < w.start || now-w.start > 120 || c.tx < w.base.tx || c.packets < w.base.packets || c.failed < w.base.failed {
		return qualityWindow{start: now, base: c}
	}
	if now-w.start < 60 {
		return w
	}
	retried := c.tx - w.base.tx
	attempts := c.packets - w.base.packets + retried
	penalty := int(min(c.failed-w.base.failed, 100))
	if attempts > 0 {
		pct := int(retried * 100 / attempts)
		penalty += max(0, pct-25) * 100 / 75
	}
	return qualityWindow{start: now, base: c, penalty: min(100, penalty)}
}

// Approximate the legacy UniFi score with the metrics available on Broadcom.
func experience(sta map[string]any, penalty int) (int, bool) {
	snr, ok := sta["rssi"].(int)
	if !ok {
		return 0, false
	}
	score := min(100, snr+75)
	if snr < 15 {
		score = 5*snr + 15
	}
	if snr < 5 {
		score = 0
	}
	reason, anomalies := 0, 0
	if score < 100 {
		reason = 1
	}
	if score < 50 {
		anomalies = 1
	}
	tx, _ := sta["tx_rate"].(uint64)
	rx, _ := sta["rx_rate"].(uint64)
	rate := max(tx, rx)
	if min(tx, rx) > 0 {
		rate = tx/2 + rx/2
	}
	if rate > 0 {
		for _, step := range []struct {
			kbps  uint64
			score int
		}{
			{6000, 10}, {12000, 25}, {18000, 50}, {24000, 70}, {36000, 75}, {54000, 80}, {100000, 85}, {200000, 90}, {400000, 95},
		} {
			if rate <= step.kbps {
				if step.score < score {
					score, reason = step.score, 2
				}
				if step.score < 50 {
					anomalies |= 2
				}
				break
			}
		}
	}
	if 100-penalty < score {
		score, reason = 100-penalty, 16
	}
	if penalty > 50 {
		anomalies |= 16
	}
	sta["satisfaction"], sta["satisfaction_reason"], sta["anomalies"] = score, reason, anomalies
	return score, true
}

type scores struct{ sum, count int }

func (s scores) mean() int {
	if s.count == 0 {
		return -1
	}
	return s.sum / s.count
}

func (a *airCounters) quality(now int64, clients []map[string]any) scores {
	windows := make(map[string]qualityWindow, len(clients))
	var result scores
	for _, sta := range clients {
		mac, _ := sta["mac"].(string)
		var w qualityWindow
		if sample, ok := a.previous[mac]; ok {
			w = a.windows[mac].update(now, sample)
			windows[mac] = w
		}
		if score, ok := experience(sta, w.penalty); ok {
			result.sum += score
			result.count++
		}
	}
	a.windows = windows
	return result
}
