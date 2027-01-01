package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRecoveryRequestsFreshProfile(t *testing.T) {
	dir := radioFixture(t)
	m := &meshPeer{meshTarget: meshTarget{Parent: syntheticParent, BSSID: syntheticMesh}, VLAN: 7, dir: dir}
	parents := map[string]string{os.Getenv("PARENT"): syntheticParent}
	state := map[string]any{"uplink": "eth6", "uplink_bssid": os.Getenv("PARENT")}
	s := session{GCM: true, Key: strings.Repeat("cd", 16), mesh: m}
	if err := os.WriteFile(filepath.Join(dir, "mesh.enabled"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	const script = `set -eu
test "$*" = "boot 02:10:20:30:40:52 7 $PARENT 36"
read -r name
read -r secret
test "$name" = vwire-0123456789abcdef
test "$secret" = synthetic-passphrase
touch launched
`
	if err := os.WriteFile(filepath.Join(dir, "mesh.sh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	var recovery meshRecovery
	if err := recovery.resume(m, filepath.Join(dir, "runtime"), parents, state, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := m.launch(parents); err != nil || m.action != "boot" {
		t.Fatal("attempted launch without a new profile", err)
	}
	raw, err := json.Marshal(map[string]string{
		"_type":      "setparam",
		"system_cfg": "mesh.status=enabled\nmesh.version=3\nconnectivity.status=enabled\nmesh.essid=" + meshNetwork + "\nmesh.psk=synthetic-passphrase",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.update(raw); err != nil {
		t.Fatal(err)
	}
	if err := m.launch(parents); err != nil || m.action != "" || m.profile != "" {
		t.Fatal("launch did not consume the profile", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "launched")); err != nil {
		t.Fatal(err)
	}
}

func TestMeshRecovery(t *testing.T) {
	const ordinary = "02:10:20:30:40:51"
	dir := t.TempDir()
	runtime := filepath.Join(dir, "runtime")
	parents := map[string]string{ordinary: syntheticParent}
	state := map[string]any{"uplink": "eth6", "uplink_bssid": ordinary}
	m := &meshPeer{meshTarget: meshTarget{Parent: syntheticParent, BSSID: syntheticMesh}, dir: dir}
	now := time.Now()
	var recovery meshRecovery
	resume := func(want string) {
		t.Helper()
		if err := recovery.resume(m, runtime, parents, state, now); err != nil || m.action != want || m.profile != "" {
			t.Fatalf("want %q, got %q with error %v", want, m.action, err)
		}
	}
	resume("")
	marker := filepath.Join(dir, "mesh.enabled")
	if err := os.WriteFile(marker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	state["uplink_bssid"] = "02:10:20:30:40:99"
	resume("")
	state["uplink_bssid"] = ordinary
	resume("boot")
	for _, delay := range []int{1, 2, 4, 8, 16, 30, 30} {
		m.action = ""
		resume("")
		now = now.Add(time.Duration(delay)*time.Minute - time.Second)
		resume("")
		now = now.Add(time.Second)
		resume("boot")
	}
	m.action = ""
	state["uplink_bssid"] = syntheticMesh
	now = now.Add(15 * time.Minute)
	resume("")
	if recovery != (meshRecovery{}) {
		t.Fatal("retry delay did not reset after stable operation")
	}
	state["uplink_bssid"] = ordinary
	if err := os.Mkdir(runtime, 0700); err != nil {
		t.Fatal(err)
	}
	resume("")
	if err := os.WriteFile(filepath.Join(runtime, "retry"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	resume("")
	now = now.Add(time.Minute)
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	resume("")
	if err := os.WriteFile(marker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	resume("boot")
	if _, err := os.Lstat(runtime); !os.IsNotExist(err) {
		t.Fatal("did not retire recovered runtime")
	}
}

func TestMeshRecoveryPreservesBusyRuntime(t *testing.T) {
	for _, name := range []string{"stop", "armed", "active", "mesh.profile", "timer.pid", "supervisor.pid", "trial.pid"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, name)
			if err := os.WriteFile(file, []byte(strconv.Itoa(os.Getpid())), 0600); err != nil {
				t.Fatal(err)
			}
			if err := retireMesh(dir); err == nil {
				t.Fatal("accepted a busy runtime")
			}
			if _, err := os.Stat(file); err != nil {
				t.Fatal(err)
			}
		})
	}
}
