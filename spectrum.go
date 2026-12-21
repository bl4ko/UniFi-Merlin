package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

type measurement struct {
	tx, rx, other int
	stamp         uint32
}

func channelFrequency(channel int) int {
	switch {
	case channel >= 1 && channel <= 13:
		return 2407 + channel*5
	case channel >= 36 && channel <= 177:
		return 5000 + channel*5
	}
	return 0
}

func channelBand(iface string, channel int) bool {
	return channelFrequency(channel) != 0 && ((iface == "eth5" && channel < 14) || (iface == "eth6" && channel >= 36))
}

func parseChannelStats(iface string, data []byte) (map[int]measurement, error) {
	const header, rowSize = 12, 36
	invalid := errors.New("invalid Broadcom channel measurements")
	if len(data) < header {
		return nil, invalid
	}
	le := binary.LittleEndian
	size, version, n := int(le.Uint32(data)), le.Uint32(data[4:]), int(le.Uint32(data[8:]))
	if version != 2 || n < 1 || n > (len(data)-header)/rowSize || size != header+n*rowSize {
		return nil, invalid
	}
	out := make(map[int]measurement, n)
	for i := 0; i < n; i++ {
		p := data[header+i*rowSize:][:rowSize]
		spec := le.Uint16(p[18:])
		ch := int(spec & 255)
		if !channelBand(iface, ch) || (iface == "eth5" && spec>>8 != 0x10) || (iface == "eth6" && spec>>8 != 0xd0) {
			continue
		}
		if _, dup := out[ch]; dup {
			return nil, invalid
		}
		stamp := le.Uint32(p[20:])
		if stamp == 0 || int8(p[17]) >= 0 || p[17] == 128 {
			continue
		}
		tx, rx := int(p[8]), int(p[9])
		if tx+rx > 100 || p[10] > 100 || p[11] > 100 || p[12] > 100 {
			continue
		}
		other := min(100-tx-rx, int(p[10])+int(p[11])+int(p[12]))
		out[ch] = measurement{tx, rx, other, stamp}
	}
	if len(out) == 0 {
		return nil, invalid
	}
	return out, nil
}

type block struct{ channel, width, center int }

func decodeChanspec(iface string, spec uint16) (block, bool) {
	if (iface == "eth5" && spec>>14 != 0) || (iface == "eth6" && spec>>14 != 3) {
		return block{}, false
	}
	width := [8]int{2: 20, 3: 40, 4: 80, 5: 160}[spec>>11&7]
	slot := int(spec >> 8 & 7)
	if width == 0 || slot >= width/20 || iface == "eth5" && width > 40 {
		return block{}, false
	}
	center := int(spec & 255)
	channel := center - 2*(width/20-1) + 4*slot
	if !channelBand(iface, channel) || !channelBand(iface, center) {
		return block{}, false
	}
	return block{channel, width, channelFrequency(center)}, true
}

func channelPlan(iface, data string) ([]block, error) {
	var plan []block
	seen := map[[2]int]bool{}
	for _, line := range strings.Split(strings.TrimSpace(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return nil, errors.New("unexpected chanspec list")
		}
		spec, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(fields[1], "("), ")"), 0, 16)
		if err != nil {
			return nil, errors.New("invalid chanspec")
		}
		b, ok := decodeChanspec(iface, uint16(spec))
		if !ok {
			continue
		}
		key := [2]int{b.channel, b.width}
		// UniFi uses one 40 MHz block per primary on overlapping 2.4 GHz channels.
		if iface == "eth5" && b.width == 40 && (b.center > channelFrequency(b.channel)) != (b.channel <= 7) {
			continue
		}
		if !seen[key] {
			plan = append(plan, b)
			seen[key] = true
		}
	}
	if len(plan) == 0 {
		return nil, fmt.Errorf("no legal channels for %s", iface)
	}
	sort.Slice(plan, func(i, j int) bool {
		if plan[i].width != plan[j].width {
			return plan[i].width < plan[j].width
		}
		return plan[i].channel < plan[j].channel
	})
	return plan, nil
}

func spectrumRows(home int, samples map[int]measurement, plan []block) ([]map[string]int, int) {
	current, ok := samples[home]
	if !ok {
		return nil, 0
	}
	var rows []map[string]int
	age := 0
	for _, b := range plan {
		m, ok := samples[b.channel]
		if !ok {
			continue
		}
		// Firmware timestamps are wrapping milliseconds on the radio's own clock.
		delta := time.Duration(int32(current.stamp-m.stamp)) * time.Millisecond
		if delta < -3*time.Second || delta > 24*time.Hour {
			continue
		}
		age = max(age, int(delta/time.Second))
		rows = append(rows, map[string]int{"channel": b.channel, "width": b.width, "center_freq": b.center, "utilization": m.tx + m.rx + m.other, "interference": m.other})
	}
	return rows, age
}

func loadPlan(iface string) ([]block, error) {
	output, err := wl(iface, "chanspecs")
	if err != nil {
		return nil, err
	}
	return channelPlan(iface, output)
}
