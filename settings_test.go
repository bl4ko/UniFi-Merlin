package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBroadcastSettings(t *testing.T) {
	cfg := "wireless.1.parent=wifi0\nwireless.1.ssid=Lab\naaa.1.id=2\naaa.1.proxy_arp=enabled\nwireless.1.dtim_period="
	for value, want := range map[string]int{"1": 1, "255": 255, "256": 0, "-1": 0, "3 x": 0} {
		networks, _, _ := parseSettings(cfg+value, "Lab")
		if networks[0].DTIM != want || networks[0].ProxyARP != "enabled" {
			t.Fatal(networks)
		}
	}
}

func TestProvisionTransaction(t *testing.T) {
	for _, fault := range []string{"", "write", "readback", "save", "link", "drift", "restore", "ssid", "key", "concurrent"} {
		t.Run(fault, func(t *testing.T) {
			dir := radioFixture(t)
			old := session{Key: strings.Repeat("cd", 16), GCM: true, Version: "original"}
			next := old
			next.Version = "updated"
			next.WLAN[0] = wlan{SSID: "Lab", ID: "2", Isolation: "enabled", Hidden: "enabled", DTIM: 1}
			next.WLAN[1] = wlan{SSID: "Lab", ID: "2", ProxyARP: "enabled", DTIM: 2}
			path := filepath.Join(dir, "state")
			if err := old.save(path); err != nil {
				t.Fatal(err)
			}
			target := path
			switch fault {
			case "write", "restore":
				t.Setenv("WRITEFAIL", "proxy_arp")
				if fault == "restore" {
					t.Setenv("BADRESTORE", "closed")
				}
			case "readback":
				t.Setenv("BADREAD", "proxy_arp")
			case "save":
				target = filepath.Join(dir, "missing", "state")
			case "link":
				t.Setenv("DISCONNECT", "1")
			case "drift":
				t.Setenv("DRIFT", "closed")
			case "ssid":
				next.WLAN[1].SSID = "different"
			case "key":
				next.Key = factoryKey
			case "concurrent":
				lock, err := lockRadio()
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
			}
			err := next.provision(old, target, radioControls{bss: true})
			if (err == nil) != (fault == "") {
				t.Fatal("unexpected result", err)
			}
			if fault == "restore" && !strings.Contains(err.Error(), "restore eth5 closed") {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			var saved session
			if err != nil || json.Unmarshal(data, &saved) != nil {
				t.Fatal(err)
			}
			calls, err := os.ReadFile(filepath.Join(dir, "calls"))
			if fault == "key" || fault == "ssid" || fault == "concurrent" {
				if saved != old || !os.IsNotExist(err) {
					t.Fatal("preflight failed open", saved.Version, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			const applied = "eth5 ap_isolate 1\neth5 closed 1\neth5 dtim 1\nwl1.1 proxy_arp 1\n"
			const rollback = "wl1.1 proxy_arp 0\neth5 dtim 3\neth5 closed 0\neth5 ap_isolate 0\n"
			if fault == "" {
				if saved != next || string(calls) != applied {
					t.Fatal(saved.Version, string(calls))
				}
				if plan, err := next.plan(0, radioControls{bss: true}); err != nil || len(plan) != 0 {
					t.Fatal(plan, err)
				}
				return
			}
			want := applied + rollback
			if fault == "drift" {
				want = "eth5 ap_isolate 1\neth5 ap_isolate 0\n"
			}
			if fault == "readback" {
				want = strings.Replace(want, "wl1.1 proxy_arp 0\n", "", 1)
			}
			if saved != old || string(calls) != want {
				t.Fatal(saved.Version, string(calls))
			}
		})
	}
}

func TestRejectMismatchedPush(t *testing.T) {
	radioFixture(t)
	paired := session{Key: strings.Repeat("cd", 16), GCM: true, Version: "original"}
	paired.WLAN[0] = wlan{SSID: "Lab", ID: "2"}
	next, err := paired.update([]byte(`{"_type":"setparam","cfgversion":"other","system_cfg":"wireless.1.parent=wifi0\nwireless.1.ssid=Other\naaa.1.id=2"}`))
	if err == nil || next != paired {
		t.Fatal("mismatch replaced the saved configuration")
	}
	for _, c := range []radioChange{{iface: "eth6", field: "wnm"}, {iface: "wl1.1", field: "dtim"}, {iface: "eth5", field: "down"}} {
		if c.write(1) == nil {
			t.Fatal("unsupported write", c)
		}
	}
}

func TestIsolationRequiresHostForwarding(t *testing.T) {
	dir := radioFixture(t)
	c := radioChange{iface: "wl1.1", field: "ap_isolate"}
	if n, err := c.read(); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if err := c.write(1); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "wl1.1.ap_isolate")); err != nil || string(got) != "1\n" {
		t.Fatal(string(got), err)
	}
	for _, v := range []string{"0", "2", "unknown"} {
		t.Setenv("RADIO_MODE", v)
		if _, err := c.read(); err == nil {
			t.Fatal("unverified firmware mode", v)
		}
		if c.write(0) == nil {
			t.Fatal("wrote with unknown forwarding mode", v)
		}
	}
}
