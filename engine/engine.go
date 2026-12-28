// Package engine is Afloat's sound engine: the backend (backend.go), which
// looks a stream up, fetches it, has a decoder decode it and plays the
// samples, and the Player, an adapter over it that the rest of Afloat uses.
//
// The adapter adds what the backend leaves to its caller:
//   - One generation per load, so a stream that finishes opening after a
//     newer action is discarded.
//   - A pending seek and pause that apply once a stream plays (the backend
//     drops a seek during the first open).
//   - An end-of-track event from Drained().
//   - Calls that never block the caller. A backend call may wait on the
//     output's speaker lock, which a read stalled on a stream can hold
//     (a seek or a stop takes it). So every backend
//     call runs on the adapter's own goroutines; the caller only reads state
//     the adapter keeps and queues requests.
//   - Every load has a context that lasts as long as the load: its open and
//     everything the stream runs (yt-dlp, ffmpeg) belong to it. Cancelling
//     never waits on the backend first: Load, Stop and Close end the old
//     load's context at once, from the caller, which stops its processes
//     and so ends a decoder blocked on their pipe; a worker stuck in a pause
//     or seek behind the speaker lock goes on. Then, on the worker, the
//     backend is stopped and the superseded opens and seeks are waited for
//     before the new stream opens.
//   - Seeks have their own identity and context: one rebuild runs at a time,
//     a newer seek ends the context of the one running, and of the seeks
//     asked for meanwhile only the newest runs next. A failed seek is
//     reported as a failure of the load, at the place heard before the seek
//     or at the pending offset for a seek asked for during opening.
//   - Gapless preparation (gapless.go): the caller publishes what follows
//     the current load (Prepare); about prepLead before a known end, while
//     it plays, the adapter prepares it, and the backend switches to it
//     without a gap when the current track runs out cleanly. That is
//     reported as one Advanced event.
package engine

import (
	"context"
	"errors"
	"sync"
	"time"

	"afloat/clock"
)

// Backend is what the adapter drives: Open's, or Fake in tests. The
// processes an open starts belong to its context and run until it ends; a
// seek's context stops the seek until it has landed.
type Backend interface {
	// SetGeneration makes generation current: a start for an
	// older one is discarded, and a new one silences the stream playing,
	// also what a read stalled on it brings back. It never waits on the
	// speaker, so the caller's goroutine may call it.
	SetGeneration(generation uint64)
	// AdvanceGeneration does not retire the output after a natural
	// end; the next Stop plays the buffered tail out.
	AdvanceGeneration(generation uint64)
	// Play opens location (Source.Location) at offset: its first sample is
	// the one at offset.
	Play(ctx context.Context, location string, knownDuration, offset time.Duration, generation uint64) error
	// LookAhead starts looking the following page up, or clears it for an
	// empty page. It returns without waiting for the helper or the speaker.
	LookAhead(page string)
	// Poise opens a page that Play may be asked for next, which then has its
	// sound at once, or lets go of it for another or an empty one, and then
	// looks those near it up. It returns without waiting.
	Poise(page string, knownDuration time.Duration, near ...string)
	// Preparation of the next track (see gapless.go): BeginPreload gives a
	// preload generation; Preload opens a track under ctx, which owns
	// it from then on, and arm it for a gapless switch if that generation
	// is still current; CancelPreload withdraws it, without waiting for
	// the speaker, and reports whether the switch to it already happened;
	// LastTransition is the last switch.
	BeginPreload() uint64
	Preload(ctx context.Context, location string, knownDuration time.Duration, generation uint64) error
	CancelPreload(generation uint64) (Transition, bool)
	LastTransition() (Transition, bool)
	Stop()
	Close()
	TogglePause()
	// SetPauseWanted sets the pause wanted, at once: while it is set
	// nothing more is heard, also from a read under way, and a stream that
	// starts playing starts paused. TogglePause still pauses the output. It
	// never waits on the speaker, so the caller's goroutine may call it.
	SetPauseWanted(paused bool)
	IsPlaying() bool
	IsPaused() bool
	Drained() bool
	Seek(ctx context.Context, d time.Duration) error // relative; opens the stream anew there
	PositionAndDuration() (time.Duration, time.Duration)
	StreamErr() error
	// OutputErr is why the output stopped by itself (it wraps
	// ErrOutputLost): nothing plays then until the next Play or resume.
	OutputErr() error
	SetVolume(db float64)
	Volume() float64
	SetEQBand(band int, db float64)
	SetEven(on bool) // songs are turned to one loudness (loudness.go)
	// Peaks reads a whole song without playing it (see Player.Peaks).
	Peaks(ctx context.Context, location string, known time.Duration, rate int) ([]float32, error)
	printLevels(generation uint64, location string, after uint32) PrintLevels
}

