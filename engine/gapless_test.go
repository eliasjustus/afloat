package engine

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// Tests of gapless preparation, on the fake's clock (stepped): playback and
// polls move only when a test moves them.

var (
	srcA = Source{Location: "https://soundcloud.com/a/a", Duration: time.Minute}
	srcB = Source{Location: "https://soundcloud.com/a/b", Duration: 2 * time.Minute}
	srcC = Source{Location: "https://soundcloud.com/a/c", Duration: 3 * time.Minute}
)

// planFor is a plan of src, as entry, after load gen.
func planFor(gen, entry uint64, src Source) *Plan { return &Plan{Gen: gen, Entry: entry, Src: src} }

// playing loads A and plans B after it; nothing is prepared yet.
func playing(t *testing.T) (*Fake, *Player, chan Event, uint64) {
	t.Helper()
	f, p, ev := stepped(t)
	gen := p.Load(srcA, 0, false)
	started(t, ev)
	if _, ok := p.Prepare(planFor(gen, 2, srcB)); ok {
		t.Fatal("a switch before anything was prepared")
	}
	return f, p, ev, gen
}

// armed is playing, at 55 s: B is prepared and armed.
func armed(t *testing.T) (*Fake, *Player, chan Event, uint64) {
	t.Helper()
	f, p, ev, gen := playing(t)
	f.Advance(55 * time.Second)
	waitArmed(t, f, srcB.Location)
	soon(t, f, "once armed") // the poll that prepared B is done
	return f, p, ev, gen
}

// waitArmed waits until loc is armed, letting the polls due within 5 ms
// happen meanwhile (the clock moves, playback doesn't). A poll a kick set
// off (Prepare's) can run while the test moves playback, read the position
// from before, and leave the next poll due only after the move: on the
// fake clock that poll then waits for the clock to move again.
func waitArmed(t *testing.T, f *Fake, loc string) {
	t.Helper()
	limit := time.Now().Add(2 * time.Second)
	for time.Now().Before(limit) {
		if l, ok := f.Armed(); ok && l == loc {
			return
		}
		if f.Clock().Due(5 * time.Millisecond) {
			f.Wait(5 * time.Millisecond)
		} else {
			time.Sleep(time.Millisecond)
		}
	}
	t.Fatalf("%s not armed", loc)
}

// advancedTo checks that ev is the switch from load from to plan entry.
func advancedTo(t *testing.T, ev Event, from, entry uint64) {
	t.Helper()
	if ev.Kind != Advanced || ev.From != from || ev.Gen <= from || ev.Plan.Entry != entry {
		t.Fatalf("event %+v, want Advanced from %d to entry %d", ev, from, entry)
	}
}

// polled lets the polls due within 5 ms happen until one reports an event,
// and returns it. (A poll the player was kicked to make may have seen it
// already.)
func polled(t *testing.T, f *Fake, ev chan Event) Event {
	t.Helper()
	limit := time.Now().Add(2 * time.Second)
	for time.Now().Before(limit) {
		select {
		case e := <-ev:
			return e
		default:
		}
		if f.Clock().Due(5 * time.Millisecond) {
			f.Wait(5 * time.Millisecond)
		} else {
			time.Sleep(100 * time.Microsecond)
		}
	}
	t.Fatal("no event")
	return Event{}
}

// quiet fails if an event comes over a few polls.
func quiet(t *testing.T, f *Fake, ev chan Event) {
	t.Helper()
	for range 4 {
		f.Wait(5 * time.Millisecond)
	}
	none(t, ev)
}

func TestLookAheadOnlyForStartedGeneration(t *testing.T) {
	f, p, ev := stepped(t)
	gate := make(chan struct{}, 1)
	f.SetGate(gate)
	gen := p.Load(srcA, 0, false)
	if p.LookAhead(gen, srcB.Location) {
		t.Fatal("requested a lookahead before the track started")
	}
	gate <- struct{}{}
	started(t, ev)
	if p.LookAhead(gen-1, srcC.Location) || !p.LookAhead(gen, srcB.Location) {
		t.Fatal("lookahead did not follow the playing generation")
	}
	p.Stop()
	if got := f.LookaheadCalls(); !slices.Equal(got, []string{srcB.Location, ""}) {
		t.Fatalf("backend lookahead calls = %v, want the next page and a clear", got)
	}
}

