package main

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testPeer() peerIdentity {
	return peerIdentity{ssid: "Lab", bssid: [2]net.HardwareAddr{{2, 0, 0, 0, 0, 16}, {2, 0, 0, 0, 0, 20}}}
}

func peerPacket(p peerIdentity, i int, beacon, present bool) []byte {
	start := 30
	if beacon {
		start = 42
	}
	data := make([]byte, start)
	if beacon {
		data[6] = 0x80
	}
	copy(data[start-26:], p.bssid[i])
	copy(data[start-20:], p.bssid[i])
	data[start-2] = 0x11
	data = append(data, 0, 3, 'L', 'a', 'b', 48, 20, 1, 0, 0, 15, 172, 4, 1, 0, 0, 15, 172, 4, 1, 0, 0, 15, 172, 2, 12, 0)
	if i == 0 {
		data[start+6] = 26
		data[start+25] |= 0x80
		data = append(data, 0, 0, 0, 15, 172, 6)
	}
	if present {
		data = append(data, 221, 19)
		data = append(data, p.element()...)
	}
	return append(data, 221, 4, 0, 80, 242, 1)
}

func dumpPacket(data []byte) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Data: 0x1000 Len: %d bytes", len(data))
	for i := 0; i < len(data); i += 16 {
		fmt.Fprintf(&b, "\n%04d: % x", i, data[i:min(i+16, len(data))])
	}
	return b.String()
}

func TestPeerTemplates(t *testing.T) {
	p := testPeer()
	if !bytes.Equal(p.element(), []byte{0, 21, 109, 0, 1, 1, 0, 1, 2, 0, 0, 129, 6, 2, 0, 0, 0, 0, 16}) {
		t.Fatal("wrong identity element")
	}
	for i := range peerRadios {
		for _, beacon := range []bool{false, true} {
			for _, present := range []bool{false, true} {
				data := peerPacket(p, i, beacon, present)
				got, err := frameDump(dumpPacket(data))
				if err != nil || !bytes.Equal(got, data) {
					t.Fatal(err)
				}
				f, err := p.frame(i, beacon, got)
				if err != nil || f.present != present || len(f.vendor) != 5 || len(f.rsn) != []int{26, 20}[i] {
					t.Fatal(i, beacon, present, err)
				}
			}
		}
	}
	b := peerPacket(p, 0, true, true)
	dump := dumpPacket(b)
	for _, bad := range []string{
		"", dump[:len(dump)-3],
		strings.Replace(dump, "0016:", "0020:", 1),
		strings.Replace(dump, "0x1000", "0x10zz", 1),
		strings.Replace(dump, "0000: 00", "0000: zz", 1),
		strings.Replace(dump, "bytes", "words", 1),
		"Data: 0x100 Len: 4097 bytes\n0000: 80",
	} {
		if _, err := frameDump(bad); err == nil {
			t.Fatal("malformed dump")
		}
	}
	for _, at := range []int{6, 16, 22, 40, 44, 49, 60, 74, len(b) - 7, len(b) - 5} {
		changed := bytes.Clone(b)
		changed[at] ^= 1
		if _, err := p.frame(0, true, changed); err == nil {
			t.Fatalf("accepted modified byte %d", at)
		}
	}
	for _, bad := range [][]byte{
		b[:28], b[:len(b)-1],
		append(bytes.Clone(b), b[42:]...),
		append(bytes.Clone(b), append([]byte{221, 19}, p.element()...)...),
	} {
		if _, err := p.frame(0, true, bad); err == nil {
			t.Fatal("accepted invalid broadcast")
		}
	}
}