// Volume range in dB (the engine's).
const (
	MinVolume = -50.0
	MaxVolume = 6.0
)

// Source is what to play.
type Source struct {
	Location string        // a page's address, or a file's absolute path
	Duration time.Duration // known length, 0 if unknown
}

// Kind of an Event.
type Kind int

const (
	Started  Kind = iota // the stream plays (or is paused, if a pause was pending)
	Failed               // the stream could not be opened, or the sound output was lost while it played (ErrOutputLost, at Final); Err says why
	Ended                // the stream ran out; Err is set if it broke off early
	Advanced             // the stream ran out and the prepared one followed without a gap
)

// ErrTruncated is an Ended event's error when the stream ran out well
// before its known length without saying why.
var ErrTruncated = errors.New("stream ended before its length")

// Event reports what happened to the load with generation Gen.
//
// Advanced is the end of load From and the start of load Gen, which plays
// Plan: From ran out at Final, of length Length. Ended also carries where
// the stream ran out and its length then (0: unknown).
type Event struct {
	Gen  uint64
	Kind Kind
	Err  error

	From          uint64
	Plan          Plan
	Final, Length time.Duration
}

// Player plays one source at a time.
type Player struct {
	b      Backend
	notify func(Event)
	near   time.Duration // backend polling in the last seconds of a known length
	poll   time.Duration // backend polling while the length is unknown
	far    time.Duration // backend polling otherwise, and the most Position runs ahead of a poll
	clk    clock.Clock
	wait   time.Duration // how long Close waits for the backend
	hurry  time.Duration // SetHurry
	dwell  time.Duration

	mu        sync.Mutex
	gen       uint64
	load      context.Context    // the current load's: its open and stream belong to it
	endLoad   context.CancelFunc // ends load
	endSeek   context.CancelFunc // ends the running seek's context
	src       Source
	opening   bool
	started   bool          // the current load plays: opened, not ended, failed or stopped
	seek      time.Duration // pending seek target while opening
	hasSeek   bool
	openAt    time.Duration // the load's offset: a stream opens there
	loadSeek  bool          // the pending seek is still the load's offset (no SeekTo since)
	seeking   bool          // a seek is asked for or running; Position reads its target
	seekingTo time.Duration // the newest seek's target
	seekID    uint64        // identity of the newest seek
	seekRun   bool          // the seek runner is running
	paused    bool          // wanted pause state
	pos, dur  time.Duration // last position read from the backend (or seeked or loaded to), and length
	posAt     time.Time     // when pos was read
	movedAt   time.Time     // since when it is that, or was to go on from there
	posSeq    uint64        // counts changes of pos, so a reading begun before one is dropped
	shown     time.Duration // the most Position returned since the last load or seek
	moving    bool          // pos advances with the clock: playing, not paused, at the last poll
	kick      chan struct{} // makes the current load's watcher poll now
	settling  bool          // a Settle's backend read is running
	endedGen  uint64        // the last load whose stream ran out, and when that was seen
	endedAt   time.Time
	closed    bool
	chosenAt  time.Time     // the last Load by hand; zero once its opening failed
	plan      *Plan         // what follows the current load, as last published
	prep      *prepJob      // the preparation under way or armed; nil if none
	prepRun   int           // preparations still in the backend, also dropped ones
	holds     int           // while above 0, no preparation begins
	failedAt  Plan          // the last plan whose preparation failed
	adv       Event         // the last switch adopted
	ops       []func() bool // backend requests in order; one returning true ends the worker
	wake      chan struct{}
	done      chan struct{}

	lookingAhead bool // the window published a page, guarded by mu

	inflight sync.WaitGroup // opens and stream seeks running in the backend
	preps    sync.WaitGroup // preparations running in the backend
}

