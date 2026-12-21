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

func (s session) apply(previousPower int, manageBSS bool) error {
	if !s.GCM || s.Key == factoryKey || nvram("wlc_band") != "1" || nvram("wl0_ifname") != "eth5" {
		return nil
	}
	lock, err := lockRadio()
	if err != nil {
		return err
	}
	defer lock.Close()
	for i, iface := range []string{"eth5", "wl1.1"} {
		w := s.WLAN[i]
		prefix := []string{"wl0", "wl1.1"}[i]
		if w.ID == "" || w.SSID == "" || w.SSID != nvram(prefix+"_ssid") || nvram(prefix+"_bss_enabled") != "1" {
			continue
		}
		if manageBSS {
			if err := bssSwitch(iface, "ap_isolate", w.Isolation); err != nil {
				return err
			}
			if err := bssSwitch(iface, "closed", w.Hidden); err != nil {
				return err
			}
		}
		if w.Transition != "" {
			if err := transition(iface, w.Transition); err != nil {
				return err
			}
		}
		if i == 0 && (s.PowerDBM > 0 || (s.PowerDBM == autoPower && previousPower > 0)) {
			if err := setPower(s.PowerDBM, previousPower); err != nil {
				return err
			}
		}
		if i == 0 && s.Channel != 0 {
			if err := setChannel(s.Channel); err != nil {
				return err
			}
		}
	}
	return nil
}

func transition(iface, mode string) error {
	current, err := wl(iface, "wnm")
	if err != nil {
		return err
	}
	mask, _, ok := strings.Cut(current, ":")
	if !ok {
		return errors.New("unknown WNM format")
	}
	value, err := strconv.ParseUint(mask, 0, 32)
	if err != nil {
		return err
	}
	target := value &^ 1
	switch mode {
	case "enabled":
		target |= 1
	case "disabled":
	default:
		return errors.New("invalid BSS transition setting")
	}
	if target == value {
		return nil
	}
	if _, err = wl(iface, "wnm", strconv.FormatUint(target, 10)); err != nil {
		return err
	}
	actual, err := wl(iface, "wnm")
	if err != nil {
		return err
	}
	if !strings.HasPrefix(actual, fmt.Sprintf("0x%x:", target)) {
		return errors.New("BSS transition readback failed")
	}
	return nil
}

func setChannel(target int) error {
	if target != 1 && target != 6 && target != 11 {
		return errors.New("invalid 2.4 GHz channel")
	}
	output, err := wl("eth5", "channel")
	if err != nil {
		return err
	}
	current := currentChannel(output)
	if current == target {
		return nil
	}
	if current < 1 || current > 13 {
		return errors.New("unknown 2.4 GHz channel")
	}
	status, err := wl("eth5", "status")
	if err != nil {
		return err
	}
	if width, _ := channelWidth(status); width != 20 {
		return errors.New("expected 20 MHz on eth5")
	}
	if _, err := wl("eth5", "csa", "0", "5", strconv.Itoa(target)); err != nil {
		return err
	}
	for range 10 {
		time.Sleep(250 * time.Millisecond)
		actual, err := wl("eth5", "channel")
		if err != nil {
			return err
		}
		if currentChannel(actual) == target {
			return nil
		}
	}
	return errors.New("channel switch not confirmed")
}

func currentPower() (int, error) {
	output, err := wl("eth5", "txpwr1")
	if err != nil {
		return 0, err
	}
	var value int
	if _, err := fmt.Sscanf(output, "TxPower is %d qdbm,", &value); err != nil || !strings.HasSuffix(output, "Override is Off") {
		return 0, errors.New("unexpected power mode")
	}
	return value, nil
}

func setPower(dbm, previous int) error {
	target := driverAuto
	if dbm != autoPower {
		if dbm < minPower || dbm > maxPower {
			return errors.New("invalid 2.4 GHz power cap")
		}
		target = dbm * 4
	}
	old, err := currentPower()
	if err != nil {
		return err
	}
	if old == target {
		return nil
	}
	if old != driverAuto && (previous <= 0 || old != previous*4) {
		return errors.New("local power setting changed")
	}
	if _, err = wl("eth5", "txpwr1", "-q", strconv.Itoa(target)); err != nil {
		return err
	}
	if got, err := currentPower(); err == nil && got == target {
		return nil
	}
	_, restoreErr := wl("eth5", "txpwr1", "-q", strconv.Itoa(old))
	return errors.Join(errors.New("power readback failed"), restoreErr)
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

func bssSwitch(iface, field, mode string) error {
	if mode == "" {
		return nil
	}
	if (iface != "eth5" && iface != "wl1.1") || (field != "closed" && field != "ap_isolate") {
		return errors.New("unsupported BSS setting")
	}
	var target string
	switch mode {
	case "enabled":
		target = "1"
	case "disabled":
		target = "0"
	default:
		return errors.New("invalid BSS mode")
	}
	old, err := wl(iface, field)
	if err != nil {
		return err
	}
	if old == target {
		return nil
	}
	if old != "0" && old != "1" {
		return fmt.Errorf("unknown %s format", field)
	}
	if _, err = wl(iface, field, target); err != nil {
		return err
	}
	if actual, err := wl(iface, field); err == nil && actual == target {
		return nil
	}
	_, restoreErr := wl(iface, field, old)
	return errors.Join(fmt.Errorf("%s readback failed on %s", field, iface), restoreErr)
}
