package player

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"afloat/engine"
	"afloat/internal/testpath"
	"afloat/library"
	"afloat/youtube"
)

// offers are n songs that a source offers for one, by numbers from first on.
func offers(first, n int) (out []library.Place) {
	for i := range n {
		out = append(out, place(sc(first+i), fmt.Sprint("Near ", first+i)))
	}
	return
}

func (r *room) keys() (out []library.Key) {
	for _, e := range r.Queue.Entries() {
		out = append(out, e.Key)
	}
	return
}

func (r *room) wants(asked ...string) {
	r.t.Helper()
	if !slices.Equal(r.out.asked, asked) {
		r.t.Fatalf("asked %v, want %v", r.out.asked, asked)
	}
}

// A single song is followed by songs like it at once: all that its source
// offers, then what it offers further on, then what the nearest of them lead to.
func TestStaysNearTheSong(t *testing.T) {
	in(t, 3, func(r *room) {
		r.SetAutoplay(true)
		page := 0
		r.out.after = func(p library.Place) ([]library.Place, error) {
			if p.Key == sc(9) {
				return append([]library.Place{p}, offers(100, 60)...), nil
			}
			return append(offers(100, 2), place(sc(400), "From "+p.Title)), nil
		}
		r.out.further = func(library.Place) ([]library.Place, error) {
			if page++; page < 3 {
				return offers(100, page*4+57), nil // the first of them brings nothing new
			}
			return nil, nil
		}
		r.Library.Put(place(sc(9), "Lantern"))
		r.PlayNow(sc(9))
		r.starts()
		if got := r.keys(); len(got) != 52 || got[1] != sc(9) || got[2] != sc(100) || got[51] != sc(149) {
			t.Fatalf("%v", got)
		}
		r.wants("after soundcloud:9")
		r.Jump(51)
		r.starts()
		r.wants("after soundcloud:9", "further soundcloud:9")
		if r.Queue.Len() != 63 { // to number 160: ten of the first answer weren't taken
			t.Fatalf("%d songs", r.Queue.Len())
		}
		r.Jump(62)
		r.starts()
		r.wants("after soundcloud:9", "further soundcloud:9", "further soundcloud:9")
		r.Jump(r.Queue.Len() - 1)
		r.starts()
		r.wants("after soundcloud:9", "further soundcloud:9", "further soundcloud:9", "further soundcloud:9", "after soundcloud:100")
		if r.Queue.At(r.Queue.Len()-1).Key != sc(400) {
			t.Fatalf("%v", r.keys())
		}
		// Another one starts anew, and stops what was asked for the first.
		r.Library.Put(place(sc(10), "Harbour"))
		r.out.asked = nil
		r.PlayNow(sc(10))
		r.starts()
		r.wants("after soundcloud:10")
	})
}

// After a list several of its songs are asked about, and what more than one of
// them leads to comes first.
func TestGoesOnLikeTheList(t *testing.T) {
	in(t, 0, func(r *room) {
		r.SetAutoplay(true)
		var keys []library.Key
		for i := 1; i <= 9; i++ {
			keys = append(keys, r.Library.Put(place(sc(i), fmt.Sprint("Song ", i)))...)
		}
		r.out.after = func(p library.Place) ([]library.Place, error) {
			switch p.Key {
			case sc(9):
				return []library.Place{place(sc(20), "Only here"), place(sc(3), "Song 3"), place(sc(21), "Shared")}, nil
			case sc(5):
				return []library.Place{place(sc(22), "Middle"), place(sc(21), "Shared")}, nil
			}
			return nil, nil
		}
		r.PlayAll(keys, 0, library.Origin{ID: "l", Name: "Evening"})
		r.starts()
		r.wants() // the list isn't over
		r.Jump(7)
		r.starts()
		r.wants("after soundcloud:9", "after soundcloud:5", "after soundcloud:1")
		if got := r.keys()[9:]; !slices.Equal(got, []library.Key{sc(21), sc(20), sc(22)}) {
			t.Fatalf("%v", got)
		}
	})
}

// The same recording put up twice is one song, also one that was heard lately.
func TestSameSongDoesNotFollow(t *testing.T) {
	in(t, 0, func(r *room) {
		r.SetAutoplay(true)
		video, long := place(sc(13), "Heard (Official Video)"), place(sc(16), "Heard")
		video.Length += time.Second
		long.Length += 5 * time.Second
		r.Library.Put(place(sc(1), "Lantern"), place(sc(2), "Heard"))
		r.Library.Played(sc(2), time.Now())
		r.out.after = func(library.Place) ([]library.Place, error) {
			return []library.Place{place(sc(11), "Lantern"), place(sc(12), "Harbour"), video, long, place(sc(14), "Harbour"), place(sc(15), "Lantern (live)")}, nil
		}
		r.PlayNow(sc(1))
		r.starts()
		if got := r.keys(); !slices.Equal(got, []library.Key{sc(1), sc(12), sc(15)}) {
			t.Fatalf("%v", got)
		}
	})
}

