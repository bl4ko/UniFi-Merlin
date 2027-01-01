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
	if m.request("boot", filepath.Join(dir, "runtime")) == nil {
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
		if value, err := (&meshPeer{meshTarget: meshTarget{Parent: syntheticParent}}).credentials(wrong); err == nil || value != "" || strings.Contains(err.Error(), key) {
			t.Fatal("invalid profile")
		}
	}
	radioFixture(t)
	for _, auth := range []bool{false, true} {
		link := &meshPeer{meshTarget: meshTarget{Parent: syntheticParent}, action: "enroll"}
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
	if err := writeMeshHeartbeat(dir, state, true, ""); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "inform")); err != nil || string(data) != "100 true\n" {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if writeMeshHeartbeat(dir, state, true, "") == nil {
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

func TestBackupIdentityAndSelection(t *testing.T) {
	dir := t.TempDir()
	const second = "02:10:20:30:41:50"
	const alternate = "02:10:20:30:41:52"
	const ordinary = "02:10:20:30:40:51"
	const other = "02:10:20:30:41:51"
	cfg := fmt.Sprintf(`{"parent":%q,"bssid":%q,"channel":36,"vlan":7,"backup":{"parent":%q,"bssid":%q,"channel":44}}`, syntheticParent, syntheticMesh, second, alternate)
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "mesh.json"), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	parents := map[string]string{ordinary: syntheticParent, other: second}
	for _, tc := range [][2]string{
		{alternate, syntheticMesh}, {second, syntheticParent}, {alternate, ordinary}, {second, syntheticMesh},
		{alternate, other}, {second, "02:10:20:30:88:50"}, {alternate, "03:10:20:30:41:52"},
		{"36", "0"}, {"44", "52"}, {"44", "6"}, {`"channel":44`, `"channel":44,"vlan":8`},
		{`"backup"`, `"other"`}, {`}}`, `}}{}`},
	} {
		write(strings.Replace(cfg, tc[0], tc[1], 1))
		if _, err := loadMesh(dir, parents); err == nil || len(parents) != 2 {
			t.Fatal("invalid backup accepted or mapping changed", tc)
		}
	}
	write(cfg)
	m, err := loadMesh(dir, parents)
	if err != nil || m.Backup == nil || parents[alternate] != second || parents[syntheticMesh] != syntheticParent {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		from           string
		ch             int
		first, standby string
	}{
		{ordinary, 36, syntheticMesh, alternate}, {other, 44, alternate, syntheticMesh},
		{ordinary, 44, "", ""}, {alternate, 44, "", ""}, {syntheticMesh, 36, "", ""}, {"02:10:20:30:42:50", 36, "", ""},
	} {
		one, two, err := m.endpoints(parents, surveyLink{parent: tc.from, home: [2]int{6, tc.ch}})
		if tc.first == "" {
			if err == nil {
				t.Fatal("unexpected WET uplink", tc)
			}
		} else if err != nil || one.BSSID != tc.first || two == nil || two.BSSID != tc.standby {
			t.Fatal(tc, err)
		}
	}
	push := "mesh.status=enabled\nmesh.version=3\nconnectivity.status=enabled\nmesh.essid=" + meshNetwork + "\nmesh.psk=synthetic-passphrase\nmesh.serial1=" + syntheticParent + "\nmesh.serial2="
	if _, err = m.credentials(push + second); err != nil {
		t.Fatal(err)
	}
	if _, err = m.credentials(push + ordinary); err == nil {
		t.Fatal("accepted different controller backup")
	}
}

func TestReportsFollowAuthenticatedMeshPeer(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	const backup = "02:10:20:30:41:52"
	m := meshPeer{meshTarget: meshTarget{BSSID: syntheticMesh}, Backup: &meshTarget{BSSID: backup}}
	state := map[string]any{"uplink": "eth6", "uplink_bssid": syntheticMesh, "uptime": int64(100)}
	m.observed, m.lastPeer = true, syntheticMesh
	read := func(expect string) {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, "inform"))
		if err != nil || string(b) != expect {
			t.Fatal(string(b), err)
		}
	}
	report := func() {
		t.Helper()
		if err := m.recordReport(dir, state); err != nil {
			t.Fatal(err)
		}
	}
	report()
	read("100 true " + syntheticMesh + "\n")
	state["uplink_bssid"], state["uptime"] = backup, int64(120)
	report()
	read("120 false " + backup + "\n")
	state["uplink_bssid"], state["uptime"] = "02:10:20:30:99:98", int64(140)
	report()
	read("120 false " + backup + "\n")
	if m.lastPeer != "" || m.observed {
		t.Fatal("carried evidence between networks")
	}
	state["uplink_bssid"], state["uplink"] = syntheticMesh, "eth5"
	report()
	read("120 false " + backup + "\n")
}