func peerFixture(t *testing.T) (session, []net.Interface) {
	t.Helper()
	dir := radioFixture(t)
	p := testPeer()
	devices := []net.Interface{{Name: "br0", Flags: net.FlagUp, HardwareAddr: p.bssid[0]}}
	s := session{GCM: true, MAC: p.bssid[0].String(), Version: "cfg", Key: strings.Repeat("cd", 16),
		mesh: &meshPeer{dir: dir, meshTarget: meshTarget{Parent: syntheticParent, BSSID: syntheticMesh}, lastPeer: syntheticMesh}}
	for i, iface := range peerRadios {
		devices = append(devices, net.Interface{Name: iface, Flags: net.FlagUp, HardwareAddr: p.bssid[i]})
		s.WLAN[i] = wlan{SSID: p.ssid, ID: "1"}
	}
	old := peerInterfaces
	peerInterfaces = func() ([]net.Interface, error) { return devices, nil }
	t.Cleanup(func() { peerInterfaces = old })
	t.Setenv("PARENT", syntheticMesh)
	return s, devices
}

func TestPeerIdentity(t *testing.T) {
	s, devices := peerFixture(t)
	if _, err := s.localPeer(); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*session){
		func(a *session) { a.mesh = nil },
		func(a *session) { a.GCM = false },
		func(a *session) { a.Key = factoryKey },
		func(a *session) { a.Version = "" },
		func(a *session) { a.MAC = syntheticParent },
		func(a *session) { a.WLAN[0].ID = "" },
		func(a *session) { a.WLAN[1].SSID = "other" },
	} {
		next := s
		change(&next)
		if _, err := next.localPeer(); err == nil {
			t.Fatal("unpaired or mismatched identity")
		}
	}
	for i := range devices {
		devices[i].Flags = 0
		if _, err := s.localPeer(); err == nil {
			t.Fatal("inactive interface", i)
		}
		devices[i].Flags = net.FlagUp
	}
	devices[0].HardwareAddr = devices[2].HardwareAddr
	if _, err := s.localPeer(); err == nil {
		t.Fatal("wrong bridge")
	}
	devices[0].HardwareAddr = devices[1].HardwareAddr
	t.Setenv("FIRMWARE", "unverified")
	if _, err := s.localPeer(); err == nil {
		t.Fatal("unsupported firmware")
	}
}