// Own files that no source has are followed by others, and nobody is asked.
func TestOwnFilesGoOn(t *testing.T) {
	file := func(n int, artist string) library.Place {
		p := place(library.KeyOf(library.File, testpath.Of(fmt.Sprintf("/songs/%d.mp3", n))), fmt.Sprint("Own ", n))
		p.Artist, p.Length = artist, p.Length+time.Duration(n)*10*time.Second
		return p
	}
	in(t, 2, func(r *room) {
		r.SetAutoplay(true)
		var all []library.Key
		for i := range 6 {
			all = append(all, r.Library.Put(file(i, map[bool]string{true: "Ana", false: "Ben"}[i%2 == 0]))...)
		}
		r.PlayNow(all[0])
		r.starts()
		got := r.keys()[1:]
		if len(got) != 6 || got[0] != all[0] {
			t.Fatalf("%v", got)
		}
		if first := got[1:3]; !slices.Contains(first, all[2]) || !slices.Contains(first, all[4]) {
			t.Errorf("the same artist's don't come first: %v", got)
		}
		for i := 2; i < 6; i++ { // to the last, which comes to its end
			r.ends(nil)
			r.starts()
		}
		if r.paused {
			t.Error("silence")
		}
		r.wants()
		// Heard ones come again rather than silence.
		for _, k := range all {
			r.Library.Played(k, time.Now())
		}
		r.PlayNow(all[1])
		r.starts()
		if r.Queue.Left() != 5 {
			t.Errorf("%v", r.keys())
		}
		// The last one there is: it ends.
		r.PlayAll(all, 5, library.Origin{Name: "Your music"})
		r.starts()
		r.ends(nil)
		if s := r.Now(); s.Playing || s.Waiting || s.Note != "The queue has ended." {
			t.Errorf("%+v", s)
		}
		r.wants()
	})
	// At the very end, with nothing prepared, too.
	in(t, 0, func(r *room) {
		k := r.Library.Put(file(0, "Ana"), file(1, "Ben"))
		r.PlayAll(k[:1], 0, library.Origin{Name: "One"})
		r.starts()
		r.Queue.Autoplay = true
		r.ends(nil)
		if r.Queue.Pos() != 1 || r.last().at != k[1].ID() || r.paused {
			t.Errorf("at %d", r.Queue.Pos())
		}
	})
}

// While nothing can be reached, no more is asked than about one place each of
// its sources, and a source that asks for quiet ends the round at once.
func TestAsksLittleInVain(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want int
	}{"no connection": {youtube.ErrNetwork, 1}, "limited": {tooMany, 1}} {
		in(t, 6, func(r *room) {
			r.SetAutoplay(true)
			r.out.after = func(library.Place) ([]library.Place, error) { return nil, c.err }
			r.out.further = r.out.after
			r.Jump(5)
			r.starts()
			if len(r.out.asked) != c.want {
				t.Fatalf("%s: a list: %v", name, r.out.asked)
			}
		})
		in(t, 1, func(r *room) {
			r.SetAutoplay(true)
			r.out.after = func(library.Place) ([]library.Place, error) { return nil, c.err }
			r.out.further = r.out.after
			r.PlayNow(sc(1))
			r.starts()
			if len(r.out.asked) != c.want {
				t.Fatalf("%s: a song: %v", name, r.out.asked)
			}
		})
	}
	// What one of them has is taken, though the next asks for quiet; then it has it.
	in(t, 3, func(r *room) {
		r.SetAutoplay(true)
		r.out.after = func(p library.Place) ([]library.Place, error) {
			if p.Key == sc(3) {
				return offers(100, 1), nil
			}
			return nil, tooMany
		}
		r.Jump(2)
		r.starts()
		r.wants("after soundcloud:3", "after soundcloud:2")
		r.ends(nil)
		r.starts()
		r.plays(time.Minute)
		r.wants("after soundcloud:3", "after soundcloud:2")
		if r.last().at != page(sc(100)) {
			t.Errorf("plays %s", r.last().at)
		}
	})
}