func TestUplinkAfterMeshFallback(t *testing.T) {
	radioFixture(t)
	const ordinary = "02:10:20:30:40:51"
	const driver = `#!/bin/sh
case "$3" in
bssid) echo "$PARENT";;
sta_info) echo "state: AUTHENTICATED ASSOCIATED AUTHORIZED"; echo "flags 0x1: WME $FLAGS";;
ssid) echo 'Current SSID: "vwire-0123456789abcdef"';;
rssi) echo -61;;
noise) echo -92;;
*) exit 1;;
esac
`
	if err := os.WriteFile(wlPath, []byte(driver), 0700); err != nil {
		t.Fatal(err)
	}
	metrics := telemetry{parents: map[string]string{ordinary: syntheticParent, syntheticMesh: syntheticParent}}
	peer := meshPeer{meshTarget: meshTarget{BSSID: syntheticMesh}}
	for _, tc := range []struct{ bssid, flags, ssid string }{
		{syntheticMesh, "DWDS_ACTIVE", meshNetwork},
		{ordinary, "DWDS_CAP", "Lab"},
		{syntheticMesh, "DWDS_CAP", ""},
		{ordinary, "DWDS_ACTIVE", ""},
	} {
		t.Setenv("PARENT", tc.bssid)
		t.Setenv("FLAGS", tc.flags)
		link, err := metrics.uplinkStats("eth6", "02:10:20:30:40:53", "", &peer, map[string]any{}, nil)
		if tc.ssid == "" {
			if err == nil || link != nil {
				t.Fatal("accepted inconsistent link", tc)
			}
		} else if err != nil || link["uplink_bssid"] != tc.bssid || link["essid"] != tc.ssid {
			t.Fatal(tc, link, err)
		}
	}
}

func TestMeshUplinkSummary(t *testing.T) {
	const other = "02:10:20:30:41:52"
	p := meshPeer{meshTarget: meshTarget{BSSID: syntheticMesh}}
	got, err := p.uplinkSummary(syntheticMesh, 36, 101, []byte("100 true\n"))
	if err != nil || !strings.Contains(got, "primary parent, channel 36") || strings.Contains(got, syntheticMesh) {
		t.Fatal(got, err)
	}
	p.Channel = 36
	p.Backup = &meshTarget{BSSID: other, Channel: 44}
	got, err = p.uplinkSummary(other, 44, 110, []byte("100 false "+other+"\n"))
	if err != nil || !strings.Contains(got, "backup parent, channel 44") || !strings.Contains(got, "10 seconds ago") || !strings.Contains(got, "No client has increased") || strings.Contains(got, other) {
		t.Fatal(got, err)
	}
	for _, raw := range []string{"", "100 true", "100 true " + syntheticMesh, "100 invalid " + other, "100 true " + other + " extra", "111 true " + other, "0 true " + other, "19 false " + other} {
		if _, err := p.uplinkSummary(other, 44, 110, []byte(raw)); err == nil {
			t.Fatal("bad report accepted", raw)
		}
	}
	if _, err := p.uplinkSummary(other, 36, 110, []byte("100 true "+other)); err == nil {
		t.Fatal("incorrect channel accepted")
	}
}