func TestLookAheadDoesNotDuplicateAnExistingPreparation(t *testing.T) {
	f, p, _, gen := armed(t)
	if !p.LookAhead(gen, srcB.Location) {
		t.Fatal("lookahead did not accept the current generation")
	}
	if got := f.LookaheadCalls(); len(got) != 0 {
		t.Fatalf("backend got an extra lookahead for the prepared page: %v", got)
	}
}

// E1: the next stream is prepared within prepLead of a known end, not
// before; at the end it follows without a load, reported as one Advanced
// event with where the first ended; the new load then plays and ends as
// any.
func TestPreparedStreamFollowsWithoutALoad(t *testing.T) {
	f, p, ev, gen := playing(t)
	f.Advance(50 * time.Second)
	poll(t, f)
	if prepared, _, _, _ := f.Preps(); len(prepared) != 0 {
		t.Fatalf("prepared %v 10 s before the end", prepared)
	}
	f.Advance(5 * time.Second)
	waitArmed(t, f, srcB.Location)
	f.Finish()
	e := polled(t, f, ev)
	advancedTo(t, e, gen, 2)
	if e.Final != time.Minute || e.Length != time.Minute || e.Plan.Src != srcB {
		t.Fatalf("switch %+v, want A ended at 1m of 1m and B", e)
	}
	if opened, _, _ := f.Opens(); len(opened) != 1 {
		t.Fatalf("opened %v: B was loaded", opened)
	}
	if loc, _, _ := f.State(); loc != srcB.Location || p.Gen() != e.Gen || p.Duration() != 2*time.Minute {
		t.Fatalf("playing %q as load %d of %v", loc, p.Gen(), p.Duration())
	}
	if pos := p.Position().Pos; pos != 0 {
		t.Fatalf("position %v right after the switch", pos)
	}
	f.Advance(2 * time.Minute)
	f.Finish()
	if e2 := polled(t, f, ev); e2.Kind != Ended || e2.Gen != e.Gen || e2.Err != nil {
		t.Fatalf("event %+v, want B's end", e2)
	}
}

// A local file follows without a load as a stream does.
func TestPreparedFileFollowsWithoutALoad(t *testing.T) {
	a := Source{Location: "/music/a.flac", Duration: time.Minute}
	b := Source{Location: "/music/b.flac", Duration: 2 * time.Minute}
	f, p, ev := stepped(t)
	gen := p.Load(a, 0, false)
	started(t, ev)
	p.Prepare(planFor(gen, 2, b))
	f.Advance(55 * time.Second)
	waitArmed(t, f, b.Location)
	f.Finish()
	advancedTo(t, polled(t, f, ev), gen, 2)
	if loc, _, _ := f.State(); loc != b.Location {
		t.Fatalf("playing %q after the switch", loc)
	}
}

// The intermittent failure of TestPreparedStreamFollowsWithoutALoad, gated:
// a poll that a kick set off reads the position (50 s) and is held there
// while playback moves to 55 s. It then sets its next poll after the move;
// waitArmed lets that poll happen, which prepares.
func TestKickedPollDuringAMoveStillPrepares(t *testing.T) {
	f, p, _, gen := playing(t)
	f.Advance(50 * time.Second)
	poll(t, f)
	hold := f.HoldRead()
	p.Prepare(planFor(gen, 2, srcB)) // unchanged: only a kick
	<-hold                           // the kicked poll has read 50 s
	f.Advance(5 * time.Second)       // its timer is stopped: nothing fires
	hold <- struct{}{}
	waitArmed(t, f, srcB.Location)
}

// Unknown lengths keep the end as it was: nothing is prepared.
func TestNoPreparationForAnUnknownLength(t *testing.T) {
	f, p, ev := stepped(t)
	gen := p.Load(Source{Location: "https://soundcloud.com/a/x"}, 0, false)
	started(t, ev)
	p.Prepare(planFor(gen, 2, srcB))
	for range 20 {
		f.Advance(time.Minute)
	}
	f.Finish()
	if e := polled(t, f, ev); e.Kind != Ended {
		t.Fatalf("event %+v, want Ended", e)
	}
	if prepared, _, _, _ := f.Preps(); len(prepared) != 0 {
		t.Fatalf("prepared %v for an unknown length", prepared)
	}
}

