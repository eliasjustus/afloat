package engine

import (
	"errors"
	"testing"
	"time"

	"afloat/clock"
	"afloat/internal/patient"
)

// realTimers is the fake backend with its clock's time but real timers: the
// player polls and waits on its own, as in Afloat.
type realTimers struct{ *Fake }

func (realTimers) NewTimer(d time.Duration) clock.Timer { return clock.System.NewTimer(d) }

// setup sets up a player that polls the fake every 5 ms of real time.
func setup(t *testing.T) (*Fake, *Player, chan Event) {
	t.Helper()
	f := &Fake{}
	ev := make(chan Event, 16)
	p := New(realTimers{f}, func(e Event) { ev <- e })
	p.SetPoll(5*time.Millisecond, 5*time.Millisecond, 5*time.Millisecond)
	t.Cleanup(p.Close)
	return f, p, ev
}

func next(t *testing.T, ev chan Event) Event {
	t.Helper()
	select {
	case e := <-ev:
		return e
	case <-patient.Context(t, 2*time.Second).Done():
		t.Fatal("no event")
	}
	return Event{}
}

func none(t *testing.T, ev chan Event) {
	t.Helper()
	select {
	case e := <-ev:
		t.Fatalf("unexpected event %+v", e)
	case <-time.After(50 * time.Millisecond):
	}
}

var stream = Source{Location: "https://soundcloud.com/a/b", Duration: 3 * time.Minute}

func TestSeekWhileStreamOpensIsAppliedOncePlaying(t *testing.T) {
	f, p, ev := setup(t)
	gate := make(chan struct{})
	f.SetGate(gate)
	gen := p.Load(stream, 0, false)
	p.SeekTo(p.Gen(), 30*time.Second)
	if got := p.Position().Pos; got != 30*time.Second {
		t.Fatalf("Position while opening = %v, want the pending 30s", got)
	}
	gate <- struct{}{}
	if e := next(t, ev); e.Kind != Started || e.Gen != gen {
		t.Fatalf("event %+v, want Started gen %d", e, gen)
	}
	waitFor(t, func() bool { _, s, _ := f.State(); return len(s) == 1 })
	if _, seeks, _ := f.State(); seeks[0] != 30*time.Second {
		t.Fatalf("seeks %v, want one of +30s", seeks)
	}
	waitFor(t, func() bool { return p.Position().Pos == 30*time.Second })
}

// S8: a stream loaded at an offset (a resume after a retry) opens there:
// its first sample is the one at the offset, with no seek after a start
// at 0:00 (held here, so a start at 0:00 would show).
func TestLoadOffsetForStreamGoesToTheOpen(t *testing.T) {
	f, p, ev := setup(t)
	f.SetSeekGate(make(chan struct{}))
	p.Load(stream, 30*time.Second, false)
	if e := next(t, ev); e.Kind != Started {
		t.Fatalf("event %+v", e)
	}
	if pos, _ := f.PositionAndDuration(); pos != 30*time.Second {
		t.Fatalf("the stream started at %v, want at the 30s offset", pos)
	}
	if got := p.Position().Pos; got != 30*time.Second {
		t.Fatalf("Position = %v, want 30s", got)
	}
}

// A seek asked for while a stream loaded at an offset opens, before or
// after the open read the offset, does not move the open: it opens at the
// offset (never at 0:00), and the seek follows once it plays.
func TestSeekWhileResumingKeepsTheOffset(t *testing.T) {
	for _, when := range []string{"before the open", "during the open"} {
		f, p, ev := setup(t)
		seekGate := make(chan struct{})
		f.SetSeekGate(seekGate)
		gate := make(chan struct{})
		f.SetGate(gate)
		if when == "before the open" {
			f.Stall() // the worker waits in the backend's stop: the open has not begun
		}
		p.Load(stream, 30*time.Second, false)
		if when == "during the open" {
			waitFor(t, func() bool { _, active, _ := f.Opens(); return active == 1 })
		}
		p.SeekTo(p.Gen(), 40*time.Second)
		f.Unstall()
		gate <- struct{}{}
		if e := next(t, ev); e.Kind != Started {
			t.Fatalf("%s: event %+v", when, e)
		}
		if pos, _ := f.PositionAndDuration(); pos != 30*time.Second {
			t.Fatalf("%s: the stream opened at %v, want at the 30s offset", when, pos)
		}
		seekGate <- struct{}{}
		waitFor(t, func() bool { pos, _ := f.PositionAndDuration(); return pos == 40*time.Second })
	}
}

// A stop (end of queue, the sleep timer, a rest) or a close (quit) while a
// read is stalled: what the read brings back once released is not heard.
func TestStopSilencesAStalledRead(t *testing.T) {
	for _, end := range []string{"stop", "close"} {
		f, p, ev := setup(t)
		p.Load(stream, 0, false)
		next(t, ev)
		f.Stall()
		if end == "stop" {
			p.Stop()
			waitFor(t, func() bool { l, _, _ := f.State(); return l == "" })
		} else {
			p.Close()
		}
		if n := f.HeardLate(); n != 0 {
			t.Fatalf("%s: %d stalled reads reached the speaker", end, n)
		}
	}
}

