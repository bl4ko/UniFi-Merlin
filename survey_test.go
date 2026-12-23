package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAuthenticatedRequests(t *testing.T) {
	s := session{Key: strings.Repeat("ab", 16), GCM: true, MAC: "02:00:00:00:00:01"}
	for body, band := range map[string]string{
		`"cmd":"quick-scan","scan-band":0`:                "ng",
		`"cmd":"quick-scan","scan-band":1`:                "na",
		`"cmd":"scan_band","band":"na"`:                   "na",
		`"cmd":"quick-scan","scan-band":2`:                "invalid",
		`"cmd":"quick-scan"`:                              "invalid",
		`"cmd":"scan_band","band":"6e"`:                   "invalid",
		`"cmd":"spectrum-scan","mac":"02:00:00:00:00:02"`: "invalid",
	} {
		next, err := s.update([]byte(`{"_type":"cmd",` + body + `}`))
		var request scanRequest
		ok := errors.As(err, &request)
		if next != s || err == nil || ok != (band != "invalid") || (ok && request.band != band) {
			t.Fatal(body, err)
		}
	}
	c := surveyController{}
	if c.start(scanRequest{}) == nil || !c.lastStart.IsZero() {
		t.Fatal("survey without opt-in")
	}
	c.enabled = true
	c.lastStart = time.Now()
	if err := c.start(scanRequest{}); err == nil || !strings.Contains(err.Error(), "rate limited") {
		t.Fatal(err)
	}
}

func radioFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	mockTools(t, dir)
	oldPing, oldStats := pingPath, surveyStats
	pingPath = filepath.Join(dir, "ping")
	t.Cleanup(func() { pingPath, surveyStats = oldPing, oldStats })
	t.Setenv("OUTFILE", filepath.Join(dir, "calls"))
	t.Setenv("PARENT", "02:00:00:00:00:01")
	for _, k := range []string{"BUSY", "LOSS", "CLIENT", "HANG", "WRITEFAIL", "DRIFT", "BADREAD", "BADRESTORE", "DISCONNECT", "RADIO_MODE", "ASSOCIATED", "CAPACITY", "FIRMWARE"} {
		t.Setenv(k, "")
	}
	const nv = `#!/bin/sh
case "$2" in
productid) echo RT-AC86U;;
buildno) echo "${FIRMWARE:-386.14}";;
lan_hwaddr) echo 02:00:00:00:00:10;;
wl0_ifname) echo eth5;;
wl1_ifname) echo eth6;;
wlc_band|wl0_bss_enabled|wl1.1_bss_enabled) echo 1;;
wlc_ssid|wl0_ssid|wl1.1_ssid) echo Lab;;
wl1_mode) echo wet;;
lan_gateway) echo 192.168.10.1;;
*) exit 2;;
esac
`
	const driver = `#!/bin/sh
case "$3" in
bssid) echo "$PARENT";;
sta_info) echo 'state: AUTHENTICATED ASSOCIATED AUTHORIZED';;
bss) echo up;;
autho_sta_list)
    if test -n "$DISCONNECT" && test -f "$OUTFILE"; then echo changed; else echo "$CLIENT"; fi;;
maxassoc) echo "${CAPACITY:-64 (0x40)}";;
assoclist) echo "$ASSOCIATED";;
wme_apsd) echo 1;;
mfp) echo 1;;
rrm) echo "0x30  Beacon_Passive Beacon_Active";;
fbt) exit 211;;
ap_isolate|closed|proxy_arp|dtim|wnm|bss_maxassoc|bssload)
    if test "${0##*/}" = wl && test "$3" = ap_isolate; then
        test "$#" -eq 3 || exit 2
        echo "${RADIO_MODE:-1}"
        exit 0
    fi
    if test "${0##*/}" = dhd && test "$3" != ap_isolate; then exit 2; fi
    file="${OUTFILE%/*}/$2.$3"
    if test "$#" -eq 4; then
        echo "$2 $3 $4" >>"$OUTFILE"
        if test "$BADRESTORE" = "$3" && test "$4" = 0; then exit 1; fi
        if test "$BADREAD" != "$3"; then echo "$4" >"$file"; fi
        if test "$WRITEFAIL" = "$3" && test "$4" = 1; then exit 1; fi
    elif test "$DRIFT" = "$3" && test -f "$OUTFILE"; then echo 1
    elif test -f "$file"; then cat "$file"
    elif test "$3" = bss_maxassoc; then echo "64 (0x40)"
    elif test "$3" = dtim; then echo 3
    else echo 0; fi;;
channel)
    if test -n "$BUSY" || { test -n "$HANG" && test -f "$OUTFILE"; }; then echo "Scan in progress"; exit 0; fi
    echo "No scan in progress."
    if test "$2" = eth5; then echo 'current mac channel 6'; else echo 'current mac channel 36'; fi;;
chanspecs) echo '36 (0xd024)'; echo '44 (0xd02c)';;
scan) echo "$*" >>"$OUTFILE";;
scanabort) echo abort >>"$OUTFILE";;
*) exit 2;;
esac
`
	for name, data := range map[string]string{"wl": driver, "dhd": driver, "nvram": nv, "ping": "#!/bin/sh\ntest -z \"$LOSS\"\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	stamp := uint32(2000)
	surveyStats = func(iface string) (map[int]measurement, error) {
		if iface != "eth6" {
			return nil, errors.New("wrong radio")
		}
		stamp++
		return map[int]measurement{36: {stamp: stamp}, 44: {tx: 1, rx: 3, other: 7, stamp: stamp}}, nil
	}
	return dir
}

