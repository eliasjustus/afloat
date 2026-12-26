package engine

import (
	"math"
	"sync/atomic"
	"testing"
)

func TestLimiterTransientAndRelease(t *testing.T) {
	var l limiter
	quiet := [2]float64{0.02, -0.01}
	block := [][2]float64{quiet, {2, -4}, quiet}
	l.apply(block, 0)
	if block[0] != quiet {
		t.Fatal("quiet signal was altered")
	}
	if math.Abs(block[1][1]+0.891) > 1e-9 || block[1][1] != -2*block[1][0] {
		t.Fatalf("first transient clipped or unbalanced: %v", block[1])
	}
	prev := block[2][0]
	if prev <= 0 || prev >= quiet[0]/2 {
		t.Fatalf("abrupt recovery: %v", block[2])
	}
	// The reduction carries over to the next output read, with a slow,
	// monotonic release and neither an overshoot nor a permanent reduction.
	rest := make([][2]float64, 2*sampleRate)
	for i := range rest {
		rest[i] = quiet
	}
	l.apply(rest, 0)
	for i, s := range rest {
		if s[0] < prev || s[0] > quiet[0] || s[1] != -s[0]/2 || s[0]-prev > 0.00001 {
			t.Fatalf("output %d: %v after %v", i, s, prev)
		}
		prev = s[0]
	}
	if prev < quiet[0]*0.999 {
		t.Fatalf("did not release: %g", prev)
	}
}

func TestLimiterSustainedAndPeakCeilings(t *testing.T) {
	for _, db := range []float64{GuardedVolume, MaxVolume} {
		var l limiter
		frames := make([][2]float64, sampleRate)
		for i := range frames {
			frames[i] = [2]float64{1, 0.125}
		}
		l.apply(frames, db)
		peak, rms := 0.891, 0.5
		if db == GuardedVolume {
			peak, rms = 0.447, 0.251
		}
		for i, s := range frames {
			if !(s[0] > 0 && s[0] <= peak+1e-9) || s[1] != s[0]/8 {
				t.Fatalf("at %g dB, sample %d: %v", db, i, s)
			}
			if i > sampleRate/2 && s[0] > rms+0.0001 {
				t.Fatalf("sustained level at %g dB: %v", db, s)
			}
		}
	}
}

// A gapless transition inside one read: quiet samples followed by a
// full-scale tone, with the EQ boosting precisely that frequency.
type limiterSignal [][2]float64

func (s *limiterSignal) Stream(dst [][2]float64) (int, bool) {
	n := copy(dst, *s)
	*s = (*s)[n:]
	return n, len(*s) > 0
}

func TestLimiterGaplessPCM(t *testing.T) {
	var paused atomic.Bool
	var db atomic.Uint64
	var bands [10]atomic.Uint64
	bands[4].Store(math.Float64bits(12))
	db.Store(math.Float64bits(GuardedVolume))
	quiet := make(limiterSignal, 111)
	for i := range quiet {
		quiet[i] = [2]float64{0.005, 0}
	}
	loud := make(limiterSignal, sampleRate/4)
	for i := range loud {
		loud[i] = [2]float64{math.Cos(2 * math.Pi * 1000 * float64(i) / sampleRate), 0}
	}
	g := &gapless{}
	g.Replace(&quiet)
	g.Arm(&loud, 1)
	c := &chain{g: g, eq: newEqualizer(&bands), paused: &paused, volume: &db}
	o := newOutput(nil)
	o.src = c
	out := pulled(o, sampleRate/4/passFrames)
	if _, ok := g.Record(); !ok {
		t.Fatal("no gapless switch")
	}
	var peak float64
	for i, s := range out {
		left, right := math.Abs(float64(s[0])), s[1]
		if left > 0.447 || right != 0 {
			t.Fatalf("PCM at %d: %g, %g", i, left, right)
		}
		peak = max(peak, left)
	}
	if peak < 0.44 {
		t.Fatalf("did not exercise ceiling: %g", peak)
	}
}

func TestLimiterInvalidSamplesAndGain(t *testing.T) {
	var l limiter
	block := [][2]float64{{math.NaN(), 0}, {1, math.Inf(1)}, {0.1, 0}}
	l.apply(block, 0)
	if block[0] != [2]float64{} || block[1] != [2]float64{} || block[2][0] != 0.1 {
		t.Fatalf("invalid samples propagated: %v", block)
	}
	l.apply(block, math.NaN())
	if block[2] != [2]float64{} {
		t.Fatal("invalid gain was audible")
	}
}

func TestLimiterDoesNotAllocate(t *testing.T) {
	var l limiter
	var block [outputChunk][2]float64
	if n := testing.AllocsPerRun(100, func() { block[0] = [2]float64{1, 2}; l.apply(block[:], GuardedVolume) }); n != 0 {
		t.Fatalf("%g allocations per output block", n)
	}
}
