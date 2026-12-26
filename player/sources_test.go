package player

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"afloat/engine"
	"afloat/library"
	"afloat/recording"
)

// Where names don't say which place found is the song, the likeliest two are
// heard and compared with the picture of its sound.
func TestFindByTheSound(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	sound := func() (peaks []float32, drawn []float64) {
		for i := range 1800 { // 200 s, nine columns a second
			x := r.Float64()
			drawn = append(drawn, 140*x)
			for len(peaks) < (i+1)*200*recording.Rate/1800 {
				peaks = append(peaks, float32(x))
			}
		}
		return
	}
	right, drawn := sound()
	wrong, _ := sound()
	song := place(sc(1), "Blue Evening")
	song.Waveform = "https://wave.sndcdn.com/x.json"
	other := func(n int, title string, change func(*library.Place)) library.Place {
		p := place(yt(n), title)
		p.Artist = "Uploads"
		if change != nil {
			change(&p)
		}
		return p
	}
	far := func(p *library.Place) { p.Length += time.Minute }
	cut := func(p *library.Place) { p.Preview = true }
	busy := errors.New("ERROR: HTTP Error 429: Too Many Requests")
	for name, c := range map[string]struct {
		found  []library.Place
		is     library.Key // whose sound is the song's
		fail   error
		silent bool // SoundCloud gives no picture
		want   library.Key
		heard  []library.Key
	}{
		"the second":       {found: []library.Place{other(1, "Blue Evening (lyrics)", nil), other(2, "blue evening", nil)}, is: yt(2), want: yt(2), heard: []library.Key{yt(1), yt(2)}},
		"another version":  {found: []library.Place{other(1, "Blue Evening (Instrumental)", nil), other(2, "Blue Evening live", nil)}, is: yt(1)},
		"most alike first": {found: []library.Place{other(1, "Evening", nil), other(2, "evening blue x", nil)}, is: yt(2), want: yt(2), heard: []library.Key{yt(2)}},
		"none":             {found: []library.Place{other(1, "Blue Evening", nil), other(2, "Blue Evening", nil), other(3, "Blue Evening", nil)}, is: yt(3), heard: []library.Key{yt(1), yt(2)}},
		"nothing likely":   {found: []library.Place{other(1, "Red Morning", nil), other(2, "Blue Evening", far), other(3, "Blue Evening", cut)}, is: yt(1)},
		"by its name":      {found: []library.Place{other(1, "Blue Evening", nil), place(yt(2), "Blue Evening")}, is: yt(1)},
		"asked for quiet":  {found: []library.Place{other(1, "Blue Evening", nil), other(2, "Blue Evening", nil)}, is: yt(2), fail: busy, heard: []library.Key{yt(1)}},
		"no picture":       {found: []library.Place{other(1, "Blue Evening", nil)}, is: yt(1), silent: true},
	} {
		w := &web{yt: c.found, drawn: drawn}
		if c.silent {
			w.drawn = nil
		}
		var heard []library.Key
		s := Sources{All: sides(w), Peaks: func(ctx context.Context, src engine.Source, rate int) ([]float32, error) {
			if _, ends := ctx.Deadline(); ends {
				t.Error("the wait for its turn counts")
			}
			for _, p := range c.found {
				if p.Address == src.Location {
					heard = append(heard, p.Key)
					if c.fail != nil {
						return nil, c.fail
					}
					if p.Key == c.is {
						return right, nil
					}
				}
			}
			return wrong, nil
		}}
		got, same, err := s.Find(t.Context(), song)
		if c.silent {
			heard = nil // it may be read for nothing
		}
		if len(got) != len(c.found) || same != c.want || !errors.Is(err, c.fail) || !slices.Equal(heard, c.heard) {
			t.Errorf("%s: %d found, same %q, heard %v, %v", name, len(got), same, heard, err)
		}
	}
	w := &web{sc: []library.Place{song}}
	if _, same, err := (Sources{All: sides(w)}).Find(t.Context(), place(yt(1), "Blue Evening")); same != "" || err != nil {
		t.Errorf("the other way round: %q, %v", same, err)
	}
}
