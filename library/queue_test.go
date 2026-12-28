package library

import (
	"testing"
	"time"
)

func queue(n int, r Repeat) *Queue {
	q := NewQueue()
	q.Repeat, q.Autoplay = r, false // the rules without autoplay; autoplay_test.go has its own
	for i := 0; i < n; i++ {
		q.Append(Key(rune('a' + i)))
	}
	return q
}

func TestFirstLaunchDefaults(t *testing.T) {
	q := NewQueue()
	if !q.Autoplay || q.Repeat != RepeatOff || q.Pos() != -1 || q.Len() != 0 {
		t.Fatalf("NewQueue() = autoplay %v repeat %v pos %d len %d", q.Autoplay, q.Repeat, q.Pos(), q.Len())
	}
	if _, ok := q.Current(); ok {
		t.Fatal("empty queue has a current entry")
	}
}

func TestEntriesHaveOwnIdentity(t *testing.T) {
	q := NewQueue()
	tr := Key("same")
	q.Append(tr, tr)
	e := q.Entries()
	if e[0].ID == e[1].ID {
		t.Fatalf("two copies of a track share ID %d", e[0].ID)
	}
	if c, _ := q.Current(); c.ID != e[0].ID {
		t.Fatal("first appended entry is not current")
	}
}

func TestInsertNextPreservesOccurrencesAndUnshuffle(t *testing.T) {
	q := queue(4, RepeatOff)
	q.Jump(1)
	q.setShuffle(true, func(n int, swap func(i, j int)) { swap(0, n-1) })
	current, _ := q.Current()
	before := q.Version()
	q.Add(current.Key)
	q.Append(Key("added last"))
	inserted := q.At(2)
	if kept, _ := q.Current(); kept != current || q.Pos() != 1 || inserted.ID == current.ID ||
		inserted.Key != current.Key || q.Version() != before+2 {
		t.Fatalf("current %v, duplicate %v, entries %v", kept, inserted, q.Entries())
	}
	if got := q.At(3).Key; got != "d" {
		t.Fatalf("existing shuffled order changed: %q, want d", got)
	}
	q.SetShuffle(false)
	if q.At(2) != inserted || q.At(3).Key != "c" || q.At(4).Key != "d" || q.At(5).Key != "added last" {
		t.Fatalf("unshuffle displaced an explicit choice or the older order: %v", q.Entries())
	}
	if q.Next() != Play || q.At(q.Pos()).ID != inserted.ID {
		t.Fatal("Next did not take the inserted occurrence")
	}
}

// step runs op from position start and reports the outcome and new position.
type step struct {
	name    string
	repeat  Repeat
	start   int
	op      func(q *Queue) Outcome
	want    Outcome
	wantPos int
}

func TestQueueRules(t *testing.T) {
	ended := func(q *Queue) Outcome { return q.Ended() }
	next := func(q *Queue) Outcome { return q.Next() }
	prevAt := func(d time.Duration) func(q *Queue) Outcome {
		return func(q *Queue) Outcome { return q.Previous(d) }
	}
	steps := []step{
		// Natural end.
		{"end/off/middle", RepeatOff, 1, ended, Play, 2},
		{"end/off/last", RepeatOff, 2, ended, EndOfQueue, 2},
		{"end/one/middle", RepeatOne, 1, ended, Play, 1},
		{"end/one/last", RepeatOne, 2, ended, Play, 2},
		{"end/all/middle", RepeatAll, 1, ended, Play, 2},
		{"end/all/last", RepeatAll, 2, ended, Play, 0},
		// Next: as natural end, but repeat one doesn't hold.
		{"n/off/middle", RepeatOff, 1, next, Play, 2},
		{"n/off/last", RepeatOff, 2, next, EndOfQueue, 2},
		{"n/one/middle", RepeatOne, 1, next, Play, 2},
		{"n/one/last", RepeatOne, 2, next, EndOfQueue, 2},
		{"n/all/middle", RepeatAll, 1, next, Play, 2},
		{"n/all/last", RepeatAll, 2, next, Play, 0},
		// Previous: restart after more than 3 s, else previous, or restart the first.
		{"p/off/late", RepeatOff, 1, prevAt(3100 * time.Millisecond), Play, 1},
		{"p/off/early", RepeatOff, 1, prevAt(3 * time.Second), Play, 0},
		{"p/off/first", RepeatOff, 0, prevAt(time.Second), Play, 0},
		{"p/one/early", RepeatOne, 2, prevAt(0), Play, 1},
		{"p/one/late", RepeatOne, 2, prevAt(time.Minute), Play, 2},
		{"p/all/first", RepeatAll, 0, prevAt(0), Play, 0}, // no wrap backwards
		{"p/all/late", RepeatAll, 0, prevAt(10 * time.Second), Play, 0},
	}
	for _, s := range steps {
		t.Run(s.name, func(t *testing.T) {
			q := queue(3, s.repeat)
			q.pos = s.start
			if got := s.op(q); got != s.want || q.Pos() != s.wantPos {
				t.Fatalf("outcome %v pos %d, want %v pos %d", got, q.Pos(), s.want, s.wantPos)
			}
		})
	}
}

