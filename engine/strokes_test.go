package engine

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// strokesIn has the meter hear a song as a track lets it, ahead of what is
// played, and says when something was struck, as the window is told: each once
// and well before it is heard.
func strokesIn(t *testing.T, song [][2]float64) (bass, others []float64) {
	t.Helper()
	var m printMeter
	m.want.Store(int64(len(song)) + 1)
	last := int64(0)
	for at := 0; at < len(song)+aheadFrames; at += outputChunk {
		if at < len(song) {
			m.add(song[at:min(len(song), at+outputChunk)], int64(at))
		}
		soon, n := m.strokes.coming(int64(at + outputChunk - aheadFrames))
		slices.SortFunc(soon[:n], func(a, b Stroke) int { return int(a.At - b.At) })
		for _, s := range soon[:n] {
			if s.At <= last {
				continue
			}
			if last = s.At; s.In < .1 && s.At > sampleRate/2 {
				t.Errorf("the one at %d is told only %.0f ms before", s.At, s.In*1000)
			}
			if when := float64(s.At) / sampleRate; s.Hard > 0 {
				bass = append(bass, when)
			} else {
				others = append(others, when)
			}
		}
	}
	return
}

// off says how many of the times lie on a beat, and how far off half of these are.
func off(times []float64, every, from float64) (on int, far float64) {
	var all []float64
	for _, at := range times {
		if d := math.Abs(math.Mod(at-from+every/2, every) - every/2); d < .03 {
			all = append(all, d)
		}
	}
	if len(all) == 0 {
		return 0, 1
	}
	slices.Sort(all)
	return len(all), all[len(all)/2]
}

// TestStrokes: loud and hard songs, cut off at the limit of loudness, with a
// stroke of the bass at every beat over a bass that never ends, and a clap
// between them, slow and quick.
func TestStrokes(t *testing.T) {
	const secs = 24
	for _, every := range []float64{.6, .5, .4, .32} {
		song, noise := make([][2]float64, secs*sampleRate), rand.New(rand.NewPCG(1, 2))
		for i := range song {
			at := float64(i) / sampleRate
			k, c := math.Mod(at, every), math.Mod(at+every/2, every)
			v := .5*math.Sin(2*math.Pi*50*at) + 2*math.Exp(-k*14)*math.Sin(2*math.Pi*60*k) + .9*math.Exp(-c*25)*(noise.Float64()*2-1)
			song[i] = [2]float64{max(-1, min(1, v)), max(-1, min(1, v))}
		}
		bass, others := strokesIn(t, song)
		beats := int(secs / every)
		hits, far := off(bass, every, 0)
		claps, wide := off(others, every, every/2)
		t.Logf("every %v s: of %d beats %d of %d, %.0f ms off, and %d of %d claps, %.0f ms off", every, beats, hits, len(bass), far*1000, claps, len(others), wide*1000)
		if hits < beats*9/10 || len(bass) > hits+2 || claps < beats*85/100 || len(others) > claps+1 || far > .015 || wide > .015 {
			t.Errorf("every %v s: of %d beats %d of %d, %.0f ms off, and %d of %d claps, %.0f ms off", every, beats, hits, len(bass), far*1000, claps, len(others), wide*1000)
		}
	}

	// Drums whose deep comes well after a click of theirs, or after a hat that leads into them: each is one beat.
	for _, later := range []float64{0, .03, .05, .07, .09, .107, .12} {
		song, noise := make([][2]float64, secs*sampleRate), rand.New(rand.NewPCG(1, 2))
		for i := range song {
			k := math.Mod(float64(i)/sampleRate, .5)
			v := .5 * math.Exp(-k*40) * (noise.Float64()*2 - 1)
			if k > later {
				v += .7 * math.Exp((later-k)*12) * math.Sin(2*math.Pi*55*(k-later))
			}
			song[i] = [2]float64{v, v}
		}
		bass, others := strokesIn(t, song)
		hits, far := off(bass, .5, 0) // the click is heard as the drum's own where the deep follows at once
		if later > .03 {
			deep, wide := off(bass, .5, later)
			if later > .05 {
				hits = 0 // it isn't there
			}
			hits, far = hits+deep, wide
		}
		if hits < 46 || len(bass) > 48 || len(others) > 1 || far > .015 {
			t.Errorf("the deep %v s after the click: of 48 beats %d of %d, %.0f ms off, and %d of what lies above", later, hits, len(bass), far*1000, len(others))
		}
	}

	even := make([][2]float64, 8*sampleRate)
	for i := range even {
		v := .4 * math.Sin(2*math.Pi*70*float64(i)/sampleRate)
		even[i] = [2]float64{v, v}
	}
	if bass, others := strokesIn(t, even); len(bass)+len(others) != 0 {
		t.Errorf("strokes in one even tone: %v, %v", bass, others)
	}
}
