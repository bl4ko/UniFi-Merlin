package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	meshTarget
	Backup    *meshTarget `json:"backup"`
	VLAN      int         `json:"vlan"`
	lastPeer  string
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

type meshTarget struct {
	Parent  string `json:"parent"`
	BSSID   string `json:"bssid"`
	Channel int    `json:"channel"`
}

func (p meshTarget) check(parents map[string]string) error {
	if !validUnicast(p.Parent) || !validUnicast(p.BSSID) || p.Parent == p.BSSID {
		return errors.New("invalid mesh parent")
	}
	if _, found := parents[p.BSSID]; found {
		return errors.New("mesh BSSID must be separate from ordinary uplinks")
	}
	for addr, parent := range parents {
		if validUnicast(addr) && parent == p.Parent {
			return nil
		}
	}
	return errors.New("mesh parent missing from normal uplink map")
}

func (m *meshPeer) matches(bssid string) bool {
	return bssid == m.BSSID || m.Backup != nil && bssid == m.Backup.BSSID
}

func (m *meshPeer) endpoints(parents map[string]string, link surveyLink) (meshTarget, *meshTarget, error) {
	primary, other := m.meshTarget, m.Backup
	if other != nil && parents[link.parent] == other.Parent {
		primary, other = *other, &m.meshTarget
	}
	if m.matches(link.parent) || parents[link.parent] != primary.Parent || primary.Channel != 0 && primary.Channel != link.home[1] {
		return meshTarget{}, nil, errors.New("unexpected primary uplink or channel for mesh activation")
	}
	return primary, other, nil
}

