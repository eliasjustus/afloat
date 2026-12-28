package player

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"afloat/engine"
	"afloat/library"
	"afloat/source"
	"afloat/youtube"
)

// third is a source from outside that notes all it is told.
type third struct {
	told []string
	has  []library.Place
	err  error
}

func (o *third) source() source.Source {
	note := func(what string) ([]library.Place, error) { o.told = append(o.told, what); return o.has, o.err }
	return source.Source{ID: "standin", Name: "Stand-in",
		Takes:  func(text string) bool { return strings.HasPrefix(text, "https://standin.example/") },
		Search: func(_ context.Context, words string) ([]library.Place, error) { return note("search " + words) },
		Open: func(_ context.Context, address string) (library.List, []library.Place, error) {
			got, err := note("open " + address)
			return library.List{}, got, err
		},
		After: func(_ context.Context, p library.Place) ([]library.Place, error) {
			return note("after " + string(p.Key))
		},
		Ask: func(_ context.Context, p library.Place) ([]library.Place, error) { return note("ask " + string(p.Key)) }}
}

func there(title string) library.Place {
	p := place("standin:1", title)
	p.Address = "https://standin.example/1"
	return p
}

// A source from outside is asked for a song only where today's have none, and
// is told no more than its names.
func TestFindWithAnotherSource(t *testing.T) {
	song := place(sc(1), "Blue Evening")
	for name, c := range map[string]struct {
		yt    []library.Place
		down  bool
		err   error
		asked bool
		is    bool // there
	}{
		"found":                     {yt: []library.Place{place(yt(1), "Blue Evening")}},
		"not found":                 {yt: []library.Place{place(yt(1), "Red")}, asked: true, is: true},
		"not reached":               {down: true, asked: true, is: true},
		"nowhere":                   {asked: true},
		"it wants to be left alone": {asked: true, err: source.Fail(source.Limited, "standin: wait")},
	} {
		w, o := &web{yt: c.yt, down: c.down}, &third{err: c.err}
		if c.is {
			o.has = []library.Place{there("Blue Evening")}
		}
		got, _, err := Sources{All: append(sides(w), o.source())}.Find(t.Context(), song)
		if asked := len(o.told) > 0; asked != c.asked {
			t.Errorf("%s: told %q", name, o.told)
		}
		if c.asked && o.told[0] != "search "+w.asked[0][len("yt "):] {
			t.Errorf("%s: told %q, YouTube %q", name, o.told, w.asked)
		}
		if classify(err) == limited || errors.Is(err, youtube.ErrNetwork) != c.down {
			t.Errorf("%s: %v", name, err)
		}
		if there := slices.ContainsFunc(got, func(p library.Place) bool { return p.Key == "standin:1" }); there != c.is {
			t.Errorf("%s: %v", name, got)
		}
	}
	// Its own songs are looked for at SoundCloud, as any other's.
	w, o := &web{}, &third{}
	if _, _, err := (Sources{All: append(sides(w), o.source())}).Find(t.Context(), there("Blue Evening")); err != nil || len(o.told) != 0 || len(w.asked) != 1 || !strings.HasPrefix(w.asked[0], "sc ") {
		t.Error(err, o.told, w.asked)
	}
}

// An address goes to its own source and to nobody else, and nobody is asked
// whose it is; what is asked of a song goes to its own source.
func TestAddressesGoHome(t *testing.T) {
	for _, address := range []string{"https://soundcloud.com/a/b/s-Secret1", "https://soundcloud.com/a/b?secret_token=s-Secret1", "https://on.soundcloud.com/abc",
		"https://www.youtube.com/watch?v=abcdefghij1", "https://example.com/a/s-Secret1", "http://standin.example.evil/1"} {
		w, o := &web{sc: []library.Place{place(sc(1), "x")}}, &third{}
		from := Sources{All: append(sides(w), o.source())}
		from.Open(t.Context(), address)
		if len(o.told) != 0 || strings.Contains(address, "example") && len(w.asked) != 0 {
			t.Errorf("%s: told %q and %q", address, o.told, w.asked)
		}
	}
	w, o := &web{}, &third{}
	from := Sources{All: append(sides(w), o.source())}
	from.Open(t.Context(), "https://standin.example/1")
	from.After(t.Context(), there("x"))
	from.Ask(t.Context(), there("x"))
	if len(w.asked) != 0 || len(o.told) != 3 {
		t.Errorf("told %q and %q", w.asked, o.told)
	}
	from.After(t.Context(), place(sc(1), "x"))
	from.Ask(t.Context(), place(sc(1), "x"))
	from.After(t.Context(), place(yt(1), "x"))
	if len(o.told) != 3 {
		t.Errorf("told %q", o.told)
	}
	if _, err := from.Ask(t.Context(), place(yt(1), "x")); err == nil || source.KindOf(err) == source.Missing {
		t.Errorf("a source that can't be asked says %v", err)
	}
}

