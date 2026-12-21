package main

import (
	"encoding/binary"
	"errors"
	"syscall"
	"unsafe"
)

// impl51 wl_ioctl_t on HND. The extra zero word selects the radio rather than DHD.
type wlRequest struct {
	cmd                       uint32
	buf                       *byte
	length                    uint32
	set, used, needed, driver uint32
}

func readChannelStats(iface string) (map[int]measurement, error) {
	var buf [8192]byte
	pos := copy(buf[:], "chanim_stats\x00")
	binary.LittleEndian.PutUint32(buf[pos:], uint32(len(buf)))
	binary.LittleEndian.PutUint32(buf[pos+8:], 0xff)    // WL_CHANIM_COUNT_ALL
	if err := readRadio(iface, 262, &buf); err != nil { // WLC_GET_VAR
		return nil, err
	}
	return parseChannelStats(iface, buf[:])
}

func readBeacons(v visit) ([]beacon, error) {
	var buf [8192]byte
	binary.LittleEndian.PutUint32(buf[:], uint32(len(buf)))
	if err := readRadio(v.iface, 51, &buf); err != nil { // WLC_SCAN_RESULTS
		return nil, err
	}
	return parseBeacons(v, buf[:])
}

func readRadio(iface string, command uint32, buf *[8192]byte) error {
	if iface != "eth5" && iface != "eth6" {
		return errors.New("invalid measurement interface")
	}
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	req := wlRequest{cmd: command, buf: &buf[0], length: uint32(len(buf))}
	var dev struct {
		name [16]byte
		data *wlRequest
		pad  [16]byte
	}
	copy(dev.name[:], iface)
	dev.data = &req
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), syscall.SIOCDEVPRIVATE, uintptr(unsafe.Pointer(&dev)))
	if errno != 0 {
		return errno
	}
	return nil
}
