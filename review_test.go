package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestBroadcastReview(t *testing.T) {
	dir := radioFixture(t)
	const settings = "wireless.7.parent=wifi0\nwireless.7.ssid=Lab\naaa.7.id=2\n" +
		"wireless.7.uapsd=disabled\nwireless.7.qbssload=1\naaa.7.11k.status=enabled\naaa.7.ft.status=disabled\naaa.7.pmf.status=enabled\naaa.7.pmf.mode=1\n" +
		"wireless.3.parent=wifi1\nwireless.3.ssid=Lab\naaa.3.id=2\nwireless.3.uapsd=1\naaa.3.pmf.status=enabled\naaa.3.pmf.mode=2\n" +
		"wireless.4.parent=wifi1\nwireless.4.ssid=Other\naaa.4.id=3\nwireless.4.qbssload=1\naaa.4.ft.status=enabled"
	cfg, err := json.Marshal(map[string]string{"_type": "setparam", "system_cfg": settings})
	if err != nil {
		t.Fatal(err)
	}
	s := session{Key: strings.Repeat("12", 16)}
	clear, err := s.update(cfg)
	if err != nil || clear.WLAN[0].QBSS != "" || clear.WLAN[0].Review != (featureReview{}) {
		t.Fatal("unpaired policy", err)
	}
	s.GCM = true
	next, err := s.update(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a, b := next.WLAN[0], next.WLAN[1]
	if a.QBSS != "enabled" || a.Review != (featureReview{UAPSD: "disabled", PMF: "optional", NeighborReports: "enabled", FastTransition: "disabled"}) ||
		b.QBSS != "" || b.Review != (featureReview{UAPSD: "enabled", PMF: "required"}) {
		t.Fatal(a, b)
	}
	live := localFeatures("eth5")
	if live != (featureReview{UAPSD: "enabled", PMF: "optional", NeighborReports: "disabled"}) {
		t.Fatal(live)
	}
	lines := strings.Join(compareFeatures("eth5", live, a.Review), "\n")
	for _, phrase := range []string{"U-APSD, driver enabled, controller disabled", "PMF, driver optional, controller optional", "11k neighbor bit, driver disabled, controller enabled", "11r driver flag, driver unavailable, controller disabled"} {
		if !strings.Contains(lines, phrase) {
			t.Fatal(lines)
		}
	}
	if p, err := next.plan(0, radioControls{}); err != nil || len(p) != 0 {
		t.Fatal("unexpected write", p, err)
	}
	p, err := next.plan(0, radioControls{bss: true})
	if err != nil || len(p) != 1 || p[0].field != "bssload" || p[0].target != 1 || p[0].iface != "eth5" {
		t.Fatal(p, err)
	}
	if err = next.provision(s, filepath.Join(dir, "pair"), radioControls{bss: true}); err != nil {
		t.Fatal(err)
	}
	if v, err := p[0].read(); err != nil || v != 1 {
		t.Fatal(v, err)
	}
	if err := p.restore(); err != nil {
		t.Fatal(err)
	}
	if v, err := p[0].read(); err != nil || v != 0 {
		t.Fatal(v, err)
	}
}
func TestUnknownFeatures(t *testing.T) {
	const canary = "never-display-this-value"
	export := requestedFeatures(map[string]string{"aaa.1.pmf.status": "enabled", "aaa.1.pmf.mode": "9", "aaa.1.ft.status": canary, "wireless.1.uapsd": canary, "aaa.1.11k.status": "yes", "aaa.1.wpa.psk": canary}, "1")
	if export != (featureReview{}) {
		t.Fatal("unsupported input retained")
	}
	for _, line := range compareFeatures("wl1.1", featureReview{}, export) {
		if !strings.Contains(line, "unavailable, controller not reported") || strings.Contains(line, canary) {
			t.Fatal(line)
		}
	}
}
