package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type meshRecovery struct {
	delay time.Duration
	due   time.Time
}

func (r *meshRecovery) resume(m *meshPeer, runtime string, parents map[string]string, state map[string]any, now time.Time) error {
	if m == nil || m.action != "" || state["uplink"] != "eth6" {
		return nil
	}
	bssid, _ := state["uplink_bssid"].(string)
	if m.matches(bssid) {
		if now.Sub(m.requested) >= 10*time.Minute {
			*r = meshRecovery{}
		}
		return nil
	}
	parent := parents[bssid]
	if parent != m.Parent && (m.Backup == nil || parent != m.Backup.Parent) {
		return nil
	}
	enrolled, err := peerMarker(m.dir, "mesh.enabled")
	if err != nil || !enrolled || now.Before(r.due) {
		return err
	}
	previous, err := os.Lstat(runtime)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if previous != nil {
		if !previous.IsDir() || previous.Mode().Perm() != 0700 || previous.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
			return errors.New("unsafe mesh runtime directory")
		}
		if ready, err := peerMarker(runtime, "retry"); err != nil || !ready {
			return err
		}
	}
	if r.due.IsZero() && (previous != nil || r.delay > 0) {
		r.delay = max(time.Minute, r.delay)
		r.due = now.Add(r.delay)
		return nil
	}
	if previous != nil {
		if err := retireMesh(runtime); err != nil {
			return err
		}
	}
	r.due = time.Time{}
	r.delay = min(30*time.Minute, max(time.Minute, 2*r.delay))
	return m.request("boot", runtime)
}

func retireMesh(dir string) error {
	for _, name := range []string{"stop", "armed", "active", "mesh.profile"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			return errors.Join(err, fmt.Errorf("cannot retire mesh while %s exists", name))
		}
	}
	for _, name := range []string{"timer.pid", "supervisor.pid", "trial.pid"} {
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil || pid <= 1 || syscall.Kill(pid, 0) != syscall.ESRCH {
			return fmt.Errorf("cannot confirm %s exited", name)
		}
	}
	return os.RemoveAll(dir)
}
