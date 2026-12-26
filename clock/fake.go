package clock

import (
	"sync"
	"time"
)

// Fake is a clock for tests. Its time moves only by Advance or Step, and a
// timer fires only then. It knows when the owner of a timer waits on it (the
// owner reads the timer's channel through C as it waits), so a test that
// moves the time also knows when what that set off is done:
//
//   - Advance fires each timer that falls due once its owner waits on it, and
//     returns when every owner it woke waits again or has stopped its timer.
//
// An owner held up elsewhere (a backend call that blocks) is waited for at
// most Grace of real time; then its timer fires without waiting for it.
type Fake struct {
	mu      sync.Mutex
	now     time.Time
	timers  map[*fakeTimer]bool // set, or fired and its owner not yet back
	changed chan struct{}       // closed and replaced on every change
}

// Grace is how long real time Fake waits for an owner.
const Grace = 2 * time.Second

// NewFake returns a fake clock set to t.
func NewFake(t time.Time) *Fake {
	return &Fake{now: t, timers: map[*fakeTimer]bool{}, changed: make(chan struct{})}
}

type fakeTimer struct {
	f     *Fake
	c     chan time.Time
	at    time.Time
	armed bool // set: not fired or stopped
	waits bool // its owner read C since the timer was last set or fired
	woken bool // fired, and its owner has not read C or stopped it since
}

// quiet: set and waited on, or neither set nor busy with a firing.
func (t *fakeTimer) quiet() bool { return (t.armed && t.waits) || (!t.armed && !t.woken) }

// signal tells waiters something changed; called with mu held.
func (f *Fake) signal() {
	close(f.changed)
	f.changed = make(chan struct{})
}

// track keeps t in the set while it matters; called with mu held.
func (f *Fake) track(t *fakeTimer) {
	if t.armed || t.woken {
		f.timers[t] = true
	} else {
		delete(f.timers, t)
	}
	f.signal()
}

func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

func (f *Fake) NewTimer(d time.Duration) Timer {
	t := &fakeTimer{f: f, c: make(chan time.Time, 1)}
	t.Reset(d)
	return t
}

func (t *fakeTimer) C() <-chan time.Time {
	f := t.f
	f.mu.Lock()
	defer f.mu.Unlock()
	t.waits, t.woken = true, false
	f.track(t)
	return t.c
}

func (t *fakeTimer) Stop() bool {
	f := t.f
	f.mu.Lock()
	defer f.mu.Unlock()
	was := t.armed
	t.armed, t.woken = false, false
	t.drain()
	f.track(t)
	return was
}

func (t *fakeTimer) Reset(d time.Duration) bool {
	f := t.f
	f.mu.Lock()
	defer f.mu.Unlock()
	was := t.armed
	t.drain()
	t.waits, t.woken = false, false
	if d <= 0 { // due at once, as a time.Timer is
		t.armed = false
		t.c <- f.now
	} else {
		t.armed, t.at = true, f.now.Add(d)
	}
	f.track(t)
	return was
}

// drain drops a firing not yet taken: after Stop or Reset none is received,
// as with time.Timer.
func (t *fakeTimer) drain() {
	select {
	case <-t.c:
	default:
	}
}

// fire fires t; called with mu held.
func (f *Fake) fire(t *fakeTimer) {
	t.armed, t.waits, t.woken = false, false, true
	select {
	case t.c <- f.now:
	default:
	}
	f.track(t)
}

// wait waits until cond, checked with mu held, holds, at most Grace; it
// reports whether it held.
func (f *Fake) wait(cond func() bool) bool {
	limit := time.NewTimer(Grace)
	defer limit.Stop()
	for {
		f.mu.Lock()
		ok, ch := cond(), f.changed
		f.mu.Unlock()
		if ok {
			return true
		}
		select {
		case <-ch:
		case <-limit.C:
			return false
		}
	}
}

// firstDue is the set timer that falls due first by now, or nil; called with mu
// held.
func (f *Fake) firstDue() *fakeTimer {
	var first *fakeTimer
	for t := range f.timers {
		if t.armed && !t.at.After(f.now) && (first == nil || t.at.Before(first.at)) {
			first = t
		}
	}
	return first
}

// fireDue fires the timers due by now, earliest first, each once its owner
// waits, and waits for each owner it woke to be back.
func (f *Fake) fireDue() {
	for {
		f.mu.Lock()
		t := f.firstDue()
		f.mu.Unlock()
		if t == nil {
			return
		}
		f.wait(func() bool { return !t.armed || t.waits })
		f.mu.Lock()
		fired := t.armed && !t.at.After(f.now)
		if fired {
			f.fire(t)
		}
		f.mu.Unlock()
		if fired {
			f.wait(t.quiet)
		}
	}
}

// Advance moves the time on by d and fires what falls due.
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.signal()
	f.mu.Unlock()
	f.fireDue()
}

// Step moves the time on to the next set timer and fires it, if every owner
// waits on its timer; it reports whether it did.
func (f *Fake) Step() bool {
	f.mu.Lock()
	var next *fakeTimer
	for t := range f.timers {
		if !t.quiet() {
			f.mu.Unlock()
			return false
		}
		if t.armed && (next == nil || t.at.Before(next.at)) {
			next = t
		}
	}
	if next == nil {
		f.mu.Unlock()
		return false
	}
	if next.at.After(f.now) {
		f.now = next.at
	}
	f.mu.Unlock()
	f.fireDue()
	return true
}

// idle: every set timer is waited on, and no owner is busy with a firing;
// called with mu held.
func (f *Fake) idle() bool {
	for t := range f.timers {
		if !t.quiet() {
			return false
		}
	}
	return true
}

// Waiting is how many set timers are waited on.
func (f *Fake) Waiting() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for t := range f.timers {
		if t.armed && t.waits {
			n++
		}
	}
	return n
}

// AwaitTimer waits, at most Grace, until every owner waits on its timer and
// one of them is set to fire within d from now; it reports whether that
// came.
func (f *Fake) AwaitTimer(d time.Duration) bool {
	return f.wait(func() bool { return f.due(d) })
}

// Due reports that every owner waits on its timer and one of them is set to
// fire within d from now.
func (f *Fake) Due(d time.Duration) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.due(d)
}

// due is Due with mu held.
func (f *Fake) due(d time.Duration) bool {
	if !f.idle() {
		return false
	}
	for t := range f.timers {
		if t.armed && !t.at.After(f.now.Add(d)) {
			return true
		}
	}
	return false
}

// Changed is closed at the next change of the clock or its timers.
func (f *Fake) Changed() <-chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.changed
}
