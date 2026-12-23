package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type scanRequest struct{ command, band string }

func (r scanRequest) Error() string { return "received " + r.command }

func scanCommand(command, band string, index *int) error {
	switch command {
	case "spectrum-scan":
		return scanRequest{command, ""}
	case "quick-scan":
		if index != nil && (*index == 0 || *index == 1) {
			return scanRequest{command, []string{"ng", "na"}[*index]}
		}
	case "scan_band":
		if band == "ng" || band == "na" {
			return scanRequest{command, band}
		}
	}
	return errors.New("unsupported controller command")
}

type surveyLink struct {
	parent, gateway string
	home            [2]int
	clients         [2]string
}

func currentLink() (surveyLink, error) {
	var link surveyLink
	gateway, err := netip.ParseAddr(nvram("lan_gateway"))
	if err != nil || !gateway.Is4() || !gateway.IsPrivate() {
		return link, errors.New("no private gateway")
	}
	link.gateway = gateway.String()
	parent, err := wl("eth6", "bssid")
	if err != nil {
		return link, err
	}
	addr, err := net.ParseMAC(parent)
	if err != nil || len(addr) != 6 || addr[0]&1 != 0 || addr.String() == "00:00:00:00:00:00" {
		return link, errors.New("no wireless parent")
	}
	link.parent = addr.String()
	info, err := wl("eth6", "sta_info", parent)
	if err != nil || stationInfo(info) == nil {
		return link, errors.New("parent authorization unavailable")
	}
	for i, iface := range []string{"eth5", "eth6"} {
		out, err := wl(iface, "channel")
		if err != nil || !strings.HasPrefix(out, "No scan in progress.\n") || !channelBand(iface, currentChannel(out)) {
			return link, fmt.Errorf("%s channel is busy or unavailable", iface)
		}
		link.home[i] = currentChannel(out)
		ap := []string{"eth5", "wl1.1"}[i]
		if state, err := wl(ap, "bss"); err != nil || state != "up" {
			return link, fmt.Errorf("%s unavailable", ap)
		}
		clients, err := wl(ap, "autho_sta_list")
		if err != nil {
			return link, err
		}
		list := strings.Fields(clients)
		sort.Strings(list)
		link.clients[i] = strings.Join(list, " ")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, pingPath, "-c", "1", "-W", "1", link.gateway).Run(); err != nil {
		return link, fmt.Errorf("gateway check: %w", err)
	}
	return link, nil
}

var pingPath = "/bin/ping"
var surveyStats = readChannelStats

type visit struct {
	iface   string
	channel int
}
type survey struct {
	request scanRequest
	lock    *os.File
	link    surveyLink
	pending []visit
	start   time.Time
	last    map[string]any
}

