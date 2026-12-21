package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const releaseLimit = -1

type radioControls struct{ bss, limits bool }

func controllerLimit(fields map[string]string, band int) int {
	phy := []string{"wifi0", "wifi1"}[band]
	label := []string{"ng", "na"}[band]
	idx := ""
	for key, value := range fields {
		if !strings.HasPrefix(key, "radio.") || !strings.HasSuffix(key, ".phyname") || value != phy {
			continue
		}
		if idx != "" {
			return 0
		}
		idx = strings.TrimSuffix(strings.TrimPrefix(key, "radio."), ".phyname")
	}
	if idx == "" {
		return 0
	}
	prefix := "stamgr." + idx + "."
	b := fields[prefix+"radio"]
	status, hasStatus := fields[prefix+"loadbalance.status"]
	maximum, hasMax := fields[prefix+"loadbalance.maxsta"]
	if b == "" && !hasStatus && !hasMax {
		// Network can drop the entire station manager block when disabled.
		for k, v := range fields {
			if strings.HasPrefix(k, "stamgr.") && strings.HasSuffix(k, ".radio") && v == label {
				return 0
			}
		}
		return releaseLimit
	}
	if b != label {
		return 0
	}
	switch wireSwitch(status) {
	case "disabled":
		return releaseLimit
	case "enabled":
		n, e := strconv.ParseUint(maximum, 10, 8)
		if e == nil && n > 0 && n <= 64 {
			return int(n)
		}
	}
	return 0
}

func readLimit(value string) (int, error) {
	decimal, _, _ := strings.Cut(value, " ")
	n, err := strconv.Atoi(decimal)
	if err == nil && n >= 1 && n <= 64 && (value == strconv.Itoa(n) || value == fmt.Sprintf("%d (0x%x)", n, n)) {
		return n, nil
	}
	return 0, errors.New("invalid driver association limit")
}

func checkCapacity(iface string, target int) error {
	if target < 1 || target > 64 {
		return errors.New("association limit out of range")
	}
	raw, err := wl(iface, "maxassoc")
	if err != nil {
		return err
	}
	if n, err := readLimit(raw); err != nil || n != 64 {
		return errors.New("unexpected radio association capacity")
	}
	list, err := wl(iface, "assoclist")
	if err != nil {
		return err
	}
	count := 0
	for _, line := range strings.Split(list, "\n") {
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != "assoclist" || !validUnicast(strings.ToLower(fields[1])) {
			return errors.New("invalid association list")
		}
		count++
	}
	if count > target {
		return errors.New("association limit below current client count")
	}
	return nil
}