func TestGuardedSweep(t *testing.T) {
	for _, fault := range []string{"", "PARENT", "CLIENT", "LOSS", "BUSY", "STALE", "TIMEOUT"} {
		t.Run(fault, func(t *testing.T) {
			dir := radioFixture(t)
			c := surveyController{enabled: true}
			request := scanRequest{"quick-scan", "na"}
			if err := c.start(request); err != nil {
				t.Fatal(err)
			}
			if _, err := lockRadio(); err == nil {
				t.Fatal("concurrent write")
			}
			state := map[string]any{"wifi_caps": 16}
			if c.decorate(state) || state["quickscan_scanning"] != true || state["wifi_caps2"] != 128 {
				t.Fatal(state)
			}
			switch fault {
			case "":
			case "STALE":
				surveyStats = func(string) (map[int]measurement, error) {
					return map[int]measurement{36: {stamp: 9}, 44: {stamp: 8}}, nil
				}
			case "TIMEOUT":
				c.job.start = time.Now().Add(-3 * time.Minute)
			default:
				t.Setenv(fault, "02:00:00:00:00:44")
			}
			c.wait(time.Second)
			if c.job != nil {
				t.Fatal("running after termination")
			}
			lock, err := lockRadio()
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Close()
			calls, err := os.ReadFile(filepath.Join(dir, "calls"))
			if fault == "" || fault == "STALE" {
				if err != nil || string(calls) != "-i eth6 scan -t passive -p 35 -h 100 -c 44\n" {
					t.Fatal(string(calls), err)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatal("scan started despite changed conditions")
			}
			if c.decorate(state) || state["quickscan_scanning"] != false {
				t.Fatal(state)
			}
			if fault != "" {
				if c.notification != nil {
					t.Fatal("false scan completion")
				}
				return
			}
			c.publish = false
			if !c.decorate(state) || c.notification["interference"] != 7 || c.notification["channel"] != 44 || state["inform_as_notif"] != true {
				t.Fatal(state)
			}
		})
	}
}

func TestSurveyTimeoutAbortsScan(t *testing.T) {
	dir := radioFixture(t)
	t.Setenv("HANG", "1")
	if _, err := measure(visit{"eth6", 44}, 36); err == nil {
		t.Fatal("stuck scan reported complete")
	}
	calls, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil || !strings.HasSuffix(string(calls), "\nabort\n") {
		t.Fatal(string(calls), err)
	}
}
