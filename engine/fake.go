package engine

import (
	"context"
	"errors"
	"sync"
	"time"

	"afloat/clock"
)

// Fake is a Backend for tests. It behaves as the engine's backend does where the
// adapter depends on it: a start for a stale generation is discarded, a seek
// before anything plays is silently dropped, Stop clears the stream.
//
// Hooks: opens block while a gate is set (SetGate) until a value is sent on
// it; seeks block likewise on a seek gate (SetSeekGate); Stall makes the
// calls that take the speaker lock block, as they do while a decoder waits
// on a stalled pipe. Ending a context is what stopping the
// processes that belong to it does: a blocked open or seek under it fails
// with its error, and ending the playing stream's context ends a stall.
//
// The fake keeps its own clock (Clock), which the player runs by: time moves
// only with Advance and Wait, and the player's polls and waits happen only
// then.
type Fake struct {
	mu         sync.Mutex
	gate       chan struct{}
	seekGate   chan struct{}
	stall      chan struct{}          // non-nil while stalled; closed to end the stall
	OpenErr    error                  // the next open that is released fails with it
	OpenCheck  func(loc string) error // when set, every open that is released fails with what it returns
	Err        error                  // StreamErr
	Lost       error                  // OutputErr
	gen        uint64
	playGen    uint64 // the generation of the stream playing
	playing    bool
	paused     bool
	holdPause  bool // SetPauseWanted's
	heardLate  int  // stalled reads that reached the speaker when released
	Unpaused   int  // starts that began playing, not paused
	drained    bool
	eq         [10]float64
	even       bool
	pos, dur   time.Duration
	clk        *clock.Fake
	polls      int           // PositionAndDuration calls
	hold       chan struct{} // see HoldRead
	stopHold   chan struct{} // see HoldStop
	volume     float64
	Loc        string          // location of the stream that plays
	Seeks      []time.Duration // relative seeks that were applied
	SeekLocs   []string        // the location each of them was applied to
	Opened     []string        // every location whose open began, in order
	openCtx    []context.Context
	seekCtx    []context.Context
	active     int            // opens running now
	Max        int            // most opens ever running at once
	SeekErr    error          // the next seek fails with it
	SeekLand   *time.Duration // the next seek lands here, not at its target (a stream falling back to the position heard)
	seeking    int            // seeks running now
	SeekMax    int            // most seeks ever running at once
	muted      bool           // a cancelled seek left the source muted, as the backend does
	cancelGate chan struct{}

	// Generation publications in call order, guarded by mu.
	generationCalls []GenerationCall
	lookaheadCalls  []string // next-page publications in call order

	// Preparation: preparations block on prepGate as opens do on gate.
	prepGate   chan struct{}
	prepLinger chan struct{}          // see SetPrepLinger
	PrepErr    error                  // the next preparation that is released fails with it
	PrepCheck  func(loc string) error // when set, every preparation released fails with what it returns
	preloadGen uint64
	next       *fakeNext // the armed preparation
	Prepared   []string  // every location whose preparation began, in order
	prepCtx    []context.Context
	prepActive int // preparations running now
	PrepMax    int // most ever running at once
	trans      Transition
	Switches   int // gapless switches made
}

// fakeNext is an armed preparation.
type fakeNext struct {
	loc string
	dur time.Duration
	gen uint64
	ctx context.Context
}

var (
	_ Backend     = (*Fake)(nil)
	_ clock.Clock = (*Fake)(nil)
)

// wait blocks on gate (if any) until a value comes or ctx ends; it reports
// whether ctx ended.
func (f *Fake) wait(ctx context.Context, gate chan struct{}) bool {
	if gate == nil {
		return ctx.Err() != nil
	}
	select {
	case <-gate:
		return ctx.Err() != nil
	case <-ctx.Done():
		return true
	}
}

// stalled blocks while a stall is on.
func (f *Fake) stalled() {
	f.mu.Lock()
	s := f.stall
	f.mu.Unlock()
	if s != nil {
		<-s
	}
}

// GenerationCall records a caller's choice to cut the output or let it drain.
type GenerationCall struct {
	Gen     uint64
	Advance bool
}

func (f *Fake) SetGeneration(g uint64) {
	f.mu.Lock()
	f.gen = g
	f.generationCalls = append(f.generationCalls, GenerationCall{Gen: g})
	f.mu.Unlock()
}

func (f *Fake) AdvanceGeneration(g uint64) {
	f.mu.Lock()
	f.gen = g
	f.generationCalls = append(f.generationCalls, GenerationCall{Gen: g, Advance: true})
	f.mu.Unlock()
}

// GenerationCalls returns the generation publications in call order.
func (f *Fake) GenerationCalls() []GenerationCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]GenerationCall(nil), f.generationCalls...)
}

