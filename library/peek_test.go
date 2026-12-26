package library

import "testing"

// PeekEnded says what Ended would do, in the same order (repeat one,
// successor, repeat all, autoplay, stop), and changes nothing: not the
// position, not the failure budget.
func TestPeekEndedAgreesWithEndedAndChangesNothing(t *testing.T) {
	for _, c := range []struct {
		name     string
		repeat   Repeat
		autoplay bool
		start    int
	}{
		{"one", RepeatOne, true, 2},
		{"successor", RepeatOff, true, 0},
		{"all wraps", RepeatAll, true, 2},
		{"autoplay", RepeatOff, true, 2},
		{"stop", RepeatOff, false, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			q := queue(3, c.repeat)
			q.Autoplay = c.autoplay
			q.Jump(c.start)
			q.budget = 5 // a failure budget is being counted
			o, e := q.PeekEnded()
			o2, e2 := q.PeekEnded()
			if q.Pos() != c.start || q.budget != 5 || o != o2 || e.ID != e2.ID {
				t.Fatalf("PeekEnded changed the queue: pos %d budget %d", q.Pos(), q.budget)
			}
			got := q.Ended()
			if got != o {
				t.Fatalf("PeekEnded %v, Ended %v", o, got)
			}
			if o == Play {
				if cur, _ := q.Current(); cur.ID != e.ID {
					t.Fatalf("PeekEnded entry %d, Ended made %d current", e.ID, cur.ID)
				}
			} else if e.ID != 0 {
				t.Fatalf("an entry %d for %v", e.ID, o)
			}
			if q.budget != -1 {
				t.Fatal("Ended did not clear the budget")
			}
		})
	}
}
