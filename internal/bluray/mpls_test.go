package bluray

import (
	"encoding/binary"
	"testing"
)

func fixture(items ...PlayItem) []byte {
	data := make([]byte, 50)
	copy(data, "MPLS0200")
	binary.BigEndian.PutUint32(data[8:12], 40)
	binary.BigEndian.PutUint16(data[46:48], uint16(len(items)))
	for _, item := range items {
		b := make([]byte, 36)
		binary.BigEndian.PutUint16(b[:2], 34)
		copy(b[2:7], item.ClipID)
		copy(b[7:11], "M2TS")
		binary.BigEndian.PutUint32(b[14:18], item.In)
		binary.BigEndian.PutUint32(b[18:22], item.Out)
		data = append(data, b...)
	}
	binary.BigEndian.PutUint32(data[40:44], uint32(len(data)-44))
	return data
}

func TestParseOrderedIntervalsAndRepeatedClips(t *testing.T) {
	p, err := Parse(fixture(PlayItem{ClipID: "00100", In: 45000, Out: 135000}, PlayItem{ClipID: "00001", In: 0, Out: 45000}, PlayItem{ClipID: "00100", In: 90000, Out: 180000}))
	if err != nil {
		t.Fatal(err)
	}
	if p.Seconds() != 5 || len(p.Items) != 3 || p.Items[0].ClipID != "00100" || p.Items[2].In != 90000 {
		t.Fatalf("wrong sequence: %+v", p)
	}
}

func TestParseRejectsMalformed(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func([]byte) []byte
	}{
		{"empty", func(b []byte) []byte { return nil }},
		{"short_header", func(b []byte) []byte { return b[:39] }},
		{"magic", func(b []byte) []byte { b[0] = 'X'; return b }},
		{"version", func(b []byte) []byte { copy(b[4:8], "9999"); return b }},
		{"offset_before_header", func(b []byte) []byte { binary.BigEndian.PutUint32(b[8:12], 20); return b }},
		{"offset_overflow", func(b []byte) []byte { binary.BigEndian.PutUint32(b[8:12], ^uint32(0)); return b }},
		{"section_overflow", func(b []byte) []byte { binary.BigEndian.PutUint32(b[40:44], ^uint32(0)); return b }},
		{"mark_overlap", func(b []byte) []byte { binary.BigEndian.PutUint32(b[12:16], 44); return b }},
		{"extension_oob", func(b []byte) []byte { binary.BigEndian.PutUint32(b[16:20], ^uint32(0)); return b }},
		{"no_items", func(b []byte) []byte { binary.BigEndian.PutUint16(b[46:48], 0); return b }},
		{"too_many", func(b []byte) []byte { binary.BigEndian.PutUint16(b[46:48], MaxPlayItems+1); return b }},
		{"item_bounds", func(b []byte) []byte { binary.BigEndian.PutUint16(b[50:52], 65535); return b }},
		{"item_short", func(b []byte) []byte { binary.BigEndian.PutUint16(b[50:52], 20); return b }},
		{"clip_traversal", func(b []byte) []byte { copy(b[52:57], "../00"); return b }},
		{"codec", func(b []byte) []byte { copy(b[57:61], "XXXX"); return b }},
		{"zero_time", func(b []byte) []byte { binary.BigEndian.PutUint32(b[68:72], 0); return b }},
		{"reverse_time", func(b []byte) []byte { binary.BigEndian.PutUint32(b[64:68], 90001); return b }},
		{"stn_bounds", func(b []byte) []byte { binary.BigEndian.PutUint16(b[84:86], 65535); return b }},
		{"angle_zero", func(b []byte) []byte { b[62] |= 0x10; return b }},
		{"angle_truncated", func(b []byte) []byte { b[62] |= 0x10; b[84] = 2; return b }},
		{"subpath_truncated", func(b []byte) []byte { binary.BigEndian.PutUint16(b[48:50], 1); return b }},
		{"file_limit", func(b []byte) []byte { return make([]byte, MaxPlaylistBytes+1) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.mutate(fixture(PlayItem{ClipID: "00001", Out: 90000})))
			if err == nil {
				t.Fatal("accepted invalid playlist")
			}
		})
	}
}

func TestMultiAngleMainOrder(t *testing.T) {
	b := fixture(PlayItem{ClipID: "00001", Out: 90000})
	b[62] |= 0x10
	// Main item has count+flags, one alternate-angle clip record, then STN.
	b = b[:84]
	b = append(b, 2, 0)
	b = append(b, []byte("00002M2TS")...)
	b = append(b, 0, 0, 0)
	binary.BigEndian.PutUint16(b[50:52], uint16(len(b)-52))
	binary.BigEndian.PutUint32(b[40:44], uint32(len(b)-44))
	p, err := Parse(b)
	if err != nil || !p.Items[0].MultiAngle || p.Items[0].ClipID != "00001" {
		t.Fatalf("%+v %v", p, err)
	}
}

func TestMainSelection(t *testing.T) {
	p := func(id, clip string, seconds int64) Playlist {
		return Playlist{ID: id, Ticks: seconds * TicksPerSecond, Items: []PlayItem{{ClipID: clip, Out: uint32(seconds * TicksPerSecond)}}}
	}
	for _, tc := range []struct {
		name       string
		programs   []Playlist
		status, id string
	}{
		{"empty", nil, "unavailable", ""},
		{"one", []Playlist{p("00100", "00001", 7200)}, "selected", "00100"},
		{"not_zero", []Playlist{p("00000", "00001", 120), p("00100", "00002", 7200)}, "selected", "00100"},
		{"duplicate", []Playlist{p("00001", "00001", 7200), p("00002", "00001", 7200)}, "selected", "00001"},
		{"near", []Playlist{p("00001", "00001", 7200), p("00002", "00002", 7000)}, "ambiguous", ""},
		{"equal_different_order", []Playlist{p("00001", "00001", 7200), p("00002", "00002", 7200)}, "ambiguous", ""},
		{"short_floor", []Playlist{p("00001", "00001", 600), p("00002", "00002", 480)}, "ambiguous", ""},
		{"outside_floor", []Playlist{p("00001", "00001", 600), p("00002", "00002", 479)}, "selected", "00001"},
		{"percent_boundary", []Playlist{p("00001", "00001", 7200), p("00002", "00002", 6840)}, "ambiguous", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, status := Main(tc.programs)
			if status != tc.status || got.ID != tc.id {
				t.Fatalf("%s %s", status, got.ID)
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	f.Add(fixture(PlayItem{ClipID: "00001", Out: 90000}))
	f.Add([]byte("MPLS"))
	f.Fuzz(func(t *testing.T, b []byte) {
		p, err := Parse(b)
		if err == nil {
			if len(p.Items) == 0 || p.Ticks <= 0 || len(p.Items) > MaxPlayItems {
				t.Fatal("invalid accepted result")
			}
			for _, item := range p.Items {
				if !ValidID(item.ClipID) || item.Out <= item.In {
					t.Fatal("unsafe item")
				}
			}
		}
	})
}
