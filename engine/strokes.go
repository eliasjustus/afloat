package engine

import (
	"math"
	"sync/atomic"
)

// strokes hears where something is struck: the bass, or what lies above it, a
// snare or a clap. A stroke is where it gets louder at once by a good part of
// how loud this song gets, more than just before and after. So it is found in
// a song at the limit of loudness too, and where it began is known to a
// hundredth of a second. That is known up to a quarter later: the track lets it
// hear further ahead than that (listen in stream.go).
type strokes struct {
	power [2]float64
	n     int
	looks int64
	bands [2]band // the bass, and the others
	found [MaxStrokes]atomic.Uint64
	count int
	fine  int64 // where the last one was, if it was above the bass
}

// Stroke is something struck at a frame of the song, and in how many seconds
// that is heard. Hard is up to 1, more than 0 for the bass and less than 0 for
// what lies above it.
type Stroke struct {
	At       int64
	In, Hard float64
}

const (
	strokeHop   = 368 // frames to a look: 120 looks a second
	strokeNear  = 5   // it rises more than so many looks before
	strokeWait  = 3   // and after: so long it waits
	strokeClick = 5   // looks from the click of a drum to its deep, at most
	strokeLeads = 16  // looks in which one above the bass belongs to the bass that follows
	strokeBack  = 10  // looks from where it began to its height, at most
	strokeKept  = strokeBack + strokeClick + strokeWait + strokeNear + 1
)

type band struct {
	power, usual, loud float64 // of the last look; how hard its strokes are of late; how loud it gets
	level, rise        [strokeKept]float64
	since              int // looks since the last one
}

func (b *band) hear(power float64) {
	if b.loud == 0 {
		b.usual = .4 // until it knows the song
	}
	now := math.Sqrt((power + b.power) / 2) // a deep tone swings within two looks
	b.power = power
	b.loud = max(now, b.loud*.99962, .01)
	copy(b.level[:], b.level[1:])
	copy(b.rise[:], b.rise[1:])
	b.level[strokeKept-1] = now
	b.rise[strokeKept-1] = max(0, now-min(b.level[strokeKept-5], b.level[strokeKept-7], b.level[strokeKept-9])) / b.loud
	b.usual *= .99925
	b.since++
}

// MaxStrokes is how many are kept, those of more than a second.
const MaxStrokes = 16

// strokeSoon is how many frames before it is heard one is told: a pause or a
// seek takes back nothing that was told.
const strokeSoon = sampleRate * 15 / 100

const strokeLeast = .18 // of how loud it gets

// struck says how hard, 0 for not at all, where it stands out by so much of
// the usual one and lies so many looks behind the last, and how many looks
// before it began.
func (b *band) struck(much float64, apart int) (hard float64, before int) {
	now := strokeKept - 1 - strokeWait // the look that is judged
	r := b.rise[now]
	if r < max(strokeLeast, much*b.usual) || b.since < apart {
		return 0, 0
	}
	for i, x := range b.rise[now-strokeNear : now+strokeWait+1] {
		if x > r || x == r && i < strokeNear {
			return 0, 0
		}
	}
	b.usual += max(0, r-b.usual) * .3
	for before < strokeBack && b.level[now-before-1] > b.level[now]-.65*r*b.loud {
		before++
	}
	return min(1, r), before
}

func (s *strokes) clear() {
	s.power, s.n, s.looks, s.bands, s.count, s.fine = [2]float64{}, 0, 0, [2]band{}, 0, 0
	for i := range s.found {
		s.found[i].Store(0)
	}
}

// feel takes a sample of both.
func (s *strokes) feel(bass, rest float64) {
	s.power[0] += bass * bass
	s.power[1] += rest * rest
	s.n++
}

// look ends a look at a frame.
func (s *strokes) look(at int64) {
	if s.n == 0 {
		return
	}
	for i := range s.bands {
		s.bands[i].hear(s.power[i] / float64(s.n))
	}
	s.power, s.n = [2]float64{}, 0
	if s.looks++; s.looks < strokeKept {
		return
	}
	low, high := &s.bands[0], &s.bands[1]
	if hard, before := low.struck(.65, 26); hard > 0 {
		low.since = strokeWait
		// It is heard from its click on, and the deep comes a little later.
		for i := max(1, before-2); i <= before+strokeClick; i++ {
			if at := strokeKept - 1 - strokeWait - i; high.rise[at] > .5*max(strokeLeast, high.usual) && high.rise[at] >= high.rise[at-1] && high.rise[at] >= high.rise[at+1] {
				before = max(before, i)
				break
			}
		}
		began := at - int64(strokeWait+before+1)*strokeHop
		if s.fine > 0 && began-s.fine < strokeLeads*strokeHop {
			s.count-- // that one was its click, or leads into it: one beat, one string
		}
		s.fine = 0
		s.tell(began, hard)
	} else if hard, before := high.struck(.6, 20); hard > 0 && low.since > 14+strokeWait {
		high.since = strokeWait
		s.fine = at - int64(strokeWait+before+1)*strokeHop
		s.tell(s.fine, -hard)
	}
}

func (s *strokes) tell(at int64, hard float64) {
	word := uint64(max(0, at))<<8 | uint64(1+math.Abs(hard)*126)
	if hard < 0 {
		word |= 128
	}
	s.found[s.count%len(s.found)].Store(word)
	s.count++
}

// coming gives the strokes that are heard in a moment, or were just now, where
// that is so many frames into the song. In no order.
func (s *strokes) coming(heard int64) (out [MaxStrokes]Stroke, n int) {
	for i := range s.found {
		word := s.found[i].Load()
		at := int64(word >> 8)
		if word == 0 || at < heard-sampleRate/20 || at > heard+strokeSoon {
			continue
		}
		out[n] = Stroke{at, float64(at-heard) / sampleRate, float64(word&127) / 127}
		if word&128 != 0 {
			out[n].Hard *= -1
		}
		n++
	}
	return
}
