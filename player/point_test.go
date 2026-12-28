package player

import (
	"slices"
	"testing"
	"time"

	"afloat/library"
)

// What the listener points at is opened where a press would play it, and
// changes nothing: not what plays, nor what is known of a song.
func TestPointing(t *testing.T) {
	in(t, 5, func(r *room) {
		r.Play()
		r.starts()
		loads, looked := len(r.s.loads), len(r.out.asked)
		wants := func(what string, pages ...string) {
			t.Helper()
			r.run()
			if !slices.Equal(r.s.poised, pages) {
				t.Errorf("%s: opened %q, want %q", what, r.s.poised, pages)
			}
			r.s.poised = nil
		}
		r.Point(sc(3))
		wants("a song", page(sc(3)))
		r.Point(sc(3), sc(2), sc(99), sc(1), sc(4))
		wants("a song and those near it", page(sc(3)), page(sc(2)))
		r.Point(sc(1))
		wants("the one that plays")
		r.Point(sc(1), sc(2), sc(3)) // it is in hand by itself where the queue is shown
		wants("the one that plays, with others")
		r.Point(sc(99))
		wants("one nobody knows")

		file := library.KeyOf(library.File, t.TempDir()+"/4.mp3")
		r.Library.Put(place(file, "Song 4"))
		if !r.Library.Join(sc(4), file) {
			t.Fatal("not one song")
		}
		r.Point(sc(4))
		wants("one that is here, too", file.ID())

		r.Library.SetLocked(sc(5), time.Now())
		r.Point(sc(5))
		wants("one that would have to be found first")

		if len(r.s.loads) != loads || len(r.out.asked) != looked || r.current().Key != sc(1) {
			t.Errorf("pointing played or asked something: %v, %v", r.s.loads, r.out.asked)
		}
		r.PlayNow(sc(3))
		r.at(1, page(sc(1)), page(sc(3)))
	})
}

// A source that wants quiet gets it.
func TestPointingWhereQuietIsWanted(t *testing.T) {
	in(t, 3, func(r *room) {
		r.quiet = time.Now().Add(time.Minute)
		r.Point(sc(3))
		if len(r.s.poised) != 0 {
			t.Errorf("asked all the same: %v", r.s.poised)
		}
		r.wait(2 * time.Minute)
		r.Point(sc(3))
		if len(r.s.poised) != 1 {
			t.Error("never again")
		}
	})
}
