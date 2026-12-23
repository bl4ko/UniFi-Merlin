package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
)

// The paired device address is also the first radio's BSSID on this layout.
// System ID zero leaves the model unspecified.
func (p peerIdentity) element() []byte {
	return append([]byte{0x00, 0x15, 0x6d, 0, 1, 1, 0, 1, 2, 0, 0, 0x81, 6}, p.bssid[0]...)
}

func (p peerIdentity) set(i int, add bool) error {
	if i < 0 || i >= len(peerRadios) || !validUnicast(p.bssid[0].String()) {
		return errors.New("invalid peer radio or device address")
	}
	op := "del_ie"
	if add {
		op = "add_ie"
	}
	b := p.element()
	// Broadcom flag 3 selects the beacon and probe response on this BSS.
	_, err := wl(peerRadios[i], op, "3", strconv.Itoa(len(b)), net.HardwareAddr(b[:3]).String(), hex.EncodeToString(b[3:]))
	return err
}

func frameDump(raw string) ([]byte, error) {
	header, rows, ok := strings.Cut(raw, "\n")
	f := strings.Fields(header)
	bad := errors.New("invalid Broadcom frame dump")
	if !ok || len(f) != 5 || f[0] != "Data:" || f[2] != "Len:" || f[4] != "bytes" {
		return nil, bad
	}
	if _, err := strconv.ParseUint(f[1], 0, 64); err != nil {
		return nil, bad
	}
	n, err := strconv.Atoi(f[3])
	if err != nil || n < 32 || n > 4096 {
		return nil, bad
	}
	data := make([]byte, 0, n)
	for _, line := range strings.Split(rows, "\n") {
		addr, fields, ok := strings.Cut(strings.TrimSpace(line), ":")
		offset, err := strconv.Atoi(addr)
		if !ok || err != nil || offset != len(data) {
			return nil, bad
		}
		chunk, err := hex.DecodeString(strings.Join(strings.Fields(fields), ""))
		if err != nil || len(chunk) == 0 || len(chunk) > 16 || len(data)+len(chunk) > n {
			return nil, bad
		}
		data = append(data, chunk...)
	}
	if len(data) != n {
		return nil, bad
	}
	return data, nil
}

type peerFrame struct {
	present     bool
	rsn, vendor string
}

func (p peerIdentity) frame(i int, beacon bool, data []byte) (peerFrame, error) {
	var out peerFrame
	bad := errors.New("unexpected client broadcast template")
	// The driver prepends six bytes to beacons and omits the first six
	// bytes of the MAC header from probe response templates.
	start := 30
	if beacon {
		start = 42
	}
	if len(data) < start || i < 0 || i >= len(p.bssid) || len(p.bssid[i]) != 6 {
		return out, bad
	}
	if beacon && data[6] != 0x80 || data[start-2]&0x13 != 0x11 {
		return out, bad
	}
	if !bytes.Equal(data[start-26:start-20], p.bssid[i]) || !bytes.Equal(data[start-20:start-14], p.bssid[i]) {
		return out, bad
	}
	found := false
	peer := p.element()
	for rest := data[start:]; len(rest) > 0; {
		if len(rest) < 2 || int(rest[1])+2 > len(rest) {
			return out, bad
		}
		id, n := rest[0], int(rest[1])
		b := rest[2 : 2+n]
		rest = rest[2+n:]
		switch id {
		case 0:
			if found || string(b) != p.ssid {
				return out, bad
			}
			found = true
		case 48:
			// RSN v1, CCMP group and pairwise ciphers, WPA2-PSK.
			wpa2 := []byte{1, 0, 0, 15, 172, 4, 1, 0, 0, 15, 172, 4, 1, 0, 0, 15, 172, 2}
			if out.rsn != "" || !bytes.HasPrefix(b, wpa2) || (n != 20 && n != 26) {
				return out, bad
			}
			if n == 26 && !bytes.Equal(b[20:], []byte{0, 0, 0, 15, 172, 6}) {
				return out, bad
			}
			out.rsn = string(b)
		case 221:
			if n < 3 {
				return out, bad
			}
			if !bytes.HasPrefix(b, peer[:3]) {
				out.vendor += string([]byte{byte(n)}) + string(b)
			} else if !bytes.Equal(b, peer) || out.present {
				return out, errors.New("conflicting discovery element")
			} else {
				out.present = true
			}
		}
	}
	if !found || out.rsn == "" {
		return out, bad
	}
	return out, nil
}

type peerTemplates [2][2]peerFrame

func (p peerIdentity) inspect() (peerTemplates, error) {
	var out peerTemplates
	for i, iface := range peerRadios {
		for j, op := range []string{"beacon_info", "probe_resp_info"} {
			raw, err := wl(iface, op, "-r")
			if err != nil {
				return out, err
			}
			data, err := frameDump(raw)
			if err != nil {
				return out, err
			}
			out[i][j], err = p.frame(i, j == 0, data)
			if err != nil {
				return out, fmt.Errorf("%s %s: %w", iface, op, err)
			}
		}
		if out[i][0].present != out[i][1].present || out[i][0].rsn != out[i][1].rsn {
			return out, fmt.Errorf("%s beacon and probe response disagree", iface)
		}
	}
	return out, nil
}
