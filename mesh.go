package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const meshRuntime = "/tmp/merlin-mesh"

type meshPeer struct {
	BSSID     string `json:"bssid"`
	Parent    string `json:"parent"`
	VLAN      int    `json:"vlan"`
	dir       string
	action    string
	profile   string
	requested time.Time
	traffic   map[string]trafficSample
	observed  bool
}

func validUnicast(s string) bool {
	a, err := net.ParseMAC(s)
	return err == nil && len(a) == 6 && a[0]&1 == 0 && a.String() == s && s != "00:00:00:00:00:00"
}

func loadMesh(dir string, parents map[string]string) (*meshPeer, error) {
	data, err := os.ReadFile(filepath.Join(dir, "mesh.json"))
	if err != nil {
		return nil, err
	}
	var m meshPeer
	if json.Unmarshal(data, &m) != nil || !validUnicast(m.Parent) || !validUnicast(m.BSSID) || m.Parent == m.BSSID || m.VLAN < 1 || m.VLAN > 4094 {
		return nil, errors.New("invalid mesh parent or client VLAN")
	}
	known := false
	for bssid, parent := range parents {
		if bssid == m.BSSID && parent != m.Parent {
			return nil, errors.New("conflicting mesh parent mapping")
		}
		if validUnicast(bssid) && bssid != m.BSSID && parent == m.Parent {
			known = true
		}
	}
	if !known {
		return nil, errors.New("mesh parent missing from normal uplink map")
	}
	parents[m.BSSID] = m.Parent
	m.dir = dir
	return &m, nil
}

func meshSSID(s string) bool {
	suffix, ok := strings.CutPrefix(s, "vwire-")
	if !ok || len(suffix) != 16 {
		return false
	}
	_, err := hex.DecodeString(suffix)
	return err == nil
}

func meshCredentials(system, parent string) (string, error) {
	values := map[string]string{}
	invalid := errors.New("missing or unsupported UniFi mesh profile")
	for _, line := range strings.Split(system, "\n") {
		name, val, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
		if !ok {
			continue
		}
		switch name {
		case "mesh.status", "mesh.version", "mesh.essid", "mesh.psk", "mesh.serial1", "connectivity.status":
			if _, dup := values[name]; dup {
				return "", invalid
			}
			values[name] = val
		}
	}
	if values["mesh.status"] != "enabled" || values["mesh.version"] != "3" {
		return "", errors.New("controller did not enable mesh v3")
	}
	if values["connectivity.status"] != "enabled" {
		return "", errors.New("controller did not enable connectivity monitoring")
	}
	if !meshSSID(values["mesh.essid"]) {
		return "", errors.New("unexpected controller mesh SSID format")
	}
	if preferred := values["mesh.serial1"]; preferred != "" && !strings.EqualFold(preferred, parent) {
		return "", errors.New("controller prefers a different mesh parent")
	}
	key := values["mesh.psk"]
	if len(key) < 8 || len(key) > 63 || strings.Trim(key, "*") == "" {
		return "", invalid
	}
	for _, c := range key {
		if c < 32 || c > 126 {
			return "", invalid
		}
	}
	return values["mesh.essid"] + "\n" + key + "\n", nil
}

func (m *meshPeer) request(mode string) error {
	if m.action != "" || mode != "enroll" && mode != "boot" {
		return errors.New("invalid or duplicate mesh request")
	}
	if _, err := os.Lstat(meshRuntime); !errors.Is(err, os.ErrNotExist) {
		return errors.New("existing mesh runtime, check guard before retrying")
	}
	if _, err := os.Lstat(filepath.Join(m.dir, "psta.enabled")); !errors.Is(err, os.ErrNotExist) {
		return errors.New("disable PSTA before mesh enrollment")
	}
	m.action = mode
	m.requested = time.Now()
	return nil
}

func (m *meshPeer) launch(parents map[string]string) error {
	if m == nil || m.action == "" {
		return nil
	}
	if time.Since(m.requested) > 2*time.Minute {
		m.action, m.profile = "", ""
		return errors.New("mesh request expired")
	}
	if m.profile == "" {
		return nil
	}
	defer func() { m.action, m.profile = "", "" }()
	link, err := currentLink()
	if err != nil {
		return err
	}
	if parents[link.parent] != m.Parent || link.parent == m.BSSID {
		return errors.New("unexpected primary uplink for mesh activation")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "./mesh.sh", m.action, m.BSSID, strconv.Itoa(m.VLAN), link.parent, strconv.Itoa(link.home[1]))
	cmd.Dir = m.dir
	cmd.Stdin = strings.NewReader(m.profile)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("mesh preflight or launch failed: %w", err)
	}
	return nil
}

func nativeSSID(info string) (string, error) {
	active := false
	for _, line := range strings.Split(info, "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || f[0] != "flags" {
			continue
		}
		for _, flag := range f[2:] {
			if flag == "DWDS_ACTIVE" {
				active = true
			}
		}
	}
	if !active {
		return "", nil
	}
	val, err := wl("eth6", "ssid")
	if err != nil {
		return "", err
	}
	name, err := strconv.Unquote(strings.TrimSpace(strings.TrimPrefix(val, "Current SSID:")))
	if err != nil || !meshSSID(name) {
		return "", errors.New("unexpected DWDS network")
	}
	return name, nil
}

type trafficSample struct {
	tx, rx uint64
	uptime int
}

func (m *meshPeer) observeClients(state map[string]any) {
	if m.observed {
		return
	}
	current := map[string]trafficSample{}
	vaps, _ := state["vap_table"].([]map[string]any)
	for _, vap := range vaps {
		if vap["usage"] != "user" {
			continue
		}
		stations, _ := vap["sta_table"].([]map[string]any)
		for _, sta := range stations {
			mac, _ := sta["mac"].(string)
			tx, t := sta["tx_bytes"].(uint64)
			rx, r := sta["rx_bytes"].(uint64)
			up, u := sta["uptime"].(int)
			if !validUnicast(mac) || !t || !r || !u || sta["authorized"] != true {
				continue
			}
			old, ok := m.traffic[mac]
			if ok && up > old.uptime && tx > old.tx && rx > old.rx {
				m.observed = true
				m.traffic = nil
				return
			}
			current[mac] = trafficSample{tx, rx, up}
		}
	}
	m.traffic = current
}

func (m *meshPeer) reportAccepted(state map[string]any) error {
	if m == nil || state["uplink_bssid"] != m.BSSID || state["uplink"] != "eth6" {
		return nil
	}
	m.observeClients(state)
	return writeMeshHeartbeat(meshRuntime, state, m.observed)
}

func writeMeshHeartbeat(dir string, state map[string]any, traffic bool) error {
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode().Perm() != 0700 {
		return errors.New("unsafe mesh runtime directory")
	}
	now, ok := state["uptime"].(int64)
	if !ok || now <= 0 {
		return errors.New("missing mesh uptime")
	}
	f, err := os.CreateTemp(dir, ".inform-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := fmt.Fprintln(f, now, traffic)
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "inform"))
}
