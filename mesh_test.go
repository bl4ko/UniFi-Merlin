package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const syntheticParent = "02:10:20:30:40:50"
const syntheticMesh = "02:10:20:30:40:52"
const meshNetwork = "vwire-0123456789abcdef"

func TestMeshPeer(t *testing.T) {
	dir := t.TempDir()
	write := func(bssid, root string, vlan int) {
		data := fmt.Sprintf(`{"bssid":%q,"parent":%q,"vlan":%d}`, bssid, root, vlan)
		if err := os.WriteFile(filepath.Join(dir, "mesh.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	parents := map[string]string{"02:10:20:30:40:51": syntheticParent}
	for _, v := range []int{-1, 0, 4095} {
		write(syntheticMesh, syntheticParent, v)
		if _, err := loadMesh(dir, parents); err == nil {
			t.Fatal("invalid VLAN", v)
		}
	}
	for _, mac := range []string{"", "00:00:00:00:00:00", "03:11:22:33:44:55", syntheticParent} {
		write(mac, syntheticParent, 5)
		if _, err := loadMesh(dir, parents); err == nil {
			t.Fatal("invalid BSSID", mac)
		}
	}
	write(syntheticMesh, syntheticParent, 5)
	if _, err := loadMesh(dir, nil); err == nil {
		t.Fatal("no known parent")
	}
	m, err := loadMesh(dir, parents)
	if err != nil || m.VLAN != 5 || parents[syntheticMesh] != syntheticParent {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "psta.enabled"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if m.request("boot") == nil {
		t.Fatal("PSTA conflict")
	}
	m.action = "enroll"
	m.requested = time.Now().Add(-3 * time.Minute)
	if m.launch(parents) == nil || m.action != "" {
		t.Fatal("expired job")
	}
}

func TestControllerMeshProfile(t *testing.T) {
	key := strings.Repeat("xY=", 8)
	cfg := "mesh.status=enabled\nmesh.version=3\nconnectivity.status=enabled\nmesh.essid=" + meshNetwork + "\nmesh.psk=" + key + "\nmesh.serial1=" + syntheticParent
	for _, wrong := range []string{
		cfg + "\nmesh.status=enabled", strings.Replace(cfg, "mesh.status=enabled", "mesh.status=disabled", 1),
		strings.Replace(cfg, key, "short", 1), strings.Replace(cfg, key, "**********", 1), strings.Replace(cfg, syntheticParent, syntheticMesh, 1),
		strings.Replace(cfg, "vwire-", "other-", 1), strings.Replace(cfg, "connectivity.status=enabled", "", 1), strings.Replace(cfg, "version=3", "version=2", 1),
	} {
		if value, err := meshCredentials(wrong, syntheticParent); err == nil || value != "" || strings.Contains(err.Error(), key) {
			t.Fatal("invalid profile")
		}
	}
	radioFixture(t)
	for _, auth := range []bool{false, true} {
		link := &meshPeer{Parent: syntheticParent, action: "enroll"}
		s := session{Key: strings.Repeat("ab", 16), GCM: auth, mesh: link}
		raw, err := json.Marshal(map[string]string{"_type": "setparam", "system_cfg": cfg})
		if err != nil {
			t.Fatal(err)
		}
		next, err := s.update(raw)
		if err != nil || (link.profile == meshNetwork+"\n"+key+"\n") != auth {
			t.Fatal("profile authentication", err)
		}
		saved, err := json.Marshal(next)
		if err != nil || strings.Contains(string(saved), key) || strings.Contains(string(saved), meshNetwork) {
			t.Fatal("profile persisted")
		}
	}
}

func TestMeshLinkEvidence(t *testing.T) {
	dir := t.TempDir()
	mockTools(t, dir)
	data := "#!/bin/sh\n[ \"$3\" = ssid ] || exit 1\necho 'Current SSID: \"" + meshNetwork + "\"'\n"
	if err := os.WriteFile(wlPath, []byte(data), 0700); err != nil {
		t.Fatal(err)
	}
	for _, flags := range []string{"DWDS", "DWDS_CAP", "WDS", "DWDS_ACTIVE"} {
		got, err := nativeSSID("flags 0xa: WME " + flags)
		if err != nil || (got == meshNetwork) != (flags == "DWDS_ACTIVE") {
			t.Fatal(flags, err)
		}
	}
	state := map[string]any{"uptime": int64(100)}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeMeshHeartbeat(dir, state, true); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "inform")); err != nil || string(data) != "100 true\n" {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if writeMeshHeartbeat(dir, state, true) == nil {
		t.Fatal("unsafe runtime")
	}
}

func TestMeshTrafficEvidence(t *testing.T) {
	var peer meshPeer
	station := map[string]any{"mac": "02:00:00:01:02:03", "uptime": 20, "authorized": true, "tx_bytes": uint64(7), "rx_bytes": uint64(90)}
	vap := map[string]any{"usage": "uplink", "sta_table": []map[string]any{station}}
	state := map[string]any{"vap_table": []map[string]any{vap}}
	peer.observeClients(state)
	vap["usage"] = "user"
	station["tx_bytes"] = uint64(8)
	station["rx_bytes"] = uint64(92)
	station["uptime"] = 31
	peer.observeClients(state)
	station["tx_bytes"] = uint64(15)
	station["uptime"] = 50
	peer.observeClients(state)
	if peer.observed {
		t.Fatal("uplink or one-way traffic accepted")
	}
	station["tx_bytes"] = uint64(16)
	station["rx_bytes"] = uint64(95)
	station["uptime"] = 51
	peer.observeClients(state)
	if !peer.observed || peer.traffic != nil {
		t.Fatal("bidirectional traffic not detected")
	}
}