// Back leads to the song that was left, at its second, and that is so after a
// restart too: the songs of the list are kept as long as it can be gone back to.
func TestBackWhereItWas(t *testing.T) {
	in(t, 0, func(r *room) {
		var keys []library.Key
		for i := 1; i <= 4; i++ {
			keys = append(keys, r.Library.Put(place(sc(i), fmt.Sprint("Song ", i)))...)
		}
		other := r.Library.Put(place(sc(8), "Other"), place(sc(9), "Added"))
		if r.Back() {
			t.Fatal("back to nothing")
		}
		r.PlayAll(keys, 1, library.Origin{ID: "l", Name: "Evening"})
		r.starts()
		r.plays(70 * time.Second)
		r.PlayNow(other[0])
		r.starts()
		r.Add(other[1:], true)
		r.Asked()
		r.run()
		for _, k := range keys { // nothing else keeps them
			if !strings.Contains(string(r.saved["library"]), string(k)) || !strings.Contains(string(r.saved["queue"]), place(k, "").Address) {
				t.Fatalf("%s isn't kept", k)
			}
		}
		q, _, err := read(t, r.saved["queue"])
		if err != nil || q.Away() == nil || !slices.Equal(q.Away().Songs, keys) || q.Away().Offset != 70*time.Second || !q.Origin().One {
			t.Fatalf("%+v, %v", q.Away(), err)
		}
		r.Queue = q // as after a restart
		if !r.Back() {
			t.Fatal("no way back")
		}
		if l := r.last(); l.at != page(sc(2)) || l.from != 70*time.Second || l.paused {
			t.Fatalf("%+v", l)
		}
		r.starts()
		if !slices.Equal(r.keys(), []library.Key{sc(1), sc(2), sc(9), sc(3), sc(4)}) {
			t.Fatalf("%v", r.keys())
		}
		// A list that has ended is none to go back to.
		r.Jump(4)
		r.starts()
		r.ends(nil)
		r.PlayNow(other[0])
		if r.Queue.Away() != nil {
			t.Fatalf("%+v", r.Queue.Away())
		}
	})
}

// The engine goes on by itself, without a gap: to what was added, and round.
func TestAddedFollowsWithoutAGap(t *testing.T) {
	in(t, 2, func(r *room) {
		r.Queue.Repeat = library.RepeatAll
		r.Play()
		r.starts()
		r.Library.Put(place(sc(7), "Seven"), place(sc(8), "Eight"))
		r.Add([]library.Key{sc(7)}, true)
		r.Add([]library.Key{sc(8)}, true)
		r.run()
		var heard []string
		for range 6 {
			if r.s.plan == nil {
				t.Fatal("nothing is ready")
			}
			heard = append(heard, r.s.plan.Src.Location)
			r.Event(engine.Event{Kind: engine.Advanced, From: r.gen, Gen: r.gen + 1, Plan: *r.s.plan, Final: 200 * time.Second, Length: 200 * time.Second})
			r.s.gen, r.s.pos = r.gen, 0
			r.run()
		}
		want := []string{page(sc(7)), page(sc(8)), page(sc(2)), page(sc(1)), page(sc(2)), page(sc(1))}
		if !slices.Equal(heard, want) {
			t.Fatalf("%v", heard)
		}
	})
}

// Turned off, songs that nobody chose don't follow, also those there already;
// turned on again they come.
func TestWithoutSimilarSongs(t *testing.T) {
	in(t, 0, func(r *room) {
		r.SetAutoplay(true)
		r.out.after = func(library.Place) ([]library.Place, error) { return offers(100, 20), nil }
		r.Library.Put(place(sc(1), "Lantern"), place(sc(2), "Added"))
		r.PlayNow(sc(1))
		r.starts()
		r.Add([]library.Key{sc(2)}, true)
		r.SetAutoplay(false)
		if !slices.Equal(r.keys(), []library.Key{sc(1), sc(2)}) {
			t.Fatalf("%v", r.keys())
		}
		r.SetAutoplay(true)
		r.run()
		if r.Queue.Len() != 22 || len(r.out.asked) != 2 {
			t.Fatalf("%v, asked %v", r.keys(), r.out.asked)
		}
	})
}

// byName is the song at k as a list knows it: by its name.
func (r *room) byName(p library.Place, k library.Key) library.Key {
	r.t.Helper()
	name, ok := r.Library.Names().Put(library.NameOnly(p.Title, p.Artist, p.Length, true))
	if !ok || !r.Library.Same(name, k) && !r.Library.Join(name, k) {
		r.t.Fatal("they aren't one song")
	}
	return name
}

