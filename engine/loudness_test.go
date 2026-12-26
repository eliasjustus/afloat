package engine

import (
	"math"
	"sync"
	"testing"
)

func tone(hz, amplitude, seconds float64) [][2]float64 {
	p := make([][2]float64, int(seconds*sampleRate))
	for i := range p {
		x := amplitude * math.Sin(2*math.Pi*hz*float64(i)/sampleRate)
		p[i] = [2]float64{x, x}
	}
	return p
}

// The standard's own case: 997 Hz at full scale in one ear is -3.01 LUFS.
func TestLoudnessMeter(t *testing.T) {
	for _, c := range []struct {
		name string
		p    [][2]float64
		want float64
	}{
		{"both ears", tone(997, 1, 5), 0},
		{"quieter", tone(997, .1, 5), -20},
		{"a pause is not counted", append(tone(997, .1, 5), make([][2]float64, 20*sampleRate)...), -20},
		{"nor a much quieter part", append(tone(997, .1, 5), tone(997, .001, 20)...), -20},
	} {
		m := newLoudnessMeter()
		for p := c.p; len(p) > 0; p = p[min(1000, len(p)):] {
			m.add(p[:min(1000, len(p))])
		}
		if got, ok := m.integrated(); !ok || math.Abs(got-c.want) > .15 {
			t.Errorf("%s: %.2f LUFS, want %.2f", c.name, got, c.want)
		}
	}
	m := newLoudnessMeter()
	m.add(make([][2]float64, sampleRate))
	if _, ok := m.integrated(); ok {
		t.Error("silence has a loudness")
	}
}

func TestLevelBeginsAtOnceAndMovesGently(t *testing.T) {
	flat := func(n int) [][2]float64 {
		p := make([][2]float64, n)
		for i := range p {
			p[i] = [2]float64{.5, .5}
		}
		return p
	}
	var l leveller
	l.aim(-6)
	p := flat(100)
	if l.apply(p); math.Abs(20*math.Log10(p[0][0]/.5)+6) > .01 {
		t.Fatalf("began at %v", p[0][0])
	}
	l.aim(0)
	p = flat(3 * sampleRate)
	l.apply(p)
	if one := 20 * math.Log10(p[sampleRate][0]/.5); math.Abs(one+3) > .05 {
		t.Fatalf("after a second %.2f dB", one)
	}
	if p[len(p)-1][0] != .5 {
		t.Fatalf("ended at %v", p[len(p)-1][0])
	}
	if evenGain(-30) != evenRaise || evenGain(evenTarget) != 0 || evenGain(5) != -evenLower {
		t.Fatal("the limits of the gain")
	}
}

// A playing song is measured once, with even loudness on, and then plays at
// its level; off, it is not read a second time and plays as it is.
func TestPlayingSongIsMeasuredAndTurned(t *testing.T) {
	for _, on := range []bool{false, true} {
		var mu sync.Mutex
		found, told := map[string]float64{}, 0
		r := makeRig(t, false, func(_ *rig, c *Commands) {
			c.Loudness = func(page string) (float64, bool) { mu.Lock(); defer mu.Unlock(); v, ok := found[page]; return v, ok }
			c.Measured = func(page string, lufs float64) { mu.Lock(); defer mu.Unlock(); found[page], told = lufs, told+1 }
		})
		r.p.SetEven(on)
		r.load("src.wav", 0, false)
		r.want(t, Started)
		level := func() float64 {
			r.b.mu.Lock()
			defer r.b.mu.Unlock()
			return math.Float64frombits(r.b.cur.level.want.Load())
		}
		if !on {
			r.sound(t, 0, sampleRate)
			if level() != 0 {
				t.Fatalf("off: level %v", level())
			}
			r.p.SetEven(true)
		}
		await(t, "the song's loudness", func() bool { mu.Lock(); defer mu.Unlock(); return told == 1 })
		mu.Lock()
		lufs := found[pagePrefix+"src.wav"]
		mu.Unlock()
		await(t, "its level", func() bool { return level() == evenGain(lufs) })
		r.p.SetEven(false)
		if level() != 0 {
			t.Fatalf("switched off: level %v", level())
		}
	}
}
