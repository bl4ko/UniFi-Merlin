package main

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdopt(t *testing.T) {
	const id = "02:ad:86:00:00:01"
	const paired = "0123456789abcdef0123456789abcdef"
	mac, _ := net.ParseMAC(id)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, err := bounded(r.Body)
		if err != nil || len(b) < 40 || !bytes.Equal(b[8:14], mac) || r.URL.Path != "/inform" {
			t.Error("bad request")
			return
		}
		key, _ := hex.DecodeString(factoryKey)
		gcm := b[15] == 9
		reply := `{"_type":"setparam","mgmt_cfg":"authkey=` + paired + `\nuse_aes_gcm=true\ninform_url=http://example.invalid","cfgversion":"abc"}`
		if gcm {
			key, _ = hex.DecodeString(paired)
			reply = `{"_type":"noop"}`
		}
		data, err := unpack(b, key, gcm)
		if err != nil || !json.Valid(data) {
			t.Error("invalid state")
			return
		}
		out, err := packet(mac, key, []byte(reply), gcm)
		if err != nil {
			t.Error(err)
			return
		}
		if _, err = w.Write(out); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	s := session{Controller: server.URL + "/inform", MAC: id, Key: factoryKey}
	state := map[string]any{"_type": "state"}
	next, err := s.exchange(state)
	if err != nil || !next.GCM || next.Key != paired || next.Version != "abc" || next.Controller != s.Controller {
		t.Fatal("pairing failed", err)
	}
	path := filepath.Join(t.TempDir(), "state")
	if err = next.save(path); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatal("unsafe state file")
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &s) != nil || s != next {
		t.Fatal("pairing lost")
	}
	if again, err := s.exchange(state); err != nil || again != s {
		t.Fatal("heartbeat failed", err)
	}
}

