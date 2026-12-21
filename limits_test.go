package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadBalanceSettings(t *testing.T) {
	const cfg = "radio.1.phyname=wifi1\nradio.2.phyname=wifi0\nwireless.6.parent=wifi0\nwireless.6.ssid=Lab\naaa.6.id=2\nwireless.1.parent=wifi1\nwireless.1.ssid=Lab\naaa.1.id=2\n"
	const sm = "stamgr.2.radio=ng\nstamgr.2.loadbalance.status=true\nstamgr.2.loadbalance.maxsta="
	for _, tc := range []struct {
		block string
		want  int
	}{
		{sm + "8", 8}, {sm + "64", 64}, {sm + "65", 0}, {sm + "0", 0}, {sm + "-2", 0}, {sm + "10 extra", 0},
		{strings.Replace(sm, "true", "false", 1) + "8", releaseLimit}, {"", releaseLimit},
		{strings.Replace(sm, "ng", "na", 1) + "8", 0}, {sm + "8\nradio.3.phyname=wifi0", 0},
		{sm + "8\nstamgr.2.loadbalance.maxsta=9", 0}, {strings.ReplaceAll(sm, ".2.", ".3.") + "4", 0},
	} {
		w, _, _ := parseSettings(cfg+tc.block, "Lab")
		if w[0].ClientLimit != tc.want {
			t.Fatal(tc, w)
		}
		if w[1].ClientLimit > 0 {
			t.Fatal("cap applied to wrong radio", w)
		}
	}
	w, _, _ := parseSettings(cfg+sm+"12\nstamgr.1.radio=na\nstamgr.1.loadbalance.status=true\nstamgr.1.loadbalance.maxsta=15", "Lab")
	if w[0].ClientLimit != 12 || w[1].ClientLimit != 15 {
		t.Fatal(w)
	}
	radioFixture(t)
	for _, auth := range []bool{false, true} {
		s := session{Key: strings.Repeat("12", 16), GCM: auth}
		data, err := json.Marshal(map[string]string{"_type": "setparam", "system_cfg": cfg + sm + "12"})
		if err != nil {
			t.Fatal(err)
		}
		next, err := s.update(data)
		if err != nil || (next.WLAN[0].ClientLimit == 12) != auth {
			t.Fatal("limit authentication", err)
		}
	}
}
func TestClientLimit(t *testing.T) {
	for _, fault := range []string{"", "no permission", "drift", "driver", "invalid", "busy", "malformed list", "write", "incomplete", "save"} {
		t.Run(fault, func(t *testing.T) {
			dir := radioFixture(t)
			path := filepath.Join(dir, "pair")
			old := session{GCM: true, Key: strings.Repeat("01", 16)}
			for i := range old.WLAN {
				old.WLAN[i] = wlan{SSID: "Lab", ID: "2"}
			}
			if err := old.save(path); err != nil {
				t.Fatal(err)
			}
			next := old
			next.WLAN[0].ClientLimit = 8
			next.WLAN[1].ClientLimit = 1
			target := path
			switch fault {
			case "drift":
				if err := os.WriteFile(filepath.Join(dir, "eth5.bss_maxassoc"), []byte("32"), 0600); err != nil {
					t.Fatal(err)
				}
			case "driver":
				t.Setenv("CAPACITY", "32")
			case "invalid":
				next.WLAN[1].ClientLimit = 90
			case "busy":
				t.Setenv("ASSOCIATED", "assoclist 02:00:00:00:11:33\nassoclist 02:00:00:00:22:44")
			case "malformed list":
				t.Setenv("ASSOCIATED", "error")
			case "write":
				t.Setenv("WRITEFAIL", "bss_maxassoc")
			case "incomplete":
				t.Setenv("BADREAD", "bss_maxassoc")
			case "save":
				target = filepath.Join(dir, "missing", "state")
			}
			controls := radioControls{limits: fault != "no permission"}
			err := next.provision(old, target, controls)
			if (err == nil) != (fault == "" || fault == "no permission") {
				t.Fatal("unexpected provisioning result", err)
			}
			read := func(iface string) int {
				t.Helper()
				v, err := (radioChange{iface: iface, field: "bss_maxassoc"}).read()
				if err != nil {
					t.Fatal(err)
				}
				return v
			}
			if fault != "" {
				if next.AppliedLimits != [2]int{} {
					t.Fatal("incorrect ownership")
				}
				if (fault != "drift" && read("eth5") != 64) || (fault == "drift" && read("eth5") != 32) || read("wl1.1") != 64 {
					t.Fatal("rollback")
				}
				return
			}
			if next.AppliedLimits != [2]int{8, 1} || read("eth5") != 8 || read("wl1.1") != 1 {
				t.Fatal("write failed")
			}
			data, err := os.ReadFile(path)
			var saved session
			if err != nil || json.Unmarshal(data, &saved) != nil || saved != next {
				t.Fatal("ownership was not persisted")
			}
			saved.WLAN[0].ClientLimit = releaseLimit
			saved.WLAN[1].ClientLimit = 0
			if err := saved.provision(next, path, controls); err != nil {
				t.Fatal(err)
			}
			if saved.AppliedLimits != [2]int{0, 1} || read("eth5") != 64 || read("wl1.1") != 1 {
				t.Fatal("incorrect release")
			}
			if err := (radioChange{iface: "eth6", field: "bss_maxassoc"}).write(1); err == nil {
				t.Fatal("backhaul accepted")
			}
		})
	}
}
func TestCapacityFormat(t *testing.T) {
	for _, v := range []string{"", "0", "0x20", "64 (0x20)", "0 (0x0)", "128 (0x80)", "63x", "1x", "-5"} {
		if _, err := readLimit(v); err == nil {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"63", "63 (0x3f)"} {
		if value, err := readLimit(v); err != nil || value != 63 {
			t.Fatal(v)
		}
	}
}