// One source that asks for quiet doesn't end the music that others have.
func TestQuietIsForOne(t *testing.T) {
	o := &third{err: source.Fail(source.Limited, "standin: wait")}
	from := Sources{All: append(sides(&web{}), o.source())}
	if _, err := from.After(t.Context(), there("x")); err == nil || classify(err) == limited {
		t.Error(err)
	}
	if got, err := from.Search(t.Context(), "x", nil); len(got) != 0 || err == nil || err.Error() != "Stand-in asks us to wait. Try again later." {
		t.Error(got, err)
	}
}

// Songs of a source that isn't here are passed, and stay.
func TestSourceThatIsNotHere(t *testing.T) {
	in(t, 1, func(r *room) {
		r.Library.Put(there("Gone"))
		r.Queue.Append("standin:1", sc(1))
		r.PlayAll([]library.Key{"standin:1", sc(1)}, 0, library.Origin{})
		r.run()
		if r.Player.at != sc(1) {
			t.Fatalf("at %s", r.Player.at)
		}
		if n := r.Now().Note; n != "Skipped, standin isn't here: Gone" {
			t.Fatalf("%q", n)
		}
		if !r.Library.Has("standin:1") || r.Queue.Len() != 2 {
			t.Fatal("it is gone from here")
		}
	})
}

// What a like that stays says fits in the smallest window, whatever the source is called.
func TestLikeStaysFits(t *testing.T) {
	s := Sources{All: []source.Source{{ID: library.SoundCloud, Name: "SoundCloud"}, {ID: "long", Name: "A source with a very long name"}}}
	for id, want := range map[library.Source]string{
		library.SoundCloud: "You can only undo this like on SoundCloud.",
		"long":             "You can only undo this like in its account.",
		"gone":             "You can only undo this like in its account.",
	} {
		if got := s.likeStays(id); got != want || len([]rune(got)) > 46 {
			t.Errorf("%s: %q", id, got)
		}
	}
}

// One that fails holds up its own songs only. Where nothing else is left to
// play, its song keeps its place.
func TestFailingSourceIsPassedOver(t *testing.T) {
	for _, c := range []struct {
		why   error
		after bool // another source's song comes after it
		says  string
	}{
		{source.Fail(source.Passing, "no answer in time"), true, "Skipped, Stand-in can't be reached: Theirs"},
		{source.Fail(source.Limited, "it asked for quiet"), true, "Skipped, Stand-in asks us to wait: Theirs"},
		{source.Fail(source.Passing, "no answer in time"), false, "Stand-in can't be reached. Play goes on from here."},
		{source.Fail(source.Limited, "it asked for quiet"), false, "Stand-in asks us to wait. Play goes on from here."},
	} {
		at(t, func(d *desk) {
			o := &third{}
			d.Control.from.All = append(d.Control.from.All, o.source())
			d.Player.out = d.Control.from
			two := there("Theirs too")
			two.Key, two.Address = "standin:2", "https://standin.example/2"
			d.on(func() (string, error) {
				d.Library.Put(there("Theirs"), two, place(yt(1), "Mine"), place(yt(2), "Mine two"))
				d.SetAutoplay(false)
				keys := []library.Key{yt(1), "standin:1", "standin:2"}
				if c.after {
					keys = append(keys[:2:2], yt(2))
				}
				d.PlayAll(keys, 0, library.Origin{})
				return "", nil
			})
			synctest.Wait()
			d.on(func() (string, error) {
				d.Player.Event(engine.Event{Kind: engine.Ended, Gen: d.s.gen, Final: 200 * time.Second, Length: 200 * time.Second})
				return "", nil
			})
			for range 11 * 60 { // longer than it waits for a connection
				synctest.Wait()
				d.on(func() (string, error) {
					if d.Player.at.Source() == "standin" && d.Player.gen != 0 {
						d.Player.Event(engine.Event{Kind: engine.Failed, Gen: d.s.gen, Err: fmt.Errorf("lookup: %w", c.why)})
					}
					return "", nil
				})
				synctest.Wait()
				time.Sleep(time.Second)
			}
			d.on(func() (string, error) {
				want := library.Key("standin:1")
				if c.after {
					want = yt(2)
				}
				if e, _ := d.Queue.Current(); e.Key != want || !strings.HasPrefix(d.Player.note, c.says) || d.Player.paused == c.after {
					t.Errorf("%v, another after it %v: at %s, paused %v, says %q", c.why, c.after, e.Key, d.Player.paused, d.Player.note)
				}
				return "", nil
			})
		})
	}
}

// A saved song of a page that its source doesn't take any more is left alone.
func TestPageNoLongerTaken(t *testing.T) {
	at(t, func(d *desk) {
		d.Control.from.All = append(d.Control.from.All, (&third{}).source())
		d.Player.out = d.Control.from
		moved := there("Moved")
		moved.Key, moved.Address = "standin:2", "https://elsewhere.example/2"
		d.on(func() (string, error) {
			d.Library.Put(there("Theirs"), moved)
			if !d.Player.here("standin:1") || len(d.Player.places("standin:1", true)) != 1 {
				t.Error("its own page isn't played")
			}
			if len(d.Player.places("standin:2", true)) != 0 {
				t.Error("another page is played")
			}
			return "", nil
		})
	})
}