// New returns a Player over b. notify receives every event, from the
// adapter's goroutines; it may block until the caller takes the event.
// The player runs by the system clock, or by the backend's if it is a
// clock.Clock, as the test fake is.
func New(b Backend, notify func(Event)) *Player {
	p := &Player{b: b, notify: notify,
		near: 20 * time.Millisecond, poll: 100 * time.Millisecond, far: 500 * time.Millisecond,
		clk: clock.System, wait: 3 * time.Second,
		wake: make(chan struct{}, 1), done: make(chan struct{})}
	p.load, p.endLoad = context.WithCancel(context.Background())
	if c, ok := b.(clock.Clock); ok {
		p.clk = c
	}
	go p.work()
	return p
}

// SetPoll sets how often the backend is polled: near a known end, while the
// length is unknown, and otherwise. Tests use it; call it before the first
// Load.
func (p *Player) SetPoll(near, unknown, far time.Duration) {
	p.near, p.poll, p.far = near, unknown, far
}

// SetHurry makes a Load that follows another within `within` wait for
// `dwell` before it asks for its stream, so that songs passed over quickly
// are never asked for. The first Load, one after a natural end and one after
// a failed opening do not wait. Call it before the first Load.
func (p *Player) SetHurry(within, dwell time.Duration) { p.hurry, p.dwell = within, dwell }

// poke makes the current load's watcher poll now; called with mu held.
func (p *Player) poke() {
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

// enqueue queues a backend request; it never blocks. After Close nothing
// more is queued.
func (p *Player) enqueue(op func() bool) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.push(op)
	p.mu.Unlock()
}

// push appends op and wakes the worker; called with mu held.
func (p *Player) push(op func() bool) {
	p.ops = append(p.ops, op)
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

func (p *Player) work() {
	defer close(p.done)
	for {
		p.mu.Lock()
		for len(p.ops) == 0 {
			p.mu.Unlock()
			<-p.wake
			p.mu.Lock()
		}
		op := p.ops[0]
		p.ops = p.ops[1:]
		p.mu.Unlock()
		if op() {
			return
		}
	}
}

// current reports whether gen is the current load.
func (p *Player) current(gen uint64) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return gen == p.gen && !p.closed
}

// Load starts playing src at offset, paused if paused is set, and returns
// the load's generation. The stream opens in the background and reports
// Started or Failed. Any earlier load is cancelled.
func (p *Player) Load(src Source, offset time.Duration, paused bool) uint64 {
	return p.loadSource(src, offset, paused, false)
}

// LoadAfterEnd starts src after a natural end, preserving the previous
// track's buffered tail. Manual track changes use Load.
func (p *Player) LoadAfterEnd(src Source, paused bool) uint64 {
	return p.loadSource(src, 0, paused, true)
}

