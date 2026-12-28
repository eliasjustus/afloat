package player

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"afloat/library"
)

// named puts n songs that are known by name only into the queue, and begins.
func (r *room) named(n int, told bool) (keys []library.Key) {
	for i := range n {
		k, ok := r.Library.Names().Put(library.NameOnly("Tune "+string(rune('A'+i)), "Someone", 200*time.Second, told))
		if !ok {
			r.t.Fatal("a name wasn't taken in")
		}
		keys = append(keys, k)
	}
	r.Queue.Append(keys...)
	return keys
}

// known has YouTube know every song by name.
func known(p library.Place) ([]library.Place, error) {
	return []library.Place{place(library.KeyOf(library.YouTube, "y"+p.Title[len(p.Title)-1:]), p.Title)}, nil
}

func (r *room) told(what string) (n int) {
	r.out.mu.Lock()
	defer r.out.mu.Unlock()
	for _, a := range r.out.asked {
		if strings.HasPrefix(a, what) {
			n++
		}
	}
	return n
}

func TestNamedPlays(t *testing.T) {
	in(t, 0, func(r *room) {
		r.out.seek = known
		keys := r.named(2, true)
		r.Jump(0)
		r.run()
		if r.last().at != "https://www.youtube.com/watch?v=yA" || r.Library.Places(keys[0])[0] == "" || !r.Library.FoundFor("youtube:yA") {
			t.Fatalf("opened %v, places %v", r.last(), r.Library.Places(keys[0]))
		}
		r.starts()
		if r.s.plan == nil || r.s.plan.Src.Location != "https://www.youtube.com/watch?v=yB" || r.told("seek") != 2 {
			t.Fatalf("what follows isn't ready: %+v, asked %v", r.s.plan, r.out.asked)
		}
		if at, _ := r.Queue.Current(); at.Key != keys[0] {
			t.Fatal("the queue holds the place that was found instead of the name")
		}
	})
}

// Only the next of a long list is looked for, not the whole list.
func TestNamedAreSoughtOneByOne(t *testing.T) {
	in(t, 0, func(r *room) {
		r.out.seek = known
		r.named(20, true)
		r.Jump(0)
		r.run()
		r.starts()
		r.plays(30 * time.Second)
		if n := r.told("seek"); n != 2 {
			t.Fatalf("%d were looked for", n)
		}
	})
}

func TestNamedNotTold(t *testing.T) {
	in(t, 1, func(r *room) {
		r.out.seek = known
		r.named(1, false)
		r.Jump(1)
		r.run()
		if n := r.told("seek") + r.told("find"); n != 0 {
			t.Fatalf("a private name was told: %v", r.out.asked)
		}
	})
}

func TestNamedFoundNowhere(t *testing.T) {
	in(t, 0, func(r *room) {
		r.out.seek = func(p library.Place) ([]library.Place, error) {
			if p.Title == "Tune A" {
				return []library.Place{place(yt(1), "Another song")}, nil
			}
			return known(p)
		}
		keys := r.named(2, true)
		r.Jump(0)
		r.run()
		r.at(1, "https://www.youtube.com/watch?v=yB")
		if name, _ := r.Library.NameOf(keys[0]); name.Sought.IsZero() || !strings.HasPrefix(r.note, "Skipped, not found: Tune A") {
			t.Fatalf("sought %v, note %q", name.Sought, r.note)
		}
		if r.Library.Has(yt(1)) {
			t.Error("a song that doesn't fit was kept")
		}
		// Not soon again by itself, but at once if it is chosen.
		r.starts()
		r.Queue.Repeat = library.RepeatAll
		r.run()
		if n := r.told("seek Someone Tune A"); n != 1 {
			t.Fatalf("looked for %d times", n)
		}
		r.out.seek = known
		r.Jump(0)
		r.run()
		if name, _ := r.Library.NameOf(keys[0]); r.last().at != "https://www.youtube.com/watch?v=yA" || !name.Sought.IsZero() {
			t.Fatalf("opened %v, sought %v", r.last(), name.Sought)
		}
	})
}

func TestNamedPageIsGone(t *testing.T) {
	in(t, 0, func(r *room) {
		n := 0
		r.out.seek = func(p library.Place) ([]library.Place, error) {
			n++
			return []library.Place{place(yt(1), p.Title), place(yt(2), p.Title)}, nil
		}
		k := r.named(1, true)[0]
		r.Jump(0)
		r.run()
		r.fails(errors.New("ERROR: [youtube] v1: Video unavailable. This video has been removed by the uploader"))
		r.at(0, page(yt(1)), page(yt(2)))
		if r.Library.Same(k, yt(1)) || !r.Library.Same(k, yt(2)) {
			t.Fatal("the place that is gone is still the song's")
		}
		// It ends, also where every answer is one that is gone.
		r.fails(errors.New("ERROR: [youtube] v2: Video unavailable"))
		if len(r.s.loads) != 2 || n > 4 || r.gen != 0 {
			t.Fatalf("%d loads after %d searches", len(r.s.loads), n)
		}
	})
}

