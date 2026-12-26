package library

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

var evening = Origin{ID: "l1", Name: "Evening"}

func list(names string, start int, of Origin) *Queue {
	q := NewQueue()
	q.Replace(keysOf(names), start, of, 0)
	return q
}

func keysOf(names string) (keys []Key) {
	for _, r := range names {
		keys = append(keys, Key(r))
	}
	return
}

// now is what plays and what follows: "b|cd".
func now(q *Queue) string {
	if q.Pos() < 0 {
		return ""
	}
	return titlesOf(q.Entries()[q.Pos():q.Pos()+1]) + "|" + titlesOf(q.Upcoming())
}

func says(t *testing.T, q *Queue, want string) {
	t.Helper()
	if got := now(q); got != want {
		t.Fatalf("%s, want %s", got, want)
	}
}

func all(Key) bool { return true }

// What is added comes next, in the order it was added in, and stays until it
// has played, whatever else is started.
func TestAddedStays(t *testing.T) {
	q := list("abcd", 0, evening)
	q.Add("x")
	q.Add("y", "z")
	says(t, q, "a|xyzbcd")
	q.SetShuffle(true)
	if got := now(q); got[:5] != "a|xyz" {
		t.Fatalf("shuffled: %s", got)
	}
	q.SetShuffle(false)
	says(t, q, "a|xyzbcd")
	q.Jump(q.Pos() + 5) // further down in the queue
	says(t, q, "c|xyzd")
	q.PlayNow("s", 0)
	says(t, q, "s|xyz")
	q.Replace(keysOf("klm"), 1, Origin{ID: "l2"}, 0)
	says(t, q, "l|xyzm")
	raw, _ := json.Marshal(q.Save())
	var s Saved
	json.Unmarshal(raw, &s)
	q, ok := Restore(s)
	if !ok {
		t.Fatal("not restored")
	}
	says(t, q, "l|xyzm")
	q.Next()
	says(t, q, "x|yzm")
	q.Previous(0)
	says(t, q, "l|xyzm") // it had hardly begun, so it still waits, whatever is started
	was := q.Copy()
	q.PlayNow("s", 0)
	says(t, q, "s|xyz")
	q = was
	q.Next()
	q.Previous(time.Minute) // from its start again
	q.Previous(0)
	says(t, q, "l|yzxm") // x was heard; the others still come first
	q.Next()
	q.Add("w")
	says(t, q, "y|zwxm")
	q.Remove(q.Pos() + 1)
	says(t, q, "y|wxm")
}

// Stepping back through added songs that were heard brings none of them again.
func TestHeardOnceIsEnough(t *testing.T) {
	q := list("ab", 0, evening)
	q.Add("x", "y")
	for range 3 {
		q.Next()
	}
	for q.Pos() > 0 {
		q.Previous(0)
	}
	q.PlayNow("s", 0)
	says(t, q, "s|")
	q = list("ab", 0, evening)
	q.Add("x")
	q.Next()
	q.Heard() // and then sought back in
	q.Previous(time.Second)
	q.PlayNow("s", 0)
	says(t, q, "s|")
}

// Behind the list isn't behind the songs that come by themselves, and behind a
// single song it is next.
func TestAppendedGoesBeforeSimilar(t *testing.T) {
	q := list("ab", 0, evening)
	q.AddSimilar("s", "t")
	q.Append("c", "d")
	says(t, q, "a|bcdst")
	q.PlayNow("e", 0)
	q.AddSimilar("s", "t")
	q.Append("f")
	q.Append("g")
	says(t, q, "e|fgst")
	q.Add("t") // it was to come by itself
	says(t, q, "e|fgts")
	q = NewQueue()
	q.Add("a", "b")
	says(t, q, "a|b")
	if !q.Origin().One || q.Away() != nil {
		t.Error("the first song isn't a single one")
	}
}

