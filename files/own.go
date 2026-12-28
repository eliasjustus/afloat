package files

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// What a file says of its song, read here for the common kinds. ffprobe has to
// be started for every file, which takes a hundred times as long. It is still
// asked wherever a file isn't as plain as these are: nothing here guesses.

type said struct {
	title, artist string
	length        time.Duration
}

// A song's file says it all in a few dozen small pieces; pictures of some
// megabytes among them are skipped, but in Ogg, where that takes reading.
// Whatever takes more is ffprobe's to look through: it can be ended.
const (
	mostRead   = 16 << 20
	mostPieces = 2000
	mostHeads  = 4 << 20 // of an Ogg file
	mostName   = 1 << 16 // one piece of a kind that is small in any song
)

// own is what the file at path says, and false where ffprobe has to be asked.
func own(ctx context.Context, path string) (s said, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return s, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return s, false
	}
	defer func() { // a file that ends early, or says a size it doesn't have
		if recover() != nil {
			s, ok = said{}, false
		}
	}()
	r := &reader{ctx: ctx, f: f, size: info.Size()}
	head := string(r.at(0, 12))
	switch {
	case head[:4] == "fLaC":
		s, ok = r.flac()
	case head[:4] == "OggS":
		s, ok = r.ogg()
	case head[4:8] == "ftyp":
		s, ok = r.mp4()
	case head[:4] == "RIFF" && head[8:] == "WAVE":
		s, ok = r.wav()
	case head[:3] == "ID3" || head[0] == 0xff && strings.EqualFold(path[max(0, len(path)-4):], ".mp3"):
		s, ok = r.mp3()
	}
	return s, ok && s.length > 0 && s.length < 1e7*time.Second && utf8.ValidString(s.title) && utf8.ValidString(s.artist)
}

type reader struct {
	ctx          context.Context
	f            *os.File
	size         int64
	deep         int    // boxes around the one being read
	pieces, read int64  // so far
	ticks        uint64 // a second has, for the whole of an MP4
}

// at are n bytes at off. own takes the panic for "not this way".
func (r *reader) at(off, n int64) []byte {
	if off < 0 || n < 0 || n > mostRead || off+n > r.size {
		panic("not there")
	}
	if r.pieces, r.read = r.pieces+1, r.read+n; r.pieces > mostPieces || r.read > mostRead {
		panic("too much")
	}
	b := make([]byte, n)
	for left := b; ; {
		if err := r.ctx.Err(); err != nil {
			panic(err)
		}
		now := left[:min(len(left), 1<<18)] // of a slow drive no more than that once nobody waits
		if _, err := io.ReadFull(io.NewSectionReader(r.f, off, int64(len(now))), now); err != nil {
			panic(err)
		}
		if left, off = left[len(now):], off+int64(len(now)); len(left) == 0 {
			return b
		}
	}
}

// small is what lies from off to end, where a song has only little.
func (r *reader) small(off, end int64) []byte {
	if end-off > mostName {
		panic("not small")
	}
	return r.at(off, end-off)
}

func seconds(n uint64, rate uint64) time.Duration {
	if rate == 0 || n > 1<<50 {
		return 0
	}
	return time.Duration(float64(n) / float64(rate) * float64(time.Second))
}

var be, le = binary.BigEndian, binary.LittleEndian

// comments are the names in a Vorbis comment, which FLAC and Opus have, too.
// at gives a part of it.
func (s *said) comments(at func(off, n int64) []byte) bool {
	number := func(off int64) int64 { return int64(le.Uint32(at(off, 4))) }
	off := 4 + number(0)
	n := number(off)
	for off += 4; n > 0; n-- {
		size := number(off)
		off += 4
		name, value, there := bytes.Cut(at(off, min(size, 64)), []byte("="))
		if !there {
			return false
		}
		if which := strings.ToLower(string(name)); which == "title" || which == "artist" {
			if size > mostName {
				return false
			}
			value = at(off, size)[len(name)+1:]
			if !s.name(which, string(value)) {
				return false
			}
		}
		off += size
	}
	return true
}