// E2, a new plan: invalidation first, the old preparation is withdrawn (its
// context ends) and the new one prepared; nothing follows a plan of
// nothing.
func TestNewPlanReplacesThePreparation(t *testing.T) {
	f, p, ev, gen := armed(t)
	if _, ok := p.Prepare(planFor(gen, 3, srcC)); ok {
		t.Fatal("a switch reported")
	}
	_, _, _, ctxs := f.Preps()
	if ctxs[0].Err() == nil {
		t.Fatal("B's preparation still owns its processes")
	}
	waitArmed(t, f, srcC.Location)
	f.Finish()
	advancedTo(t, polled(t, f, ev), gen, 3)
	if loc, _, _ := f.State(); loc != srcC.Location {
		t.Fatalf("playing %q, want C", loc)
	}

	f2, p2, ev2, gen2 := armed(t)
	p2.Prepare(nil)
	if _, ok := f2.Armed(); ok {
		t.Fatal("still armed after a plan of nothing")
	}
	f2.Finish()
	if e := polled(t, f2, ev2); e.Kind != Ended || e.Gen != gen2 {
		t.Fatalf("event %+v, want A's end", e)
	}
	if f2.Switched() != 0 {
		t.Fatal("switched to B")
	}
}

// E2, a new plan, the switch first: the switch stands, comes back from
// Prepare, and is not reported again.
func TestNewPlanAfterTheSwitchReturnsIt(t *testing.T) {
	f, p, ev, gen := armed(t)
	f.Finish() // the backend switches; no poll has seen it
	e, ok := p.Prepare(planFor(gen, 3, srcC))
	if !ok {
		t.Fatal("the switch was not returned")
	}
	advancedTo(t, e, gen, 2)
	if p.Gen() != e.Gen {
		t.Fatalf("load %d, want %d", p.Gen(), e.Gen)
	}
	quiet(t, f, ev)
	if prepared, _, _, _ := f.Preps(); len(prepared) != 1 {
		t.Fatalf("prepared %v: C was prepared after the switch", prepared)
	}
}

// E2/E4, the switch first: what is adopted is the record the backend
// returned with the switch, with where A ended.
func TestSwitchIsAdoptedWithItsOwnRecord(t *testing.T) {
	f, p, ev, gen := armed(t)
	f.Finish()
	e, ok := p.Prepare(planFor(gen, 3, srcC))
	if !ok {
		t.Fatal("the switch was not returned")
	}
	advancedTo(t, e, gen, 2)
	if e.Final != time.Minute || e.Length != time.Minute {
		t.Fatalf("adopted A's end as %v of %v, want 1m of 1m", e.Final, e.Length)
	}
	quiet(t, f, ev)
}

// TakeSwitch and the watcher race to adopt one complete switch; with the
// watcher first, gated inside TakeSwitch after it read the preparation,
// TakeSwitch still returns the watcher's switch. With TakeSwitch first,
// the watcher adopts nothing more.
func TestTakeSwitchRacesTheWatcher(t *testing.T) {
	t.Run("watcher first", func(t *testing.T) {
		f, p, ev, gen := armed(t)
		f.Finish()
		var seen Event
		afterCapture = func() { seen = polled(t, f, ev) } // the watcher adopts here
		defer func() { afterCapture = nil }()
		e, ok := p.TakeSwitch(gen)
		if !ok || e != seen {
			t.Fatalf("TakeSwitch %+v %v, want the watcher's %+v", e, ok, seen)
		}
		advancedTo(t, e, gen, 2)
		quiet(t, f, ev)
	})
	t.Run("TakeSwitch first", func(t *testing.T) {
		f, p, ev, gen := armed(t)
		f.Finish()
		e, ok := p.TakeSwitch(gen)
		if !ok {
			t.Fatal("not taken")
		}
		advancedTo(t, e, gen, 2)
		quiet(t, f, ev)
		if p.Gen() != e.Gen {
			t.Fatalf("load %d, want %d", p.Gen(), e.Gen)
		}
	})
}