func (p *Player) loadSource(src Source, offset time.Duration, paused, naturalEnd bool) uint64 {
	p.mu.Lock()
	if p.closed {
		defer p.mu.Unlock()
		return p.gen
	}
	p.gen++
	gen := p.gen
	job, tok := p.takePrep(false)
	p.plan = nil
	// A manual load retires the old output before ending its context,
	// so nothing a stalled read brings back is heard. After a natural
	// end, the backend instead lets the buffered tail play out.
	if naturalEnd {
		p.b.AdvanceGeneration(gen)
	} else {
		p.b.SetGeneration(gen)
	}
	p.newLoad()
	load := p.load
	var dwell time.Duration
	if p.hurry > 0 && !naturalEnd {
		now := p.clk.Now()
		if !p.chosenAt.IsZero() && now.Sub(p.chosenAt) < p.hurry {
			dwell = p.dwell
		}
		p.chosenAt = now
	}
	p.src, p.opening, p.started = src, true, false
	p.seek, p.hasSeek, p.loadSeek, p.openAt = offset, offset > 0, offset > 0, offset
	p.seeking, p.paused = false, paused
	p.b.SetPauseWanted(paused)
	p.pos, p.dur, p.moving, p.kick, p.shown = offset, src.Duration, false, nil, offset
	p.posSeq++
	p.mu.Unlock()
	p.drop(job, tok)
	p.enqueue(func() bool {
		p.cancel()
		if p.current(gen) { // otherwise a newer request follows
			p.inflight.Add(1)
			go p.open(gen, load, src, dwell)
		}
		return false
	})
	return gen
}

// newLoad ends the current load's context, which stops everything it runs
// at once, and makes the next one; called with mu held, right after the
// generation changed. Ending a context never waits.
func (p *Player) newLoad() {
	p.endLoad()
	p.load, p.endLoad = context.WithCancel(context.Background())
}

// cancel ends whatever the backend plays or opens: run on the worker.
func (p *Player) cancel() {
	p.mu.Lock()
	gen := p.gen
	p.mu.Unlock()
	p.b.SetGeneration(gen)
	p.b.Stop()
	p.inflight.Wait() // the opens and seeks of ended loads; they return once stopped
}

func (p *Player) open(gen uint64, load context.Context, src Source, dwell time.Duration) {
	defer p.inflight.Done()
	if dwell > 0 {
		t := p.clk.NewTimer(dwell)
		select {
		case <-t.C():
		case <-load.Done(): // passed over, or stopped
		}
		t.Stop()
		if load.Err() != nil {
			return
		}
	}
	// A stream opens at the load's offset (a resume after a retry), so its
	// opening is never heard, also when a seek was asked for since (it
	// follows once the stream plays); a pending seek that is still the
	// load's offset is done by the open.
	p.mu.Lock()
	offset := time.Duration(0)
	if p.gen == gen {
		offset = p.openAt
		if p.hasSeek && p.loadSeek {
			p.hasSeek = false
		}
	}
	p.mu.Unlock()
	err := p.b.Play(load, src.Location, src.Duration, offset, gen)

	p.mu.Lock()
	if gen != p.gen || p.closed { // a newer request won; it stops this stream
		p.mu.Unlock()
		return
	}
	p.opening = false
	if err != nil {
		p.chosenAt = time.Time{} // what follows was not chosen in a hurry
		p.mu.Unlock()
		p.notify(Event{Gen: gen, Kind: Failed, Err: err})
		return
	}
	p.started, p.movedAt = true, p.clk.Now()
	// A pending seek becomes the newest seek now, before the load shows as
	// started: one asked for after this point is newer and wins.
	var opening uint64
	if p.hasSeek {
		p.seekID++
		opening = p.seekID
		p.seeking, p.seekingTo, p.hasSeek = true, p.seek, false
	}
	p.mu.Unlock()
	// The pending pause and the opening seek go through the worker, in order
	// with any later request.
	p.enqueue(func() bool {
		p.mu.Lock()
		if gen != p.gen || !p.started {
			p.mu.Unlock()
			return false
		}
		paused := p.paused
		p.mu.Unlock()
		// It started as the wanted pause was then (SetPauseWanted); one
		// asked for since is applied now.
		if paused != p.b.IsPaused() {
			p.b.TogglePause()
		}
		if opening != 0 {
			p.mu.Lock()
			// Only if it is still the newest and no runner took it up already.
			if gen == p.gen && p.started && p.seekID == opening && !p.seekRun {
				p.seekRun = true
				p.inflight.Add(1)
				go p.runSeeks(gen, opening)
			}
			p.mu.Unlock()
		}
		p.mu.Lock()
		kick := make(chan struct{}, 1)
		if gen == p.gen {
			p.kick = kick
		}
		p.mu.Unlock()
		go p.watch(gen, kick)
		p.notify(Event{Gen: gen, Kind: Started})
		return false
	})
}

