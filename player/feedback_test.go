package player

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"afloat/engine"
	"afloat/feedback"
	"afloat/library"
)

type way func(*http.Request) (*http.Response, error)

func (f way) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// writes gives the desk a box; answer is the inbox's.
func (d *desk) writes(answer func(context.Context, string) int) {
	s := feedback.NewSender("http://127.0.0.1:9/messages").Through(way(func(r *http.Request) (*http.Response, error) {
		var m struct{ Text string }
		json.NewDecoder(r.Body).Decode(&m)
		code := answer(r.Context(), m.Text)
		if code == 0 {
			return nil, errors.New("no network")
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	}))
	b, err := feedback.Open(filepath.Join(d.t.TempDir(), "feedback.json"), s, d.loop.Post, slog.New(slog.DiscardHandler))
	if err != nil {
		d.t.Fatal(err)
	}
	d.on(func() (string, error) { d.Feedback, d.Heard = b, b.Listen; return "", nil })
}

func none(context.Context, []library.Place) (string, error) { return "", nil }

// A message goes on without the window it was written in, and the next window
// knows how it went.
func TestAMessageDoesNotNeedItsWindow(t *testing.T) {
	at(t, func(d *desk) {
		var came []string
		open := make(chan struct{})
		d.writes(func(_ context.Context, text string) int { <-open; came = append(came, text); return 200 })
		v := d.window(none, nil)
		if v.back.Version == "" || v.back.System != map[string]string{"linux": "Linux", "windows": "Windows"}[runtime.GOOS] || v.back.Arrived {
			t.Errorf("at first: %+v", v.back)
		}
		v.ask(ask{Do: "send", Text: "a wish"})
		if v.back.Try.Text != "a wish" || v.back.Try.Over || v.back.Went.Text != "" || v.back.Arrived {
			t.Errorf("on its way: %+v", v.back)
		}
		v.conn.Close()
		synctest.Wait()
		w := d.window(none, nil)
		if w.back.Try != v.back.Try {
			t.Errorf("another window: %+v", w.back)
		}
		w.ask(ask{Do: "send", Text: "a wish"})
		close(open)
		time.Sleep(time.Second)
		synctest.Wait()
		if !w.back.Try.Over || w.back.Try.Why != "" || !w.back.Arrived || w.back.Went.Text != "a wish" || !slices.Equal(came, []string{"a wish"}) {
			t.Errorf("after it: %+v, came %q", w.back, came)
		}
	})
	at(t, func(d *desk) {
		d.writes(func(context.Context, string) int { return 0 })
		v := d.window(none, nil)
		v.ask(ask{Do: "send", Text: "a wish"})
		if !v.back.Try.Over || v.back.Arrived || v.back.Try.Why != feedback.ErrNotSent.Error() || v.back.Went.Text != "" {
			t.Errorf("no network: %+v", v.back)
		}
	})
}

// An hour is one of music: heard with or without a window, not of pauses. Two
// windows get one bottle.
func TestAnHourOfMusicBringsOneBottle(t *testing.T) {
	at(t, func(d *desk) {
		d.writes(func(context.Context, string) int { return 200 })
		places, k := some(1)
		places[0].Length = 5 * time.Hour
		d.has(places)
		d.on(func() (string, error) { d.PlayNow(k[0]); return "", nil })
		play := func(long time.Duration) {
			for range int(long / time.Second) {
				d.loop.Do(func() { d.s.pos += time.Second })
				time.Sleep(time.Second)
			}
			synctest.Wait()
		}
		play(30 * time.Minute)
		time.Sleep(3 * time.Hour) // it stands still
		v := d.window(none, nil)
		play(29 * time.Minute)
		if v.back.Due != "" {
			t.Errorf("too early: %+v", v.back)
		}
		play(2 * time.Minute)
		w := d.window(none, nil)
		if v.back.Due != feedback.First || w.back.Due != "" {
			t.Errorf("after an hour: %q and %q", v.back.Due, w.back.Due)
		}
		v.conn.Close()
		play(2 * time.Second)
		if w.back.Due != feedback.First {
			t.Errorf("the other window is alone: %q", w.back.Due)
		}
		w.ask(ask{Do: "clicked", Text: feedback.First})
		play(2 * time.Hour)
		if w.back.Due != "" || !w.back.Clicked {
			t.Errorf("clicked: %+v", w.back)
		}
	})
}

// A bottle is offered for a song that plays nowhere without a reason that will
// be over, and a name only where it may leave.
func TestWhichFailuresAreWorthAWord(t *testing.T) {
	for name, c := range map[string]struct {
		err    error
		hide   bool
		n      int
		called string
	}{
		"nobody knows why": {errors.New("it broke"), false, 1, "“Song 1”"},
		"only encrypted":   {isLocked, false, 1, "“Song 1”"},
		"a private one":    {errors.New("it broke"), true, 1, ""},
		"gone":             {gone, false, 1, ""},
		"no program":       {noProgram, false, 0, ""},
		"no network":       {offline, false, 0, ""},
		"asked to wait":    {tooMany, false, 0, ""},
		"no sound output":  {outputErr, false, 0, ""},
	} {
		at(t, func(d *desk) {
			d.writes(func(context.Context, string) int { return 200 })
			p := place(sc(1), "Song 1")
			p.Public, p.Artist = !c.hide, ""
			d.has([]library.Place{p, place(sc(2), "Song 2")})
			d.s.loaded = func(gen uint64) {
				of := d.at
				time.AfterFunc(50*time.Millisecond, func() {
					d.loop.Post(func() {
						if of == sc(1) {
							d.Event(engine.Event{Kind: engine.Failed, Gen: gen, Err: c.err})
						} else {
							d.Event(engine.Event{Kind: engine.Started, Gen: gen})
						}
					})
				})
			}
			v := d.window(none, nil)
			d.on(func() (string, error) { d.PlayAll([]library.Key{sc(1), sc(2)}, 0, library.Origin{}); return "", nil })
			time.Sleep(5 * time.Second)
			synctest.Wait()
			if v.back.Failed != c.n || v.back.Name != c.called {
				t.Errorf("%s: %d failed, called %q, note %q", name, v.back.Failed, v.back.Name, v.now.Note)
			}
		})
	}
}

// The name of a song that came from a playlist file may only be looked for:
// it isn't offered.
func TestAnImportedNameIsNotOffered(t *testing.T) {
	at(t, func(d *desk) {
		d.writes(func(context.Context, string) int { return 200 })
		p := library.NameOnly("Song 1", "Ana", time.Minute, true)
		d.has([]library.Place{p})
		v := d.window(none, nil)
		d.on(func() (string, error) { d.unplayable = unplayable{1, p.Key, false}; return "", nil })
		synctest.Wait()
		if _, ok := d.Library.Name(p.Key); !ok || v.back.Failed != 1 || v.back.Name != "" {
			t.Errorf("known %v, told %+v", ok, v.back)
		}
	})
}