func (f *Fake) LookAhead(page string) {
	f.mu.Lock()
	f.lookaheadCalls = append(f.lookaheadCalls, page)
	f.mu.Unlock()
}

// LookaheadCalls returns the published pages and clears in call order.
func (f *Fake) LookaheadCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.lookaheadCalls...)
}

func (f *Fake) Play(ctx context.Context, loc string, d, offset time.Duration, g uint64) error {
	f.mu.Lock()
	gate := f.gate
	f.Opened = append(f.Opened, loc)
	f.openCtx = append(f.openCtx, ctx)
	f.active++
	f.Max = max(f.Max, f.active)
	f.mu.Unlock()
	ended := f.wait(ctx, gate)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.active--
	if ended {
		return ctx.Err()
	}
	if f.OpenCheck != nil {
		if err := f.OpenCheck(loc); err != nil {
			return err
		}
	}
	if err := f.OpenErr; err != nil {
		f.OpenErr = nil
		return err
	}
	if g != f.gen {
		return nil // discarded, as the player does
	}
	f.Loc, f.playing, f.paused, f.drained, f.muted = loc, true, f.holdPause, false, false
	f.playGen = g
	if !f.paused {
		f.Unpaused++
	}
	f.pos, f.dur = offset, d
	f.next = nil // a new track drops the armed one, as the player does
	// The stream's processes belong to ctx: ending it ends a stall, as
	// killing them ends a decoder's wait on their pipe.
	context.AfterFunc(ctx, f.Unstall)
	return nil
}

func (f *Fake) Stop() {
	f.stalled()
	f.mu.Lock()
	if h := f.stopHold; h != nil { // this stop waits, the stream still playing
		f.stopHold = nil
		f.mu.Unlock()
		h <- struct{}{} // held
		<-h             // released
		f.mu.Lock()
	}
	defer f.mu.Unlock()
	f.Loc, f.playing, f.paused, f.drained, f.pos = "", false, false, false, 0
	f.next = nil
}

func (f *Fake) Close() { f.Stop() }

func (f *Fake) TogglePause() {
	f.stalled()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.playing {
		f.paused = !f.paused
	}
}

// HeardLate is how many stalled reads reached the speaker when released.
func (f *Fake) HeardLate() int { f.mu.Lock(); defer f.mu.Unlock(); return f.heardLate }

func (f *Fake) SetPauseWanted(p bool) { f.mu.Lock(); f.holdPause = p; f.mu.Unlock() }

func (f *Fake) IsPlaying() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.playing }
func (f *Fake) IsPaused() bool  { f.mu.Lock(); defer f.mu.Unlock(); return f.paused }
func (f *Fake) Drained() bool   { f.mu.Lock(); defer f.mu.Unlock(); return f.drained }

// Seek models the backend's stream seek: if ctx has ended by the time the rebuild is
// done, the rebuild is discarded and ctx's error returned, with the source
// left muted. With a cancel gate set (SetCancelGate), the end of ctx is seen
// only once the gate closes.
func (f *Fake) Seek(ctx context.Context, d time.Duration) error {
	f.mu.Lock()
	gate := f.seekGate
	ended := func() bool { return ctx.Err() != nil }
	if cg := f.cancelGate; cg != nil {
		seen := make(chan struct{})
		context.AfterFunc(ctx, func() { <-cg; close(seen) })
		ended = func() bool {
			select {
			case <-seen:
				return true
			default:
				return false
			}
		}
	}
	f.seeking++
	f.SeekMax = max(f.SeekMax, f.seeking)
	f.seekCtx = append(f.seekCtx, ctx)
	f.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
		}
	}
	f.stalled()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seeking--
	if err := f.SeekErr; err != nil {
		f.SeekErr = nil
		return err
	}
	if !f.playing {
		return nil // dropped, as during the player's first open
	}
	f.muted = true // the old source is muted while the stream rebuilds
	if ended() {
		return ctx.Err() // cancelled: the rebuilt stream is discarded
	}
	f.muted = false
	f.next = nil // the player drops an armed track at a seek
	f.pos = max(0, f.pos+d)
	if l := f.SeekLand; l != nil {
		f.pos, f.SeekLand = *l, nil
	}
	f.Seeks = append(f.Seeks, d)
	f.SeekLocs = append(f.SeekLocs, f.Loc)
	return nil
}

// SetCancelGate makes the seeks begun from now on see the end of their
// context only once gate closes (nil: at once), as a cancellation that lands
// late.
func (f *Fake) SetCancelGate(g chan struct{}) { f.mu.Lock(); f.cancelGate = g; f.mu.Unlock() }

// Muted reports a source left muted by a discarded seek.
func (f *Fake) Muted() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.muted }