// name takes a name, once: of several ffprobe makes one.
func (s *said) name(which, value string) bool {
	to := &s.title
	switch which {
	case "title":
	case "artist":
		to = &s.artist
	default:
		return true
	}
	if *to != "" || len(value) > mostName || strings.TrimSpace(value) == "" || strings.ContainsRune(value, 0) {
		return false
	}
	*to = value
	return true
}

func (r *reader) flac() (s said, ok bool) {
	for off := int64(4); ; {
		h := r.at(off, 4)
		size := int64(be.Uint32(h) & 0xffffff)
		switch h[0] & 0x7f {
		case 0:
			if size != 34 {
				return s, false
			}
			v := be.Uint64(r.at(off+4, size)[10:])
			s.length = seconds(v&(1<<36-1), v>>44)
		case 4:
			if ok {
				return s, false
			}
			start := off + 4
			if ok = s.comments(func(off, n int64) []byte {
				if off+n > size {
					panic("not there")
				}
				return r.at(start+off, n)
			}); !ok {
				return s, false
			}
		}
		off += 4 + size
		if h[0]&0x80 != 0 {
			return s, ok && off < r.size
		}
	}
}

const mostHead, mostPage = 27 + 255, mostHead + 255*255

var sums = func() (t [256]uint32) {
	for i := range t {
		c := uint32(i) << 24
		for range 8 {
			c = c<<1 ^ c>>31*0x04c11db7
		}
		t[i] = c
	}
	return t
}()

// page is the page of an Ogg file that b begins with, nothing if it is broken.
func page(b []byte) (head, laces, body []byte) {
	if len(b) < 27 || string(b[:4]) != "OggS" || len(b) < 27+int(b[26]) {
		return nil, nil, nil
	}
	head, laces = b[:27], b[27:27+int(b[26])]
	n := 27 + len(laces)
	for _, l := range laces {
		n += int(l)
	}
	if n > len(b) {
		return nil, nil, nil
	}
	sum := uint32(0)
	for i, c := range b[:n] {
		if i >= 22 && i < 26 {
			c = 0
		}
		sum = sum<<8 ^ sums[byte(sum>>24)^c]
	}
	if sum != le.Uint32(b[22:]) {
		return nil, nil, nil
	}
	return head, laces, b[27+len(laces) : n]
}

func (r *reader) ogg() (s said, ok bool) {
	serial := string(r.at(14, 4))
	var packets [][]byte
	var part, head []byte
	heads, before := 2, 0 // packets there have to be, and those before this page
	for off := int64(0); len(packets) < heads; {
		b := r.at(off, min(r.size-off, mostHead))
		size := int64(27 + int(b[26]))
		for _, l := range b[27:size] {
			size += int64(l)
		}
		h, laces, body := page(r.at(off, size))
		if h == nil || string(h[14:18]) != serial || off > mostHeads {
			return s, false // broken, or several streams in one
		}
		off += int64(len(h) + len(laces) + len(body))
		head, before = h, len(packets)
		for _, n := range laces {
			part, body = append(part, body[:n]...), body[n:]
			if n < 255 {
				packets, part = append(packets, part), nil
			}
		}
		if len(packets) > 0 && bytes.HasPrefix(packets[0], []byte("\x01vorbis")) {
			heads = 4 // the last of them with sound
		}
	}
	id, names := packets[0], packets[1]
	var rate, skipped uint64
	switch {
	case bytes.HasPrefix(id, []byte("OpusHead")) && bytes.HasPrefix(names, []byte("OpusTags")):
		rate, skipped, names = 48000, uint64(le.Uint16(id[10:])), names[8:]
	case heads == 4 && before == 3 && bytes.HasPrefix(names, []byte("\x03vorbis")) && fromStart(id[28], packets[3:], le.Uint64(head[6:])):
		rate, names = uint64(le.Uint32(id[12:])), names[7:]
	default:
		return s, false
	}
	// The last page says how long it is.
	end := r.at(max(0, r.size-mostPage), min(mostPage, r.size))
	h, _, _ := page(end[max(0, bytes.LastIndex(end, []byte("OggS"))):])
	if h == nil || string(h[14:18]) != serial {
		return s, false
	}
	last := le.Uint64(h[6:])
	if last <= skipped || last > 1<<50 {
		return s, false
	}
	s.length = seconds(last-skipped, rate)
	return s, s.comments(func(off, n int64) []byte { return names[off : off+n] })
}