// A pause and the switch, both orders: the pause is for the track that
// plays after the switch, and the backend is paused.
func TestPauseAndSwitchBothOrders(t *testing.T) {
	t.Run("adopted first", func(t *testing.T) {
		f, p, ev, gen := armed(t)
		f.Finish()
		advancedTo(t, polled(t, f, ev), gen, 2)
		p.SetPaused(true)
		waitFor(t, f.IsPaused)
		if loc, _, _ := f.State(); loc != srcB.Location {
			t.Fatalf("paused %q", loc)
		}
	})
	t.Run("pause first", func(t *testing.T) {
		f, p, ev, gen := armed(t)
		f.Finish()
		p.SetPaused(true) // finds the switch and adopts it
		advancedTo(t, next(t, ev), gen, 2)
		waitFor(t, f.IsPaused)
		if loc, _, _ := f.State(); loc != srcB.Location || !p.Paused() {
			t.Fatalf("paused %q (wanted %v)", loc, p.Paused())
		}
		quiet(t, f, ev)
	})
}

// TakeSwitch hands over a switch already made, adopted or not, once.
func TestTakeSwitch(t *testing.T) {
	f, p, ev, gen := armed(t)
	if _, ok := p.TakeSwitch(gen); ok {
		t.Fatal("a switch before the end")
	}
	f.Finish() // made, not yet seen
	e, ok := p.TakeSwitch(gen)
	if !ok {
		t.Fatal("the switch made was not taken")
	}
	advancedTo(t, e, gen, 2)
	if e.Final != time.Minute || p.Gen() != e.Gen {
		t.Fatalf("switch %+v, load %d", e, p.Gen())
	}
	if e2, ok := p.TakeSwitch(gen); !ok || e2 != e {
		t.Fatal("the adopted switch is not handed over again")
	}
	quiet(t, f, ev)

	f2, p2, ev2, gen2 := armed(t)
	f2.Finish()
	e3 := polled(t, f2, ev2) // the watcher adopted it
	if e4, ok := p2.TakeSwitch(gen2); !ok || e4 != e3 {
		t.Fatalf("TakeSwitch after the watcher adopted: %+v %v", e4, ok)
	}
}

// E2, a pause: invalidation first, it withdraws the preparation; a resume
// prepares again. While it is being prepared, a pause ends its context.
func TestPauseWithdrawsAndResumePreparesAgain(t *testing.T) {
	f, p, ev, gen := armed(t)
	p.SetPaused(true)
	if _, ok := f.Armed(); ok {
		t.Fatal("armed while paused")
	}
	waitFor(t, f.IsPaused)
	p.SetPaused(false)
	waitFor(t, func() bool { return !f.IsPaused() })
	poll(t, f)
	waitArmed(t, f, srcB.Location)
	f.Finish()
	advancedTo(t, polled(t, f, ev), gen, 2)

	f2, p2, _, _ := playing(t)
	gate := make(chan struct{})
	f2.SetPrepGate(gate)
	f2.Advance(55 * time.Second)
	waitFor(t, func() bool { _, active, _, _ := f2.Preps(); return active == 1 })
	p2.SetPaused(true)
	_, _, _, ctxs := f2.Preps()
	if ctxs[0].Err() == nil {
		t.Fatal("a pause left the preparation running")
	}
	waitFor(t, func() bool { _, active, _, _ := f2.Preps(); return active == 0 })
	if _, ok := f2.Armed(); ok {
		t.Fatal("armed after the pause")
	}
}

// E2, a pause, the switch first: the switch is reported once, and the pause
// is for the track it switched to.
func TestPauseAfterTheSwitch(t *testing.T) {
	f, p, ev, gen := armed(t)
	f.Finish()
	p.SetPaused(true)
	advancedTo(t, next(t, ev), gen, 2)
	waitFor(t, f.IsPaused)
	if loc, _, _ := f.State(); loc != srcB.Location || !p.Paused() {
		t.Fatalf("playing %q, paused %v", loc, p.Paused())
	}
	quiet(t, f, ev)
}