// Added while nothing plays, the first waits like the others: another song that
// is started doesn't pass it by.
func TestAddedToSilence(t *testing.T) {
	q := NewQueue()
	q.Add("a", "b")
	raw, _ := json.Marshal(q.Save())
	var s Saved
	json.Unmarshal(raw, &s)
	q, _ = Restore(s)
	other := q.Copy()
	q.PlayNow("s", 0)
	says(t, q, "s|ab")
	q = other.Copy()
	q.Replace(keysOf("kl"), 0, evening, 0)
	says(t, q, "k|abl")
	q = other.Copy()
	q.PlayNow("a", 0) // just that one
	says(t, q, "a|b")
	q = other.Copy()
	q.Begun()
	if q.At(0).Why != Chosen || q.Ended() != Play || q.At(1).Why != Passed {
		t.Errorf("%+v", q.Entries())
	}
	q = other
	if q.Next(); q.Pos() != 1 || q.Len() != 2 { // passed by
		t.Errorf("%+v at %d", q.Entries(), q.Pos())
	}
}

// Shuffle and repeat all are about the list alone.
func TestRoundIsTheListAlone(t *testing.T) {
	q := list("abc", 0, evening)
	q.Autoplay, q.Repeat = true, RepeatAll
	q.Add("x")
	q.AddSimilar("s", "t")
	var heard []Key
	for range 8 {
		e, _ := q.Current()
		heard = append(heard, e.Key)
		if _, next := q.PeekEnded(); q.Ended() != Play {
			t.Fatal("it ends")
		} else if e, _ := q.Current(); e.ID != next.ID {
			t.Fatalf("%v follows, not %v", e, next)
		}
	}
	if got := string(slices.Concat(asBytes(heard)...)); got != "axbcabca" {
		t.Fatalf("heard %s", got)
	}
	if q.Wants() {
		t.Error("a list that begins anew needs no similar songs")
	}
	// Before the current one nothing moves, and what came by itself isn't mixed in.
	q = list("abcdef", 1, evening)
	q.AddSimilar("s", "t")
	q.SetShuffle(true)
	if got := now(q); got[:2] != "b|" || got[len(got)-2:] != "st" || !sameLetters(got[2:6], "cdef") {
		t.Fatalf("shuffled: %s", got)
	}
}

func asBytes(keys []Key) (out [][]byte) {
	for _, k := range keys {
		out = append(out, []byte(k))
	}
	return
}

// A single song is followed by what is near it, at once; another begins anew.
func TestSingleSongBeginsAnew(t *testing.T) {
	q := NewQueue()
	q.PlayNow("a", 0)
	if !q.Wants() {
		t.Fatal("nothing is asked for")
	}
	q.Add("x")
	if !q.Wants() {
		t.Fatal("an added song isn't enough to go on with")
	}
	q.AddSimilar("s", "t", "u")
	if q.Wants() {
		t.Fatal("there is enough")
	}
	q.PlayNow("b", 0)
	says(t, q, "b|x")
	if !q.Wants() {
		t.Fatal("nothing is asked for behind the second")
	}
	if q.Previous(0) != Play || q.At(q.Pos()).Key != "a" {
		t.Fatalf("back from it: %s", now(q))
	}
	if q.Away() != nil {
		t.Error("a single song isn't a list to go back to")
	}
}