// fromStart says that a Vorbis stream's clock starts at nought: its first page
// with sound ends at as many samples as its packets hold. What a radio sends,
// or was cut out, says more. sizes are the short and the long block's. Which
// of them a packet has is taken from its second bit, as the usual encoders
// have it: with another the sum doesn't come out, and ffprobe is asked.
func fromStart(sizes byte, packets [][]byte, end uint64) bool {
	var sum, was uint64
	for i, p := range packets {
		if len(p) == 0 || p[0]&1 != 0 {
			return false
		}
		size := uint64(1) << (sizes >> (p[0] >> 1 & 1 * 4) & 15)
		if i > 0 {
			sum += (was + size) / 4
		}
		was = size
	}
	return sum == end
}

func (r *reader) wav() (s said, ok bool) {
	var rate uint64
	for off := int64(12); off+8 <= r.size; {
		h := r.at(off, 8)
		size := int64(le.Uint32(h[4:]))
		switch string(h[:4]) {
		case "fmt ":
			b := r.small(off+8, off+8+size)
			kind, channels, align, bits := le.Uint16(b), le.Uint16(b[2:]), le.Uint16(b[12:]), le.Uint16(b[14:])
			if rate = uint64(le.Uint32(b[8:])); rate == 0 || kind != 1 && kind != 3 && kind != 0xfffe || channels == 0 || bits < 8 || bits > 64 || bits%8 != 0 ||
				align != channels*(bits/8) || rate != uint64(le.Uint32(b[4:]))*uint64(align) {
				return s, false
			}
		case "data":
			if s.length != 0 || off+8+size > r.size {
				return s, false
			}
			s.length = seconds(uint64(size), rate)
		case "LIST":
			if size < 4 || string(r.at(off+8, 4)) != "INFO" {
				break
			}
			for i, end := off+12, off+8+size; i+8 <= end; {
				h := r.at(i, 8)
				n := int64(le.Uint32(h[4:]))
				if i+8+n > end {
					return s, false
				}
				if which := map[string]string{"INAM": "title", "IART": "artist"}[string(h[:4])]; which != "" && !s.name(which, string(bytes.TrimRight(r.small(i+8, i+8+n), "\x00"))) {
					return s, false
				}
				i += 8 + n + n&1
			}
		case "fact", "JUNK", "PEAK", "bext", "cue ", "smpl":
		default:
			return s, false // names may be there in another way
		}
		off += 8 + size + size&1
	}
	return s, true
}

// boxes gives what lies in a part of an MP4 file, each with its place.
func (r *reader) boxes(off, end int64, each func(kind string, off, end int64) bool) bool {
	if r.deep++; r.deep > 16 {
		return false
	}
	defer func() { r.deep-- }()
	for off+8 <= end {
		h := r.at(off, 8)
		size, head := int64(be.Uint32(h)), int64(8)
		switch size {
		case 0:
			size = end - off
		case 1:
			size, head = int64(be.Uint64(r.at(off+8, 8))), 16
		}
		if size < head || off+size > end || !each(string(h[4:]), off+head, off+size) {
			return false
		}
		off += size
	}
	return true
}