func (f *Fake) PositionAndDuration() (time.Duration, time.Duration) {
	f.stalled()
	f.mu.Lock()
	if h := f.hold; h != nil { // this read sees now and answers when released
		f.hold = nil
		pos, dur, playing := f.pos, f.dur, f.playing
		f.mu.Unlock()
		h <- struct{}{} // held
		<-h             // released
		if !playing {
			return 0, 0
		}
		return pos, dur
	}
	defer f.mu.Unlock()
	f.polls++
	if !f.playing {
		return 0, 0
	}
	return f.pos, f.dur
}

func (f *Fake) StreamErr() error    { f.mu.Lock(); defer f.mu.Unlock(); return f.Err }
func (f *Fake) OutputErr() error    { f.mu.Lock(); defer f.mu.Unlock(); return f.Lost }
func (f *Fake) SetVolume(v float64) { f.mu.Lock(); f.volume = v; f.mu.Unlock() }
func (f *Fake) Volume() float64     { f.mu.Lock(); defer f.mu.Unlock(); return f.volume }

func (f *Fake) SetEQBand(band int, db float64) { f.mu.Lock(); f.eq[band] = db; f.mu.Unlock() }
func (f *Fake) SetEven(on bool)                { f.mu.Lock(); f.even = on; f.mu.Unlock() }

func (f *Fake) Peaks(context.Context, string, time.Duration, int) ([]float32, error) {
	return nil, errors.New("the stand-in has no sound")
}

func (f *Fake) printLevels(uint64, string, uint32) PrintLevels { return PrintLevels{} }

// Advance moves the playing position, if a stream plays unpaused, and then
// the fake's clock, forward by d; it returns once the player has done what
// came due meanwhile (see clock.Fake.Advance).
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	if f.playing && !f.paused {
		f.pos += d
	}
	f.mu.Unlock()
	f.Clock().Advance(d)
}

// Wait moves only the fake's clock: time passes, playback doesn't (a stall).
func (f *Fake) Wait(d time.Duration) { f.Clock().Advance(d) }

// Clock is the fake's clock, which starts at the Unix epoch.
func (f *Fake) Clock() *clock.Fake {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.clk == nil {
		f.clk = clock.NewFake(time.Unix(0, 0))
	}
	return f.clk
}

// NewTimer makes a timer on the fake's clock.
func (f *Fake) NewTimer(d time.Duration) clock.Timer { return f.Clock().NewTimer(d) }

// HoldRead makes the next position read take its reading and then wait:
// receiving from the returned channel says it is held, sending releases it.
func (f *Fake) HoldRead() chan struct{} {
	h := make(chan struct{})
	f.mu.Lock()
	f.hold = h
	f.mu.Unlock()
	return h
}

// HoldStop makes the next Stop wait before it stops anything: receiving
// from the returned channel says it is held, sending releases it.
func (f *Fake) HoldStop() chan struct{} {
	h := make(chan struct{})
	f.mu.Lock()
	f.stopHold = h
	f.mu.Unlock()
	return h
}

// Polls is how often the position was read.
func (f *Fake) Polls() int { f.mu.Lock(); defer f.mu.Unlock(); return f.polls }

// Now is the fake's clock: it moves only with Advance and Wait, so
// positions in tests are exact.
func (f *Fake) Now() time.Time { return f.Clock().Now() }

// Finish makes the playing stream run out at its end: an armed preparation
// follows without a gap.
func (f *Fake) Finish() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pos = f.dur
	f.runOut()
}

// RunOut makes the playing stream run out where it is, without an error.
// An armed preparation follows only if that is within 5 s of its length, as
// the player's clean end requires.
func (f *Fake) RunOut() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runOut()
}

func (f *Fake) runOut() {
	n := f.next
	f.next = nil
	if n == nil || f.Err != nil || !f.playing || (f.dur > 0 && f.pos < f.dur-5*time.Second) {
		f.drained = true
		return
	}
	f.trans = Transition{Preload: n.gen, Final: f.pos, Length: f.dur} // with the switch, as the player does
	f.Switches++
	f.Loc, f.pos, f.dur, f.drained, f.muted = n.loc, 0, n.dur, false, false
	context.AfterFunc(n.ctx, f.Unstall)
}

// Break makes the playing stream stop early with err, as a dropped
// connection does. Nothing armed follows it.
func (f *Fake) Break(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.drained, f.Err, f.next = true, err, nil
}

func (f *Fake) BeginPreload() uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.preloadGen++
	return f.preloadGen
}

// errStalePreload is a preparation armed too late, as the player refuses it.
var errStalePreload = errors.New("preload superseded")