// nearEnd is how close to a known end the backend is polled often, so the
// next track follows without a gap.
const nearEnd = 2 * time.Second

// watch keeps the position of generation gen and reports its end. Each poll
// wakes the process, so far from a known end it polls every far interval
// (Position runs on with the clock in between), from nearEnd before the end
// every near interval, and while the length is unknown every poll interval.
// The first poll comes soon after the start, and a kick (a seek landing, a
// resume) brings the next one forward.
func (p *Player) watch(gen uint64, kick chan struct{}) {
	t := p.clk.NewTimer(p.near)
	defer t.Stop()
	for {
		select {
		case <-t.C():
		case <-kick:
			t.Stop()
		}
		p.mu.Lock()
		if gen != p.gen || p.closed {
			p.mu.Unlock()
			return
		}
		from := p.mark()
		p.mu.Unlock()
		pos, dur := p.b.PositionAndDuration()
		playing, paused, drained, lost := p.b.IsPlaying(), p.b.IsPaused(), p.b.Drained(), p.b.OutputErr()
		// A switch to the prepared track is read after the position: if it
		// happened before that reading, it is seen here.
		switched := p.switched()
		switch left := dur - pos; {
		case dur <= 0:
			t.Reset(p.poll)
		case paused:
			t.Reset(p.far)
		case left <= nearEnd:
			t.Reset(p.near)
		case left <= prepLead:
			t.Reset(min(p.far, left-nearEnd))
		default:
			t.Reset(min(p.far, left-prepLead))
		}
		p.mu.Lock()
		if gen != p.gen || !p.started {
			p.mu.Unlock()
			return
		}
		if job := p.prep; switched != nil && job != nil && job.token == switched.Preload && job.plan.Gen == gen {
			p.prep = nil
			ev, next, kick := p.adopt(job, *switched)
			p.mu.Unlock()
			p.notify(ev)
			go p.watch(next, kick)
			return
		}
		if lost != nil {
			p.started, p.moving = false, false
			if !p.seeking && p.mark() == from {
				p.pos = pos
				p.posSeq++
			}
			job, tok := p.takePrep(false)
			final, length := p.pos, p.dur
			if p.seeking {
				final = p.seekingTo
			}
			p.mu.Unlock()
			p.drop(job, tok)
			p.notify(Event{Gen: gen, Kind: Failed, Err: lost, Final: final, Length: length})
			return
		}
		if p.seeking || p.mark() != from {
			// The old position until the rebuilt stream lands; and a seek or
			// another reading since this one began makes it stale.
			p.mu.Unlock()
			continue
		}
		if playing {
			p.moves(pos)
			p.pos, p.posAt = pos, p.clk.Now()
			p.posSeq++
			p.moving = !paused && !p.paused
			if dur > 0 {
				p.dur = dur
			}
		}
		if !playing || paused || !drained {
			p.considerPrep(gen, playing && !paused, pos, dur)
			p.mu.Unlock()
			continue
		}
		p.started = false
		p.endedGen, p.endedAt = gen, p.clk.Now()
		job, tok := p.takePrep(false) // nothing follows a stream that ran out
		p.mu.Unlock()
		p.drop(job, tok)
		// Read where it ended again, now that it has: the stream may have
		// set its length to where its audio ended (a natural end short of
		// the listed length) after the reading above.
		if end, length := p.b.PositionAndDuration(); length > 0 {
			pos, dur = end, length
		}
		ev := Event{Gen: gen, Kind: Ended, Err: p.b.StreamErr(), Final: pos, Length: dur}
		if ev.Err == nil && dur > 0 && pos < dur-5*time.Second {
			ev.Err = ErrTruncated
		}
		p.notify(ev)
		return
	}
}