func (r *reader) mp4() (s said, ok bool) {
	tracks, names := 0, false
	var in func(kind string, off, end int64) bool
	in = func(kind string, off, end int64) bool {
		switch kind {
		case "moov", "udta":
			return r.boxes(off, end, in)
		case "mvhd":
			b := r.small(off, end)
			if r.ticks = uint64(be.Uint32(b[12:])); b[0] == 1 {
				r.ticks = uint64(be.Uint32(b[20:]))
			}
		case "moof", "mvex": // in pieces: its length is that of them all
			return false
		case "trak":
			tracks++
			return tracks == 1 && r.track(off, end, &s)
		case "meta":
			if string(r.at(off+4, 4)) == "hdlr" {
				off -= 4
			}
			return r.boxes(off+4, end, in)
		case "ilst":
			if names {
				return false
			}
			names = true
			return r.boxes(off, end, func(kind string, off, end int64) bool {
				which := map[string]string{"\xa9nam": "title", "\xa9ART": "artist"}[kind]
				switch kind {
				case "----":
					return r.boxes(off, end, func(kind string, off, end int64) bool {
						if kind != "name" {
							return true
						}
						b := bytes.ToLower(r.small(off, end))
						return !bytes.Contains(b, []byte("title")) && !bytes.Contains(b, []byte("artist"))
					})
				case "\xa9aut":
					return false
				case "\xa9nam", "\xa9ART":
					b := r.small(off, end)
					return int(be.Uint32(b)) == len(b) && string(b[4:8]) == "data" && be.Uint32(b[8:]) == 1 && s.name(which, string(b[16:]))
				}
				return true
			})
		case "keys", "titl", "perf", "auth", "\xa9nam", "\xa9ART", "\xa9aut": // names in other ways
			return false
		}
		return true
	}
	return s, r.boxes(0, r.size, in) && tracks == 1
}

// track reads how long the only track is. One that is cut differently from how it lies there is left to ffprobe.
func (r *reader) track(off, end int64, s *said) bool {
	sound, known := false, false
	var media, shown time.Duration
	var rate uint64
	var starts, cut uint64
	edits := 0
	var in func(kind string, off, end int64) bool
	in = func(kind string, off, end int64) bool {
		switch kind {
		case "mdia", "edts", "minf", "stbl":
			return r.boxes(off, end, in)
		case "stsd":
			b := r.small(off, end)
			known = be.Uint32(b[4:]) == 1 && int(be.Uint32(b[8:])) == len(b)-8 && (string(b[12:16]) == "mp4a" || string(b[12:16]) == "alac")
		case "stsc":
			return end-off >= 20 && be.Uint32(r.at(off+8, 4)) == 1
		case "stsz": // a piece of a megabyte is none of a song
			b := r.at(off, 12)
			if be.Uint32(b[4:]) != 0 {
				return true
			}
			off += 12
			last := off + 4*int64(be.Uint32(b[8:]))
			if last > end {
				return false
			}
			for ; off < last; off += mostName {
				for b := r.at(off, min(last-off, mostName)); len(b) > 0; b = b[4:] {
					if be.Uint32(b) > 1<<20 {
						return false
					}
				}
			}
		case "hdlr":
			sound = string(r.at(off+8, 4)) == "soun"
		case "mdhd":
			b := r.small(off, end)
			if b[0] == 1 {
				rate, cut = uint64(be.Uint32(b[20:])), be.Uint64(b[24:])
			} else {
				rate, cut = uint64(be.Uint32(b[12:])), uint64(be.Uint32(b[16:]))
			}
			media = seconds(cut, rate)
		case "elst":
			b := r.small(off, end)
			edits = int(be.Uint32(b[4:]))
			if b[0] != 0 || edits != 1 {
				edits = 2
				return true
			}
			shown, starts = seconds(uint64(be.Uint32(b[8:])), r.ticks), uint64(be.Uint32(b[12:]))
		}
		return true
	}
	if !r.boxes(off, end, in) || !sound || !known || edits > 1 || starts >= cut {
		return false
	}
	s.length = media - seconds(starts, rate)
	return edits == 0 || (shown-s.length).Abs() < 50*time.Millisecond
}