// E2, a seek back out of the last seconds withdraws the preparation and
// nothing is prepared again; a seek within them prepares again once it has
// landed.
func TestSeekWithdrawsThePreparation(t *testing.T) {
	f, p, ev, gen := armed(t)
	p.SeekTo(p.Gen(), 10*time.Second)
	if _, ok := f.Armed(); ok {
		t.Fatal("armed after a seek")
	}
	waitFor(t, func() bool { return len(f.SeeksOn(srcA.Location)) == 1 })
	for range 4 {
		poll(t, f)
	}
	if prepared, _, _, _ := f.Preps(); len(prepared) != 1 {
		t.Fatalf("prepared %v after a seek back", prepared)
	}
	f.Finish()
	if e := polled(t, f, ev); e.Kind != Ended || e.Gen != gen {
		t.Fatalf("event %+v, want A's end", e)
	}

	f2, p2, ev2, gen2 := armed(t)
	p2.SeekTo(p2.Gen(), 57*time.Second)
	waitFor(t, func() bool { return len(f2.SeeksOn(srcA.Location)) == 1 })
	poll(t, f2)
	waitFor(t, func() bool { prepared, _, _, _ := f2.Preps(); return len(prepared) == 2 })
	waitArmed(t, f2, srcB.Location)
	f2.Finish()
	advancedTo(t, polled(t, f2, ev2), gen2, 2)
}

// E2, a seek, the switch first: the switch is adopted first and reported
// once, and the seek, meant for the track that ended, is dropped (I3): it
// moves neither that track nor the one the switch made current.
func TestSeekAfterTheSwitchIsDropped(t *testing.T) {
	f, p, ev, gen := armed(t)
	f.Finish()
	if p.SeekTo(gen, 10*time.Second) {
		t.Fatal("a seek for the track that ended was taken")
	}
	adv := next(t, ev)
	advancedTo(t, adv, gen, 2)
	quiet(t, f, ev)
	if seeks := append(f.SeeksOn(srcA.Location), f.SeeksOn(srcB.Location)...); len(seeks) != 0 {
		t.Fatalf("seeks %v applied after the switch", seeks)
	}
	if p.Position().Pos >= 10*time.Second {
		t.Fatalf("position %v: the dropped seek shows", p.Position().Pos)
	}
	// One for the track the switch made current goes to it.
	if !p.SeekTo(adv.Gen, 10*time.Second) {
		t.Fatal("a seek for the current track was dropped")
	}
	waitFor(t, func() bool { return len(f.SeeksOn(srcB.Location)) == 1 })
}

// A load withdraws the preparation, also after the switch: then nothing is
// reported, and the load plays.
func TestLoadEndsThePreparation(t *testing.T) {
	for _, switched := range []bool{false, true} {
		f, p, ev, _ := armed(t)
		if switched {
			f.Finish()
		}
		genC := p.Load(srcC, 0, false)
		_, _, _, ctxs := f.Preps()
		if ctxs[0].Err() == nil {
			t.Fatalf("switched %v: B's context still runs", switched)
		}
		if e := next(t, ev); e.Kind != Started || e.Gen != genC {
			t.Fatalf("switched %v: event %+v, want C's start", switched, e)
		}
		quiet(t, f, ev)
		if loc, _, _ := f.State(); loc != srcC.Location {
			t.Fatalf("switched %v: playing %q", switched, loc)
		}
	}
}

// E3: a preparation that fails is not reported and not retried for the
// same plan; the track ends as before, for the caller to open what follows.
// A new plan is tried.
func TestFailedPreparationFallsBackToTheEnd(t *testing.T) {
	f, p, ev, gen := playing(t)
	f.PrepErr = errors.New("ERROR: HTTP Error 404: Not Found")
	f.Advance(55 * time.Second)
	waitFor(t, func() bool { prepared, active, _, _ := f.Preps(); return len(prepared) == 1 && active == 0 })
	for range 10 {
		poll(t, f)
	}
	if prepared, _, _, _ := f.Preps(); len(prepared) != 1 {
		t.Fatalf("prepared %v: retried", prepared)
	}
	none(t, ev)
	p.Prepare(planFor(gen, 3, srcC))
	waitArmed(t, f, srcC.Location)
	p.Prepare(planFor(gen, 2, srcB)) // B again: its failure stands
	for range 4 {
		poll(t, f)
	}
	if prepared, _, _, _ := f.Preps(); len(prepared) != 2 {
		t.Fatalf("prepared %v", prepared)
	}
	f.Finish()
	if e := polled(t, f, ev); e.Kind != Ended || e.Gen != gen || e.Err != nil {
		t.Fatalf("event %+v, want A's clean end", e)
	}
}

