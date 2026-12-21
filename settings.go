package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	minPower   = 6
	maxPower   = 14
	autoPower  = -1
	driverAuto = 127
)

type radioChange struct {
	iface, field   string
	before, target int
}

func (c radioChange) allowed() error {
	if c.iface != "eth5" && c.iface != "wl1.1" {
		return errors.New("unsupported radio interface")
	}
	switch c.field {
	case "closed", "ap_isolate", "proxy_arp", "wnm", "bss_maxassoc", "bssload":
	case "channel", "txpwr1", "dtim":
		if c.iface != "eth5" {
			return errors.New("setting requires independent radio")
		}
	default:
		return errors.New("unsupported radio setting")
	}
	return nil
}

func (c radioChange) command(args ...string) (string, error) {
	if c.field != "ap_isolate" {
		return wl(c.iface, args...)
	}
	// AP_ISOLATE_SENDUP_ALL delegates forwarding to the DHD host driver.
	mode, err := wl(c.iface, "ap_isolate")
	if err != nil {
		return "", err
	}
	if mode != "1" {
		return "", fmt.Errorf("unknown AP forwarding mode on %s", c.iface)
	}
	return driverCommand(dhdPath, c.iface, args...)
}

func (c radioChange) read() (int, error) {
	if err := c.allowed(); err != nil {
		return 0, err
	}
	value, err := c.command(c.field)
	if err != nil {
		return 0, err
	}
	switch c.field {
	case "bss_maxassoc":
		return readLimit(value)
	case "wnm":
		mask, _, _ := strings.Cut(value, ":")
		if n, e := strconv.ParseUint(mask, 0, 32); e == nil {
			return int(n), nil
		}
	case "channel":
		ch := currentChannel(value)
		if ch >= 1 && ch <= 13 {
			return ch, nil
		}
	case "dtim":
		if n, e := strconv.Atoi(value); e == nil && n >= 1 && n <= 255 {
			return n, nil
		}
	case "txpwr1":
		var n int
		if _, e := fmt.Sscanf(value, "TxPower is %d qdbm,", &n); e == nil && n >= 0 && n <= driverAuto && strings.HasSuffix(value, "Override is Off") {
			return n, nil
		}
	default:
		if value == "0" {
			return 0, nil
		}
		if value == "1" {
			return 1, nil
		}
	}
	return 0, fmt.Errorf("unknown %s format on %s", c.field, c.iface)
}

func (c radioChange) write(target int) error {
	if err := c.allowed(); err != nil {
		return err
	}
	args := []string{c.field, strconv.Itoa(target)}
	attempts := 1
	switch c.field {
	case "bss_maxassoc":
		if err := checkCapacity(c.iface, target); err != nil {
			return err
		}
	case "channel":
		args = []string{"csa", "0", "5", strconv.Itoa(target)}
		attempts = 10
	case "txpwr1":
		args = []string{"txpwr1", "-q", strconv.Itoa(target)}
	}
	if _, err := c.command(args...); err != nil {
		return err
	}
	for range attempts {
		if c.field == "channel" {
			time.Sleep(250 * time.Millisecond)
		}
		actual, err := c.read()
		if err != nil {
			return err
		}
		if actual == target {
			return nil
		}
	}
	return fmt.Errorf("%s readback failed on %s", c.field, c.iface)
}

func wireSwitch(v string) string {
	switch v {
	case "enabled", "true", "1":
		return "enabled"
	case "disabled", "false", "0":
		return "disabled"
	}
	return ""
}

type radioPlan []radioChange

func (plan *radioPlan) add(iface, field string, target, previous int) error {
	c := radioChange{iface: iface, field: field, target: target}
	old, err := c.read()
	if err != nil {
		return err
	}
	c.before = old
	switch field {
	case "bss_maxassoc":
		if old != 64 && old != previous {
			return errors.New("local association limit changed")
		}
		if target == releaseLimit {
			c.target = 64
		}
		if err := checkCapacity(iface, c.target); err != nil {
			return err
		}
	case "wnm":
		if target != 0 && target != 1 {
			return errors.New("invalid transition setting")
		}
		c.target = old&^1 | target
	case "channel":
		if target != 1 && target != 6 && target != 11 {
			return errors.New("invalid 2.4 GHz channel")
		}
		if old != target {
			status, err := wl(iface, "status")
			if err != nil {
				return err
			}
			if width, _ := channelWidth(status); width != 20 {
				return errors.New("expected 20 MHz on eth5")
			}
		}
	case "txpwr1":
		if target == autoPower {
			c.target = driverAuto
		} else if target >= minPower && target <= maxPower {
			c.target = target * 4
		} else {
			return errors.New("invalid power cap")
		}
		if old != c.target && old != driverAuto && (previous < minPower || previous > maxPower || old != previous*4) {
			return errors.New("local power setting changed")
		}
	case "dtim":
		if target < 1 || target > 255 {
			return errors.New("invalid DTIM")
		}
	default:
		if target != 1 && target != 0 {
			return errors.New("invalid BSS mode")
		}
	}
	if old != c.target {
		*plan = append(*plan, c)
	}
	return nil
}