// I1: another track chosen while a read is stalled: the load's new
// generation reaches the backend before the old load's context ends the
// stalled read, so what that read brings back is not heard.
func TestLoadDuringStallSilencesTheStalledRead(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(stream, 0, false)
	next(t, ev)
	f.Stall()
	// A pause and a resume meanwhile: the worker waits behind the stall in
	// the pause, so it is the old load's context that ends the stall.
	p.SetPaused(true)
	p.SetPaused(false)
	p.Load(Source{Location: "/music/b.flac", Duration: time.Minute}, 0, false)
	if e := next(t, ev); e.Kind != Started {
		t.Fatalf("event %+v", e)
	}
	if n := f.HeardLate(); n != 0 {
		t.Fatalf("%d stalled reads of the old track reached the speaker", n)
	}
}

func TestLoadOffsetForFileGoesToTheOpen(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(Source{Location: "/music/a.flac", Duration: time.Minute}, 20*time.Second, false)
	if e := next(t, ev); e.Kind != Started {
		t.Fatalf("event %+v", e)
	}
	if _, seeks, _ := f.State(); len(seeks) != 0 {
		t.Fatalf("seeks %v, want the offset passed to the open", seeks)
	}
	if got := p.Position().Pos; got != 20*time.Second {
		t.Fatalf("Position = %v, want 20s", got)
	}
}

func TestNewerLoadWinsOverLateOpen(t *testing.T) {
	f, p, ev := setup(t)
	gate := make(chan struct{})
	f.SetGate(gate)
	p.Load(Source{Location: "A"}, 0, false)
	genB := p.Load(Source{Location: "B"}, 0, false)
	gate <- struct{}{} // A's open was ended for B; B's goes ahead
	e := next(t, ev)
	if e.Kind != Started || e.Gen != genB {
		t.Fatalf("event %+v, want Started for B (gen %d)", e, genB)
	}
	none(t, ev)
	if loc, _, _ := f.State(); loc != "B" {
		t.Fatalf("playing %q, want B", loc)
	}
}

func TestLateFailureOfCancelledLoadIsIgnored(t *testing.T) {
	f, p, ev := setup(t)
	gate := make(chan struct{})
	f.SetGate(gate)
	p.Load(Source{Location: "A"}, 0, false)
	f.mu.Lock()
	f.OpenErr = errors.New("HTTP Error 404")
	f.mu.Unlock()
	genB := p.Load(Source{Location: "B"}, 0, false)
	gate <- struct{}{} // A's open was ended (and failed) for B; B's takes the error
	// Only B's outcome is reported.
	e := next(t, ev)
	if e.Gen != genB {
		t.Fatalf("event %+v for a cancelled load", e)
	}
	none(t, ev)
}

func TestFailureIsReported(t *testing.T) {
	f, p, ev := setup(t)
	f.OpenErr = errors.New("HTTP Error 404")
	gen := p.Load(stream, 0, false)
	if e := next(t, ev); e.Kind != Failed || e.Gen != gen || e.Err == nil {
		t.Fatalf("event %+v, want Failed", e)
	}
}

func TestPauseWhileOpeningApplies(t *testing.T) {
	f, p, ev := setup(t)
	gate := make(chan struct{})
	f.SetGate(gate)
	p.Load(stream, 0, false)
	p.SetPaused(true)
	gate <- struct{}{}
	next(t, ev)
	if _, _, paused := f.State(); !paused || !p.Paused() {
		t.Fatal("pause during the open was lost")
	}
	p.SetPaused(false)
	waitFor(t, func() bool { _, _, paused := f.State(); return !paused })
}

// S8: a stream loaded paused, or paused while it opens (a retry after the
// network came back), starts paused in the backend: it never plays first
// and pauses after. One resumed while it opens starts playing.
func TestPausedOpenNeverPlays(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(stream, 0, true)
	next(t, ev)
	if _, _, paused := f.State(); !paused || f.Unpaused != 0 {
		t.Fatalf("loaded paused: paused %v, %d starts played", paused, f.Unpaused)
	}

	gate := make(chan struct{})
	f.SetGate(gate)
	p.Load(stream, 0, false)
	p.SetPaused(true)
	gate <- struct{}{}
	next(t, ev)
	if _, _, paused := f.State(); !paused || f.Unpaused != 0 {
		t.Fatalf("paused while opening: paused %v, %d starts played", paused, f.Unpaused)
	}

	p.Load(stream, 0, true)
	p.SetPaused(false)
	gate <- struct{}{}
	next(t, ev)
	if _, _, paused := f.State(); paused || p.Paused() {
		t.Fatal("resumed while opening: the stream stays paused")
	}
}

func TestEndIsReportedOnce(t *testing.T) {
	f, p, ev := setup(t)
	gen := p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	next(t, ev)
	f.Finish()
	if e := next(t, ev); e.Kind != Ended || e.Gen != gen || e.Err != nil {
		t.Fatalf("event %+v, want Ended", e)
	}
	none(t, ev)
}

