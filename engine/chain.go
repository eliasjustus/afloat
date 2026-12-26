package engine

// The chain the output plays: gapless streamer, equaliser, volume. Adapted
// from cliamp's gapless.go, eq.go and volume.go (MIT, © Bjarne Øverli; see
// NOTICE).

import (
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// chain is what the output reads: the gapless streamer through the
// equaliser, volume and limiter, silent while paused.
type chain struct {
	g      *gapless
	eq     equalizer
	paused *atomic.Bool
	volume *atomic.Uint64 // dB as Float64bits
	limit  limiter
}

func (c *chain) Stream(samples [][2]float64) (int, bool) {
	if c.paused.Load() {
		clear(samples)
		return len(samples), true
	}
	n, ok := c.g.Stream(samples)
	c.eq.apply(samples[:n])
	c.limit.apply(samples[:n], math.Float64frombits(c.volume.Load()))
	return n, ok
}

// gapless sequences tracks with zero-gap transitions. It always fills the
// whole block, with silence when nothing plays.
type gapless struct {
	mu             sync.Mutex
	current, next  streamer
	currentVersion uint64 // counts manual replacements
	nextToken      uint64 // identifies next
	nextTokenSeq   uint64
	nextTag        uint64     // the caller's identity of next (Arm)
	swapped        uint64     // the token of the last next a swap took
	record         Transition // the last swap to a tagged next, made with it
	drained        atomic.Bool
	onSwap         func(token uint64) // called on a swap, without mu
	// end reports whether current ran out cleanly, and where it ended, of
	// what length; only after a clean end does next follow. Called without mu.
	end func() (clean bool, final, length time.Duration)
}

func (g *gapless) Stream(samples [][2]float64) (int, bool) {
	g.mu.Lock()
	cur, version := g.current, g.currentVersion
	g.mu.Unlock()
	if cur == nil {
		clear(samples)
		return len(samples), true
	}
	n, ok := cur.Stream(samples)
	// A short read is the end only once the stream says so.
	for ok && n > 0 && n < len(samples) {
		var m int
		m, ok = cur.Stream(samples[n:])
		n += m
		if m == 0 {
			break
		}
	}
	if !ok || n < len(samples) {
		clean, final, length := true, time.Duration(0), time.Duration(0)
		if g.end != nil {
			clean, final, length = g.end()
		}
		g.mu.Lock()
		if version != g.currentVersion { // a manual replacement won meanwhile
			g.mu.Unlock()
			clear(samples[n:])
			return len(samples), true
		}
		next, token := g.next, g.nextToken
		if !clean {
			next, token = nil, 0
		}
		if next != nil {
			g.swapped = token
			if g.nextTag != 0 {
				g.record = Transition{Preload: g.nextTag, Final: final, Length: length}
			}
		}
		g.next, g.nextToken, g.nextTag = nil, 0, 0
		g.current = next
		g.currentVersion++
		swap := g.onSwap
		g.mu.Unlock()
		if next != nil {
			if n < len(samples) {
				m, _ := next.Stream(samples[n:])
				n += m
			}
			if swap != nil {
				swap(token)
			}
			g.drained.Store(false)
		} else {
			g.drained.Store(true)
		}
	}
	clear(samples[n:])
	return len(samples), true
}

// Arm publishes s as next, tagged tag, in one acquisition of mu, and
// returns its token.
func (g *gapless) Arm(s streamer, tag uint64) uint64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.next, g.nextTag = s, tag
	if s == nil {
		g.nextToken, g.nextTag = 0, 0
		return 0
	}
	g.nextTokenSeq++
	g.nextToken = g.nextTokenSeq
	return g.nextToken
}

// Unarm withdraws the next registered as token, unless a swap has taken it:
// then it returns the swap's record. No sample of it plays after Unarm
// returns unless it reports the swap.
func (g *gapless) Unarm(token uint64) (Transition, bool) {
	if token == 0 {
		return Transition{}, false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.nextToken == token {
		g.next, g.nextToken, g.nextTag = nil, 0, 0
		return Transition{}, false
	}
	return g.record, g.swapped == token
}

// Record is the last swap to a tagged next.
func (g *gapless) Record() (Transition, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.record, g.record.Preload != 0
}

// Replace makes s current at once (nil: silence), dropping next.
func (g *gapless) Replace(s streamer) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.current, g.next = s, nil
	g.currentVersion++
	g.nextToken, g.nextTag = 0, 0
	g.drained.Store(false)
}

// eqFreqs are the 10 bands' centres.
var eqFreqs = [10]float64{70, 180, 320, 600, 1000, 3000, 6000, 12000, 14000, 16000}

// biquad is a peaking filter per the Audio EQ Cookbook; it reads its gain
// once per block.
type biquad struct {
	freq   float64
	gain   *atomic.Uint64 // dB as Float64bits
	x1, x2 [2]float64
	y1, y2 [2]float64

	lastGain           float64
	b0, b1, b2, a1, a2 float64
	inited             bool
}

// equalizer applies the active bands in frequency order in one pass.
type equalizer struct{ bands [10]biquad }

func newEqualizer(gains *[10]atomic.Uint64) equalizer {
	var e equalizer
	for i, f := range eqFreqs {
		e.bands[i] = biquad{freq: f, gain: &gains[i]}
	}
	return e
}

func (b *biquad) coeffs(dB float64) {
	if b.inited && dB == b.lastGain {
		return
	}
	b.lastGain, b.inited = dB, true
	a := math.Pow(10, dB/40)
	w0 := 2 * math.Pi * b.freq / sampleRate
	alpha := math.Sin(w0) / (2 * 1.4)
	cos := math.Cos(w0)
	a0 := 1 + alpha/a
	b.b0, b.b1, b.b2 = (1+alpha*a)/a0, -2*cos/a0, (1-alpha*a)/a0
	b.a1, b.a2 = -2*cos/a0, (1-alpha/a)/a0
}

func (e *equalizer) apply(samples [][2]float64) {
	var active [10]*biquad
	count := 0
	for i := range e.bands {
		b := &e.bands[i]
		dB := math.Float64frombits(b.gain.Load())
		if dB > -0.1 && dB < 0.1 { // bypassed; its memory is kept
			continue
		}
		b.coeffs(dB)
		active[count] = b
		count++
	}
	for i := range samples {
		if count == 0 {
			break
		}
		l, r := samples[i][0], samples[i][1]
		for _, b := range active[:count] {
			yl := b.b0*l + b.b1*b.x1[0] + b.b2*b.x2[0] - b.a1*b.y1[0] - b.a2*b.y2[0]
			yr := b.b0*r + b.b1*b.x1[1] + b.b2*b.x2[1] - b.a1*b.y1[1] - b.a2*b.y2[1]
			b.x2[0], b.x1[0] = b.x1[0], l
			b.x2[1], b.x1[1] = b.x1[1], r
			b.y2[0], b.y1[0] = b.y1[0], yl
			b.y2[1], b.y1[1] = b.y1[1], yr
			l, r = yl, yr
		}
		samples[i][0], samples[i][1] = l, r
	}
}

// reset clears the filters' memory of the audio before: at a replacement or
// a stop, never at a gapless switch.
func (e *equalizer) reset() {
	for i := range e.bands {
		b := &e.bands[i]
		b.x1, b.x2, b.y1, b.y2 = [2]float64{}, [2]float64{}, [2]float64{}, [2]float64{}
	}
}
