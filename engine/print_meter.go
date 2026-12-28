package engine

import (
	"math"
	"sync/atomic"
)

// A picture listens only while the visible native player asks. No samples leave
// the existing output path, no history is saved, and the analyser cannot block playback.
// Thirty looks a second, so that a beat is seen when it is heard.
const printHop = sampleRate / 30

type printMeter struct {
	want        atomic.Int64
	bins        [128]atomic.Uint64 // 4 seconds of scalar bands, with absolute track bin
	next        int64
	low, smooth [2]float64
	power       [3]float64
	n           int
	deep        [2]float64
	strokes     strokes
}

// wanted says whether a picture asks for what is played at a frame.
func (m *printMeter) wanted(at int64) bool { return m.want.Load() > at }

func (m *printMeter) add(p [][2]float64, from int64) {
	if len(p) == 0 || !m.wanted(from) {
		return
	}
	if m.next != from {
		// A backward seek inside the four-second ring cannot lend its old bin to the new occurrence.
		for i := range m.bins {
			m.bins[i].Store(0)
		}
		m.n = 0
		m.low = [2]float64{}
		m.smooth = [2]float64{}
		m.power = [3]float64{}
		m.deep = [2]float64{}
		m.strokes.clear()
	}
	// One two-channel measurement per four input frames; average the nearby
	// samples before decimation. No lock, file, packet, allocation or FFT on audio.
	for j := 0; j < len(p); j++ {
		at := from + int64(j)
		if at%4 == 0 {
			for ear := 0; ear < 2; ear++ {
				x := p[j][ear]
				if j+2 < len(p) {
					x = (x + 2*p[j+1][ear] + p[j+2][ear]) * .25
				}
				m.low[ear] += .076 * (x - m.low[ear])
				m.smooth[ear] += .65 * (x - m.smooth[ear])
				l, mid, hi := m.low[ear], m.smooth[ear]-m.low[ear], x-m.smooth[ear]
				m.power[0] += l * l
				m.power[1] += mid * mid
				m.power[2] += hi * hi
				m.deep[ear] += .076 * (l - m.deep[ear])
				m.strokes.feel(m.deep[ear], hi)
			}
			m.n += 2
		}
		if (at+1)%strokeHop == 0 {
			m.strokes.look(at + 1)
		}
		if (at+1)%printHop == 0 {
			id := (at + 1) / printHop
			// A fragment after a seek is not a previous full observation.
			if m.n >= printHop/3 {
				q := func(f float64) uint64 {
					return uint64(math.Round(255 * min(1., math.Sqrt(max(0., f/float64(m.n)))*3.6)))
				}
				word := (uint64(id) << 32) | 0x01000000 | (q(m.power[0]) << 16) | (q(m.power[1]) << 8) | q(m.power[2])
				m.bins[id%int64(len(m.bins))].Store(word)
			}
			m.power = [3]float64{}
			m.n = 0
		}
	}
	m.next = from + int64(len(p))
}

// The newest look at what is heard by now, so many frames behind what the output was handed.
func (m *printMeter) past(handed, behind int64) uint64 {
	m.want.Store(handed + sampleRate*2)
	id := (handed - behind) / printHop
	if id < 1 {
		return 0
	}
	v := m.bins[id%int64(len(m.bins))].Load()
	if int64(v>>32) != id {
		return 0
	}
	return v
}

// MaxPrintLevels bounds catch-up to half a second.
const MaxPrintLevels = 16

// PrintLevels carries no samples. Each word has the absolute measurement
// number in its upper half, then a bit that says it is valid, and low, middle
// and high RMS levels. A reader can skip repeats even when repainting faster than 30 Hz.
type PrintLevels struct {
	Frames [MaxPrintLevels]uint64
	Count  int
	// ToDrop is how many seconds after the last of them the nearest drop
	// comes, less than 0 when it was before, and Hard how much it is one.
	// Hard is 0 where none is near.
	ToDrop, Hard float64
	// Strokes are those that are heard in a moment, each told more than once.
	Strokes [MaxStrokes]Stroke
	Struck  int
}

// A drop is near from dropSoon seconds before it until dropPast after it.
const dropSoon, dropPast = 8.0, 4.0

// near finds the drop that is near at a time of the song.
func near(drops []Drop, at float64) (to, hard float64) {
	for _, d := range drops {
		if to = d.At.Seconds() - at; to > -dropPast {
			if to < dropSoon {
				return to, d.Hard
			}
			break
		}
	}
	return 0, 0
}

func (m *printMeter) delivered(handed, behind int64, after uint32) (out PrintLevels) {
	current := m.past(handed, behind)
	if current == 0 {
		return
	}
	last := uint32(current >> 32)
	if last <= after && after-last < 10 {
		return // nothing new; how far behind the output is changes a little all the time
	}
	// On a fresh window, new song, seek, or a gap too long for this paint
	// cycle, take the present verified observation only. Do not recover a
	// hidden interval, extrapolate missing notes, or observe lookahead.
	one := func() PrintLevels {
		return PrintLevels{Frames: [MaxPrintLevels]uint64{current}, Count: 1}
	}
	if after == 0 || after > last || last-after > MaxPrintLevels {
		return one()
	}
	for j := uint32(1); j <= last-after; j++ {
		id := after + j
		x := id % uint32(len(m.bins))
		b := m.bins[x].Load()
		if uint32(b>>32) != id {
			return one()
		}
		out.Frames[out.Count] = b
		out.Count++
	}
	return
}

func (b *backend) printLevels(gen uint64, page string, after uint32) (out PrintLevels) {
	if b.pauseWanted.Load() || !b.playing.Load() {
		return
	}
	b.mu.Lock()
	cur, current := b.cur, b.playGen.Load()+b.meterAdvances
	b.mu.Unlock()
	if current != gen || cur == nil || cur.page != page {
		return
	}
	handed, behind := cur.pos.Load()-cur.heldN.Load(), b.out.behind()
	out = cur.meter.delivered(handed, behind, after)
	out.Strokes, out.Struck = cur.meter.strokes.coming(handed - behind)
	if drops := cur.drops.Load(); drops != nil && out.Count > 0 {
		out.ToDrop, out.Hard = near(*drops, float64(out.Frames[out.Count-1]>>32)/30)
	}
	return
}

// PrintHistory returns only measurements of the current audible occurrence.
func (p *Player) PrintHistory(gen uint64, after uint32) PrintLevels {
	p.mu.Lock()
	ready := p.gen == gen && p.started && !p.paused && !p.seeking
	page := p.src.Location
	p.mu.Unlock()
	if ready {
		return p.b.printLevels(gen, page, after)
	}
	return PrintLevels{}
}