// Gen is the current load's generation.
func (p *Player) Gen() uint64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.gen
}

// Stop ends playback of the current load without a new one.
func (p *Player) Stop() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	// Nothing more is heard from now: also not what a read stalled in the
	// backend brings back before the stop gets to it (a later load sets
	// its own pause).
	p.b.SetPauseWanted(true)
	// Right after a stream ran out, its last samples are still in the
	// speaker's buffer; stopping now would cut them off.
	var tail time.Duration
	naturalEnd := p.endedGen == p.gen
	if naturalEnd {
		tail = speakerBuffer - p.clk.Now().Sub(p.endedAt)
	}
	p.gen++
	p.setLookAhead("")
	if naturalEnd {
		// Publish before the worker's SetGeneration: the same
		// generation must leave the ended track's output alive to drain.
		p.b.AdvanceGeneration(p.gen)
	}
	job, tok := p.takePrep(false)
	p.plan = nil
	p.newLoad()
	p.opening, p.started, p.hasSeek, p.seeking = false, false, false, false
	p.mu.Unlock()
	p.drop(job, tok)
	p.enqueue(func() bool {
		if tail > 0 {
			t := p.clk.NewTimer(tail)
			<-t.C()
			t.Stop()
		}
		p.cancel()
		return false
	})
}

// Close stops playback and releases the audio device. It first stops the
// child processes, which ends a decoder stalled on its pipe, and waits a
// bounded time for the backend.
func (p *Player) Close() {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return
	}
	p.closed = true
	p.setLookAhead("")
	p.b.SetPauseWanted(true) // nothing more is heard, as for Stop
	p.gen++
	job, tok := p.takePrep(false)
	p.plan = nil
	p.newLoad()
	p.opening, p.started = false, false
	p.push(func() bool {
		p.cancel()
		p.preps.Wait()
		p.b.Close()
		return true
	})
	p.mu.Unlock()
	p.drop(job, tok)
	t := p.clk.NewTimer(p.wait)
	defer t.Stop()
	select {
	case <-p.done:
	case <-t.C():
	}
}

// SetPaused pauses or resumes. While a stream opens, it applies once it plays.
func (p *Player) SetPaused(paused bool) {
	p.mu.Lock()
	p.position()     // the display stops where it is now
	p.moving = false // until a poll sees it play
	if p.paused && !paused {
		p.movedAt = p.clk.Now()
	}
	p.paused = paused
	p.b.SetPauseWanted(paused) // heard no more from now, whatever the worker waits on
	var job *prepJob
	var tok uint64
	if paused { // nothing is prepared while paused
		job, tok = p.takePrep(false)
	}
	p.mu.Unlock()
	// A switch that has already happened stands: the pause is for the
	// track it switched to.
	p.withdraw(job, tok)
	p.mu.Lock()
	started := p.started
	p.mu.Unlock()
	if !started {
		return
	}
	// The wanted state goes to whatever load plays when this runs: also one
	// a gapless switch made current meanwhile (a load sets its own, and an
	// opening one takes it once it plays).
	p.enqueue(func() bool {
		p.mu.Lock()
		want, ok := p.paused, p.started
		p.mu.Unlock()
		if ok && p.b.IsPlaying() && p.b.IsPaused() != want {
			p.b.TogglePause()
		}
		if ok && !want { // resumed: poll now, the end may be near
			p.mu.Lock()
			p.poke()
			p.mu.Unlock()
		}
		return false
	})
}

// Paused reports the wanted pause state.
func (p *Player) Paused() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.paused
}

