package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Public UniFi bootstrap value used by unpaired devices. It cannot authenticate a controller.
const factoryKey = "ba86f2bbe107c7c57eb5f2690775c712"

type session struct {
	Controller    string
	MAC           string
	Key           string
	GCM           bool
	WLAN          [2]wlan
	Channel       int
	PowerDBM      int
	AppliedLimits [2]int
	Version       string
	mesh          *meshPeer
}

func validKey(key string) bool {
	b, err := hex.DecodeString(key)
	return err == nil && len(b) == 16 && !strings.EqualFold(key, factoryKey)
}

func (s session) save(path string) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".pair-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func (s session) update(body []byte) (session, error) {
	var r struct {
		Command    string `json:"cmd"`
		Band       string `json:"band"`
		ScanBand   *int   `json:"scan-band"`
		MAC        string `json:"mac"`
		Type       string `json:"_type"`
		System     string `json:"system_cfg"`
		Management string `json:"mgmt_cfg"`
		Version    string `json:"cfgversion"`
	}
	if json.Unmarshal(body, &r) != nil {
		return s, errors.New("invalid controller response")
	}
	switch r.Type {
	case "cmd":
		if s.GCM && validKey(s.Key) && (r.MAC == "" || strings.EqualFold(r.MAC, s.MAC)) {
			return s, scanCommand(r.Command, r.Band, r.ScanBand)
		}
		return s, errors.New("unsupported controller command")
	case "noop":
		return s, nil
	case "setparam":
		next := s
		if r.System != "" {
			next.WLAN, next.Channel, next.PowerDBM = parseSettings(r.System, nvram("wlc_ssid"))
			for i, old := range s.WLAN {
				if old.ID != "" && next.WLAN[i].ID == "" {
					return s, errors.New("controller configuration no longer matches an existing broadcast")
				}
			}
			if s.Key == factoryKey || !s.GCM {
				next.Channel = 0
				next.PowerDBM = 0
				for i := range next.WLAN {
					w := next.WLAN[i]
					next.WLAN[i] = wlan{SSID: w.SSID, ID: w.ID}
				}
			}
		}
		for _, line := range strings.Split(r.Management, "\n") {
			name, value, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "=")
			if !ok {
				continue
			}
			switch name {
			case "authkey":
				if s.Key == factoryKey {
					if !validKey(value) {
						return s, errors.New("invalid adoption key")
					}
					next.Key = value
				}
			case "use_aes_gcm":
				next.GCM = s.GCM || value == "true"
			case "cfgversion":
				next.Version = value
			}
		}
		if r.Version != "" {
			next.Version = r.Version
		}
		if next.Key == factoryKey {
			return s, errors.New("awaiting adoption key")
		}
		if s.mesh != nil && s.mesh.action != "" && s.GCM && validKey(s.Key) && r.System != "" {
			profile, err := s.mesh.credentials(r.System)
			if err != nil {
				s.mesh.action, s.mesh.profile = "", ""
				log.Print(err)
			} else {
				s.mesh.profile = profile
			}
		}
		return next, nil
	default:
		return s, errors.New("unsupported controller command")
	}
}