func TestPausedTrackDoesNotEnd(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	next(t, ev)
	p.SetPaused(true)
	f.Finish()
	none(t, ev)
}

// TestStaleEndIsNotReported: a track that ends after a newer load was asked
// for, while the backend has not stopped it yet, is not reported as ended.
func TestStaleEndIsNotReported(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	next(t, ev)
	gate := make(chan struct{})
	f.SetGate(gate)
	stop := f.HoldStop()
	genB := p.Load(Source{Location: "/b.mp3"}, 0, false)
	<-stop     // the load's stop has not stopped A yet
	f.Finish() // A ends meanwhile
	if !f.IsPlaying() || !f.Drained() {
		t.Fatal("A is not there to end")
	}
	none(t, ev) // polls come every 5 ms
	stop <- struct{}{}
	gate <- struct{}{}
	if e := next(t, ev); e.Gen != genB || e.Kind != Started {
		t.Fatalf("event %+v", e)
	}
}

func TestVolumeClamped(t *testing.T) {
	f, p, _ := setup(t)
	p.SetVolume(10)
	if f.Volume() != MaxVolume {
		t.Fatalf("volume %v, want %v", f.Volume(), MaxVolume)
	}
	p.SetVolume(-80)
	if f.Volume() != MinVolume {
		t.Fatalf("volume %v, want %v", f.Volume(), MinVolume)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not reached")
}

// within fails the test if fn does not return within d.
func within(t *testing.T, d time.Duration, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { fn(); close(done) }()
	select {
	case <-done:
	case <-patient.Context(t, d).Done():
		t.Fatalf("%s blocked", what)
	}
}

// Even while an event callback blocks waiting for the UI loop, the loop
// can call the player to handle a key.
func TestUICallsWhileAnEventWaits(t *testing.T) {
	f := &Fake{}
	entered := make(chan struct{}, 8)
	ev := make(chan Event)
	p := New(realTimers{f}, func(e Event) { entered <- struct{}{}; ev <- e })
	stop := make(chan struct{})
	t.Cleanup(func() {
		go func() {
			for {
				select {
				case <-ev:
				case <-stop:
					return
				}
			}
		}()
		p.Close()
		close(stop)
	})
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	<-entered // Started is waiting for delivery
	within(t, time.Second, "the UI loop", func() {
		p.SetPaused(true)
		p.SeekTo(p.Gen(), time.Second)
		_ = p.Position().Pos
		p.Load(Source{Location: "/b.mp3", Duration: time.Minute}, 0, false)
	})
}

// TestLateSeekDoesNotReachTheNextTrack: a stream seek whose backend call
// begins late, after the owner moved to another track, must not seek it.
func TestLateSeekDoesNotReachTheNextTrack(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(stream, 0, false)
	next(t, ev)
	gate := make(chan struct{})
	f.SetSeekGate(gate)
	p.SeekTo(p.Gen(), 60*time.Second) // its backend call waits at the gate
	time.Sleep(20 * time.Millisecond)
	genB := p.Load(Source{Location: "https://soundcloud.com/a/c", Duration: time.Minute}, 0, false)
	go func() {
		time.Sleep(50 * time.Millisecond)
		select { // the delayed seek now goes ahead, unless it was already ended
		case gate <- struct{}{}:
		case <-time.After(time.Second):
		}
	}()
	for {
		e := next(t, ev)
		if e.Gen == genB {
			if e.Kind != Started {
				t.Fatalf("event %+v", e)
			}
			break
		}
	}
	time.Sleep(80 * time.Millisecond)
	loc, _, _ := f.State()
	seeks := f.SeeksOn("https://soundcloud.com/a/c")
	if loc != "https://soundcloud.com/a/c" || len(seeks) != 0 || p.Position().Pos != 0 {
		t.Fatalf("playing %q with seeks %v at %v: the old seek reached the new track", loc, seeks, p.Position().Pos)
	}
}

// TestRapidLoadsDoNotPileUpOpens: skipping through tracks whose streams are
// still opening ends each superseded open before the next one begins.
func TestRapidLoadsDoNotPileUpOpens(t *testing.T) {
	f, p, ev := setup(t)
	gate := make(chan struct{})
	f.SetGate(gate)
	var last uint64
	for _, loc := range []string{"A", "B", "C", "D"} {
		last = p.Load(Source{Location: loc}, 0, false)
		time.Sleep(5 * time.Millisecond)
	}
	waitFor(t, func() bool { o, _, _ := f.Opens(); return len(o) > 0 && o[len(o)-1] == "D" })
	gate <- struct{}{}
	if e := next(t, ev); e.Gen != last || e.Kind != Started {
		t.Fatalf("event %+v, want Started for D", e)
	}
	if opened, _, most := f.Opens(); most > 1 {
		t.Fatalf("%d opens ran at once (opened %v); superseded ones were not ended first", most, opened)
	}
}

// TestCloseEndsOpensInFlight: after Close no open runs and none begins.
func TestCloseEndsOpensInFlight(t *testing.T) {
	f := &Fake{}
	p := New(realTimers{f}, func(Event) {})
	f.SetGate(make(chan struct{})) // never released
	p.Load(stream, 0, false)
	waitFor(t, func() bool { o, _, _ := f.Opens(); return len(o) == 1 })
	within(t, 2*time.Second, "Close", p.Close)
	p.Load(stream, 0, false)
	time.Sleep(50 * time.Millisecond)
	if opened, active, _ := f.Opens(); active != 0 || len(opened) != 1 {
		t.Fatalf("after Close: %d opens running, opened %v", active, opened)
	}
}

// TestStalledBackendDoesNotBlockTheUI: while the backend's speaker lock is held
// by a decoder waiting on a stalled pipe, every call the UI makes returns,
// and Close ends the stall by stopping the children.
func TestStalledBackendDoesNotBlockTheUI(t *testing.T) {
	f := &Fake{}
	ev := make(chan Event, 16)
	p := New(realTimers{f}, func(e Event) { ev <- e })
	p.SetPoll(5*time.Millisecond, 5*time.Millisecond, 5*time.Millisecond)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	next(t, ev)
	f.Stall()
	time.Sleep(20 * time.Millisecond) // the poller is now stuck too
	within(t, 200*time.Millisecond, "the UI calls", func() {
		_ = p.Position().Pos
		_ = p.Duration()
		_ = p.Paused()
		p.SetPaused(true)
		p.SeekTo(p.Gen(), 10*time.Second)
		p.Load(Source{Location: "/b.mp3"}, 0, false)
		p.Stop()
		p.SetVolume(-10)
	})
	within(t, 2*time.Second, "Close", p.Close)
}

// TestPositionKeptAfterFailure: a stream that breaks off keeps its position,
// and so does a load that fails to open at an offset.
func TestPositionKeptAfterFailure(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	next(t, ev)
	f.Advance(20 * time.Second)
	waitFor(t, func() bool { return p.Position().Pos == 20*time.Second })
	f.Break(errors.New("connection reset"))
	if e := next(t, ev); e.Kind != Ended || e.Err == nil {
		t.Fatalf("event %+v", e)
	}
	if got := p.Position().Pos; got != 20*time.Second {
		t.Fatalf("after the break the position is %v, want 20s", got)
	}
	f.mu.Lock()
	f.OpenErr = errors.New("urlopen error timed out")
	f.mu.Unlock()
	p.Load(stream, 20*time.Second, false)
	if e := next(t, ev); e.Kind != Failed {
		t.Fatalf("event %+v", e)
	}
	if got := p.Position().Pos; got != 20*time.Second {
		t.Fatalf("after a failed open the position is %v, want 20s", got)
	}
}

// TestReplacementStartsDuringAStall: the worker is stuck in a pause while
// the backend's speaker lock is held by a stalled decoder; the next track must
// still start, without Close.
func TestReplacementStartsDuringAStall(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(stream, 0, false)
	next(t, ev)
	f.Stall()
	p.SetPaused(true) // the worker blocks in TogglePause
	time.Sleep(20 * time.Millisecond)
	gen := p.Load(Source{Location: "/b.mp3", Duration: time.Minute}, 0, false)
	select {
	case e := <-ev:
		if e.Gen != gen || e.Kind != Started {
			t.Fatalf("event %+v", e)
		}
	case <-patient.Context(t, time.Second).Done():
		t.Fatal("the next track did not start during the stall")
	}
}

// TestSeeksLatestWins: seeks requested while one rebuilds run one at a time,
// and only the newest of the waiting ones runs.
func TestSeeksLatestWins(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(stream, 0, false)
	next(t, ev)
	gate := make(chan struct{})
	f.SetSeekGate(gate)
	p.SeekTo(p.Gen(), 10*time.Second)
	time.Sleep(20 * time.Millisecond)
	p.SeekTo(p.Gen(), 20*time.Second)
	p.SeekTo(p.Gen(), 30*time.Second)
	time.Sleep(20 * time.Millisecond)
	f.SetSeekGate(nil)
	close(gate)
	waitFor(t, func() bool { pos, _ := f.PositionAndDuration(); return pos == 30*time.Second })
	time.Sleep(30 * time.Millisecond)
	_, seeks, _ := f.State()
	if most := f.SeekStats(); most > 1 || len(seeks) > 2 {
		t.Fatalf("%d seeks ran at once, %d applied (%v): want one at a time, the newest last", most, len(seeks), seeks)
	}
	if pos, _ := f.PositionAndDuration(); pos != 30*time.Second || p.Position().Pos != 30*time.Second {
		t.Fatalf("at %v (reported %v), want 30s", pos, p.Position().Pos)
	}
}

// TestSeekShowsWhereItLanded: a stream seek that could not reach its target
// and played on from the position heard shows that position, not the
// target.
func TestSeekShowsWhereItLanded(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(stream, 0, false)
	next(t, ev)
	heard := 5 * time.Second
	f.mu.Lock()
	f.SeekLand = &heard
	f.mu.Unlock()
	p.SeekTo(p.Gen(), 40*time.Second)
	waitFor(t, func() bool { _, seeks, _ := f.State(); return len(seeks) == 1 })
	time.Sleep(30 * time.Millisecond)
	if got := p.Position().Pos; got < heard || got > heard+time.Second {
		t.Fatalf("position %v after the seek fell back to %v", got, heard)
	}
}

// A failed seek reports the load's failure at the last position heard.
func TestSeekFailureIsReported(t *testing.T) {
	f, p, ev := setup(t)
	gen := p.Load(stream, 0, false)
	next(t, ev)
	f.mu.Lock()
	f.SeekErr = errors.New("yt-dlp seek: urlopen error timed out")
	f.mu.Unlock()
	p.SeekTo(p.Gen(), 40*time.Second)
	if e := next(t, ev); e.Gen != gen || e.Kind != Failed || e.Err == nil {
		t.Fatalf("event %+v, want Failed", e)
	}
	// The place heard before the seek (the start), not the target that was
	// never heard (finding 2026-11-29-failed-seek-keeps-target).
	if got := p.Position().Pos; got != 0 {
		t.Fatalf("position %v, want the place heard before the seek, 0s", got)
	}
}

// TestFailedSeekKeepsTheHeardPosition: a stream that cannot rebuild at
// either the target or the place heard leaves the load at the place heard.
func TestFailedSeekKeepsTheHeardPosition(t *testing.T) {
	f, p, ev := slow(t)
	gen := p.Load(stream, 0, false)
	started(t, ev)
	poll(t, f) // the first poll, before the next 5 s play
	heard, target := 5*time.Second, 95*time.Second
	f.Advance(heard)
	gate := make(chan struct{})
	f.SetSeekGate(gate)
	f.mu.Lock()
	f.SeekErr = errors.New("yt-dlp seek: urlopen error timed out")
	f.mu.Unlock()
	p.SeekTo(gen, target)
	waitFor(t, func() bool { return f.SeekStats() == 1 })
	if h, pos := p.Heard(), p.Position(); h.Pos != target || pos.Pos != target {
		t.Fatalf("during the seek: Heard %v, Position %v, want %v", h.Pos, pos.Pos, target)
	}
	close(gate)
	if e := next(t, ev); e.Gen != gen || e.Kind != Failed || e.Err == nil {
		t.Fatalf("event %+v, want Failed gen %d", e, gen)
	}
	if h, pos := p.Heard(), p.Position(); h.Pos != heard || pos.Pos != heard {
		t.Fatalf("after the failed seek: Heard %v, Position %v, want %v", h.Pos, pos.Pos, heard)
	}
	if got := p.Settle(time.Second).Pos; got != heard {
		t.Fatalf("settled at %v after the failed seek, want %v", got, heard)
	}
}

// A seek requested during opening fails. Its target is kept.
func TestPendingSeekFailureIsReported(t *testing.T) {
	f, p, ev := setup(t)
	gate := make(chan struct{})
	f.SetGate(gate)
	f.SeekErr = errors.New("yt-dlp seek: urlopen error timed out")
	gen := p.Load(stream, 0, false)
	p.SeekTo(gen, 50*time.Second)
	close(gate)
	for {
		e := next(t, ev)
		if e.Kind == Failed {
			break
		}
		if e.Kind != Started {
			t.Fatalf("event %+v", e)
		}
	}
	if got := p.Position().Pos; got != 50*time.Second {
		t.Fatalf("position %v, want 50s", got)
	}
}

// TestStreamErrorNearTheEndIsReported: an error in the last seconds is
// still an error, not a natural end.
func TestStreamErrorNearTheEndIsReported(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	next(t, ev)
	f.Advance(58 * time.Second)
	f.Break(errors.New("connection reset"))
	if e := next(t, ev); e.Kind != Ended || e.Err == nil {
		t.Fatalf("event %+v, want Ended with the error", e)
	}
}

// TestEarlyEndIsReported: a stream that runs out well before its known
// length without an error is reported as broken off.
func TestEarlyEndIsReported(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(stream, 0, false)
	next(t, ev)
	f.Advance(20 * time.Second)
	f.Break(nil)
	if e := next(t, ev); e.Kind != Ended || !errors.Is(e.Err, ErrTruncated) {
		t.Fatalf("event %+v, want Ended with ErrTruncated", e)
	}
}

// TestNewerSeekIsNotCancelledLate: seek B is asked for while A rebuilds.
// B's cancellation of A is held up until A has finished and the runner has
// begun B; when it then lands, it must not discard B (the backend would
// return nil and leave the source muted for good).
func TestNewerSeekIsNotCancelledLate(t *testing.T) {
	f, p, ev := setup(t)
	p.Load(stream, 0, false)
	next(t, ev)
	seekGate, cancelGate := make(chan struct{}), make(chan struct{})
	f.SetSeekGate(seekGate)
	f.SetCancelGate(cancelGate)
	p.SeekTo(p.Gen(), 10*time.Second)
	waitFor(t, func() bool { _, s := f.Contexts(); return len(s) == 1 })
	f.SetCancelGate(nil)              // only A sees cancellation late
	p.SeekTo(p.Gen(), 20*time.Second) // ending A's context releases its seek gate
	waitFor(t, func() bool { _, s := f.Contexts(); return len(s) == 2 })
	close(cancelGate)
	_, seeks, _ := f.State()
	if len(seeks) != 1 || seeks[0] != 10*time.Second {
		t.Fatalf("seeks %v, want A applied with B still waiting", seeks)
	}
	close(seekGate)
	waitFor(t, func() bool { pos, _ := f.PositionAndDuration(); return pos == 20*time.Second && !f.Muted() })
}

// TestOpeningSeekDoesNotOverrideANewerOne: a load at 30 s whose Started
// event is held; a seek to 70 s asked for meanwhile wins over the opening
// seek.
func TestOpeningSeekDoesNotOverrideANewerOne(t *testing.T) {
	f := &Fake{}
	ev := make(chan Event, 1)
	release := make(chan struct{})
	p := New(realTimers{f}, func(e Event) {
		ev <- e
		select {
		case <-release:
		case <-t.Context().Done():
		}
	})
	t.Cleanup(p.Close)
	p.Load(stream, 30*time.Second, false)
	started(t, ev) // the callback is still held
	p.SeekTo(p.Gen(), 70*time.Second)
	close(release)
	waitFor(t, func() bool { pos, _ := f.PositionAndDuration(); return pos == 70*time.Second })
	time.Sleep(50 * time.Millisecond)
	if pos, _ := f.PositionAndDuration(); pos != 70*time.Second || p.Position().Pos != 70*time.Second {
		t.Fatalf("at %v (reported %v), want 70s: the opening seek overrode the newer one", pos, p.Position().Pos)
	}
}

// stepped sets up a player on the fake's clock, which moves only when the
// test moves it, polling every 5 ms.
func stepped(t *testing.T) (*Fake, *Player, chan Event) {
	t.Helper()
	f := &Fake{}
	ev := make(chan Event, 16)
	p := New(f, func(e Event) { ev <- e })
	p.SetPoll(5*time.Millisecond, 5*time.Millisecond, 5*time.Millisecond)
	t.Cleanup(func() { // Close waits on the fake's clock: let it run
		done := make(chan struct{})
		go func() { p.Close(); close(done) }()
		for {
			select {
			case <-done:
				return
			default:
			}
			if !f.Clock().Step() {
				time.Sleep(100 * time.Microsecond)
			}
		}
	})
	return f, p, ev
}

// slow is stepped, polling every 5 ms near a known end and while the length
// is unknown, and otherwise never again after the first poll.
func slow(t *testing.T) (*Fake, *Player, chan Event) {
	f, p, ev := stepped(t)
	p.SetPoll(5*time.Millisecond, 5*time.Millisecond, time.Hour)
	return f, p, ev
}

// soon fails unless a poll is due within 5 ms, once the player waits for it.
func soon(t *testing.T, f *Fake, what string) {
	t.Helper()
	if !f.Clock().AwaitTimer(5 * time.Millisecond) {
		t.Fatalf("no poll due within 5 ms %s", what)
	}
}

// poll lets the poll due within 5 ms happen: the clock moves, playback
// doesn't.
func poll(t *testing.T, f *Fake) {
	t.Helper()
	soon(t, f, "")
	f.Wait(5 * time.Millisecond)
}

func started(t *testing.T, ev chan Event) {
	t.Helper()
	if e := next(t, ev); e.Kind != Started {
		t.Fatalf("got %+v, want Started", e)
	}
}

// ended fails unless the load's end is reported by the poll due within
// 5 ms.
func ended(t *testing.T, f *Fake, ev chan Event, what string) {
	t.Helper()
	soon(t, f, what)
	f.Wait(5 * time.Millisecond)
	select {
	case e := <-ev:
		if e.Kind != Ended {
			t.Fatalf("got %+v, want Ended", e)
		}
	default:
		t.Fatalf("the end was not seen at once %s", what)
	}
}

// TestPollsRarelyFarFromTheEnd: far from a known end the backend is polled
// only every far interval; each poll wakes the process.
func TestPollsRarelyFarFromTheEnd(t *testing.T) {
	f, p, ev := slow(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	started(t, ev)
	poll(t, f) // the first poll
	n := f.Polls()
	f.Wait(100 * time.Millisecond)
	if got := f.Polls(); got != n {
		t.Fatalf("%d polls in 100 ms far from the end", got-n)
	}
}

// TestPollingQuickensBeforeTheEnd: within one load, a poll far from the end
// schedules the next one for when the last seconds begin, and from there the
// end is seen at once.
func TestPollingQuickensBeforeTheEnd(t *testing.T) {
	f, p, ev := slow(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, time.Minute-nearEnd-100*time.Millisecond, false)
	started(t, ev)
	poll(t, f)                        // the first poll: 100 ms before the last seconds
	f.Advance(200 * time.Millisecond) // playback reaches them; the poll due then sees it
	f.Finish()
	ended(t, f, ev, "after polling far from the end")
}

// TestSeekNearTheEndQuickensPolling: a seek into the last seconds, landing
// between two far polls, is polled at once.
func TestSeekNearTheEndQuickensPolling(t *testing.T) {
	f, p, ev := slow(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	started(t, ev)
	poll(t, f)
	p.SeekTo(p.Gen(), time.Minute-100*time.Millisecond)
	waitFor(t, func() bool { _, s, _ := f.State(); return len(s) == 1 })
	soon(t, f, "after a seek near the end") // the seek's poll came, and the next is near
	f.Finish()
	ended(t, f, ev, "after a seek near the end")
}

// TestResumeNearTheEndQuickensPolling: a resume in the last seconds is
// polled at once (while paused, polling is rare).
func TestResumeNearTheEndQuickensPolling(t *testing.T) {
	f, p, ev := slow(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, time.Minute-time.Second, true)
	started(t, ev)
	waitFor(t, func() bool { return f.IsPaused() })
	poll(t, f) // a poll while paused
	p.SetPaused(false)
	waitFor(t, func() bool { return !f.IsPaused() })
	soon(t, f, "after a resume near the end") // the resume's poll came, and the next is near
	f.Finish()
	ended(t, f, ev, "after a resume near the end")
}

// TestUnknownLengthEndIsSeenAtOnce: without a known length the end can come
// at any moment, so polling stays frequent.
func TestUnknownLengthEndIsSeenAtOnce(t *testing.T) {
	f, p, ev := slow(t)
	p.Load(Source{Location: "/a.mp3"}, 0, false)
	started(t, ev)
	poll(t, f)
	f.Finish()
	ended(t, f, ev, "with an unknown length")
}

// TestPositionRunsOnBetweenPolls: between polls the position follows the
// clock, so an action between them is counted where it happened; paused, it
// stays put.
func TestPositionRunsOnBetweenPolls(t *testing.T) {
	f, p, ev := slow(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	started(t, ev)
	poll(t, f) // the first poll, at 0
	n := f.Polls()
	f.Advance(30*time.Second + 50*time.Millisecond)
	if got := p.Position().Pos; got != 30*time.Second+50*time.Millisecond || f.Polls() != n {
		t.Fatalf("position %v after %d polls, want 30.05s without one", got, f.Polls()-n)
	}
	p.SetPaused(true)
	waitFor(t, f.IsPaused)
	f.Advance(5 * time.Second) // the clock goes on; playback doesn't
	if got := p.Position().Pos; got != 30*time.Second+50*time.Millisecond {
		t.Fatalf("position %v while paused, want 30.05s", got)
	}
	if got, _ := f.PositionAndDuration(); got != 30*time.Second+50*time.Millisecond {
		t.Fatalf("the backend played on to %v while paused", got)
	}
}

// TestShownPositionNeverGoesBack: a reading behind the shown time (the
// stream stalled) holds the shown time until playback catches up; Heard is
// the reading.
func TestShownPositionNeverGoesBack(t *testing.T) {
	f, p, ev := slow(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	started(t, ev)
	poll(t, f) // the first poll, at 0
	f.Advance(10 * time.Second)
	f.Wait(2 * time.Second) // a stall: the shown time runs on to 12 s
	if got := p.Position().Pos; got != 12*time.Second {
		t.Fatalf("shown %v, want 12s", got)
	}
	if got := p.Settle(time.Second).Pos; got != 10*time.Second || p.Heard().Pos != 10*time.Second {
		t.Fatalf("settled at %v, heard %v, want the reading 10s", got, p.Heard().Pos)
	}
	if got := p.Position().Pos; got != 12*time.Second {
		t.Fatalf("shown %v after the reading, want it held at 12s", got)
	}
	f.Advance(3 * time.Second) // runs on from the reading: 13 s
	if got := p.Position().Pos; got != 13*time.Second {
		t.Fatalf("shown %v, want 13s", got)
	}
	p.SeekTo(p.Gen(), 5*time.Second) // a seek may go back
	waitFor(t, func() bool { return p.Position().Pos == 5*time.Second })
}

// TestStopRightAfterTheEndLetsTheTailPlay: a stop that follows the end at
// once (the queue ran out) waits until the speaker's buffer has played; a
// stop during playback is immediate.
func TestStopRightAfterTheEndLetsTheTailPlay(t *testing.T) {
	f, p, ev := stepped(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	started(t, ev)
	f.Finish()
	ended(t, f, ev, "")
	p.Stop()
	if !f.Clock().AwaitTimer(speakerBuffer) { // the stop waits
		t.Fatal("the stop does not wait for the speaker's buffer")
	}
	f.Wait(speakerBuffer / 2)
	if !f.IsPlaying() {
		t.Fatal("stopped with the last samples still in the speaker's buffer")
	}
	f.Wait(speakerBuffer / 2)
	waitFor(t, func() bool { return !f.IsPlaying() })

	p.Load(Source{Location: "/b.mp3", Duration: time.Minute}, 0, false)
	started(t, ev)
	p.Stop()
	waitFor(t, func() bool { return !f.IsPlaying() })
}

// TestLateSettleDoesNotUndoASeek: a Settle whose read is held past its wait
// while a seek back runs and lands must not publish its older reading
// afterwards; Heard stays at the seek.
func TestLateSettleDoesNotUndoASeek(t *testing.T) {
	f, p, ev := slow(t)
	p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
	started(t, ev)
	poll(t, f) // the first poll; no more far from the end
	f.Advance(29700 * time.Millisecond)
	if got := p.Settle(time.Second).Pos; got != 29700*time.Millisecond {
		t.Fatalf("settled at %v, want 29.7s", got)
	}
	h := f.HoldRead()
	done := make(chan time.Duration)
	go func() { done <- p.Settle(20 * time.Millisecond).Pos }()
	<-h // the read took 29.7 s and waits
	if !f.Clock().AwaitTimer(20 * time.Millisecond) {
		t.Fatal("Settle does not wait on a timer")
	}
	f.Wait(20 * time.Millisecond) // Settle's wait runs out
	if got := <-done; got != 29700*time.Millisecond {
		t.Fatalf("timed-out Settle gave %v, want the last reading 29.7s", got)
	}
	p.SeekTo(p.Gen(), 27700*time.Millisecond)
	waitFor(t, func() bool { _, s, _ := f.State(); return len(s) == 1 })
	waitFor(t, func() bool {
		return p.Heard().Pos == 27700*time.Millisecond && p.Position().Pos == 27700*time.Millisecond
	})
	h <- struct{}{} // the old read answers now
	time.Sleep(30 * time.Millisecond)
	if got := p.Heard().Pos; got != 27700*time.Millisecond {
		t.Fatalf("heard %v after the late reading, want the seek's 27.7s", got)
	}
}

// TestNoTailWaitForALoadOrClose: right after an end, a new load (the next
// track, or the same one on repeat one) opens without the stop's wait, and
// Close still returns promptly after a stop that waits.
func TestNoTailWaitForALoadOrClose(t *testing.T) {
	f, p, ev := setup(t)
	for _, how := range []string{"manual", "next", "repeat one"} {
		p.Load(Source{Location: "/a.mp3", Duration: time.Minute}, 0, false)
		started(t, ev)
		f.Finish()
		if e := next(t, ev); e.Kind != Ended {
			t.Fatalf("got %+v, want Ended", e)
		}
		src := Source{Location: "/b.mp3", Duration: time.Minute}
		if how == "repeat one" {
			src.Location = "/a.mp3"
		}
		start := time.Now()
		if how == "manual" {
			p.Load(src, 0, false)
		} else {
			p.LoadAfterEnd(src, false)
		}
		started(t, ev)
		if d := time.Since(start); d >= speakerBuffer/2 {
			t.Fatalf("%s took %v after an end", how, d)
		}
		if loc, _, _ := f.State(); loc != src.Location {
			t.Fatalf("%s opened %q, want %q", how, loc, src.Location)
		}
	}
	f.Finish()
	if e := next(t, ev); e.Kind != Ended {
		t.Fatalf("got %+v, want Ended", e)
	}
	p.Stop()
	within(t, time.Second, "Close after a waiting stop", p.Close)
	if f.IsPlaying() {
		t.Fatal("still playing after Close")
	}
}

// How long nothing more of a song comes is known: also while whoever reads the
// place is held up, and never of a song that is paused or only began again.
func TestStillIsTold(t *testing.T) {
	f, p, ev := setup(t)
	still := func(when string, want bool) {
		t.Helper()
		over := patient.For(30 * time.Millisecond) // it is looked at every 5
		time.Sleep(30 * time.Millisecond)
		r := p.Heard()
		for ; r.Still >= 3*time.Second != want && !over(); r = p.Heard() {
			time.Sleep(time.Millisecond)
		}
		if r.Still >= 3*time.Second != want {
			t.Errorf("%s: still for %v at %v", when, r.Still, r.Pos)
		}
	}
	p.Load(stream, 0, false)
	next(t, ev)
	for range 5 {
		f.Wait(time.Second)
		f.Advance(time.Second)
		still("it plays", false)
	}
	f.Wait(4 * time.Second)
	still("nothing comes", true)
	f.Advance(time.Second)
	still("it comes again", false)
	f.Wait(4 * time.Second)
	p.SetPaused(true)
	still("paused", false)
	f.Wait(time.Hour)
	p.SetPaused(false)
	still("it goes on", false)
	f.Advance(time.Second)
	still("and plays", false)
	hold := f.HoldRead()
	<-hold
	f.Wait(4 * time.Second)
	still("the reader is held up", true)
	hold <- struct{}{}
}
