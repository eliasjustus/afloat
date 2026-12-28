package library

import (
	"slices"
	"testing"
)

// TestAutoplayIsRuleFour: with autoplay on, a queue that runs out asks for a
// refill (after repeat one and repeat all), for a natural end, Next and a
// failure alike; Continue then moves to the first new track.
func TestAutoplayIsRuleFour(t *testing.T) {
	for name, op := range map[string]func(q *Queue) Outcome{
		"end": func(q *Queue) Outcome { return q.Ended() }, "next": func(q *Queue) Outcome { return q.Next() },
		"failed": func(q *Queue) Outcome { return q.Failed() },
	} {
		q := queue(2, RepeatOff)
		q.Autoplay = true
		q.pos = 1
		if got := op(q); got != Refill || q.Pos() != 1 {
			t.Fatalf("%s: %v pos %d, want a refill at 1", name, got, q.Pos())
		}
		if got := q.Continue(); got != EndOfQueue || q.Pos() != 1 {
			t.Fatalf("%s: continue without new tracks = %v", name, got)
		}
		q.Append(Key("c"))
		if got := q.Continue(); got != Play || q.Pos() != 2 {
			t.Fatalf("%s: continue = %v pos %d", name, got, q.Pos())
		}
	}
	q := queue(2, RepeatAll)
	q.Autoplay, q.pos = true, 1
	if q.Ended() != Play || q.Pos() != 0 {
		t.Fatal("repeat all did not wrap before autoplay")
	}
	q = queue(2, RepeatOne)
	q.Autoplay, q.pos = true, 1
	if q.Ended() != Play || q.Pos() != 1 {
		t.Fatal("repeat one did not hold before autoplay")
	}
}

// TestFailureBudgetAcrossRefills: the budget set at the first failure
// (queue length plus one batch) is spent across refills and never raised by
// them.
func TestFailureBudgetAcrossRefills(t *testing.T) {
	q := queue(2, RepeatOff)
	q.Autoplay = true
	failures, refills := 0, 0
	for {
		failures++
		o := q.Failed()
		if o == Refill {
			refills++
			q.Append(Key(""), Key(""), Key(""), Key(""), Key("")) // 5 per refill
			o = q.Continue()
		}
		if o != Play {
			if o != NothingPlayable {
				t.Fatalf("stopped with %v", o)
			}
			break
		}
	}
	if failures != 2+RefillBatch || refills != 3 {
		t.Fatalf("%d failures over %d refills, want %d over 3", failures, refills, 2+RefillBatch)
	}
}

// TestReplace: playing a list replaces the queue, starts at the chosen
// track with the ones before it played, and clears the budget.
func TestReplace(t *testing.T) {
	q := queue(3, RepeatOff)
	q.Failed()
	v := q.Version()
	q.Replace([]Key{"x", "y", "z"}, 1, Origin{}, 0)
	if titlesOf(q.Entries()) != "xyz" || q.Pos() != 1 || q.budget != -1 || q.Version() == v {
		t.Fatalf("%q pos %d budget %d", titlesOf(q.Entries()), q.Pos(), q.budget)
	}
	// Shuffled, the upcoming entries are reordered: Replace's shuffle is
	// random, so replace until it has moved one (a shuffle that leaves all
	// four in place would prove nothing about the order kept).
	q.SetShuffle(true)
	list := []Key{"a", "b", "c", "d", "e"}
	for i := 0; ; i++ {
		q.Replace(list, 1, Origin{}, 0)
		if titlesOf(q.Entries()) != "abcde" {
			break
		}
		if i == 100 {
			t.Fatal("the upcoming entries were never reordered")
		}
	}
	if got := titlesOf(q.Entries()); !q.Shuffled() || q.Pos() != 1 || got[:2] != "ab" || !sameLetters(got, "abcde") {
		t.Fatalf("shuffled %q pos %d", got, q.Pos())
	}
	q.SetShuffle(false)
	if titlesOf(q.Entries()) != "abcde" || q.Pos() != 1 {
		t.Fatalf("original order %q pos %d", titlesOf(q.Entries()), q.Pos())
	}
}

// sameLetters reports whether a and b hold the same letters.
func sameLetters(a, b string) bool {
	x, y := []byte(a), []byte(b)
	slices.Sort(x)
	slices.Sort(y)
	return string(x) == string(y)
}