func (f *Fake) Preload(ctx context.Context, loc string, d time.Duration, g uint64) error {
	f.mu.Lock()
	gate := f.prepGate
	f.Prepared = append(f.Prepared, loc)
	f.prepCtx = append(f.prepCtx, ctx)
	f.prepActive++
	f.PrepMax = max(f.PrepMax, f.prepActive)
	f.mu.Unlock()
	ended := f.wait(ctx, gate)
	f.mu.Lock()
	linger := f.prepLinger
	f.mu.Unlock()
	if ended && linger != nil { // a backend slow to stop
		<-linger
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prepActive--
	if ended {
		return ctx.Err()
	}
	if f.PrepCheck != nil {
		if err := f.PrepCheck(loc); err != nil {
			return err
		}
	}
	if err := f.PrepErr; err != nil {
		f.PrepErr = nil
		return err
	}
	if g != f.preloadGen || !f.playing || f.next != nil {
		return errStalePreload
	}
	f.next = &fakeNext{loc: loc, dur: d, gen: g, ctx: ctx}
	return nil
}

func (f *Fake) CancelPreload(g uint64) (Transition, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if g == 0 {
		return Transition{}, false
	}
	if f.preloadGen == g {
		f.preloadGen++
	}
	if f.next != nil && f.next.gen == g {
		f.next = nil
		return Transition{}, false
	}
	return f.trans, f.trans.Preload == g
}

func (f *Fake) LastTransition() (Transition, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.trans, f.trans.Preload != 0
}

// SetPrepGate installs (or with nil removes) the gate that holds
// preparations.
func (f *Fake) SetPrepGate(g chan struct{}) { f.mu.Lock(); f.prepGate = g; f.mu.Unlock() }

// SetPrepLinger makes a preparation whose context ends return only once a
// value comes on g (nil: at once), as a backend slow to stop its processes.
func (f *Fake) SetPrepLinger(g chan struct{}) { f.mu.Lock(); f.prepLinger = g; f.mu.Unlock() }

// Armed returns the location of the armed preparation, if one is.
func (f *Fake) Armed() (string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.next == nil {
		return "", false
	}
	return f.next.loc, true
}

// Preps returns the locations whose preparation began, how many run now,
// the most that ran at once, and the contexts they began with.
func (f *Fake) Preps() (prepared []string, active, most int, ctxs []context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Prepared...), f.prepActive, f.PrepMax, append([]context.Context(nil), f.prepCtx...)
}

// Switched returns how many gapless switches were made.
func (f *Fake) Switched() int { f.mu.Lock(); defer f.mu.Unlock(); return f.Switches }

// SetDuration makes the playing stream's length known, as a decoder finds it.
func (f *Fake) SetDuration(d time.Duration) { f.mu.Lock(); f.dur = d; f.mu.Unlock() }

// SeeksOn returns the seeks that were applied to loc.
func (f *Fake) SeeksOn(loc string) []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []time.Duration
	for i, l := range f.SeekLocs {
		if l == loc {
			out = append(out, f.Seeks[i])
		}
	}
	return out
}

// SeekStats returns the most seeks that ran at once.
func (f *Fake) SeekStats() int { f.mu.Lock(); defer f.mu.Unlock(); return f.SeekMax }

// SetGate installs (or with nil removes) the gate that holds opens.
func (f *Fake) SetGate(g chan struct{}) { f.mu.Lock(); f.gate = g; f.mu.Unlock() }

// SetSeekGate installs (or with nil removes) the gate that holds seeks.
func (f *Fake) SetSeekGate(g chan struct{}) { f.mu.Lock(); f.seekGate = g; f.mu.Unlock() }

// Stall starts a stall of the speaker-locked calls; ending the playing
// stream's context, or Unstall, ends it.
func (f *Fake) Stall() { f.mu.Lock(); f.stall = make(chan struct{}); f.mu.Unlock() }

// Unstall ends a stall.
func (f *Fake) Unstall() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.stall != nil {
		// The read in flight completes: what it brings back is heard
		// unless a pause is wanted, the output is paused, or a newer
		// generation has retired the stream's output (the player's).
		if f.playing && !f.paused && !f.holdPause && f.gen == f.playGen {
			f.heardLate++
		}
		close(f.stall)
		f.stall = nil
	}
}

// State returns the location playing, the applied seeks and the pause state.
func (f *Fake) State() (loc string, seeks []time.Duration, paused bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Loc, append([]time.Duration(nil), f.Seeks...), f.paused
}

// Contexts returns the contexts of every open and every seek begun, in
// order.
func (f *Fake) Contexts() (opens, seeks []context.Context) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]context.Context(nil), f.openCtx...), append([]context.Context(nil), f.seekCtx...)
}

// Opens returns the locations whose open began, how many run now and the
// most that ran at once.
func (f *Fake) Opens() (opened []string, active, most int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.Opened...), f.active, f.Max
}