// A fault of the program that asks doesn't take the place from the song.
func TestNamedPlaceStaysAfterAFault(t *testing.T) {
	in(t, 0, func(r *room) {
		r.out.seek = known
		k := r.named(1, true)[0]
		r.Jump(0)
		r.run()
		r.fails(errors.New("ERROR: [youtube] yA: Requested format is not available"))
		if !r.Library.Same(k, "youtube:yA") {
			t.Fatal("the place was lost")
		}
	})
}

func TestNamedWithNobodyToAsk(t *testing.T) {
	in(t, 0, func(r *room) {
		r.out.seek = func(library.Place) ([]library.Place, error) { return nil, errNobody }
		r.named(300, true)
		r.Jump(0)
		r.run()
		if r.gen != 0 || r.Queue.Pos() != 0 || !strings.Contains(r.note, "turn on YouTube") || r.told("seek") > 2 {
			t.Fatalf("at %d after %d searches: %q", r.Queue.Pos(), r.told("seek"), r.note)
		}
		// One that has a place plays, at once.
		r.Library.Put(place(sc(1), "Song"))
		r.Queue.Append(sc(1))
		r.Jump(0)
		r.run()
		r.at(300, page(sc(1)))
		// And they do again once a source is on.
		r.out.seek = known
		r.Switched(library.YouTube, true)
		r.Jump(3)
		r.run()
		if r.Queue.Pos() != 3 || r.last().at != "https://www.youtube.com/watch?v=yD" {
			t.Fatalf("at %d, opened %v", r.Queue.Pos(), r.last())
		}
	})
}

func TestNamedWhileQuietIsAsked(t *testing.T) {
	in(t, 0, func(r *room) {
		r.out.seek = func(library.Place) ([]library.Place, error) { return nil, tooMany }
		r.named(30, true)
		r.Jump(0)
		r.run()
		r.wait(time.Minute)
		if r.gen != 0 || r.Queue.Pos() != 0 || !strings.Contains(r.note, "asks us to wait") || r.told("seek") != 1 {
			t.Fatalf("at %d after %d searches: %q", r.Queue.Pos(), r.told("seek"), r.note)
		}
	})
}

func TestNamedWithoutAConnection(t *testing.T) {
	in(t, 0, func(r *room) {
		down := true
		r.out.seek = func(p library.Place) ([]library.Place, error) {
			if down {
				return nil, offline
			}
			return known(p)
		}
		r.named(3, true)
		r.Jump(0)
		r.run()
		if !strings.Contains(r.note, "Trying again") {
			t.Fatalf("note %q", r.note)
		}
		down = false
		r.wait(time.Minute)
		r.at(0, "https://www.youtube.com/watch?v=yA")
	})
}

// More are skipped than may be looked for in a minute: none is passed by as if
// it weren't there.
func TestNamedSkippedFast(t *testing.T) {
	in(t, 0, func(r *room) {
		r.out.seek = known
		r.named(20, true)
		r.Jump(0)
		r.run()
		for range 15 {
			r.Next()
			r.run()
		}
		if r.Queue.Pos() != 15 {
			t.Fatalf("at %d", r.Queue.Pos())
		}
		r.wait(2 * time.Minute)
		if r.Queue.Pos() != 15 || r.last().at != "https://www.youtube.com/watch?v=yP" {
			t.Fatalf("at %d, opened %v, note %q", r.Queue.Pos(), r.last(), r.note)
		}
		if n := r.told("seek"); n > 3*findsAMinute {
			t.Errorf("%d searches", n)
		}
	})
}

func TestNamedPaused(t *testing.T) {
	in(t, 0, func(r *room) {
		r.out.seek = known
		r.named(20, true)
		r.Jump(0)
		r.run()
		for range 13 {
			r.Next()
			r.run()
		}
		r.Pause()
		r.run()
		r.Next()
		r.wait(2 * time.Minute)
		if strings.Contains(r.note, "onnection") {
			t.Fatalf("note %q", r.note)
		}
		r.Toggle()
		r.wait(2 * time.Minute)
		if r.Queue.Pos() != 14 || r.gen == 0 || !slices.ContainsFunc(r.s.loads, func(l load) bool { return l.at == "https://www.youtube.com/watch?v=yO" }) {
			t.Fatalf("at %d, opened %v, note %q", r.Queue.Pos(), r.last(), r.note)
		}
	})
}

