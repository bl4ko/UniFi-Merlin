package main

import (
	"encoding/binary"
	"testing"
	"time"
)

func TestDriverTable(t *testing.T) {
	b := make([]byte, 84)
	le := binary.LittleEndian
	le.PutUint32(b, 84)
	le.PutUint32(b[4:], 2)
	le.PutUint32(b[8:], 2)
	for i, channel := range []byte{36, 40} {
		p := b[12+i*36:]
		copy(p[8:], []byte{2, 3, 4, 0, 1})
		p[17], p[18], p[19] = 167, channel, 0xd0
		le.PutUint32(p[20:], uint32(10000-i*5000))
	}
	got, err := parseChannelStats("eth6", b)
	if err != nil || len(got) != 2 || got[36] != (measurement{2, 3, 5, 10000}) {
		t.Fatal(got, err)
	}
	rows, age := spectrumRows(36, got, []block{{36, 20, 5180}, {40, 20, 5200}, {36, 40, 5190}, {44, 20, 5220}})
	if len(rows) != 3 || age != 5 || rows[0]["interference"] != 5 || rows[0]["utilization"] != 10 || rows[2]["center_freq"] != 5190 {
		t.Fatal(rows, age)
	}
	for _, bad := range [][]byte{nil, b[:11], b[:83], b[:48]} {
		if _, err := parseChannelStats("eth6", bad); err == nil {
			t.Fatal("truncation")
		}
	}
	if _, err := parseChannelStats("eth5", b); err == nil {
		t.Fatal("wrong radio")
	}
	for pos, value := range map[int]byte{0: 48, 4: 7, 8: 255, 66: 36} {
		orig := b[pos]
		b[pos] = value
		if _, err := parseChannelStats("eth6", b); err == nil {
			t.Fatal("bad table accepted", pos)
		}
		b[pos] = orig
	}
	for pos, value := range map[int]byte{20: 110, 29: 0, 31: 0xd8} {
		orig := b[pos]
		b[pos] = value
		if data, err := parseChannelStats("eth6", b); err != nil || len(data) != 1 || data[40].stamp != 5000 {
			t.Fatal(data, err)
		}
		b[pos] = orig
	}
}

func TestChannelAge(t *testing.T) {
	samples := map[int]measurement{1: {stamp: 1500}, 2: {stamp: ^uint32(0) - 500}, 3: {stamp: 6000}, 4: {stamp: ^uint32(0) - uint32(25*time.Hour/time.Millisecond)}}
	plan := []block{{1, 20, 2412}, {2, 20, 2417}, {3, 20, 2422}, {4, 20, 2427}}
	rows, age := spectrumRows(1, samples, plan)
	if age != 2 || len(rows) != 2 || rows[1]["channel"] != 2 {
		t.Fatal(rows, age)
	}
	if rows, _ := spectrumRows(6, samples, plan); len(rows) != 0 {
		t.Fatal("missing clock anchor")
	}
}

func TestLegalWidths(t *testing.T) {
	for _, tc := range []struct {
		iface, list string
		want        []block
	}{
		{"eth5", "6 (0x1006)\n6u (0x1904)\n6l (0x1808)\n6l (0x1808)", []block{{6, 20, 2437}, {6, 40, 2447}}},
		{"eth6", "36 (0xd024)\n40u (0xd926)\n36l (0xd826)\n48/80 (0xe32a)\n1 (0x1001)", []block{{36, 20, 5180}, {36, 40, 5190}, {40, 40, 5190}, {48, 80, 5210}}},
	} {
		got, err := channelPlan(tc.iface, tc.list)
		if err != nil || len(got) != len(tc.want) {
			t.Fatal(got, err)
		}
		for i, b := range got {
			if b != tc.want[i] {
				t.Fatal(b, tc.want[i])
			}
		}
	}
	for _, v := range []string{"", "wl: Unsupported", "40 (0x1001)", "40 (0xffff)", "6 (bad)"} {
		if _, err := channelPlan("eth6", v); err == nil {
			t.Fatal(v)
		}
	}
}

func FuzzChannelStats(f *testing.F) {
	f.Add([]byte("test"))
	seed := make([]byte, 48)
	seed[0], seed[4], seed[8], seed[29], seed[30], seed[31], seed[32] = 48, 2, 1, 166, 36, 0xd0, 5
	f.Add(seed)
	f.Fuzz(func(t *testing.T, b []byte) {
		samples, err := parseChannelStats("eth6", b)
		if err != nil {
			return
		}
		for ch, m := range samples {
			if !channelBand("eth6", ch) || m.tx+m.rx+m.other > 100 || m.stamp == 0 {
				t.Fatal(m)
			}
		}
	})
}