func loadMesh(dir string, parents map[string]string) (*meshPeer, error) {
	data, err := os.ReadFile(filepath.Join(dir, "mesh.json"))
	if err != nil {
		return nil, err
	}
	var m meshPeer
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&m) != nil || decoder.Decode(new(any)) != io.EOF || m.VLAN < 1 || m.VLAN > 4094 {
		return nil, errors.New("invalid mesh settings or client VLAN")
	}
	if err := m.check(parents); err != nil {
		return nil, err
	}
	if b := m.Backup; b != nil {
		if err := b.check(parents); err != nil {
			return nil, err
		}
		if b.Parent == m.Parent || b.BSSID == m.BSSID || b.BSSID == m.Parent || b.Parent == m.BSSID {
			return nil, errors.New("mesh parents and radio addresses must be distinct")
		}
		for _, channel := range []int{m.Channel, b.Channel} {
			switch channel {
			case 36, 40, 44, 48, 149, 153, 157, 161, 165:
			default:
				return nil, errors.New("mesh failover needs two pinned non-DFS channels")
			}
		}
		parents[b.BSSID] = b.Parent
	} else if m.Channel != 0 {
		return nil, errors.New("mesh channel pins require a backup parent")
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

func (m *meshPeer) credentials(system string) (string, error) {
	values := map[string]string{}
	invalid := errors.New("missing or unsupported UniFi mesh profile")
	for _, line := range strings.Split(system, "\n") {
		name, val, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
		if !ok {
			continue
		}
		switch name {
		case "mesh.status", "mesh.version", "mesh.essid", "mesh.psk", "mesh.serial1", "mesh.serial2", "connectivity.status":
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
	if preferred := values["mesh.serial1"]; preferred != "" && !strings.EqualFold(preferred, m.Parent) {
		return "", errors.New("controller prefers a different mesh parent")
	}
	if backup := values["mesh.serial2"]; m.Backup != nil && backup != "" && !strings.EqualFold(backup, m.Backup.Parent) {
		return "", errors.New("controller specifies a different backup parent")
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

func (m *meshPeer) request(mode, runtime string) error {
	if m.action != "" || mode != "enroll" && mode != "boot" {
		return errors.New("invalid or duplicate mesh request")
	}
	if _, err := os.Lstat(runtime); !errors.Is(err, os.ErrNotExist) {
		return errors.New("existing mesh runtime, check guard before retrying")
	}
	if _, err := os.Lstat(filepath.Join(m.dir, "psta.enabled")); !errors.Is(err, os.ErrNotExist) {
		return errors.New("disable PSTA before mesh enrollment")
	}
	enabled, err := peerMarker(m.dir, "mesh.enabled")
	if err != nil || enabled != (mode == "boot") {
		return errors.Join(err, errors.New("mesh enrollment changed"))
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
	primary, other, err := m.endpoints(parents, link)
	if err != nil {
		return err
	}
	args := []string{"./mesh.sh", m.action, primary.BSSID, strconv.Itoa(m.VLAN), link.parent, strconv.Itoa(link.home[1])}
	if other != nil {
		args = append(args, other.BSSID, strconv.Itoa(other.Channel))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", args...)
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
	if m == nil {
		return nil
	}
	return m.recordReport(meshRuntime, state)
}

func (m *meshPeer) recordReport(dir string, state map[string]any) error {
	bssid, _ := state["uplink_bssid"].(string)
	if state["uplink"] != "eth6" || bssid == "" || !m.matches(bssid) {
		m.traffic, m.observed, m.lastPeer = nil, false, ""
		return nil
	}
	if m.lastPeer != bssid {
		m.traffic, m.observed, m.lastPeer = nil, false, bssid
	}
	m.observeClients(state)
	if m.Backup == nil {
		bssid = ""
	}
	return writeMeshHeartbeat(dir, state, m.observed, bssid)
}

func writeMeshHeartbeat(dir string, state map[string]any, traffic bool, bssid string) error {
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
	var writeErr error
	if bssid == "" {
		_, writeErr = fmt.Fprintln(f, now, traffic)
	} else {
		_, writeErr = fmt.Fprintln(f, now, traffic, bssid)
	}
	if err := errors.Join(writeErr, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "inform"))
}

func (m *meshPeer) uplinkSummary(bssid string, channel int, uptime int64, raw []byte) (string, error) {
	target, role := m.meshTarget, "primary"
	if m.Backup != nil && bssid == m.Backup.BSSID {
		target, role = *m.Backup, "backup"
	}
	if bssid != target.BSSID || !channelBand("eth6", channel) || target.Channel != 0 && channel != target.Channel {
		return "", errors.New("mesh association differs from the configured parent or channel")
	}
	fields := strings.Fields(string(raw))
	if m.Backup == nil && len(fields) != 2 || m.Backup != nil && (len(fields) != 3 || fields[2] != bssid) {
		return "", errors.New("no accepted report for the current mesh parent")
	}
	last, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil || last <= 0 || last > uptime || fields[1] != "true" && fields[1] != "false" {
		return "", errors.New("invalid mesh report timestamp or traffic flag")
	}
	if age := uptime - last; age > 90 {
		return "", fmt.Errorf("last accepted mesh report is %d seconds old", age)
	}
	traffic := "No client has increased both counters on this link yet."
	if fields[1] == "true" {
		traffic = "A client's transmit and receive counters increased on this link."
	}
	return fmt.Sprintf("Four-address uplink on %s parent, channel %d. Last accepted report %d seconds ago. %s", role, channel, uptime-last, traffic), nil
}

func (m *meshPeer) checkUplink(bssid string, channel int) error {
	wet, err := wl("eth6", "wet_enab")
	if err != nil {
		return err
	}
	if !m.matches(bssid) && wet == "1" {
		fmt.Println("Ordinary repeater uplink (WET)")
		return nil
	}
	if !m.matches(bssid) || wet != "0" {
		return errors.New("uplink mode differs from the current parent")
	}
	path := filepath.Join(meshRuntime, "inform")
	file, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !file.Mode().IsRegular() || file.Mode().Perm() != 0600 || file.Size() > 64 {
		return errors.New("unexpected mesh report file")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	now, err := routerUptime()
	if err != nil {
		return err
	}
	summary, err := m.uplinkSummary(bssid, channel, now, raw)
	if err != nil {
		return err
	}
	fmt.Println(summary)
	return nil
}
