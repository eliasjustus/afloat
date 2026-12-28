package engine

import (
	"math"
	"sync"
	"testing"
	"time"
)

// song is an invented one, a second for each letter: a bass at full weight
// (B), at under half of it (b), or none. Strokes come twice a second, with a
// tone above them all along.
func song(parts string) [][2]float64 {
	p := make([][2]float64, len(parts)*sampleRate)
	for i := range p {
		at := float64(i) / sampleRate
		x := .1 * math.Sin(2*math.Pi*440*at)
		if much := map[byte]float64{'B': .6, 'b': .25}[parts[int(at)]]; much > 0 {
			x += much * math.Exp(-5*math.Mod(at, .5)) * math.Sin(2*math.Pi*55*at)
		}
		p[i] = [2]float64{x, x}
	}
	return p
}

func TestDrops(t *testing.T) {
	const full, none, half = "BBBBBBBBBBBBBBBBBBBB", "..........", "bbbbbbbbbb"
	for _, c := range []struct {
		name, parts string
		want        []float64
	}{
		{"back after a stretch without", full + none + full, []float64{30}},
		{"first back at half its weight", full + none + half + full, []float64{40}},
		{"from the start at half", half + half + full, []float64{20}},
		{"twice", full + none + full + none + full, []float64{30, 60}},
		{"a short break", full + ".." + full, nil},
		{"never away", full + full, nil},
		{"never there", none + none + none, nil},
		{"short", "BBB...BBB", nil},
		{"nothing", "", nil},
	} {
		var m dropMeter
		for p := song(c.parts); len(p) > 0; p = p[min(1001, len(p)):] {
			m.add(p[:min(1001, len(p))])
		}
		got := m.drops()
		well := len(got) == len(c.want)
		for i := 0; well && i < len(got); i++ {
			well = math.Abs(got[i].At.Seconds()-c.want[i]) < .1 && got[i].Hard >= .4 && got[i].Hard <= 1
		}
		if !well {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	// One stroke, a gap of half a second, and then the bass stays, six strokes a second.
	lone := make([][2]float64, 55*sampleRate)
	for i := range lone {
		at := float64(i) / sampleRate
		x := .1 * math.Sin(2*math.Pi*440*at)
		if at < 20 || at >= 30 && at < 30.15 || at >= 30.6 {
			x += .6 * math.Exp(-8*math.Mod(at, .15)) * math.Sin(2*math.Pi*55*at)
		}
		lone[i] = [2]float64{x, x}
	}
	var first dropMeter
	first.add(lone)
	if got := first.drops(); len(got) != 1 || math.Abs(got[0].At.Seconds()-30.6) > .1 {
		t.Errorf("a stroke alone before it: %v, want 30.6", got)
	}
	// The same with other strokes: one alone, more than twice as far before the drop as they are apart.
	for _, each := range []float64{.3, .4, .5} {
		for _, gap := range []float64{2.5 * each, 3 * each} {
			song := make([][2]float64, 50*sampleRate)
			for i := range song {
				at := float64(i) / sampleRate
				x, since := .1*math.Sin(2*math.Pi*440*at), -1.0
				if at < 20 || at >= 32 {
					since = math.Mod(at+100*each-32, each)
				} else if at >= 32-gap && at < 32-gap+each {
					since = at - 32 + gap
				}
				if since >= 0 {
					x += .6 * math.Exp(-5*since) * math.Sin(2*math.Pi*55*at)
				}
				song[i] = [2]float64{x, x}
			}
			var m dropMeter
			m.add(song)
			if got := m.drops(); len(got) != 1 || math.Abs(got[0].At.Seconds()-32) > .1 {
				t.Errorf("strokes every %v s, one alone %.2f s before the drop at 32: %v", each, gap, got)
			}
		}
	}
	var m dropMeter
	m.add(make([][2]float64, 30*sampleRate))
	if got := m.drops(); got != nil {
		t.Errorf("silence: %v", got)
	}
}

func TestDropIsNearOnlyAroundIt(t *testing.T) {
	drops := []Drop{{30 * time.Second, .8}, {41 * time.Second, 1}}
	for at, want := range map[float64][2]float64{0: {}, 21.9: {}, 23: {7, .8}, 30: {0, .8}, 33: {-3, .8}, 34.5: {6.5, 1}, 44: {-3, 1}, 46: {}} {
		if to, hard := near(drops, at); to != want[0] || hard != want[1] {
			t.Errorf("at %v: %v %v, want %v", at, to, hard, want)
		}
	}
}

// A song's drops are looked for once, also where songs aren't turned to one
// loudness, and the picture is told of the one that is near.
func TestDropsOfAPlayingSong(t *testing.T) {
	var mu sync.Mutex
	kept, told := map[string][]Drop{}, 0
	r := makeRig(t, false, func(r *rig, c *Commands) {
		r.speed = 1 // the picture hears what is played, no faster
		c.Drops = func(page string, _ time.Duration) ([]Drop, bool) {
			mu.Lock()
			defer mu.Unlock()
			v, ok := kept[page]
			return v, ok
		}
		c.Dropped = func(page string, _ time.Duration, _ []Drop) {
			mu.Lock()
			defer mu.Unlock()
			kept[page], told = []Drop{{5 * time.Second, .9}}, told+1
		}
	})
	for range 2 {
		r.load("src.wav", 0, false)
		r.want(t, Started)
		var l PrintLevels
		await(t, "its drop", func() bool {
			r.b.mu.Lock()
			page := r.b.cur.page
			r.b.mu.Unlock()
			l = r.b.printLevels(r.b.playGen.Load(), page, 0)
			return l.Hard > 0
		})
		at := float64(l.Frames[0]>>32) / 30
		if l.Hard != .9 || math.Abs(l.ToDrop-(5-at)) > 1e-9 {
			t.Fatalf("at %v it comes in %v, %v", at, l.ToDrop, l.Hard)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if told != 1 {
		t.Errorf("looked for %d times", told)
	}
}

// An excerpt and its song have one page, and the library may list the length of
// the one while the source gives the other: what is given counts.
func TestDropsBelongToTheSoundThatIsGiven(t *testing.T) {
	for _, c := range []struct {
		file          string
		listed, given time.Duration
	}{
		{"short.wav", 24 * time.Second, 3 * time.Second},
		{"src.wav", 3 * time.Second, 24 * time.Second},
	} {
		asked := make(chan time.Duration, 99)
		r := makeRig(t, false, func(r *rig, k *Commands) {
			k.Drops = func(_ string, long time.Duration) ([]Drop, bool) { asked <- long; return nil, true }
			k.Dropped = func(string, time.Duration, []Drop) {}
		})
		r.length = c.given
		r.p.Load(r.source(c.file, c.listed), 0, false)
		r.want(t, Started)
		if long := <-asked; long != c.given {
			t.Errorf("listed as %v, given %v: looked for in %v", c.listed, c.given, long)
		}
	}
}