func peerDriver(t *testing.T, dir string) {
	t.Helper()
	for i, iface := range peerRadios {
		for _, op := range []string{"beacon_info", "probe_resp_info"} {
			for _, present := range []bool{false, true} {
				data := peerPacket(testPeer(), i, op == "beacon_info", present)
				file := fmt.Sprintf("%s.%s.%t", iface, op, present)
				if err := os.WriteFile(filepath.Join(dir, file), []byte(dumpPacket(data)), 0600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	const script = `#!/bin/sh
set -eu
dir="${OUTFILE%/*}"
state="$dir/$2.present"
case "$3" in
autho_sta_list)
    if [ "$FAULT" = occupied ] && [ "$2" = wl1.1 ]; then echo busy; else exec "$dir/dhd" "$@"; fi ;;
wet_enab)
    if [ "$FAULT" = wet ]; then echo 1; else echo 0; fi ;;
beacon_info|probe_resp_info)
    [ "$4" = -r ]
    on=false
    if [ -f "$state" ]; then on=true; fi
    if [ "$FAULT" = partial ] && [ "$3" = beacon_info ]; then on=true; fi
    if [ "$FAULT" = readback ] && [ "$on" = true ]; then exit 1; fi
    if [ "$FAULT" = silent ] && [ "$on" = true ]; then on=false; fi
    cat "$dir/$2.$3.$on" ;;
add_ie|del_ie)
    case "$2" in eth5|wl1.1) ;; *) exit 2 ;; esac
    [ "$4 $5 $6 $7" = "3 19 00:15:6d 00010100010200008106020000000010" ]
    echo "$2 $3" >>"$OUTFILE"
    if [ "$3" = del_ie ]; then rm -f "$state"; exit 0; fi
    [ ! -f "$state" ]
    touch "$state"
    if [ "$FAULT" = second ] && [ "$2" = wl1.1 ]; then exit 1; fi
    if [ "$FAULT" = revoked ]; then rm -f "$dir/peer.enabled"; fi
    if [ "$FAULT" = lost ]; then touch "$dir/changing"; fi ;;
*) exec "$dir/dhd" "$@" ;;
esac
`
	if err := os.WriteFile(wlPath, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestPeerTransaction(t *testing.T) {
	for _, fault := range []string{
		"normal", "second", "revoked", "lost", "readback", "silent", "partial",
		"busy", "client", "occupied", "disabled", "symlink", "inactive", "stale", "wet",
		"malformed", "locked", "changed", "enrolling", "no-report", "preexisting",
	} {
		t.Run(fault, func(t *testing.T) {
			s, _ := peerFixture(t)
			dir := s.mesh.dir
			peerDriver(t, dir)
			t.Setenv("FAULT", fault)
			for _, marker := range []string{"peer.enabled", "mesh.enabled", "active", "armed"} {
				if marker == "active" && fault == "inactive" || marker == "peer.enabled" && fault == "disabled" {
					continue
				}
				path := filepath.Join(dir, marker)
				if marker == "peer.enabled" && fault == "symlink" {
					if err := os.Symlink(filepath.Join(dir, "mesh.enabled"), path); err != nil {
						t.Fatal(err)
					}
				} else if err := os.WriteFile(path, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			switch fault {
			case "preexisting":
				if err := os.WriteFile(filepath.Join(dir, "eth5.present"), nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "enrolling":
				s.mesh.action = "boot"
			case "no-report":
				s.mesh.lastPeer = ""
			case "changed":
				t.Setenv("DISCONNECT", "1")
			case "client":
				t.Setenv("CLIENT", syntheticParent)
			case "busy":
				t.Setenv("BUSY", "1")
			case "stale":
				s.mesh.lastPeer = syntheticParent
			case "malformed":
				if err := os.WriteFile(filepath.Join(dir, "peer.enabled"), []byte("other"), 0600); err != nil {
					t.Fatal(err)
				}
			case "locked":
				lock, err := lockRadio()
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
			}
			var d peerDiscovery
			err := d.refresh(s, dir)
			success := fault == "normal" || fault == "preexisting" || fault == "occupied" || fault == "disabled" || fault == "enrolling" || fault == "no-report"
			if (err == nil) != success {
				t.Fatal("unexpected transaction result", err)
			}
			want := ""
			switch fault {
			case "normal", "preexisting", "occupied":
				if fault == "occupied" {
					if _, err := os.Stat(filepath.Join(dir, "wl1.1.present")); !os.IsNotExist(err) {
						t.Fatal("updated the occupied radio")
					}
					if _, err := os.Stat(filepath.Join(dir, "eth5.present")); err != nil {
						t.Fatal("missed the idle radio")
					}
					t.Setenv("FAULT", "normal")
				}
				if !d.managed {
					t.Fatal("missing ownership")
				}
				if err := s.checkDiscovery(); err != nil {
					t.Fatal(err)
				}
				d = peerDiscovery{}
				if err := d.refresh(s, dir); err != nil || !d.managed {
					t.Fatal("restart", err)
				}
				if err := os.Remove(filepath.Join(dir, "peer.enabled")); err != nil {
					t.Fatal(err)
				}
				d.last = time.Time{}
				if err := d.refresh(s, dir); err != nil || d.managed {
					t.Fatal("withdrawal", err)
				}
				want = "eth5 add_ie\nwl1.1 add_ie\neth5 del_ie\nwl1.1 del_ie\n"
				if fault == "preexisting" {
					want = strings.TrimPrefix(want, "eth5 add_ie\n")
				}
			case "second":
				want = "eth5 add_ie\nwl1.1 add_ie\nwl1.1 del_ie\neth5 del_ie\n"
			case "revoked", "lost", "readback", "silent", "changed":
				want = "eth5 add_ie\neth5 del_ie\n"
			}
			calls, e := os.ReadFile(os.Getenv("OUTFILE"))
			if (e != nil && !os.IsNotExist(e)) || string(calls) != want {
				t.Fatalf("operations %q, want %q (%v)", calls, want, e)
			}
			for _, iface := range peerRadios {
				if _, err := os.Stat(filepath.Join(dir, iface+".present")); !os.IsNotExist(err) {
					t.Fatal("leaked announcement", iface)
				}
			}
		})
	}
}
