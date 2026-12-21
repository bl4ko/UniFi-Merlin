package main

import (
	"fmt"
	"strconv"
	"strings"
)

type featureReview struct {
	UAPSD, PMF, NeighborReports, FastTransition string
}

func pmfMode(raw string) string {
	switch raw {
	case "0":
		return "disabled"
	case "1":
		return "optional"
	case "2":
		return "required"
	}
	return ""
}

func requestedFeatures(fields map[string]string, index string) featureReview {
	aaa := "aaa." + index + "."
	r := featureReview{
		UAPSD:           wireSwitch(fields["wireless."+index+".uapsd"]),
		NeighborReports: wireSwitch(fields[aaa+"11k.status"]),
		FastTransition:  wireSwitch(fields[aaa+"ft.status"]),
	}
	switch wireSwitch(fields[aaa+"pmf.status"]) {
	case "enabled":
		if v := pmfMode(fields[aaa+"pmf.mode"]); v == "optional" || v == "required" {
			r.PMF = v
		}
	case "disabled":
		r.PMF = "disabled"
	}
	return r
}

func localFeatures(iface string) featureReview {
	value := func(field string) string {
		raw, err := wl(iface, field)
		if err != nil {
			return ""
		}
		return raw
	}
	r := featureReview{
		UAPSD:          wireSwitch(value("wme_apsd")),
		PMF:            pmfMode(value("mfp")),
		FastTransition: wireSwitch(value("fbt")),
	}
	mask, _, _ := strings.Cut(value("rrm"), " ")
	if bitset, err := strconv.ParseUint(mask, 0, 64); err == nil {
		r.NeighborReports = wireSwitch(strconv.FormatBool(bitset&2 != 0))
	}
	return r
}

func compareFeatures(iface string, local, requested featureReview) []string {
	var report []string
	for _, f := range []struct{ name, actual, want string }{
		{"U-APSD", local.UAPSD, requested.UAPSD},
		{"PMF", local.PMF, requested.PMF},
		{"11k neighbor bit", local.NeighborReports, requested.NeighborReports},
		{"11r driver flag", local.FastTransition, requested.FastTransition},
	} {
		actual, want := f.actual, f.want
		if actual == "" {
			actual = "unavailable"
		}
		if want == "" {
			want = "not reported"
		}
		report = append(report, fmt.Sprintf("%s %s, driver %s, controller %s", iface, f.name, actual, want))
	}
	return report
}
