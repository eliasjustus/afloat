package engine

import (
	"context"
	"testing"
	"time"
)

// done reports whether ctx has ended.
func done(ctx context.Context) bool { return ctx.Err() != nil }

// TestLoadOwnsItsStreamUntilTheNextAction: a load's context lasts while its
// stream plays, and ends at once, from the caller, when the next load, a
// stop or a close comes, even while the worker is stuck behind a stalled
// backend.
func TestLoadOwnsItsStreamUntilTheNextAction(t *testing.T) {
	for _, next := range []string{"load", "stop", "close"} {
		t.Run(next, func(t *testing.T) {
			f, p, ev := setup(t)
			p.Load(stream, 0, false)
			started(t, ev)
			time.Sleep(20 * time.Millisecond)
			opens, _ := f.Contexts()
			if len(opens) != 1 || done(opens[0]) {
				t.Fatal("the playing load's context ended")
			}
			f.Stall()
			p.SetPaused(true) // the worker is stuck in the backend
			time.Sleep(20 * time.Millisecond)
			within(t, 500*time.Millisecond, next, func() {
				switch next {
				case "load":
					p.Load(Source{Location: "/b.mp3"}, 0, false)
				case "stop":
					p.Stop()
				case "close":
					p.Close() // waits for the worker, freed by the end of the context
				}
				if !done(opens[0]) {
					t.Errorf("the old load's context still runs after %s returned", next)
				}
			})
		})
	}
}

// TestNewerSeekEndsTheRunningOne: a seek asked for while another rebuilds
// ends that one's context (its rebuild stops), and not its own; the newest
// lands.
func TestNewerSeekEndsTheRunningOne(t *testing.T) {
	f, p, ev := setup(t)
	gen := p.Load(stream, 0, false)
	started(t, ev)
	gate := make(chan struct{})
	f.SetSeekGate(gate)
	p.SeekTo(p.Gen(), 10*time.Second)
	waitFor(t, func() bool { _, s := f.Contexts(); return len(s) == 1 })
	p.SeekTo(p.Gen(), 20*time.Second)
	_, seeks := f.Contexts()
	if !done(seeks[0]) {
		t.Fatal("the running seek's context still runs after a newer seek")
	}
	waitFor(t, func() bool { _, s := f.Contexts(); return len(s) == 2 }) // the runner went on without the gate
	_, seeks = f.Contexts()
	if done(seeks[1]) {
		t.Fatal("the newest seek's context ended")
	}
	f.SetSeekGate(nil)
	close(gate)
	waitFor(t, func() bool { pos, _ := f.PositionAndDuration(); return pos == 20*time.Second && !f.Muted() })
	waitFor(t, func() bool { _, s := f.Contexts(); return done(s[1]) }) // a landed seek's context is released
	if p.Gen() != gen || p.Position().Pos != 20*time.Second {
		t.Fatalf("at %v, want the newest seek's 20s", p.Position().Pos)
	}
	none(t, ev)
}
