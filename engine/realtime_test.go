package engine

import (
	"testing"
	"time"
)

// Real time at production intervals. The other tests run the player on the
// fake's clock or poll every few milliseconds; these keep the real polling
// intervals and the system clock covered. Each takes under half a second.

// production sets up a player on the system clock with Afloat's polling
// intervals.
func production(t *testing.T) (*Fake, *Player, chan Event) {
	t.Helper()
	f := &Fake{}
	ev := make(chan Event, 16)
	p := New(struct{ Backend }{f}, func(e Event) { ev <- e }) // not a clock: the system's
	t.Cleanup(p.Close)
	return f, p, ev
}

// TestRealTimeEndIsSeenSoonNearTheEnd: in the last seconds the end is seen
// within 100 ms, so the next track follows without a gap.
func TestRealTimeEndIsSeenSoonNearTheEnd(t *testing.T) {
	f, p, ev := production(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, time.Minute-time.Second, false)
	started(t, ev)
	waitFor(t, func() bool { return f.Polls() > 0 }) // the first poll: in the last seconds
	f.Finish()
	select {
	case e := <-ev:
		if e.Kind != Ended {
			t.Fatalf("got %+v, want Ended", e)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("the end was not seen within 100 ms")
	}
}

// TestRealTimePollsRarelyFarFromTheEnd: far from the end no poll follows
// the first one for 300 ms.
func TestRealTimePollsRarelyFarFromTheEnd(t *testing.T) {
	f, p, ev := production(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	started(t, ev)
	waitFor(t, func() bool { return f.Polls() > 0 })
	n := f.Polls()
	time.Sleep(300 * time.Millisecond)
	if got := f.Polls(); got != n {
		t.Fatalf("%d polls in 300 ms far from the end", got-n)
	}
}
