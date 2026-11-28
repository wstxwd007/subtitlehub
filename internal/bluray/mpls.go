// Package bluray parses bounded Blu-ray playlist metadata. It never opens media,
// follows paths, or joins clips; filesystem authorization belongs to the caller.
package bluray

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

const (
	TicksPerSecond   = int64(45000)
	MaxPlaylistBytes = 4 << 20
	MaxPlaylists     = 512
	MaxPlayItems     = 1024
	MaxClips         = 1024
	AmbiguitySeconds = int64(120)
	AmbiguityPercent = int64(5)
)

type PlayItem struct {
	ClipID     string `json:"clip_id"`
	In         uint32 `json:"in"`
	Out        uint32 `json:"out"`
	MultiAngle bool   `json:"multi_angle,omitempty"`
}

type Playlist struct {
	ID    string     `json:"id"`
	Items []PlayItem `json:"items"`
	Ticks int64      `json:"ticks"`
}

func ValidID(s string) bool {
	if len(s) != 5 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func version(b []byte) bool { return string(b) == "0100" || string(b) == "0200" || string(b) == "0300" }

// Parse validates all accessed sections and PlayItem boundaries before indexing.
// Secondary angles/subpaths are validated but only the ordered main angle is
// returned. IN/OUT times use the Blu-ray 45 kHz clock, not milliseconds.
func Parse(data []byte) (Playlist, error) {
	bad := func(reason string) (Playlist, error) { return Playlist{}, fmt.Errorf("invalid_mpls: %s", reason) }
	if len(data) < 40 || len(data) > MaxPlaylistBytes {
		return bad("size")
	}
	if string(data[:4]) != "MPLS" || !version(data[4:8]) {
		return bad("header")
	}
	u32 := func(i int) uint32 { return binary.BigEndian.Uint32(data[i : i+4]) }
	start := int64(u32(8))
	if start < 40 || start+10 > int64(len(data)) {
		return bad("playlist_offset")
	}
	end := start + 4 + int64(u32(int(start)))
	if end < start+10 || end > int64(len(data)) {
		return bad("playlist_length")
	}
	for _, pos := range []int{12, 16} {
		off := int64(u32(pos))
		if off == 0 {
			continue
		}
		if off < end || off+4 > int64(len(data)) || off+4+int64(u32(int(off))) > int64(len(data)) {
			return bad("section_offset")
		}
	}
	n := int(binary.BigEndian.Uint16(data[start+6 : start+8]))
	subpaths := int(binary.BigEndian.Uint16(data[start+8 : start+10]))
	if n == 0 || n > MaxPlayItems || subpaths > MaxPlayItems {
		return bad("item_count")
	}
	p := Playlist{Items: make([]PlayItem, 0, n)}
	pos := start + 10
	for i := 0; i < n; i++ {
		if pos+2 > end {
			return bad("item_length")
		}
		size := int64(binary.BigEndian.Uint16(data[pos : pos+2]))
		pos += 2
		itemEnd := pos + size
		if size < 34 || itemEnd > end {
			return bad("item_bounds")
		}
		b := data[pos:itemEnd]
		id := string(b[:5])
		if !ValidID(id) || string(b[5:9]) != "M2TS" {
			return bad("clip_id_or_codec")
		}
		in, out := binary.BigEndian.Uint32(b[12:16]), binary.BigEndian.Uint32(b[16:20])
		if out <= in {
			return bad("time_range")
		}
		multi := b[10]&0x10 != 0
		stn := 32
		if multi {
			angles := int(b[32])
			if angles < 1 || angles > 9 {
				return bad("angle_count")
			}
			stn = 34 + (angles-1)*10
			if stn+2 > len(b) {
				return bad("angle_bounds")
			}
			for angle := 1; angle < angles; angle++ {
				at := 34 + (angle-1)*10
				if !ValidID(string(b[at:at+5])) || string(b[at+5:at+9]) != "M2TS" {
					return bad("angle_clip")
				}
			}
		}
		if stn+2 > len(b) || stn+2+int(binary.BigEndian.Uint16(b[stn:stn+2])) > len(b) {
			return bad("stn_bounds")
		}
		p.Items = append(p.Items, PlayItem{ClipID: id, In: in, Out: out, MultiAngle: multi})
		p.Ticks += int64(out) - int64(in)
		pos = itemEnd
	}
	for i := 0; i < subpaths; i++ {
		if pos+4 > end {
			return bad("subpath_bounds")
		}
		length := int64(binary.BigEndian.Uint32(data[pos : pos+4]))
		pos += 4
		if length < 6 || pos+length > end {
			return bad("subpath_length")
		}
		pos += length
	}
	if pos != end {
		return bad("playlist_trailing_data")
	}
	return p, nil
}

func (p Playlist) Seconds() int64 { return (p.Ticks + TicksPerSecond/2) / TicksPerSecond }

func (p Playlist) Key() string {
	var b strings.Builder
	for _, v := range p.Items {
		fmt.Fprintf(&b, "%s:%d:%d;", v.ClipID, v.In, v.Out)
	}
	return b.String()
}

// Main returns the longest unique ordered program only when its runner-up is
// clearly shorter. Identical sequences under different IDs are not ambiguity.
func Main(playlists []Playlist) (Playlist, string) {
	unique := make(map[string]bool)
	var first, second Playlist
	for _, p := range playlists {
		if unique[p.Key()] {
			continue
		}
		unique[p.Key()] = true
		if p.Ticks > first.Ticks {
			second = first
			first = p
		} else if p.Ticks > second.Ticks {
			second = p
		}
	}
	if first.Ticks == 0 {
		return Playlist{}, "unavailable"
	}
	limit := first.Ticks * AmbiguityPercent / 100
	if floor := AmbiguitySeconds * TicksPerSecond; limit < floor {
		limit = floor
	}
	if second.Ticks > 0 && first.Ticks-second.Ticks <= limit {
		return Playlist{}, "ambiguous"
	}
	return first, "selected"
}

var ErrUnavailable = errors.New("播放列表损坏或缺失片段")