// Opening reports a stream that is still opening.
func (p *Player) Opening() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.opening
}

// SeekTo moves load gen, the one the caller means, to pos, and reports
// whether it will: a seek for a load no longer current is dropped. While the
// stream opens, the seek waits until it plays.
func (p *Player) SeekTo(gen uint64, pos time.Duration) bool {
	pos = max(0, pos)
	p.mu.Lock()
	if gen != p.gen || p.closed {
		p.mu.Unlock()
		return false
	}
	if p.opening {
		p.seek, p.hasSeek, p.loadSeek, p.pos, p.shown = pos, true, false, pos, pos
		p.posSeq++
		p.mu.Unlock()
		return true
	}
	job, tok := p.takePrep(true) // held until the seek is asked for
	p.mu.Unlock()
	// A switch that has already happened is adopted first, and reported:
	// then gen has ended, and the seek, meant for it, is dropped.
	p.withdraw(job, tok)
	ok := p.requestSeek(gen, pos)
	if job != nil {
		p.mu.Lock()
		p.holds--
		p.mu.Unlock()
	}
	return ok
}

// requestSeek asks for a seek of the playing load gen to pos, and reports
// whether gen is still the playing load. It becomes the
// newest seek; if the runner is busy with an older one, that one's context
// is ended (its rebuild is discarded) and the runner goes on with this one.
//
// Each seek has a context of its own, made by the runner under the lock it
// reads the newest seek with, so ending an older seek's context never
// reaches this one. (A discarded rebuild leaves the source muted; only a
// later seek's rebuild brings the sound back.)
func (p *Player) requestSeek(gen uint64, pos time.Duration) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if gen != p.gen || !p.started || p.closed {
		return false
	}
	if p.seekRun && p.endSeek != nil {
		p.endSeek()
	}
	p.seekID++
	p.seeking, p.seekingTo = true, pos
	if !p.seekRun {
		p.seekRun = true
		p.inflight.Add(1)
		go p.runSeeks(gen, 0)
	}
	return true
}

// runSeeks runs the seeks of load gen one at a time, always the newest. A
// stream seek restarts yt-dlp and blocks; a later load ends it and waits for
// this runner before its stream opens. openingSeek is the identity of the
// pending seek from opening, if this runner started for one.
func (p *Player) runSeeks(gen, openingSeek uint64) {
	defer p.inflight.Done()
	var done uint64
	for {
		p.mu.Lock()
		if gen != p.gen || !p.started || p.seekID == done {
			p.seekRun = false
			if gen == p.gen && p.seekID == done {
				p.seeking = false
			}
			p.mu.Unlock()
			return
		}
		id, target := p.seekID, p.seekingTo
		ctx, end := context.WithCancel(p.load)
		p.endSeek = end
		p.mu.Unlock()
		cur, _ := p.b.PositionAndDuration()
		err := p.b.Seek(ctx, target-cur)
		end() // once a seek returns, its context no longer matters
		at := target
		switch {
		case err != nil && id != openingSeek:
			at = cur
		case err == nil && p.b.IsPlaying():
			// Where it landed: a stream that could not reach the target
			// plays on from the position heard.
			at, _ = p.b.PositionAndDuration()
		}
		done = id
		p.mu.Lock()
		newest := gen == p.gen && p.started && p.seekID == id
		if newest {
			p.pos, p.posAt, p.movedAt, p.moving, p.shown = at, p.clk.Now(), p.clk.Now(), false, at
			p.posSeq++
			p.poke()
		}
		if err != nil && newest {
			p.started, p.seeking, p.seekRun = false, false, false
			p.mu.Unlock()
			p.notify(Event{Gen: gen, Kind: Failed, Err: err})
			return
		}
		p.mu.Unlock()
	}
}

