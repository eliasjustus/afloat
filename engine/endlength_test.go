package engine

import (
	"testing"
	"time"
)

// TestEndReadsTheLengthItEndedAt: the stream shortens its length to where it
// ended (a natural end confirmed short of the listed length) between the
// watcher's position reading and its drain check: the end is still clean,
// and the Ended event carries where it ended and that length.
func TestEndReadsTheLengthItEndedAt(t *testing.T) {
	f, p, ev := stepped(t)
	p.Load(Source{Location: "https://soundcloud.com/a/b", Duration: time.Minute}, 0, false)
	started(t, ev)
	f.Advance(20 * time.Second)
	h := f.HoldRead()
	poll(t, f)
	<-h // the watcher read 20 s of 60 s and waits
	f.SetDuration(20 * time.Second)
	f.RunOut()
	h <- struct{}{}
	e := next(t, ev)
	if e.Kind != Ended || e.Err != nil {
		t.Fatalf("event %+v, want a clean end", e)
	}
	if e.Final != 20*time.Second || e.Length != 20*time.Second {
		t.Fatalf("ended at %v of %v, want 20s of 20s", e.Final, e.Length)
	}
}