// A list that was left is there again as it was: its song, the second, the
// order. Only the last one, and not one that was over.
func TestBackToTheList(t *testing.T) {
	q := list("abcdef", 1, evening)
	q.setShuffle(true, func(n int, swap func(i, j int)) { swap(0, n-1) })
	says(t, q, "b|fdec")
	q.Add("x")
	q.PlayNow("s", 40*time.Second)
	q.PlayNow("t", 3*time.Second) // the list is still the one that was left
	raw, _ := json.Marshal(q.Save())
	var s Saved
	json.Unmarshal(raw, &s)
	q, _ = Restore(s)
	if a := q.Away(); a == nil || a.Name != "Evening" || a.Songs[a.Pos] != "b" {
		t.Fatalf("%+v", a)
	}
	at, ok := q.Back(0, all)
	if !ok || at != 40*time.Second || q.Away() != nil || q.Origin() != evening {
		t.Fatalf("%v, %v, %+v", at, ok, q.Away())
	}
	says(t, q, "b|xfdec")
	q.SetShuffle(false)
	says(t, q, "b|xcdef")
	if titlesOf(q.Entries()[:q.Pos()]) != "a" {
		t.Error("what was before is gone")
	}

	morning := Origin{ID: "l2", Name: "Morning"}
	q.Replace(keysOf("kl"), 0, morning, 7*time.Second)
	if a := q.Away(); a == nil || a.Name != "Evening" || a.Offset != 7*time.Second {
		t.Fatalf("from list to list: %+v", a)
	}
	if at, _ := q.Back(5*time.Second, all); at != 7*time.Second || q.Away() == nil || q.Away().Name != "Morning" {
		t.Fatalf("and back again: %v %+v", at, q.Away())
	}
	q.Replace(keysOf("kl"), 1, morning, 0) // by its own button
	if q.Away() == nil || q.Away().Name != "Evening" {
		t.Fatalf("%+v", q.Away())
	}
	q.Replace(keysOf("abcdef"), 0, evening, -1) // the other was over; this one is here now
	if q.Away() != nil {
		t.Fatalf("offers what plays: %+v", q.Away())
	}
	q.Replace(keysOf("abc"), 0, evening, 0)
	if q.Away() != nil {
		t.Fatalf("the same list is taken for another: %+v", q.Away())
	}
	q.AddSimilar("s")
	q.Jump(q.Len() - 1)
	q.PlayNow("t", 0)
	if q.Away() != nil {
		t.Fatalf("a list that was over: %+v", q.Away())
	}
}

// Leaving from an added song leads back to the song that would have followed.
func TestBackFromAnAddedSong(t *testing.T) {
	q := list("abc", 0, evening)
	q.Add("x")
	q.Next()
	q.PlayNow("s", 9*time.Second)
	at, _ := q.Back(0, all)
	if at != 0 {
		t.Errorf("at %v", at)
	}
	says(t, q, "b|c")
}

// Songs of the list that aren't known any more are left out.
func TestBackWithoutLostSongs(t *testing.T) {
	for gone, want := range map[string]string{"b": "c|d", "bcd": "a|", "ad": "b|c", "abcd": ""} {
		q := list("abcd", 1, evening)
		q.PlayNow("s", 9*time.Second)
		at, ok := q.Back(0, func(k Key) bool { return !slices.Contains(keysOf(gone), k) })
		if want == "" {
			if ok || now(q) != "s|" || q.Away() != nil {
				t.Errorf("without any: %v, %s", ok, now(q))
			}
			continue
		}
		if says(t, q, want); (at == 0) != slices.Contains(keysOf(gone), "b") {
			t.Errorf("without %s: at %v", gone, at)
		}
	}
}