// After a restart nothing is loaded yet: where the song will play is known all
// the same, and that it was found by its name.
func TestFoundSongBeforeItIsLoaded(t *testing.T) {
	in(t, 0, func(r *room) {
		k, _ := r.Library.Names().Put(library.NameOnly("Blue Door", "Ana Lind", 225*time.Second, true))
		r.Library.KeepList(library.List{ID: "x", Title: "X", Songs: []library.Key{k}})
		r.Queue.Append(k)
		if s := r.Now(); s.At != k {
			t.Errorf("not found, it plays at %q", s.At)
		}
		p := place(yt(1), "Blue Door")
		p.Artist, p.Length = "Ana Lind", 225*time.Second
		r.Library.MeetFound(k, r.Library.Put(p))
		if s := r.Now(); s.Song.Key != k || s.At != yt(1) || len(r.s.loads) != 0 {
			t.Errorf("%+v, loads %v", s, r.s.loads)
		}
	})
}

// A place that turns out to be offered only encrypted: the next that fits
// plays, and without one the song isn't looked for again and again.
func TestFoundOnlyLocked(t *testing.T) {
	in(t, 0, func(r *room) {
		other := true
		r.out.seek = func(p library.Place) ([]library.Place, error) {
			if p.Title != "Tune B" {
				return known(p)
			}
			if other {
				return []library.Place{place(sc(7), p.Title), place(sc(8), p.Title)}, nil
			}
			return []library.Place{place(sc(7), p.Title)}, nil
		}
		keys := r.named(3, true)
		r.Jump(1)
		r.run()
		r.fails(isLocked)
		r.run()
		if r.Queue.Pos() != 1 || r.last().at != page(sc(8)) {
			t.Fatalf("at %d, opened %v, %q", r.Queue.Pos(), r.s.loads, r.note)
		}
		r.Library.Lose(sc(8))
		other = false
		r.Jump(1)
		r.run()
		if r.Queue.Pos() != 2 || !strings.Contains(r.note, "not found: Tune B") {
			t.Fatalf("at %d, %q", r.Queue.Pos(), r.note)
		}
		if name, _ := r.Library.NameOf(keys[1]); name.Sought.IsZero() {
			t.Error("it isn't noted that it was looked for")
		}
		n := r.told("seek Someone Tune B")
		r.Queue.Repeat = library.RepeatAll
		r.Jump(0)
		r.run()
		r.starts()
		for range 30 {
			r.plays(6 * time.Second)
		}
		if more := r.told("seek Someone Tune B") - n; more > 0 || r.s.plan == nil || r.s.plan.Src.Location != "https://www.youtube.com/watch?v=yC" {
			t.Errorf("looked for %d times more, next is %+v", more, r.s.plan)
		}
	})
}

// What was looked for in vain is looked for again once a source is turned on.
func TestSoughtAgainWithAnotherSource(t *testing.T) {
	in(t, 0, func(r *room) {
		on := false
		r.out.seek = func(p library.Place) ([]library.Place, error) {
			if on {
				return known(p)
			}
			return nil, nil
		}
		r.named(5, true)
		r.Jump(0)
		r.run()
		on = true
		r.Switched(library.YouTube, true)
		r.Queue.Repeat = library.RepeatAll
		r.Jump(4)
		r.run()
		r.starts()
		r.Next()
		r.run()
		if r.Queue.Pos() != 0 || r.last().at != "https://www.youtube.com/watch?v=yA" {
			t.Errorf("at %d, opened %v, %q", r.Queue.Pos(), r.last(), r.note)
		}
	})
}

// So it is where that shows while the song before still plays.
func TestNextIsFoundOnlyLocked(t *testing.T) {
	in(t, 0, func(r *room) {
		r.out.seek = func(p library.Place) ([]library.Place, error) {
			got, _ := known(p)
			q := got[0]
			q.Key = library.KeyOf(library.YouTube, "z"+p.Title[len(p.Title)-1:])
			q.Address = page(q.Key)
			return append(got, q), nil
		}
		r.named(2, true)
		r.Jump(0)
		r.run()
		r.starts()
		r.NotWhole("https://www.youtube.com/watch?v=yB", false)
		r.run()
		if r.s.plan == nil || r.s.plan.Src.Location != page(library.KeyOf(library.YouTube, "zB")) {
			t.Errorf("next is %+v", r.s.plan)
		}
	})
}

// A search that began before a source was turned on says nothing of that one.
func TestSwitchedOnDuringASearch(t *testing.T) {
	in(t, 0, func(r *room) {
		on, gate := false, make(chan struct{})
		r.out.seek = func(p library.Place) ([]library.Place, error) {
			if on {
				return known(p)
			}
			<-gate
			return nil, nil
		}
		r.named(1, true)
		r.Jump(0)
		r.run()
		on = true
		r.Switched(library.YouTube, true)
		close(gate)
		r.run()
		if r.Queue.Pos() != 0 || len(r.s.loads) != 1 || r.last().at != "https://www.youtube.com/watch?v=yA" || r.told("seek") != 2 {
			t.Errorf("opened %v after %d searches, %q", r.s.loads, r.told("seek"), r.note)
		}
	})
}