func lockRadio() (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(os.TempDir(), "merlin-unifi-radio.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}

func supportedRadios() bool {
	return nvram("productid") == "RT-AC86U" && nvram("buildno") == "386.14" &&
		nvram("wl0_ifname") == "eth5" && nvram("wl1_ifname") == "eth6" &&
		nvram("wlc_band") == "1" && nvram("wl1_mode") == "wet"
}

func beginSurvey(request scanRequest) (*survey, error) {
	if !supportedRadios() {
		return nil, errors.New("unsupported survey platform")
	}
	lock, err := lockRadio()
	if err != nil {
		return nil, err
	}
	job := &survey{request: request, lock: lock, start: time.Now()}
	job.link, err = currentLink()
	if err != nil {
		return nil, errors.Join(err, lock.Close())
	}
	for i, iface := range []string{"eth5", "eth6"} {
		if request.band != "" && request.band != []string{"ng", "na"}[i] {
			continue
		}
		plan, err := loadPlan(iface)
		if err != nil {
			return nil, errors.Join(err, lock.Close())
		}
		samples, err := surveyStats(iface)
		if err != nil || samples[job.link.home[i]].stamp == 0 {
			return nil, errors.Join(errors.New("no primary-channel measurements"), err, lock.Close())
		}
		homeFound := false
		for _, b := range plan {
			if b.width != 20 {
				continue
			}
			if b.channel == job.link.home[i] {
				homeFound = true
				continue
			}
			job.pending = append(job.pending, visit{iface, b.channel})
		}
		if !homeFound {
			return nil, errors.Join(errors.New("primary channel missing from driver plan"), lock.Close())
		}
	}
	if len(job.pending) == 0 {
		return nil, errors.Join(errors.New("no additional channels"), lock.Close())
	}
	return job, nil
}

func (job *survey) verify() error {
	if time.Since(job.start) > 2*time.Minute {
		return errors.New("survey deadline exceeded")
	}
	now, err := currentLink()
	if err != nil {
		return err
	}
	if now != job.link {
		return errors.New("parent, gateway, channel or client list changed during survey")
	}
	return nil
}

func measure(v visit, home int) (measurement, error) {
	before, err := surveyStats(v.iface)
	if err != nil {
		return measurement{}, err
	}
	if _, err := wl(v.iface, "scan", "-t", "passive", "-p", "35", "-h", "100", "-c", strconv.Itoa(v.channel)); err != nil {
		return measurement{}, err
	}
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		status, e := wl(v.iface, "channel")
		if e != nil {
			err = e
			break
		}
		if strings.HasPrefix(status, "No scan in progress.\n") {
			if currentChannel(status) != home {
				return measurement{}, errors.New("radio did not return to home channel")
			}
			after, e := surveyStats(v.iface)
			if e != nil {
				return measurement{}, e
			}
			m, ok := after[v.channel]
			skew := int32(after[home].stamp - m.stamp)
			if ok && m.stamp != before[v.channel].stamp && after[home].stamp != 0 && skew >= -3000 && skew <= 3000 {
				return m, nil
			}
			return measurement{}, errors.New("no fresh measurement")
		}
	}
	_, abort := wl(v.iface, "scanabort")
	return measurement{}, errors.Join(errors.New("passive scan did not finish"), err, abort)
}

func (job *survey) step() error {
	if err := job.verify(); err != nil {
		return err
	}
	v := job.pending[0]
	index := 0
	if v.iface == "eth6" {
		index = 1
	}
	m, err := measure(v, job.link.home[index])
	if check := job.verify(); check != nil {
		return errors.Join(check, err)
	}
	if err != nil {
		return fmt.Errorf("%s channel %d: %w", v.iface, v.channel, err)
	}
	job.pending = job.pending[1:]
	job.last = map[string]any{"event_string": "EVT_AP_QuickScanEvent", "radio": []string{"ng", "na"}[index], "radio_name": fmt.Sprintf("wifi%d", index), "channel": v.channel, "width": 20, "center_freq": channelFrequency(v.channel), "utilization": m.tx + m.rx + m.other, "interference": m.other}
	log.Printf("%s channel %d measured, %d remaining", v.iface, v.channel, len(job.pending))
	return nil
}

func localSurvey() error {
	job, err := beginSurvey(scanRequest{command: "local"})
	if err != nil {
		return err
	}
	defer job.lock.Close()
	for len(job.pending) > 0 {
		if err := job.step(); err != nil {
			return err
		}
		if len(job.pending) > 0 {
			time.Sleep(time.Second)
		}
	}
	return checkHardware(session{Key: factoryKey, MAC: nvram("lan_hwaddr")}, &telemetry{})
}

type surveyController struct {
	environment  *environment
	enabled      bool
	lastStart    time.Time
	job          *survey
	notification map[string]any
	publish      bool
}

func (c *surveyController) start(request scanRequest) error {
	if !c.enabled {
		return errors.New("remote surveys disabled")
	}
	if c.job != nil || c.notification != nil || time.Since(c.lastStart) < 5*time.Minute {
		return errors.New("survey busy or rate limited")
	}
	c.lastStart = time.Now()
	job, err := beginSurvey(request)
	if err != nil {
		return err
	}
	c.job = job
	return nil
}

func (c *surveyController) decorate(state map[string]any) bool {
	if state["wifi_caps"] != nil {
		state["spectrum_scanning"] = c.job != nil && c.job.request.command == "spectrum-scan"
		if c.enabled {
			state["wifi_caps2"] = 0x80
			state["quickscan_scanning"] = c.job != nil && c.job.request.command == "quick-scan"
		}
	}
	if c.notification == nil || c.publish {
		if c.environment != nil {
			c.environment.publish(state, time.Now())
		}
		return false
	}
	state["inform_as_notif"] = true
	state["notif_reason"] = "event"
	state["notif_payload"] = c.notification
	return true
}

func (c *surveyController) wait(period time.Duration) {
	if c.job == nil {
		time.Sleep(period)
		return
	}
	end := time.Now().Add(period)
	for time.Now().Before(end) {
		v, started := c.job.pending[0], time.Now()
		err := c.job.step()
		if err == nil && c.environment != nil {
			c.environment.collect(v, started)
		}
		if err != nil || len(c.job.pending) == 0 {
			if err = errors.Join(err, c.job.lock.Close()); err != nil {
				log.Print(err)
			} else if c.job.request.command != "scan_band" {
				c.notification = c.job.last
				c.publish = true
			}
			c.job = nil
			return
		}
		time.Sleep(time.Second)
	}
}
