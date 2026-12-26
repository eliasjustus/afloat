package main

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"afloat/library"
)

func (g *giver) hold(c chan struct{}) { g.mu.Lock(); g.holds = c; g.mu.Unlock() }
func (g *giver) was() int             { g.mu.Lock(); defer g.mu.Unlock(); return g.asked }

func (r *trial) soon(what string, is func() bool) {
	r.Helper()
	for end := time.Now().Add(10 * time.Second); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			r.Fatal("not in time: " + what)
		}
	}
}

// A newer one comes by itself, for the next start; not where that is turned
// off, nor for a source that is; and never in the way of the listener.
func TestSourcesRenewThemselves(t *testing.T) {
	r := trialOf(t)
	g := r.giver()
	if _, err := r.now.Add(t.Context(), g.gives(r, "1.0", "", r.key), false); err != nil {
		t.Fatal(err)
	}
	g.gives(r, "1.1", "two", r.key)
	var mu sync.Mutex
	on, told := false, 0
	ctx, end := context.WithCancel(t.Context())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		r.now.renew(ctx, func(id library.Source) bool { mu.Lock(); defer mu.Unlock(); return on && id == library.YouTube }, func() { mu.Lock(); defer mu.Unlock(); told++ })
	}()
	next := func() string { a, _ := r.now.shelf.Here(library.YouTube); return a.Next }
	n := g.was()
	r.now.Renew(true)
	time.Sleep(100 * time.Millisecond)
	if g.was() != n {
		t.Error("asked though its source is off")
	}
	r.now.Renew(false)
	mu.Lock()
	on = true
	mu.Unlock()
	time.Sleep(100 * time.Millisecond)
	if g.was() != n {
		t.Error("asked though that is off")
	}
	holds := make(chan struct{})
	g.hold(holds)
	r.now.Renew(true)
	r.soon("it asks", func() bool { return g.was() > n })
	r.now.Renew(false) // which ends that
	r.soon("it is called off", func() bool { r.now.mu.Lock(); defer r.now.mu.Unlock(); return r.now.callOff == nil })
	n = g.was()
	r.now.Renew(true)
	r.soon("it asks again", func() bool { return g.was() > n })
	began := time.Now()
	if err := r.now.Remove(library.YouTube); err != nil || time.Since(began) > 5*time.Second {
		t.Fatal("the listener waits for it: ", err, time.Since(began))
	}
	close(holds)
	g.hold(nil)
	if _, err := r.now.Add(t.Context(), r.file("youtube", "1.0", "", r.key), false); err != nil {
		t.Fatal(err)
	}
	if err := r.now.Remove(library.YouTube); err != nil {
		t.Fatal(err)
	}
	old := g.gives(r, "1.0", "", r.key)
	if _, err := r.now.Add(t.Context(), old, false); err != nil {
		t.Fatal(err)
	}
	g.gives(r, "1.1", "two", r.key)
	r.now.Renew(true)
	r.soon("1.1 is ready", func() bool { return next() == "1.1" })
	r.finds("one song") // the one that runs goes on
	r.soon("that is told", func() bool { mu.Lock(); defer mu.Unlock(); return told > 0 })
	n = g.was()
	r.now.Renew(true)
	time.Sleep(100 * time.Millisecond)
	if g.was() != n {
		t.Error("asked twice a day")
	}
	end()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("it doesn't end")
	}
	r.starts()
	r.finds("two song")
}

// Turned off before the start it asks nobody. Where nothing can be noted it
// doesn't fetch the same again and again.
func TestSourcesRenewWithRestraint(t *testing.T) {
	r := trialOf(t)
	g := r.giver()
	if _, err := r.now.Add(t.Context(), g.gives(r, "1.0", "", r.key), false); err != nil {
		t.Fatal(err)
	}
	wakes := func() {
		select {
		case r.now.wake <- struct{}{}:
		default:
		}
		time.Sleep(150 * time.Millisecond)
	}
	r.now.leave = true
	n := g.was()
	go r.now.renew(t.Context(), func(library.Source) bool { return true }, func() {})
	if wakes(); g.was() != n {
		t.Error("asked though it was turned off before")
	}
	at := filepath.Join(r.dirs.SourcesFolder(), "youtube")
	if err := os.Chmod(at, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(at, 0o700)
	r.now.Renew(true)
	r.soon("it asks", func() bool { return g.was() > n })
	wakes()
	if in, ok := r.now.shelf.Due(library.YouTube); !ok || in > 0 {
		t.Skip("it could be noted: ", in, ok) // as root
	}
	n = g.was()
	wakes()
	r.now.Renew(true)
	if wakes(); g.was() != n {
		t.Error("asked again and again")
	}
}
