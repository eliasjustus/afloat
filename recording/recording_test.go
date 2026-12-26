package recording

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

// song makes the peaks of an invented one: beats of a tempo of its own, each
// as loud as it falls, over parts of different loudness.
func song(seed uint64, seconds int) []float32 {
	r := rand.New(rand.NewPCG(seed, 1))
	beat := 30 + r.IntN(30)
	p := make([]float32, seconds*Rate)
	loud, part := 0.0, 0.0
	for i := range p {
		if i%(beat*16) == 0 {
			part = .3 + .6*r.Float64()
		}
		if i%(beat/2) == 0 {
			loud = part * (.4 + .6*r.Float64())
		}
		p[i] = float32(loud * math.Exp(-float64(i%(beat/2))/20))
	}
	return p
}

// draw makes a source's waveform of it: 1800 columns up to 140 high.
func draw(p []float32) []float64 {
	out := make([]float64, 1800)
	for i := range out {
		for _, x := range p[i*len(p)/1800 : (i+1)*len(p)/1800] {
			out[i] = max(out[i], math.Round(float64(x)*140))
		}
	}
	return out
}

func TestSame(t *testing.T) {
	const s = 180
	a := song(1, s)
	drawn := draw(a)
	r := rand.New(rand.NewPCG(9, 9))
	rough := make([]float32, len(a)) // squeezed by another encoder and limiter
	for i, x := range a {
		rough[i] = float32(math.Tanh(2*float64(x)) * (.85 + .3*r.Float64()))
	}
	silence := make([]float32, 6*Rate)
	for name, c := range map[string]struct {
		p    []float32
		want bool
	}{
		"itself": {a, true}, "another master": {rough, true}, "begins later": {append(silence, a...), true},
		"begins earlier": {a[4*Rate:], true}, "ends earlier": {a[:(s-15)*Rate], true},
		"another song": {song(2, s), false}, "half of it": {a[:s*Rate/2], false}, "silence": {make([]float32, s*Rate), false}, "nothing": {nil, false},
	} {
		if got := Same(drawn, s*time.Second, c.p); got != c.want {
			best, beside, _ := agreement(drawn, s*time.Second, c.p)
			t.Errorf("%s: %v, %.2f and %.2f beside", name, got, best, beside)
		}
	}
	// Another end, middle or beginning, as loud as its own.
	for part, from := range []int{0, 60, 100, s - 36} {
		p := append([]float32(nil), a...)
		copy(p[from*Rate:min(len(p), (from+40)*Rate)], song(uint64(50+part), 40))
		if Same(drawn, s*time.Second, p) {
			t.Errorf("40 s of another song from %d s", from)
		}
	}
	// Also a shorter one that lies across, a silent one, and one of its own.
	joined := 0
	for seed := uint64(1); seed <= 12; seed++ {
		one := song(seed, s)
		for _, from := range []int{0, 37, 74, s - 30} {
			for _, other := range [][]float32{song(seed+70, 30), make([]float32, 30*Rate), one[((from+80)%(s-30))*Rate:][:30*Rate]} {
				p := append([]float32(nil), one...)
				copy(p[from*Rate:], other)
				if throughout(draw(one), s*time.Second, p, 0) { // where they lie on each other best
					joined++
				}
			}
		}
	}
	if joined > 0 {
		t.Errorf("%d of 144 songs with another 30 s are the same", joined)
	}
	hush := append([]float32(nil), a...) // a quiet part, where another encoder leaves other noise
	r2 := rand.New(rand.NewPCG(4, 4))
	for i := 70 * Rate; i < 110*Rate; i++ {
		a[i], hush[i] = .02*r2.Float32(), .02*r2.Float32()
	}
	if !Same(draw(a), s*time.Second, hush) {
		t.Error("a quiet part has nothing to compare")
	}
	copy(a, song(1, s))
	faster := make([]float32, len(a)*10/11)
	for i := range faster {
		faster[i] = a[i*11/10]
	}
	if Same(drawn, s*time.Second, faster) {
		t.Error("a faster version is another one")
	}
	if Same(nil, s*time.Second, a) || Same(make([]float64, 1800), s*time.Second, a) || Same(drawn, 0, a) {
		t.Error("the same as nothing")
	}
	for i := uint64(10); i < 40; i++ { // some have its tempo
		if p := song(i, s); Same(drawn, s*time.Second, p) {
			best, beside, _ := agreement(drawn, s*time.Second, p)
			t.Errorf("song %d: %.2f and %.2f beside", i, best, beside)
		}
	}
}

func TestComparable(t *testing.T) {
	for _, c := range []struct {
		a, b time.Duration
		want bool
	}{
		{3 * time.Minute, 3 * time.Minute, true}, {3 * time.Minute, 3*time.Minute + 19*time.Second, true}, {3 * time.Minute, 4 * time.Minute, false},
		{3 * time.Minute, 0, false}, {time.Hour, time.Hour, false}, {5 * time.Second, 5 * time.Second, false},
	} {
		if Comparable(c.a, c.b) != c.want {
			t.Errorf("%v, %v", c.a, c.b)
		}
	}
}