// An own file that a list knows by name too is an own file, and a song of such
// a list that was found is asked about where it was found.
func TestNamesAreNoPlaces(t *testing.T) {
	in(t, 0, func(r *room) {
		r.SetAutoplay(true)
		own := file("a.mp3", "Lantern")
		k := r.Library.Put(own, file("b.mp3", "Harbour"))
		for _, by := range []library.Key{k[0], r.byName(own, k[0])} {
			r.PlayNow(by)
			r.starts()
			if r.Queue.Left() != 1 {
				t.Errorf("%s: %v", by, r.keys())
			}
		}
		r.wants()
	})
	in(t, 0, func(r *room) {
		r.SetAutoplay(true)
		var keys []library.Key
		for i := 1; i <= 9; i++ {
			p := place(sc(i), fmt.Sprint("Song ", i))
			keys = append(keys, r.byName(p, r.Library.Put(p)[0]))
		}
		r.out.after = func(library.Place) ([]library.Place, error) { return offers(100, 20), nil }
		r.PlayAll(keys, 7, library.Origin{ID: "l", Name: "Evening"})
		r.starts()
		r.wants("after soundcloud:9", "after soundcloud:5", "after soundcloud:1")
	})
}

// Sounds that are too short for a song and files without one don't follow, and
// where nothing follows that isn't looked for all the time.
func TestOnlySongsFollowAFile(t *testing.T) {
	in(t, 0, func(r *room) {
		r.SetAutoplay(true)
		short, mute := file("ping.wav", "Ping"), file("mute.mp3", "Mute")
		short.Length = 2 * time.Second
		k := r.Library.Put(file("a.mp3", "Lantern"), short, mute)
		looked := 0
		r.silent = func(at library.Place) bool { looked++; return at.Key == mute.Key }
		r.PlayNow(k[0])
		r.starts()
		was := looked
		r.plays(20 * time.Second)
		if r.Queue.Left() != 0 || was == 0 || looked != was {
			t.Errorf("%v, looked at %d files, then at %d", r.keys(), was, looked)
		}
	})
}

// A list that begins anew shows nothing that doesn't come. The songs are there
// again once it doesn't, and nobody is asked twice.
func TestRepeatedListHasNoSimilarSongs(t *testing.T) {
	in(t, 3, func(r *room) {
		r.SetAutoplay(true)
		r.out.after = func(library.Place) ([]library.Place, error) { return offers(100, 5), nil }
		r.Jump(2)
		r.starts()
		was, asked := r.keys(), len(r.out.asked)
		r.SetRepeat(library.RepeatAll)
		if r.Queue.Len() != 3 {
			t.Errorf("%v", r.keys())
		}
		r.SetRepeat(library.RepeatOne)
		r.SetRepeat(library.RepeatOff)
		r.run()
		if !slices.Equal(r.keys(), was) || len(was) != 8 || len(r.out.asked) != asked {
			t.Errorf("%v, asked %v", r.keys(), r.out.asked)
		}
		// While one of them plays: it ends, and the list begins without it.
		r.Jump(3)
		r.starts()
		r.SetRepeat(library.RepeatAll)
		r.ends(nil)
		r.starts()
		if r.Queue.Pos() != 0 || r.Queue.Len() != 3 {
			t.Errorf("%v at %d", r.keys(), r.Queue.Pos())
		}
	})
	// It has run out and waits for more, with the connection gone: it begins anew.
	for _, paused := range []bool{false, true} {
		in(t, 3, func(r *room) {
			r.SetAutoplay(true)
			r.out.after = func(library.Place) ([]library.Place, error) { return nil, youtube.ErrNetwork }
			r.Jump(2)
			r.starts()
			r.ends(nil)
			if !r.Now().Waiting {
				t.Fatalf("%+v", r.Now())
			}
			if paused {
				r.Toggle()
			}
			r.SetRepeat(library.RepeatAll)
			if r.run(); !paused {
				r.starts()
			}
			if s := r.Now(); s.Waiting || r.paused != paused || s.Note != "" || r.Queue.Pos() != 0 || r.Queue.Len() != 3 {
				t.Errorf("paused %v: %+v, %v at %d", paused, s, r.keys(), r.Queue.Pos())
			}
		})
	}
	// The sound is at the first of them already, unseen.
	for name, change := range map[string]func(r *room){"repeat": func(r *room) { r.SetRepeat(library.RepeatAll) }, "off": func(r *room) { r.SetAutoplay(false) }} {
		in(t, 1, func(r *room) {
			r.SetAutoplay(true)
			r.out.after = func(library.Place) ([]library.Place, error) { return offers(100, 5), nil }
			r.Jump(0)
			r.starts()
			r.s.sw = &engine.Event{Kind: engine.Advanced, From: r.gen, Gen: r.gen + 1, Plan: *r.s.plan, Final: 200 * time.Second}
			if change(r); r.current().Key != sc(100) || r.Queue.Left() != 0 {
				t.Errorf("%s: %v at %d", name, r.keys(), r.Queue.Pos())
			}
		})
	}
}

