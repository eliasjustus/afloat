package engine

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"
)

// Songs passed over quickly are never asked for: only the first and the one
// landed on are. A single step, one after a failure and one after a natural
// end do not wait.
func TestQuickLoadsAskOnlyForTheLast(t *testing.T) {
	f, p, ev := setup(t)
	const dwell = 40 * time.Millisecond
	p.SetHurry(time.Hour, dwell)
	song := func(i int) Source {
		return Source{Location: fmt.Sprintf("https://soundcloud.com/a/%d", i), Duration: time.Minute}
	}
	opened := func(want ...int) {
		t.Helper()
		var all []string
		for _, i := range want {
			all = append(all, song(i).Location)
		}
		if got, _, _ := f.Opens(); !slices.Equal(got, all) {
			t.Fatalf("opened %v, want %v", got, all)
		}
	}
	p.Load(song(0), 0, false)
	if e := next(t, ev); e.Kind != Started {
		t.Fatalf("%+v", e)
	}
	var last uint64
	for i := 1; i <= 6; i++ {
		last = p.Load(song(i), 0, false)
	}
	asked := time.Now()
	if e := next(t, ev); e.Kind != Started || e.Gen != last || time.Since(asked) < dwell/2 {
		t.Fatalf("%+v after %v", e, time.Since(asked))
	}
	opened(0, 6)

	// What follows a natural end or a failed opening was not chosen in a hurry.
	at := func(load func()) time.Duration {
		t.Helper()
		began := time.Now()
		load()
		next(t, ev)
		return time.Since(began)
	}
	p.SetHurry(time.Hour, 500*time.Millisecond)
	if took := at(func() { p.LoadAfterEnd(song(8), false) }); took > 250*time.Millisecond {
		t.Fatalf("waited %v after a natural end", took)
	}
	f.mu.Lock()
	f.OpenErr = errors.New("refused")
	f.mu.Unlock()
	if e := next(t, func() chan Event { p.Load(song(9), 0, false); return ev }()); e.Kind != Failed {
		t.Fatalf("%+v", e)
	}
	if took := at(func() { p.Load(song(10), 0, false) }); took > 250*time.Millisecond {
		t.Fatalf("waited %v after a failed opening", took)
	}
	opened(0, 6, 8, 9, 10)

	// Stopped while it waits: it never opens.
	p.Load(song(7), 0, false)
	p.Stop()
	none(t, ev)
	opened(0, 6, 8, 9, 10)
}