// Position is the playback position for display: the pending or in-flight
// seek target while there is one, after an end or failure the position it
// happened at, and while the stream plays the last reading run on with the
// clock (at most one far interval), so the shown time moves smoothly between
// polls. It never goes back within a load, except by a seek: a reading
// behind it (the stream stalled) holds it until playback catches up. For
// what was actually heard, use Heard or Settle.
func (p *Player) Position() Reading {
	p.mu.Lock()
	defer p.mu.Unlock()
	return Reading{Gen: p.gen, Pos: p.position()}
}

// Reading is a position of load Gen, read together with it: a caller takes
// it only for the load it means.
type Reading struct {
	Gen   uint64
	Pos   time.Duration
	Still time.Duration // so long it is that already, though it was to play: nothing more of the song comes. Only of Heard and Settle
}

// position is Position with mu held.
func (p *Player) position() time.Duration {
	if p.seeking {
		return p.seekingTo
	}
	pos := p.pos
	if p.moving && p.started && !p.paused {
		pos += min(max(0, p.clk.Now().Sub(p.posAt)), p.far)
		if p.dur > 0 {
			pos = min(pos, p.dur)
		}
	}
	p.shown = max(p.shown, pos)
	return p.shown
}

// mark identifies what a backend reading starts from: the load, the newest
// seek and the last change of pos. Called with mu held.
func (p *Player) mark() [3]uint64 { return [3]uint64{p.gen, p.seekID, p.posSeq} }

// Heard is the position as last read from the backend: what is known to
// have played (the seek target while a seek runs).
func (p *Player) Heard() Reading {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.seeking {
		return Reading{Gen: p.gen, Pos: p.seekingTo}
	}
	r := Reading{Gen: p.gen, Pos: p.pos}
	if p.started && !p.paused {
		r.Still = max(0, p.clk.Now().Sub(p.movedAt))
	}
	return r
}

// moves notes when the place that is read is another one. Called with mu held,
// before it is kept.
func (p *Player) moves(pos time.Duration) {
	if pos != p.pos {
		p.movedAt = p.clk.Now()
	}
}

// Settle reads the position from the backend now, for an action that ends
// what is counted as heard (next, pause, quit). It waits at most wait: a
// backend held up (a decoder stalled on its pipe keeps the speaker lock) gives
// the last reading instead, as does one whose earlier Settle is still waiting.
// Like Heard, it is of the load current when it returns, which a gapless
// switch may have made the next one meanwhile.
func (p *Player) Settle(wait time.Duration) Reading {
	p.mu.Lock()
	from, ok := p.mark(), p.started && !p.seeking && !p.settling
	if ok {
		p.settling = true
	}
	p.mu.Unlock()
	if !ok {
		return p.Heard()
	}
	type reading struct {
		pos     time.Duration
		playing bool
		at      time.Time
	}
	got := make(chan reading, 1)
	go func() {
		pos, _ := p.b.PositionAndDuration()
		r := reading{pos, p.b.IsPlaying(), p.clk.Now()}
		switched := p.switched() != nil // then the reading is of the next track
		p.mu.Lock()
		p.settling = false
		// Not over a seek, or a reading, that came while this one waited.
		if r.playing && !switched && p.started && !p.seeking && p.mark() == from {
			p.moves(r.pos)
			p.pos, p.posAt = r.pos, r.at
			p.posSeq++
		}
		p.mu.Unlock()
		got <- r
	}()
	t := p.clk.NewTimer(wait)
	defer t.Stop()
	select {
	case <-got:
	case <-t.C():
	}
	return p.Heard()
}

// Duration is the current source's length: the engine's once it plays, else
// the known length, 0 if unknown.
func (p *Player) Duration() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dur
}

// SetVolume sets the volume in dB, clamped to MinVolume..MaxVolume. The
// engine keeps it in an atomic, so this never waits.
func (p *Player) SetVolume(db float64) { p.b.SetVolume(min(MaxVolume, max(MinVolume, db))) }

// Volume is the volume in dB.
func (p *Player) Volume() float64 { return p.b.Volume() }