// E3: a stream that breaks off, or runs out well before its length, is not
// followed by the prepared one; its end is reported as before, and the
// preparation's context ends.
func TestBrokenEndIsNotFollowed(t *testing.T) {
	for name, end := range map[string]func(f *Fake){
		"error": func(f *Fake) { f.Break(errors.New("connection reset by peer")) },
		"truncated": func(f *Fake) { // at 55 s of 10 min
			f.mu.Lock()
			f.dur = 10 * time.Minute
			f.runOut()
			f.mu.Unlock()
		},
	} {
		f, _, ev, gen := armed(t)
		end(f)
		e := polled(t, f, ev)
		if e.Kind != Ended || e.Gen != gen || e.Err == nil {
			t.Fatalf("%s: event %+v, want A's end with an error", name, e)
		}
		if f.Switched() != 0 {
			t.Fatalf("%s: switched", name)
		}
		_, _, _, ctxs := f.Preps()
		if ctxs[0].Err() == nil {
			t.Fatalf("%s: the preparation still runs", name)
		}
	}
}

// E8: only one preparation is in the backend at a time: a dropped one that
// is slow to stop is waited for before the next begins.
func TestOnePreparationAtATime(t *testing.T) {
	f, p, _, gen := playing(t)
	gate, linger := make(chan struct{}), make(chan struct{})
	f.SetPrepGate(gate)
	f.SetPrepLinger(linger)
	f.Advance(55 * time.Second)
	waitFor(t, func() bool { _, active, _, _ := f.Preps(); return active == 1 })
	p.Prepare(planFor(gen, 3, srcC))
	p.Prepare(planFor(gen, 4, srcB))
	for range 4 {
		poll(t, f)
	}
	if prepared, active, most, _ := f.Preps(); len(prepared) != 1 || active != 1 || most != 1 {
		t.Fatalf("prepared %v, %d running, at most %d", prepared, active, most)
	}
	close(linger)
	f.SetPrepGate(nil)
	waitArmed(t, f, srcB.Location)
	if prepared, _, most, _ := f.Preps(); len(prepared) != 2 || most != 1 {
		t.Fatalf("prepared %v, at most %d at once", prepared, most)
	}
}

// E8: close ends a preparation in flight and returns; nothing stays armed.
func TestCloseEndsThePreparation(t *testing.T) {
	f, p, _, _ := playing(t)
	gate := make(chan struct{})
	f.SetPrepGate(gate)
	f.Advance(55 * time.Second)
	waitFor(t, func() bool { _, active, _, _ := f.Preps(); return active == 1 })
	done := make(chan struct{})
	go func() { p.Close(); close(done) }()
	for {
		select {
		case <-done:
			// Close waits a bounded time, which the stepped clock may cut
			// short; the preparation's context has ended by then, and it
			// returns.
			if _, _, _, ctxs := f.Preps(); ctxs[0].Err() == nil {
				t.Fatal("after close the preparation still owns its processes")
			}
			waitFor(t, func() bool { _, active, _, _ := f.Preps(); return active == 0 })
			return
		default:
		}
		if !f.Clock().Step() {
			time.Sleep(100 * time.Microsecond)
		}
	}
}

// E4: a reading taken after the switch, before it was seen, is not taken
// for the old track's position: Settle keeps the last reading of A, and the
// switch says where A ended.
func TestSettleAfterTheSwitchKeepsTheOldTrack(t *testing.T) {
	f, p, ev, gen := armed(t)
	before := p.Heard().Pos
	f.Finish()
	if got := p.Settle(time.Second).Pos; got != before {
		t.Fatalf("Settle after the switch = %v, want A's %v", got, before)
	}
	e := polled(t, f, ev)
	advancedTo(t, e, gen, 2)
	if e.Final != time.Minute {
		t.Fatalf("A ended at %v", e.Final)
	}
}