func (r *reader) mp3() (s said, ok bool) {
	off := int64(0)
	if h := r.at(0, 10); string(h[:3]) == "ID3" {
		v := h[3]
		size := int64(h[6])<<21 | int64(h[7])<<14 | int64(h[8])<<7 | int64(h[9])
		if v != 3 && v != 4 || h[5] != 0 || (h[6]|h[7]|h[8]|h[9])&0x80 != 0 {
			return s, false
		}
		if off = 10 + size; !s.frames(r, 10, off, v) {
			return s, false
		}
	}
	if s.title == "" && s.artist == "" && r.size > 128 && string(r.at(r.size-128, 3)) == "TAG" {
		return s, false
	}
	h := r.at(off, 4)
	version, layer, rates := h[1]>>3&3, h[1]>>1&3, h[2]>>2&3
	if h[0] != 0xff || h[1]>>5 != 7 || version == 1 || layer != 1 || rates == 3 || h[2]>>4 == 15 || h[2]>>4 == 0 {
		return s, false
	}
	rate, samples, info := []uint64{44100, 48000, 32000}[rates], uint64(1152), int64(32)
	mono := h[3]>>6 == 3
	if version != 3 {
		rate, samples, info = rate/2, 576, 17
		if version == 0 {
			rate /= 2
		}
		if mono {
			info = 9
		}
	} else if mono {
		info = 17
	}
	b := r.at(off+4+info, 144)
	kind, has := string(b[:4]), be.Uint32(b[4:])
	if kind != "Xing" && kind != "Info" || has&3 != 3 {
		return s, false // its length has to be counted
	}
	frames, bytes := uint64(be.Uint32(b[8:])), int64(be.Uint32(b[12:]))
	if there := r.size - (off + 4 + info + 16); frames == 0 || bytes == 0 || max(there, bytes)-min(there, bytes) > min(there, bytes)>>4 {
		return s, false // cut off, or several in one
	}
	at := 16
	if has&4 != 0 {
		at += 100
	}
	if has&8 != 0 {
		at += 4
	}
	total := frames * samples
	if by := string(b[at : at+4]); by == "LAME" || by == "Lavf" || by == "Lavc" {
		pads := uint64(b[at+21])<<16 | uint64(b[at+22])<<8 | uint64(b[at+23])
		if cut := pads>>12 + pads&4095; cut < total {
			total -= cut
		}
	}
	s.length = seconds(total, rate)
	return s, true
}

// frames are the names in an ID3 tag, which lies from off to end.
func (s *said) frames(r *reader, off, end int64, version byte) bool {
	for end-off > 10 {
		b := r.at(off, 10)
		if b[0] == 0 {
			break
		}
		size := int64(be.Uint32(b[4:]))
		if version == 4 {
			if be.Uint32(b[4:])&0x80808080 != 0 {
				return false
			}
			size = int64(b[4])<<21 | int64(b[5])<<14 | int64(b[6])<<7 | int64(b[7])
		}
		off += 10
		if off+size > end {
			return false
		}
		which := map[string]string{"TIT2": "title", "TPE1": "artist"}[string(b[:4])]
		if string(b[:4]) == "TXXX" {
			if low := bytes.ToLower(bytes.ReplaceAll(r.at(off, min(size, 40)), []byte{0}, nil)); bytes.Contains(low, []byte("title")) || bytes.Contains(low, []byte("artist")) {
				return false
			}
		}
		if which != "" {
			if b[8] != 0 && b[8] != 0x40 || b[9] != 0 || size < 2 {
				return false
			}
			one := r.small(off, off+size)
			value, ok := text(one[0], one[1:])
			if !ok || !s.name(which, value) {
				return false
			}
		}
		off += size
	}
	return true
}

// text is one text of an ID3 tag, with or without the nought that ends it.
func text(how byte, b []byte) (string, bool) {
	switch how {
	case 0:
		out := []rune{}
		for _, c := range bytes.TrimSuffix(b, []byte{0}) {
			out = append(out, rune(c))
		}
		return string(out), true
	case 3:
		return string(bytes.TrimSuffix(b, []byte{0})), true
	case 1, 2:
		var order binary.ByteOrder = be
		if how == 1 {
			if len(b) < 2 {
				return "", false
			}
			switch string(b[:2]) {
			case "\xff\xfe":
				order = le
			case "\xfe\xff":
			default:
				return "", false
			}
			b = b[2:]
		}
		if len(b)%2 != 0 {
			return "", false
		}
		var units []uint16
		for ; len(b) > 0; b = b[2:] {
			units = append(units, order.Uint16(b))
		}
		if n := len(units); n > 0 && units[n-1] == 0 {
			units = units[:n-1]
		}
		out := string(utf16.Decode(units))
		return out, !strings.ContainsRune(out, utf8.RuneError)
	}
	return "", false
}
