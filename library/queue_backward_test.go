package library

import (
	"testing"
	"time"
)

func TestFailedBackwardOpeningUsesQueueOccurrences(t *testing.T) {
	for _, repeat := range []Repeat{RepeatOff, RepeatOne, RepeatAll} {
		q := queue(5, repeat)
		q.Autoplay = true
		q.Jump(4)
		if got := q.Previous(3 * time.Second); got != Play || q.Pos() != 3 {
			t.Fatalf("Previous: %v, %d", got, q.Pos())
		}
		for i := 2; i >= 0; i-- {
			if got := q.Failed(); got != Play || q.Pos() != i {
				t.Fatalf("mode %d: recovery %v at %d, want %d", repeat, got, q.Pos(), i)
			}
		}
		if got := q.Failed(); got != Play || q.Pos() != 4 {
			t.Fatalf("mode %d: past first: %v, %d", repeat, got, q.Pos())
		}
	}
}

func TestBackwardOpeningEndsOnNewIntent(t *testing.T) {
	for name, act := range map[string]func(*Queue){
		"Next": func(q *Queue) { q.Next() }, "end": func(q *Queue) { q.Ended() },
		"jump": func(q *Queue) { q.Jump(0) }, "play": func(q *Queue) { q.ClearBudget() },
		"restart": func(q *Queue) { q.Restart() }, "previous-restarts": func(q *Queue) { q.Previous(4 * time.Second) },
		"replace": func(q *Queue) { q.Replace([]Key{"", "", ""}, 0, Origin{}, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			q := queue(5, RepeatOff)
			q.Jump(4)
			if !q.TurnBack(1) {
				t.Fatal("cover did not select earlier occurrence")
			}
			act(q)
			pos := q.Pos()
			if got := q.Failed(); got != Play || q.Pos() != pos+1 {
				t.Fatalf("new intent recovered to %d (%v), want %d", q.Pos(), got, pos+1)
			}
		})
	}
}

func TestFailedBackwardCoverDoesNotWrapOrRefill(t *testing.T) {
	q := queue(4, RepeatAll)
	q.Autoplay = true
	q.Jump(3)
	if !q.TurnBack(1) || q.TurnBack(2) || q.TurnBack(-1) {
		t.Fatal("cover must choose a valid earlier occurrence")
	}
	if q.Failed() != Play || q.Pos() != 0 || q.Failed() != Play || q.Pos() != 3 {
		t.Fatal("refused pictured occurrence did not recover toward the beginning and then to where it began")
	}
}

func TestBackwardRecoveryReturnsOnce(t *testing.T) {
	q := queue(3, RepeatOff)
	q.Autoplay = false
	q.Jump(1)
	q.Previous(0)
	if q.Failed() != Play || q.Pos() != 1 {
		t.Fatalf("did not return to the song it set out from: %d", q.Pos())
	}
	// That one fails too: onwards by the ordinary rules, never back again.
	if q.Failed() != Play || q.Pos() != 2 || q.Failed() != NothingPlayable {
		t.Fatalf("after the return: %d", q.Pos())
	}
	q.Jump(0)
	q.Previous(0)
	if q.Failed() != NothingPlayable || q.Pos() != 0 {
		t.Fatal("the first song, failing, has nowhere to return to")
	}
}

func TestSongThatOpenedFailsForward(t *testing.T) {
	q := queue(4, RepeatOff)
	q.Jump(2)
	q.Previous(0)
	q.Opened()
	if q.Failed() != Play || q.Pos() != 2 {
		t.Fatalf("a stream breaking later went to %d, want 2", q.Pos())
	}
}