func (s session) plan(previousPower int, controls radioControls) (radioPlan, error) {
	if !s.GCM || !validKey(s.Key) {
		return nil, errors.New("radio management requires a paired GCM session")
	}
	if nvram("productid") != "RT-AC86U" || nvram("wlc_band") != "1" || nvram("wl1_mode") != "wet" || nvram("wl0_ifname") != "eth5" || nvram("wl1_ifname") != "eth6" {
		return nil, errors.New("unexpected radio layout")
	}
	var plan radioPlan
	parent := nvram("wlc_ssid")
	for i, iface := range []string{"eth5", "wl1.1"} {
		w := s.WLAN[i]
		if w.ID == "" {
			continue
		}
		prefix := []string{"wl0", "wl1.1"}[i]
		if w.SSID == "" || w.SSID != parent || w.SSID != nvram(prefix+"_ssid") || nvram(prefix+"_bss_enabled") != "1" {
			return nil, fmt.Errorf("%s no longer matches controller broadcast", iface)
		}
		for _, field := range []struct{ name, mode string }{
			{"wnm", w.Transition}, {"ap_isolate", w.Isolation}, {"closed", w.Hidden}, {"proxy_arp", w.ProxyARP}, {"bssload", w.QBSS},
		} {
			if field.mode == "" || (!controls.bss && field.name != "wnm") {
				continue
			}
			bit := 0
			if field.mode == "enabled" {
				bit = 1
			} else if field.mode != "disabled" {
				return nil, errors.New("invalid saved BSS mode")
			}
			if err := plan.add(iface, field.name, bit, 0); err != nil {
				return nil, err
			}
		}
		if controls.limits && (w.ClientLimit > 0 || w.ClientLimit == releaseLimit && s.AppliedLimits[i] > 0) {
			if err := plan.add(iface, "bss_maxassoc", w.ClientLimit, s.AppliedLimits[i]); err != nil {
				return nil, err
			}
		}
		if i == 0 && controls.bss && w.DTIM != 0 {
			if err := plan.add(iface, "dtim", w.DTIM, 0); err != nil {
				return nil, err
			}
		}
	}
	if s.WLAN[0].ID != "" {
		if s.PowerDBM > 0 || (s.PowerDBM == autoPower && previousPower > 0) {
			if err := plan.add("eth5", "txpwr1", s.PowerDBM, previousPower); err != nil {
				return nil, err
			}
		}
		if s.Channel != 0 {
			if err := plan.add("eth5", "channel", s.Channel, 0); err != nil {
				return nil, err
			}
		}
	}
	return plan, nil
}

func (plan radioPlan) restore() error {
	var failed error
	for i := len(plan) - 1; i >= 0; i-- {
		c := plan[i]
		if old, err := c.read(); err == nil && old == c.before && c.field != "channel" {
			continue
		}
		if err := c.write(c.before); err != nil {
			failed = errors.Join(failed, fmt.Errorf("restore %s %s: %w", c.iface, c.field, err))
		}
	}
	return failed
}

func (plan radioPlan) commit(save func() error) error {
	if len(plan) == 0 {
		return save()
	}
	link, err := currentLink()
	if err != nil {
		return err
	}
	for i, c := range plan {
		actual, err := c.read()
		if err != nil || actual != c.before {
			return errors.Join(fmt.Errorf("%s %s changed during provisioning", c.iface, c.field), err, plan[:i].restore())
		}
		if err := c.write(c.target); err != nil {
			return errors.Join(err, plan[:i+1].restore())
		}
		if c.field == "channel" {
			link.home[0] = c.target
		}
	}
	now, err := currentLink()
	if err != nil || now != link {
		return errors.Join(errors.New("wireless link changed during provisioning"), err, plan.restore())
	}
	for _, c := range plan {
		if actual, err := c.read(); err != nil || actual != c.target {
			return errors.Join(fmt.Errorf("final %s %s readback failed", c.iface, c.field), err, plan.restore())
		}
	}
	if err := save(); err != nil {
		return errors.Join(err, plan.restore())
	}
	return nil
}

func (s *session) provision(old session, path string, controls radioControls) error {
	lock, err := lockRadio()
	if err != nil {
		return err
	}
	defer lock.Close()
	plan, err := s.plan(old.PowerDBM, controls)
	if err != nil {
		return err
	}
	next := *s
	if controls.limits {
		for i, w := range s.WLAN {
			if w.ID != "" && w.ClientLimit != 0 {
				next.AppliedLimits[i] = max(w.ClientLimit, 0)
			}
		}
	}
	err = plan.commit(func() error {
		if old == next {
			return nil
		}
		return next.save(path)
	})
	if err == nil {
		*s = next
	}
	return err
}