// Whatever is done, in whatever order: no song is lost or doubled, what was
// added comes first, and the queue can be saved and read again.
func TestQueueHoldsTogether(t *testing.T) {
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 1))
		q := NewQueue()
		next := 0
		fresh := func(n int) (keys []Key) {
			for range n {
				next++
				keys = append(keys, Key(rune(0x4e00+next)))
			}
			return
		}
		var added []uint64 // still to come, in their order
		waited := 0
		lists := []Origin{{ID: "1"}, {ID: "2"}, {Name: "x"}, {}}
		for step := range 80 {
			did := r.IntN(17)
			offset := time.Duration(r.IntN(3)-1) * time.Second
			switch did {
			case 0:
				keys := fresh(r.IntN(6) + 1)
				q.Replace(keys, r.IntN(len(keys)), lists[r.IntN(4)], offset)
			case 1:
				q.PlayNow(fresh(1)[0], offset)
			case 2, 3:
				q.Add(fresh(r.IntN(2) + 1)...)
			case 4:
				q.Append(fresh(1)...)
			case 5:
				q.AddSimilar(fresh(r.IntN(4))...)
			case 6:
				lost := rune(r.IntN(9))
				q.Back(offset, func(k Key) bool { return []rune(k)[0]%9 != lost })
			case 7:
				q.SetShuffle(!q.Shuffled())
			case 8:
				q.Repeat = Repeat(r.IntN(3))
			case 9:
				q.Jump(r.IntN(q.Len() + 1))
			case 10:
				q.Remove(r.IntN(q.Len() + 1))
			case 11:
				q.Previous(0)
			case 12:
				q.Failed()
			case 13:
				raw, _ := json.Marshal(q.Save())
				var s Saved
				if json.Unmarshal(raw, &s) != nil {
					t.Fatal("not read")
				}
				was, away := now(q), q.Away()
				again, ok := Restore(s)
				if !ok || now(again) != was || (again.Away() == nil) != (away == nil) || again.Origin() != q.Origin() || again.Shuffled() != q.Shuffled() {
					t.Fatalf("seed %d, step %d: %s, read again %s", seed, step, was, now(again))
				}
				q, added = again, nil
			case 14:
				before := q.Entries()
				c := q.Copy()
				c.Next()
				c.Failed()
				if !slices.Equal(before, q.Entries()) {
					t.Fatalf("seed %d, step %d: trying a step changes the queue", seed, step)
				}
			case 15:
				q.DropSimilar()
			default:
				o, e := q.PeekEnded()
				if got := q.Ended(); got != o || o == Play && q.At(q.Pos()).ID != e.ID {
					t.Fatalf("seed %d, step %d: it said %v %v and did %v", seed, step, o, e, got)
				}
			}
			fail := func(what string) {
				t.Helper()
				t.Fatalf("seed %d, step %d (%d): %s: %+v at %d", seed, step, did, what, q.Entries(), q.Pos())
			}
			if (q.Len() == 0) != (q.Pos() < 0) || q.Pos() >= q.Len() {
				fail("nowhere")
			}
			ids, sorted := []uint64{}, []uint64{}
			var here []uint64
			waits := 0 // the current one can be an added song whose turn hasn't come
			if q.Len() > 0 && q.At(q.Pos()).Why == Added {
				waits = 1
			}
			for i, e := range q.Entries() {
				ids = append(ids, e.ID)
				if e.Why == Added {
					if here = append(here, e.ID); i != q.Pos()+len(here)-waits {
						fail("an added song isn't next")
					}
				}
			}
			if q.Shuffled() {
				sorted = append(sorted, q.original...)
				slices.Sort(sorted)
				slices.Sort(ids)
				if !slices.Equal(ids, sorted) {
					fail("the order to go back to is another queue's")
				}
			}
			kept := slices.DeleteFunc(slices.Clone(here), func(id uint64) bool { return !slices.Contains(added, id) })
			if did != 0 && did != 1 && did != 6 && !slices.Equal(kept, slices.DeleteFunc(slices.Clone(added), func(id uint64) bool { return !slices.Contains(here, id) })) {
				fail("the added songs changed their order")
			}
			if lost := len(added) - len(kept); did == 7 && lost > 0 || did == 14 && lost > 0 || lost > 1+waited && did != 0 && did != 1 && did != 6 {
				fail("added songs are gone")
			}
			if (did == 0 || did == 1 || did == 6) && len(here) < len(added) {
				fail("added songs are gone")
			}
			added, waited = here, waits
			if a := q.Away(); a != nil && (!a.consistent() || a.same(q.Origin())) {
				fail("a way back that leads nowhere")
			}
			if q.Len() > 0 && q.begins() >= q.Len() {
				fail("it begins nowhere")
			}
		}
	}
}
