package clock

import (
	"testing"
	"time"
)

// TestAdvanceWaitsForTheOwner: Advance fires a timer that falls due and
// returns only after its owner has handled the firing and waits again; a
// timer not yet due does not fire.
func TestAdvanceWaitsForTheOwner(t *testing.T) {
	f := NewFake(time.Unix(0, 0))
	handled := 0 // written by the owner, read after Advance: no lock needed if Advance waits
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		tm := f.NewTimer(10 * time.Millisecond)
		defer tm.Stop()
		for {
			select {
			case <-tm.C():
				handled++
				tm.Reset(10 * time.Millisecond)
			case <-stop:
				return
			}
		}
	}()
	if !f.AwaitTimer(10 * time.Millisecond) {
		t.Fatal("the owner does not wait")
	}
	f.Advance(5 * time.Millisecond)
	if handled != 0 {
		t.Fatalf("fired %d times before it was due", handled)
	}
	f.Advance(5 * time.Millisecond)
	if handled != 1 {
		t.Fatalf("fired %d times when due, want once", handled)
	}
	f.Advance(time.Second) // due once by then, set again from now
	if handled != 2 {
		t.Fatalf("fired %d times, want twice", handled)
	}
}

// TestStoppedTimerDoesNotFire: a stopped timer gives nothing, and Step with
// no timer set moves nothing.
func TestStoppedTimerDoesNotFire(t *testing.T) {
	f := NewFake(time.Unix(0, 0))
	tm := f.NewTimer(time.Millisecond)
	tm.Stop()
	f.Advance(time.Second)
	select {
	case <-tm.C():
		t.Fatal("a stopped timer fired")
	default:
	}
	if f.Step() || !f.Now().Equal(time.Unix(1, 0)) {
		t.Fatalf("Step moved the clock to %v with no timer set", f.Now())
	}
}