func TestRejectedResponses(t *testing.T) {
	s := session{Key: factoryKey}
	for _, v := range []string{`{"_type":"setparam","mgmt_cfg":"authkey=bad"}`, `{"_type":"upgrade"}`, `{"_type":"setdefault"}`, `{}`} {
		if next, err := s.update([]byte(v)); err == nil || next != s {
			t.Fatal("accepted invalid command")
		}
	}
	key := make([]byte, 16)
	b, err := packet(nil, key, []byte("test"), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{8, 15, 40} {
		bad := bytes.Clone(b)
		bad[i] ^= 1
		if _, err := unpack(bad, key, true); err == nil {
			t.Fatal("accepted modified packet")
		}
	}
	if _, err := unpack(b[:len(b)-1], key, true); err == nil {
		t.Fatal("accepted truncation")
	}
	var compressed bytes.Buffer
	z := zlib.NewWriter(&compressed)
	if _, err = z.Write(make([]byte, limit+1)); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	out, err := packet(nil, key, compressed.Bytes(), false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := unpack(bytes.Clone(out), key, true); err == nil {
		t.Fatal("accepted downgrade")
	}
	out[15] |= 2
	if _, err := unpack(out, key, false); err == nil {
		t.Fatal("accepted oversized response")
	}
}

func TestNetworks(t *testing.T) {
	cfg := "wireless.1.parent=wifi0\nwireless.1.ssid=Lab=AP\naaa.1.id=2\nwireless.2.parent=wifi1\nwireless.2.ssid=Lab=AP\naaa.2.id=2\n"
	want := wlan{SSID: "Lab=AP", ID: "2"}
	if got, _, _ := parseSettings(cfg, "Lab=AP"); got != [2]wlan{want, want} {
		t.Fatal(got)
	}
	if got, _, _ := parseSettings(cfg+"wireless.3.parent=wifi0\nwireless.3.ssid=Guest\naaa.3.id=3", "Lab=AP"); got != [2]wlan{want, want} {
		t.Fatal(got)
	}
}

func TestCurrentChannel(t *testing.T) {
	if currentChannel("No scan in progress.\ncurrent mac channel\t36\ntarget channel\t44\n") != 36 || currentChannel("target channel\t44") != 0 {
		t.Fatal("wrong operating channel")
	}
}

func TestRadioSettings(t *testing.T) {
	cfg := "wireless.1.parent=wifi0\nwireless.1.ssid=Lab\naaa.1.id=2\naaa.1.bss_transition=enabled\nradio.2.phyname=wifi0\nradio.2.mode=master\nradio.2.ieee_mode=11nght20\nradio.1.phyname=wifi1\nradio.1.channel=36\nradio.2.channel="
	for value, want := range map[string]int{"1": 1, "6": 6, "11": 11, "auto": 0, "7": 0, "6 7": 0, "36": 0} {
		networks, got, _ := parseSettings(cfg+value, "Lab")
		if got != want || networks[0].Transition != "enabled" || networks[1].ID != "" {
			t.Fatal(value, got, networks)
		}
	}
}

func TestChannelAndTransition(t *testing.T) {
	dir := t.TempDir()
	mockTools(t, dir)
	t.Setenv("RADIO", dir+"/radio")
	if err := os.WriteFile(dir+"/wl", []byte(`#!/bin/sh
[ "$1" = -i ] && [ "$2" = eth5 ] || exit 1
case "$3" in
 channel) CURRENT=6; if [ -f "$RADIO" ]; then read -r CURRENT <"$RADIO"; fi; echo "current mac channel $CURRENT" ;;
 status) echo 'Chanspec: 2.4GHz channel 6 20MHz (0x1006)' ;;
 csa) [ "$4 $5 $6" = '0 5 11' ] || exit 1; echo 11 >"$RADIO" ;;
 wnm) if [ "$#" = 4 ]; then [ "$4" = 5 ] || exit 1; echo 5 >"$RADIO.wnm"
 elif [ -f "$RADIO.wnm" ]; then echo "0x5: BSS-Transition"
 else echo "0x4: other"; fi ;;
 *) exit 1 ;;
esac
`), 0700); err != nil {
		t.Fatal(err)
	}
	var plan radioPlan
	if err := plan.add("eth5", "wnm", 1, 0); err != nil {
		t.Fatal(err)
	}
	if err := plan.add("eth5", "channel", 36, 0); err == nil {
		t.Fatal("accepted backhaul channel")
	}
	if err := plan.add("eth5", "channel", 11, 0); err != nil {
		t.Fatal(err)
	}
	if len(plan) != 2 || plan[0].target != 5 || plan[1].target != 11 {
		t.Fatal(plan)
	}
	for _, c := range plan {
		if err := c.write(c.target); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPower(t *testing.T) {
	cfg := "radio.1.phyname=wifi0\nradio.1.mode=master\nradio.1.ieee_mode=11nght20\nradio.2.phyname=wifi1\nradio.2.txpower_mode=custom\nradio.2.txpower=10\nradio.1.txpower_mode="
	for value, want := range map[string]int{"auto": autoPower, "disabled": 0, "custom\nradio.1.txpower=13": 13, "custom\nradio.1.txpower=31": 0, "custom\nradio.1.txpower=-1": 0} {
		if _, _, got := parseSettings(cfg+value, "Lab"); got != want {
			t.Fatal(value, got)
		}
	}
	dir := t.TempDir()
	mockTools(t, dir)
	t.Setenv("POWER", dir+"/power")
	if err := os.WriteFile(dir+"/wl", []byte(`#!/bin/sh
[ "$1 $2 $3" = "-i eth5 txpwr1" ] || exit 1
if [ "$#" = 5 ]; then
 [ "$4" = "-q" ] || exit 1
 echo "$5" >"$POWER"
else
 q=127
 if [ -f "$POWER" ]; then read -r q <"$POWER"; fi
 echo "TxPower is $q qdbm, Override is Off"
fi
`), 0700); err != nil {
		t.Fatal(err)
	}
	var plan radioPlan
	if err := plan.add("eth5", "txpwr1", 13, 0); err != nil {
		t.Fatal(err)
	}
	if err := plan[0].write(plan[0].target); err != nil {
		t.Fatal(err)
	}
	if err := plan.add("eth5", "txpwr1", 8, 0); err == nil {
		t.Fatal("overwrote a local cap")
	}
	if err := plan.add("eth5", "txpwr1", autoPower, 13); err != nil {
		t.Fatal(err)
	}
	if err := plan[1].write(plan[1].target); err != nil {
		t.Fatal(err)
	}
	if got, err := plan[1].read(); err != nil || got != driverAuto {
		t.Fatal(got, err)
	}
}

func TestSpectrumRefresh(t *testing.T) {
	request := []byte(`{"_type":"cmd","cmd":"spectrum-scan"}`)
	const paired = "0123456789abcdef0123456789abcdef"
	for _, s := range []session{{Key: factoryKey, GCM: true}, {Key: paired}, {Key: paired, GCM: true}, {Key: "invalid", GCM: true}} {
		next, err := s.update(request)
		var scan scanRequest
		if next != s || errors.As(err, &scan) != (s.Key == paired && s.GCM) {
			t.Fatal("incorrect scan dispatch")
		}
	}
}

func TestBSSOptIn(t *testing.T) {
	cfg := "wireless.1.parent=wifi0\nwireless.1.ssid=Lab\naaa.1.id=2\nwireless.1.l2_isolation=enabled\nwireless.1.hide_ssid=false\nwireless.1.dtim_period=3\naaa.1.proxy_arp=disabled\n"
	networks, _, _ := parseSettings(cfg, "Lab")
	if networks[0].Isolation != "enabled" || networks[0].Hidden != "disabled" {
		t.Fatal(networks)
	}
	if ambiguous, _, _ := parseSettings(cfg+"wireless.1.ssid=Other", "Lab"); ambiguous[0].ID != "" {
		t.Fatal("duplicate SSID accepted")
	}
	dir := radioFixture(t)
	s := session{Key: strings.Repeat("12", 16), GCM: true, WLAN: networks}
	if err := s.provision(s, filepath.Join(dir, "pair"), radioControls{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "calls")); !os.IsNotExist(err) {
		t.Fatal("changed without opt-in")
	}
	if err := s.provision(s, filepath.Join(dir, "pair"), radioControls{bss: true}); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "eth5.ap_isolate")); err != nil || string(b) != "1\n" {
		t.Fatal("missing isolation")
	}
	var plan radioPlan
	if err := plan.add("eth6", "closed", 1, 0); err == nil {
		t.Fatal("uplink accepted")
	}
	data, err := json.Marshal(map[string]string{"_type": "setparam", "system_cfg": cfg})
	if err != nil {
		t.Fatal(err)
	}
	s.GCM = false
	next, err := s.update(data)
	if err != nil || next.WLAN[0].Isolation != "" || next.WLAN[0].Hidden != "" || next.WLAN[0].DTIM != 0 || next.WLAN[0].ProxyARP != "" {
		t.Fatal("unauthenticated settings accepted", err)
	}
}

func mockTools(t *testing.T, dir string) {
	t.Helper()
	oldWL, oldNV, oldDHD := wlPath, nvramPath, dhdPath
	dhdPath = filepath.Join(dir, "dhd")
	wlPath, nvramPath = filepath.Join(dir, "wl"), filepath.Join(dir, "nvram")
	t.Cleanup(func() { wlPath, nvramPath, dhdPath = oldWL, oldNV, oldDHD })
}