func TestRestartAfterEndOfQueue(t *testing.T) {
	q := queue(3, RepeatOff)
	q.pos = 2
	if q.Ended() != EndOfQueue {
		t.Fatal("no end of queue")
	}
	if got := q.Restart(); got != Play || q.Pos() != 0 {
		t.Fatalf("Restart() = %v pos %d", got, q.Pos())
	}
}

func TestEmptyQueue(t *testing.T) {
	q := NewQueue()
	for name, op := range map[string]func() Outcome{
		"end": q.Ended, "next": q.Next, "restart": q.Restart,
		"prev": func() Outcome { return q.Previous(0) },
	} {
		if got := op(); got != EndOfQueue || q.Pos() != -1 {
			t.Errorf("%s on empty queue = %v pos %d", name, got, q.Pos())
		}
	}
	if q.Failed() != NothingPlayable {
		t.Error("failure on empty queue is not nothing playable")
	}
}

func TestFailureSkipsLikeNext(t *testing.T) {
	q := queue(3, RepeatOne)
	q.pos = 0
	if got := q.Failed(); got != Play || q.Pos() != 1 {
		t.Fatalf("Failed() under repeat one = %v pos %d, want skip to 1", got, q.Pos())
	}
}

func TestFailureWithNoNextIsNothingPlayable(t *testing.T) {
	q := queue(3, RepeatOff)
	q.pos = 2
	if got := q.Failed(); got != NothingPlayable || q.Pos() != 2 {
		t.Fatalf("Failed() at the last track = %v pos %d", got, q.Pos())
	}
}

func TestFailureBudgetBoundsRepeatAll(t *testing.T) {
	q := queue(3, RepeatAll)
	budget := 3 + RefillBatch
	for i := 1; i < budget; i++ {
		if got := q.Failed(); got != Play {
			t.Fatalf("failure %d = %v, want a skip", i, got)
		}
	}
	if got := q.Failed(); got != NothingPlayable {
		t.Fatalf("failure %d = %v, want nothing playable", budget, got)
	}
}

func TestBudgetClearedByNaturalEndAndPlayKeys(t *testing.T) {
	for name, clear := range map[string]func(q *Queue){
		"end":     func(q *Queue) { q.Ended() },
		"next":    func(q *Queue) { q.Next() },
		"prev":    func(q *Queue) { q.Previous(time.Minute) },
		"restart": func(q *Queue) { q.Restart() },
		"chosen":  func(q *Queue) { q.ClearBudget() },
	} {
		t.Run(name, func(t *testing.T) {
			q := queue(3, RepeatAll)
			for i := 0; i < 10; i++ {
				q.Failed()
			}
			clear(q)
			for i := 1; i < 3+RefillBatch; i++ {
				if got := q.Failed(); got != Play {
					t.Fatalf("after clearing, failure %d = %v", i, got)
				}
			}
		})
	}
}

func TestBudgetNotRaisedByAppending(t *testing.T) {
	q := queue(2, RepeatAll)
	q.Failed() // budget set: 2+15, one spent
	q.Append(Key(""), Key(""), Key(""))
	n := 1 // failures so far, counting the one that stops
	for {
		n++
		if q.Failed() != Play {
			break
		}
	}
	if n != 2+RefillBatch {
		t.Fatalf("stopped after %d failures, want %d", n, 2+RefillBatch)
	}
}
