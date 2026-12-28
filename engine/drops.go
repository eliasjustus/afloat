package engine

import (
	"math"
	"slices"
	"time"
)

// A drop is where the deep bass is back at its full weight after a stretch
// without it. How heavy a song gets is known only once all of it was read, so
// drops are found on the pass that measures its loudness, not while it plays:
// before the real one the bass often comes back at half its weight.

// Drop is one of a song's drops.
type Drop struct {
	At   time.Duration
	Hard float64 // how much it is one, of 0 to 1
}

const (
	dropRate = 30   // looks a second
	dropSpan = 1024 // samples to a look, at a quarter of the sample rate: 93 ms
	deepFrom = 3    // of the look's tones: 32 Hz
	deepTo   = 10   // before 108 Hz
	// dropGone is how many seconds the bass was missing at least, as gone counts
	// them: up to one less than from its last stroke to the next. dropApart is
	// how far one drop is from the next.
	dropGone  = 3.5
	dropApart = 10.0
	// A stroke stands alone when until the next, at most dropLone looks later,
	// there is less than dropAlone of the bass that follows.
	dropLone  = 48
	dropAlone = .7
)

// dropTones are the look's lowest tones, faded in and out with the look.
var dropTones = func() (t [deepTo][dropSpan][2]float64) {
	for i := range dropSpan {
		fade := .5 - .5*math.Cos(2*math.Pi*float64(i)/(dropSpan-1))
		for k := range t {
			s, c := math.Sincos(2 * math.Pi * float64(k*i%dropSpan) / dropSpan)
			t[k][i] = [2]float64{fade * c, fade * s}
		}
	}
	return
}()

// dropMeter reads a song. Its looks are kept as how much power is in the deep
// bass and in all of it.
type dropMeter struct {
	ring        [dropSpan]float64
	n           int // samples taken, half a look of silence before the first
	quarter     float64
	in          int
	deep, every []float64
}

func (m *dropMeter) add(p [][2]float64) {
	for _, s := range p {
		m.quarter += s[0] + s[1]
		if m.in++; m.in == 4 {
			m.take(m.quarter / 8)
			m.quarter, m.in = 0, 0
		}
	}
}

func (m *dropMeter) take(x float64) {
	m.ring[m.n%dropSpan] = x
	m.n++
	// Look i has its middle at i thirtieths of a second.
	if m.n == dropSpan/2+len(m.deep)*(sampleRate/4)/dropRate {
		m.look()
	}
}

func (m *dropMeter) look() {
	var re, im [deepTo]float64
	all := 0.0
	for i := range dropSpan {
		x := m.ring[(m.n+i)%dropSpan]
		w := x * dropTones[0][i][0]
		all += w * w
		for k := range re {
			re[k] += x * dropTones[k][i][0]
			im[k] += x * dropTones[k][i][1]
		}
	}
	every := (dropSpan*all + re[0]*re[0]) / 2
	deep := 0.0
	for k := range re {
		power := re[k]*re[k] + im[k]*im[k]
		if k < deepFrom {
			every -= power
		} else {
			deep += power
		}
	}
	m.deep, m.every = append(m.deep, deep), append(m.every, max(0, every))
}

// means gives how strong v is between two looks, whichever of them exist.
func means(v []float64) func(a, b int) float64 {
	sum := make([]float64, len(v)+1)
	for i, x := range v {
		sum[i+1] = sum[i] + x
	}
	return func(a, b int) float64 {
		a, b = min(max(a, 0), len(v)), min(max(b, 0), len(v))
		return math.Sqrt(max(0, sum[b]-sum[a]) / float64(max(1, b-a)))
	}
}

// often is what v stays below for part of the time.
func often(v []float64, part float64) float64 {
	s := slices.Sorted(slices.Values(v))
	at := part * float64(len(s)-1)
	i := int(at)
	return s[i] + (s[min(i+1, len(s)-1)]-s[i])*(at-float64(i))
}

func (m *dropMeter) drops() []Drop {
	const s = dropRate * 3 / 2
	n := len(m.deep)
	if n < 300 {
		return nil
	}
	deep, every := means(m.deep), means(m.every)
	flow, loud := make([]float64, n), make([]float64, n) // from here on
	for i := range n {
		flow[i], loud[i] = deep(i, i+s), every(i, i+s)
	}
	full, most := often(flow, .88), often(loud, .88)
	if full <= .3*most || full == 0 {
		return nil // it has no deep bass to speak of
	}
	// How much stronger the bass is from here on, 0 where it isn't back at its full weight.
	gain := make([]float64, n)
	for i := range n {
		after := min(flow[i], deep(i+s, i+2*s), deep(i+2*s, i+3*s))
		before := max(deep(i-2*s, i-s), deep(i-s, i-3))
		if after > .62*full && before < .6*full && flow[i] > .75*full && every(i, i+3*s) > .6*most && after > 1.5*before {
			gain[i] = after / max(before, .05*full)
		}
	}
	var found []Drop
	last := -99.0
	for i := 150; i < n-60; i++ {
		if gain[i] == 0 {
			continue
		}
		j := i
		for k := i; k < min(i+s, n); k++ {
			if gain[k] > gain[j] {
				j = k
			}
		}
		at := m.stroke(j, deep)
		gone := gone(flow, .6*full, at)
		miss := 1 - min(1, deep(at-150, at-3)/full)
		hard := min(1, max(.3, miss*1.15*min(1, .45+gone/8)))
		if t := float64(at) / dropRate; t-last > dropApart && gone >= dropGone && hard >= .4 {
			found = append(found, Drop{time.Duration(t * float64(time.Second)), max(.75, hard)})
			last = t
		}
		i = j + 89
	}
	return found
}

// stroke is the first full stroke of the bass around look j. One that stands
// alone, with a gap after it, only leads up to the drop: that is the stroke
// from which on the bass stays.
func (m *dropMeter) stroke(j int, deep func(a, b int) float64) int {
	a, b := max(3, j-18), min(len(m.deep)-3, j+48)
	up, most := make([]float64, 0, 66), 0.0
	for k := a; k < b; k++ {
		x := math.Sqrt(slices.Max(m.deep[k:k+3])) - math.Sqrt((m.deep[k-3]+m.deep[k-2]+m.deep[k-1])/3)
		up, most = append(up, x), max(most, x)
	}
	next := func(from int) int { // the next full stroke at its loudest, or -1
		i := slices.IndexFunc(up[min(max(from-a, 0), len(up)):], func(x float64) bool { return x > .55*most })
		if i < 0 {
			return -1
		}
		at := max(from, a) + i
		for at+1 < b && m.deep[at+1] > 1.5*m.deep[at] {
			at++
		}
		return at
	}
	at := max(a, next(a))
	for k := next(at + dropRate/4); k >= 0 && k-at <= dropLone; k = next(k + dropRate/4) {
		if deep(at, k-3) < dropAlone*deep(k, k+3*dropRate) {
			at = k
		}
	}
	return at
}

// gone is for how many seconds the bass was below low before look at.
func gone(flow []float64, low float64, at int) float64 {
	k := at - 10
	for k > 0 && flow[max(0, k-45)] < low {
		k--
	}
	return float64(at-k) / dropRate
}
