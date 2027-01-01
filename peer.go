package main

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var peerInterfaces = net.Interfaces
var peerRadios = [...]string{"eth5", "wl1.1"}

type peerIdentity struct {
	ssid  string
	bssid [2]net.HardwareAddr
}

func (s session) localPeer() (peerIdentity, error) {
	var p peerIdentity
	if s.mesh == nil || !s.GCM || !validKey(s.Key) || s.Version == "" || !validUnicast(s.MAC) {
		return p, errors.New("peer discovery requires a configured mesh pairing")
	}
	if !supportedRadios() || strings.ToLower(nvram("lan_hwaddr")) != s.MAC {
		return p, errors.New("unexpected peer hardware or LAN address")
	}
	p.ssid = nvram("wlc_ssid")
	if !visibleSSID(p.ssid) {
		return p, errors.New("expected a visible client network")
	}
	devices, err := peerInterfaces()
	if err != nil {
		return p, err
	}
	var bridge net.HardwareAddr
	for _, d := range devices {
		if d.Flags&net.FlagUp == 0 {
			continue
		}
		if d.Name == "br0" {
			bridge = d.HardwareAddr
		}
		for i, iface := range peerRadios {
			if d.Name == iface {
				p.bssid[i] = d.HardwareAddr
			}
		}
	}
	for i, w := range s.WLAN {
		if w.ID == "" || w.SSID != p.ssid || !validUnicast(p.bssid[i].String()) {
			return p, errors.New("missing or unmatched client broadcast")
		}
	}
	if bridge.String() != s.MAC || !bytes.Equal(bridge, p.bssid[0]) || bytes.Equal(bridge, p.bssid[1]) {
		return p, errors.New("paired address differs from local repeater layout")
	}
	return p, nil
}

func peerMarker(dir, name string) (bool, error) {
	f, err := os.Lstat(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !f.Mode().IsRegular() || f.Mode().Perm() != 0600 || f.Size() != 0 {
		return false, fmt.Errorf("%s must be an empty private file", name)
	}
	return true, nil
}

func (m *meshPeer) peerLink(runtime string, enable bool) (surveyLink, error) {
	var empty surveyLink
	consent, err := peerMarker(m.dir, "peer.enabled")
	if err != nil || consent != enable {
		return empty, errors.Join(err, errors.New("peer permission changed"))
	}
	for _, name := range []string{"mesh.enabled", "active", "armed"} {
		dir := runtime
		if name == "mesh.enabled" {
			dir = m.dir
		}
		present, err := peerMarker(dir, name)
		if err != nil || !present {
			return empty, errors.Join(err, fmt.Errorf("mesh inactive, check %s", name))
		}
	}
	for _, name := range []string{"stop", "change", "changing", "recovering"} {
		if _, err := os.Lstat(filepath.Join(runtime, name)); !errors.Is(err, os.ErrNotExist) {
			return empty, errors.New("mesh transition in progress")
		}
	}
	link, err := currentLink()
	if err != nil {
		return empty, err
	}
	if link.parent != m.lastPeer || !m.matches(link.parent) {
		return empty, errors.New("mesh parent differs from the accepted report")
	}
	wet, err := wl("eth6", "wet_enab")
	if err != nil || wet != "0" {
		return empty, errors.Join(err, errors.New("expected a four-address uplink"))
	}
	return link, nil
}

func (p peerIdentity) verify(want peerTemplates) error {
	deadline := time.Now().Add(time.Second)
	for {
		got, err := p.inspect()
		if err == nil && got == want {
			return nil
		}
		if err != nil || time.Now().After(deadline) {
			return errors.Join(errors.New("peer broadcast readback failed"), err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func (p peerIdentity) apply(m *meshPeer, runtime string, enable bool) (err error) {
	before, err := p.inspect()
	if err != nil || before[0][0].present == enable && before[1][0].present == enable {
		return err
	}
	link, err := m.peerLink(runtime, enable)
	if err != nil {
		return err
	}
	var added []int
	defer func() {
		if err == nil || len(added) == 0 {
			return
		}
		for i := len(added) - 1; i >= 0; i-- {
			err = errors.Join(err, p.set(added[i], false))
		}
		err = errors.Join(err, p.verify(before))
	}()
	want := before
	for i := range peerRadios {
		if before[i][0].present == enable || enable && link.clients[i] != "" {
			continue
		}
		if enable {
			added = append(added, i)
		}
		if err := p.set(i, enable); err != nil {
			return err
		}
		want[i][0].present, want[i][1].present = enable, enable
		if err := p.verify(want); err != nil {
			return err
		}
		if now, err := m.peerLink(runtime, enable); err != nil || now != link {
			return errors.Join(errors.New("link changed during peer update"), err)
		}
	}
	if enable && len(added) == 0 {
		return errors.New("waiting for idle client radios for peer discovery")
	}
	return nil
}

type peerDiscovery struct {
	last    time.Time
	managed bool
}

func (d *peerDiscovery) refresh(s session, runtime string) (err error) {
	if s.mesh == nil || s.mesh.lastPeer == "" || s.mesh.action != "" || time.Since(d.last) < time.Minute {
		return nil
	}
	enable, err := peerMarker(s.mesh.dir, "peer.enabled")
	if err != nil || !enable && !d.managed {
		return err
	}
	if active, err := peerMarker(runtime, "active"); err != nil || !active {
		return errors.Join(err, errors.New("waiting for active mesh"))
	}
	d.last = time.Now()
	lock, err := lockRadio()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, lock.Close()) }()
	p, err := s.localPeer()
	if err != nil {
		return err
	}
	if err = p.apply(s.mesh, runtime, enable); err == nil {
		d.managed = enable
	}
	return err
}

func (s session) checkDiscovery() error {
	enabled, err := peerMarker(s.mesh.dir, "peer.enabled")
	if err != nil {
		return err
	}
	p, err := s.localPeer()
	var current peerTemplates
	if err == nil {
		current, err = p.inspect()
	}
	if err != nil {
		if enabled {
			return err
		}
		fmt.Printf("Peer discovery disabled, templates unavailable (%v)\n", err)
		return nil
	}
	fmt.Printf("Peer discovery enabled %t, announcements on %s %t, %s %t\n",
		enabled, peerRadios[0], current[0][0].present, peerRadios[1], current[1][0].present)
	return nil
}