// A source that answers and refuses isn't asked about song after song.
func TestRefusalsEndTheRound(t *testing.T) {
	in(t, 9, func(r *room) {
		r.SetAutoplay(true)
		r.out.after = func(library.Place) ([]library.Place, error) { return nil, errors.New("404") }
		r.out.further = r.out.after
		r.Jump(7)
		r.starts()
		if len(r.out.asked) != inVain {
			t.Errorf("asked %v", r.out.asked)
		}
	})
	// Another source that has the song is asked all the same.
	in(t, 0, func(r *room) {
		r.SetAutoplay(true)
		r.out.after = func(p library.Place) ([]library.Place, error) {
			if p.Key.Source() == library.YouTube {
				return nil, errors.New("403")
			}
			return offers(100, 5), nil
		}
		r.out.further = r.out.after
		var keys []library.Key
		for i := range 9 {
			p := place(yt(i+1), fmt.Sprint("Song ", i))
			p.Length += time.Duration(i) * 10 * time.Second
			q := p
			q.Key, q.Address = sc(i+1), page(sc(i+1))
			k := r.Library.Put(p, q)
			if !r.Library.Same(k[0], k[1]) {
				t.Fatal("they aren't one song")
			}
			keys = append(keys, k[0])
		}
		r.PlayAll(keys, 7, library.Origin{ID: "l", Name: "Evening"})
		r.starts()
		if r.Queue.Len() != 14 {
			t.Errorf("%d songs, asked %v", r.Queue.Len(), r.out.asked)
		}
	})
}

// Added once the queue has ended, a song waits for its turn too.
func TestAddedAfterTheEnd(t *testing.T) {
	in(t, 1, func(r *room) {
		r.Library.Put(place(sc(7), "Seven"), place(sc(8), "Eight"), place(sc(9), "Nine"))
		r.Play()
		r.starts()
		r.ends(nil)
		r.Add([]library.Key{sc(7)}, true)
		r.Add([]library.Key{sc(8)}, true)
		if r.current().Key != sc(7) {
			t.Fatalf("%v at %d", r.keys(), r.Queue.Pos())
		}
		r.PlayNow(sc(9))
		r.starts()
		if !slices.Equal(r.keys()[r.Queue.Pos():], []library.Key{sc(9), sc(7), sc(8)}) {
			t.Errorf("%v at %d", r.keys(), r.Queue.Pos())
		}
	})
}

// A large library of the same songs twice holds nothing up.
func TestManyFilesAreQuick(t *testing.T) {
	l := library.New()
	var all []library.Place
	for i := range 3000 {
		for _, name := range []string{"a", "b"} {
			p := file(fmt.Sprint(i, name, ".mp3"), fmt.Sprint("Song ", i))
			p.Length = 2*time.Minute + time.Duration(i%200)*time.Second
			all = append(all, p)
		}
	}
	keys := l.Put(all...)
	var list []library.Key
	for i := 0; i < len(keys); i += 2 {
		list = append(list, keys[i])
	}
	p := New(t.Context(), &sound{}, &outside{}, l, library.NewQueue(), 0, func(func()) {}, func(string, []byte) {}, slog.New(slog.DiscardHandler))
	p.PlayAll(list, len(list)-1, library.Origin{ID: "l", Name: "Evening"})
	from := time.Now()
	p.addFiles()
	if p.Queue.Left() == 0 && p.noMoreFiles == 0 {
		t.Error("it didn't look")
	}
	if spent := time.Since(from); spent > 5*time.Second { // a small part of a second; it was most of a minute
		t.Errorf("%v", spent)
	} else {
		t.Log(spent)
	}
}

// A list of many files is followed by those that aren't in it, though they are
// few and all are by the same artist.
func TestFewFilesFollowMany(t *testing.T) {
	for _, artist := range []string{"Ana", ""} {
		in(t, 0, func(r *room) {
			var all []library.Place
			for i := range 2990 {
				p := file(fmt.Sprint(i, ".mp3"), fmt.Sprint("Song ", i))
				p.Artist = artist
				all = append(all, p)
			}
			keys := r.Library.Put(all[:2980]...)
			r.Library.Put(all[2980:]...)
			r.PlayAll(keys, len(keys)-1, library.Origin{ID: "l", Name: "Evening"})
			r.starts()
			r.SetAutoplay(true)
			r.run()
			if r.Queue.Left() != 10 {
				t.Errorf("%d follow", r.Queue.Left())
			}
		})
	}
}