var client = http.Client{Transport: &http.Transport{DisableCompression: true}, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (s session) exchange(state map[string]any) (session, error) {
	key, err := hex.DecodeString(s.Key)
	if err != nil || len(key) != 16 {
		return s, errors.New("invalid local key")
	}
	mac, err := net.ParseMAC(s.MAC)
	if err != nil || len(mac) != 6 {
		return s, errors.New("invalid device address")
	}
	data, err := json.Marshal(state)
	if err != nil {
		return s, err
	}
	wire, err := packet(mac, key, data, s.GCM)
	if err != nil {
		return s, err
	}
	resp, err := client.Post(s.Controller, "application/x-binary", bytes.NewReader(wire))
	if err != nil {
		return s, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 && s.Key == factoryKey {
		return s, errors.New("pending adoption")
	}
	if resp.StatusCode != 200 {
		return s, fmt.Errorf("controller HTTP %d", resp.StatusCode)
	}
	raw, err := bounded(resp.Body)
	if err != nil {
		return s, err
	}
	decoded, err := unpack(raw, key, s.GCM)
	if err != nil {
		return s, err
	}
	return s.update(decoded)
}

func main() {
	mesh := flag.Bool("mesh", false, "enable an explicitly configured UniFi mesh uplink")
	localScan := flag.Bool("survey", false, "run one guarded passive survey locally without sending an inform")
	remoteScan := flag.Bool("allow-survey", false, "accept authenticated requests for guarded passive surveys")
	reportEnvironment := flag.Bool("report-environment", false, "send nearby broadcast names and radio measurements to the paired controller during surveys")
	manage := flag.Bool("manage", false, "apply supported controller settings to the radios")
	bss := flag.Bool("manage-bss", false, "also manage visibility, isolation, proxy ARP, BSS load and 2.4 GHz DTIM (requires -manage)")
	limits := flag.Bool("manage-limits", false, "apply per-broadcast admission limits (requires -manage)")
	check := flag.Bool("check", false, "read local hardware and report readiness without contacting a controller")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: agent -survey | agent -check [CONTROLLER_IPV4 STATE_FILE] | agent [-mesh] [-allow-survey [-report-environment]] [-manage [-manage-bss] [-manage-limits]] CONTROLLER_IPV4 STATE_FILE")
		flag.PrintDefaults()
	}
	flag.Parse()
	if *mesh && (*localScan || *check) {
		log.Fatal("-mesh cannot be used with -check or -survey")
	}
	if *reportEnvironment && !*remoteScan {
		log.Fatal("-report-environment requires -allow-survey")
	}
	if *localScan {
		if flag.NArg() != 0 || *manage || *bss || *limits || *remoteScan || *check {
			log.Fatal("-survey must be used alone")
		}
		if err := localSurvey(); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *remoteScan && *check {
		log.Fatal("-allow-survey cannot be combined with -check")
	}
	if (*bss || *limits) && !*manage {
		log.Fatal("broadcast and limit controls require -manage")
	}
	if *check && flag.NArg() == 0 && !*manage {
		if err := checkHardware(session{Key: factoryKey, MAC: nvram("lan_hwaddr")}, &telemetry{}); err != nil {
			log.Fatal(err)
		}
		return
	}
	if flag.NArg() != 2 || (*check && *manage) {
		flag.Usage()
		os.Exit(2)
	}
	ip, err := netip.ParseAddr(flag.Arg(0))
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		log.Fatal("expected private controller IPv4")
	}
	if nvram("productid") != "RT-AC86U" || nvram("wl1_mode") != "wet" || nvram("wlc_band") != "1" {
		log.Fatal("expected RT-AC86U in 5 GHz repeater mode")
	}
	addr := nvram("lan_hwaddr")
	if addr == "" {
		addr = nvram("et0macaddr")
	}
	s := session{Controller: "http://" + ip.String() + ":8080/inform", MAC: strings.ToLower(addr), Key: factoryKey}
	path := flag.Arg(1)
	data, err := os.ReadFile(path)
	if err == nil {
		var saved session
		if json.Unmarshal(data, &saved) != nil || saved.MAC != s.MAC || saved.Controller != s.Controller || !validKey(saved.Key) {
			log.Fatal("invalid or mismatched pairing")
		}
		s = saved
	} else if *check || !errors.Is(err, os.ErrNotExist) {
		log.Fatal(err)
	}
	controls := radioControls{bss: *bss, limits: *limits}
	var applied session
	var lastApplied time.Time
	scans := surveyController{enabled: *remoteScan}
	var metrics telemetry
	var discovery peerDiscovery
	parents, err := os.ReadFile(filepath.Join(filepath.Dir(path), "parents.json"))
	if err == nil {
		if err = json.Unmarshal(parents, &metrics.parents); err != nil {
			log.Fatal("invalid wireless parent map")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		log.Fatal(err)
	}
	dir := filepath.Dir(path)
	if *reportEnvironment || *check {
		if *reportEnvironment && (!s.GCM || !validKey(s.Key)) {
			log.Fatal("environment reporting requires an existing GCM pairing")
		}
		scans.environment, err = loadEnvironment(dir, metrics.parents)
		if err != nil {
			if *check {
				log.Fatal(err)
			}
			log.Printf("Environment reports disabled: %v", err)
		} else if *check {
			fmt.Printf("Site broadcast identities available for Environment reports %d\n", len(scans.environment.site))
		}
	}
	if *mesh || *check {
		peer, loadErr := loadMesh(dir, metrics.parents)
		if loadErr != nil && (*mesh || !errors.Is(loadErr, os.ErrNotExist)) {
			log.Fatal(loadErr)
		}
		s.mesh = peer
		if *mesh {
			if !s.GCM || !validKey(s.Key) {
				log.Fatal("mesh requires an existing GCM pairing")
			}
			if _, err := os.Stat(filepath.Join(dir, "mesh.enabled")); err == nil {
				if _, err := os.Lstat(meshRuntime); errors.Is(err, os.ErrNotExist) {
					if e := peer.request("boot"); e != nil {
						log.Print(e)
					}
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				log.Fatal(err)
			}
		}
	}
	if *check {
		if err := checkHardware(s, &metrics); err != nil {
			log.Fatal(err)
		}
		return
	}
	scanSignal := make(chan os.Signal, 1)
	signal.Notify(scanSignal, syscall.SIGUSR1)
	meshSignal := make(chan os.Signal, 1)
	signal.Notify(meshSignal, syscall.SIGUSR2)
	refresh := s.GCM && validKey(s.Key)
	for {
		select {
		case <-meshSignal:
			if s.mesh != nil && scans.job == nil {
				if e := s.mesh.request("enroll"); e != nil {
					log.Print(e)
				}
			}
		case <-scanSignal:
			if scans.enabled && s.GCM && validKey(s.Key) {
				if err := scans.start(scanRequest{command: "spectrum-scan"}); err != nil {
					log.Print(err)
				}
			}
		default:
		}
		state, err := s.report(&metrics)
		if err == nil {
			var next session
			notifying := scans.decorate(state)
			if refresh {
				state["cfgversion"] = ""
			}
			next, err = s.exchange(state)
			var request scanRequest
			if errors.As(err, &request) {
				if err = scans.start(request); err == nil {
					continue
				}
			}
			if err == nil {
				refresh = false
				err = s.mesh.reportAccepted(state)
				if notifying {
					scans.notification = nil
				}
				scans.publish = false
			}
			if err == nil && scans.job != nil && next != s {
				err = scans.job.lock.Close()
				scans.job = nil
			}
			if err == nil && *manage && scans.job == nil && s.GCM && validKey(s.Key) && (next != applied || time.Since(lastApplied) >= time.Minute) {
				err = next.provision(s, path, controls)
				if err == nil {
					applied = next
					lastApplied = time.Now()
				}
			} else if err == nil && next != s {
				err = next.save(path)
			}
			if err == nil && next != s {
				pairing := s.Key == factoryKey
				s = next
				if pairing {
					log.Print("received adoption key")
					continue
				}
			}
		}
		if err == nil && scans.job == nil {
			err = s.mesh.launch(metrics.parents)
			if err == nil {
				if e := discovery.refresh(s, meshRuntime); e != nil {
					log.Printf("Peer discovery: %v", e)
				}
			}
		}
		if err != nil && s.mesh != nil && s.mesh.profile != "" {
			s.mesh.action, s.mesh.profile = "", ""
		}
		if err != nil {
			if scans.job != nil {
				err = errors.Join(err, scans.job.lock.Close())
				scans.job = nil
			}
			log.Print(err)
		} else {
			log.Print("inform accepted")
		}
		if err == nil && scans.notification != nil {
			continue
		}
		scans.wait(15 * time.Second)
	}
}
