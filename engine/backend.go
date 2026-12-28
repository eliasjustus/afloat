package engine

// The engine's backend: it looks a page's stream up
// (Commands.Lookup, yt-dlp only when that does not understand the
// answer), fetches it itself and feeds a decoder (stream.go), and plays the
// samples through the chain (chain.go) and the output (output.go). Its
// rules: one generation per load, the wanted pause, the natural end's tail,
// gapless preparation with its record, seeks that try again, and the
// look-ahead.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

// Transition is the backend's record of a gapless switch: the preload
// generation it switched to, and where the track it followed ended, of what
// length.
type Transition struct {
	Preload       uint64
	Final, Length time.Duration
}

// speakerBuffer is how long the device goes on with what it holds.
const speakerBuffer = deviceFrames * time.Second / sampleRate

// backend is the Backend that plays.
type backend struct {
	client *http.Client
	out    *audioOutput
	cmds   *Commands // nil: SetCommands'; a test's own

	reading chan struct{} // holds the one song that Peaks reads
	readFor time.Duration // at most, once its turn has come

	gapless       *gapless
	chain         *chain
	life          sync.Mutex // serializes commits, stops and seeks' swaps
	mu            sync.Mutex // guards cur, next, nextPreload, seekRun
	cur, next     *track
	nextPreload   uint64
	meterAdvances uint64 // gapless occurrences since commit, guarded by mu
	seekRun       *seekRun

	playGen     atomic.Uint64
	drainTail   atomic.Bool // the next stop or play follows a natural end
	preloadGen  atomic.Uint64
	seekGen     atomic.Uint64
	pauseWanted atomic.Bool
	paused      atomic.Bool
	playing     atomic.Bool
	volume      atomic.Uint64
	eqBands     [10]atomic.Uint64
	even        atomic.Bool // songs are turned to one loudness (loudness.go)

	lookMu     sync.Mutex
	lookPage   string
	look       *lookAhead
	lookClosed bool

	poising
}

// Open returns the engine's backend. It opens the audio output only when
// something first plays: with nothing queued, Afloat keeps no audio stream
// open. An output that fails to open fails that play.
func Open() Backend { return newBackend() }

func newBackend() *backend {
	b := &backend{client: newClient(), out: newOutput(openDevice), reading: make(chan struct{}, 1), readFor: time.Minute}
	b.gapless = &gapless{end: b.cleanEnd, onSwap: b.swapped}
	b.chain = &chain{g: b.gapless, eq: newEqualizer(&b.eqBands), paused: &b.paused, volume: &b.volume}
	b.out.src, b.out.hold = b.chain, &b.pauseWanted
	return b
}

// bounded is ctx for what is fetched for page (Commands.Within). It is limited
// once: of two limits, one within the other, either may end first.
func bounded(ctx context.Context, page string) context.Context {
	f := commands(ctx).Within
	if f == nil || ctx.Value(boundKey{}) == page {
		return ctx
	}
	return context.WithValue(f(ctx, page), boundKey{}, page)
}

type boundKey struct{} // holds the page that a context is limited for

// resolve looks page up and, for HLS, reads its playlist.
func (b *backend) resolve(ctx context.Context, page string) (*source, error) {
	ctx = bounded(ctx, page)
	may, end := context.WithCancel(bounded(b.with(context.Background()), page)) // from before it is asked
	src, err := lookup(ctx, page)
	if err == nil && src.hls {
		err = b.playlist(ctx, src)
	}
	if err != nil {
		end()
		b.heed(err)
		return nil, err
	}
	if src.quiet {
		b.quieten()
	}
	b.remember(may, end, page, src)
	return src, nil
}

// tries are the most that one page gets, with one yt-dlp after another.
const tries = 4

// openTrack opens page at at under ctx, which owns it from then on. Where that
// fails and another yt-dlp may do better (Commands.Again), it is opened once
// more with that.
func (b *backend) openTrack(ctx context.Context, page string, known, at time.Duration) (*track, error) {
	cmds, asked := commands(ctx), &atomic.Pointer[string]{}
	ctx = context.WithValue(ctx, askedKey{}, asked)
	t, err := b.openOnce(ctx, page, known, at, asked)
	for i := 1; i < tries && err != nil && ctx.Err() == nil && asked.Load() != nil && cmds.Again != nil; i++ {
		other, ok := cmds.Again(ctx, *asked.Load(), err)
		if !ok {
			break
		}
		ctx = other
		t, err = b.openOnce(ctx, page, known, at, asked)
	}
	if err == nil && cmds.Played != nil {
		// A refresh can replace a named source with an unnamed one.
		if by := t.source().by; by != nil {
			cmds.Played(ctx, *by)
		}
	}
	return t, err
}

// openOnce opens it from a held look-ahead when that is for page, or from a
// lookup made lately, else looked up now. asked is set to what looked it up,
// where that has a name.
func (b *backend) openOnce(ctx context.Context, page string, known, at time.Duration, asked *atomic.Pointer[string]) (*track, error) {
	ctx = bounded(ctx, page)
	src := b.takeLookAhead(ctx, page)
	if src == nil {
		if !early(ctx) {
			b.awaitNear(ctx, page)
		}
		if src = b.recall(page); src != nil {
			if t, err := b.openFrom(ctx, page, known, at, asked, src); err == nil || ctx.Err() != nil || early(ctx) && !b.spend(poiseLookups) {
				return t, err
			}
			src = nil // it may be the address
		}
	}
	return b.openFrom(ctx, page, known, at, asked, src)
}

// openFrom opens it from src, or looked up now without one.
func (b *backend) openFrom(ctx context.Context, page string, known, at time.Duration, asked *atomic.Pointer[string], src *source) (*track, error) {
	var err error
	if src != nil && src.by != nil {
		asked.Store(src.by)
	}
	if src == nil {
		src, err = b.resolve(ctx, page)
	}
	t := b.newTrack(ctx, ctx, page, known, src, at)
	for isRefusal(err) && t.retry() { // a refused list: looked up afresh, as a refused piece is
		err = t.refresh(t.ctx)
	}
	if err == nil {
		t.r, err = t.start(t.ctx, at)
	}
	if err != nil {
		t.cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		b.forget(page)
		return nil, err
	}
	return t, nil
}

func (b *backend) SetGeneration(g uint64) {
	if b.playGen.Swap(g) != g {
		b.drainTail.Store(false)
		b.out.retire()
	}
}

func (b *backend) AdvanceGeneration(g uint64) {
	if b.playGen.Swap(g) != g {
		b.drainTail.Store(true)
	}
}

// retireOutput retires the output's player, unless what follows comes after
// a natural end: then fence lets the buffered tail play out.
func (b *backend) retireOutput() (ended bool) {
	if b.drainTail.Swap(false) && b.gapless.drained.Load() {
		return true
	}
	b.out.retire()
	return false
}

func (b *backend) fence(ended bool) {
	if ended {
		b.out.Drain()
	} else {
		b.out.Suspend()
	}
}

// with is ctx carrying the backend's own Commands, if it has any.
func (b *backend) with(ctx context.Context) context.Context {
	if b.cmds == nil {
		return ctx
	}
	return context.WithValue(ctx, commandsKey{}, b.cmds)
}

func (b *backend) Play(ctx context.Context, page string, known, offset time.Duration, g uint64) error {
	ctx = b.with(ctx)
	if err := b.out.Open(ctx); err != nil {
		if ctx.Err() == nil {
			err = fmt.Errorf("%w (%w)", err, ErrOutputLost)
		}
		return fmt.Errorf("audio output unavailable: %w", err)
	}
	b.chosen(page)
	if offset <= 0 {
		if t := b.takePoised(ctx, page, known); t != nil {
			if by, played := t.source().by, commands(ctx).Played; by != nil && played != nil {
				played(ctx, *by)
			}
			return b.commit(t, g)
		}
	}
	t, err := b.openTrack(ctx, page, known, max(0, offset))
	if err != nil {
		return err
	}
	return b.commit(t, g)
}

// commit makes t the track heard, if g is still current: the old track is
// retired before it is interrupted, so nothing a stalled read brings back is
// heard; after a natural end its tail plays out first. A track played while a
// pause is wanted starts paused.
func (b *backend) commit(t *track, g uint64) error {
	b.life.Lock()
	if err := t.ctx.Err(); err != nil || b.playGen.Load() != g {
		b.life.Unlock()
		go t.close()
		return err
	}
	ended := b.retireOutput()
	b.mu.Lock()
	cur := b.cur
	b.mu.Unlock()
	if cur != nil {
		b.gapless.Arm(nil, 0)
		cur.interrupt()
	}
	b.out.mu.Lock()
	paused := b.pauseWanted.Load()
	b.gapless.Replace(t)
	b.chain.eq.reset()
	b.paused.Store(paused)
	b.mu.Lock()
	old, oldNext := b.cur, b.next
	b.cur, b.next, b.nextPreload = t, nil, 0
	b.meterAdvances = 0
	b.playing.Store(true)
	b.mu.Unlock()
	b.out.mu.Unlock()
	b.fence(ended)
	if !paused {
		b.out.Resume(func() bool { return b.playGen.Load() == g })
	}
	b.life.Unlock()
	t.measure(evenWait)
	go closeTracks(old, oldNext)
	return nil
}

func closeTracks(ts ...*track) {
	for _, t := range ts {
		if t != nil {
			t.close()
		}
	}
}

// swapped is the gapless streamer's switch to the prepared track.
func (b *backend) swapped(token uint64) {
	b.mu.Lock()
	next := b.next
	if next == nil || next.token != token {
		b.mu.Unlock()
		return
	}
	old := b.cur
	b.cur, b.next, b.nextPreload = next, nil, 0
	b.meterAdvances++
	b.mu.Unlock()
	if old != nil {
		go old.close()
	}
}

// cleanEnd reports whether the current track ran out cleanly (no error, not
// well before its length), and where it ended, of what length.
func (b *backend) cleanEnd() (bool, time.Duration, time.Duration) {
	b.mu.Lock()
	cur := b.cur
	b.mu.Unlock()
	if cur == nil || cur.Err() != nil {
		return false, 0, 0
	}
	pos, dur := cur.position(), cur.length()
	return dur <= 0 || pos >= dur-5*time.Second, pos, dur
}

func (b *backend) BeginPreload() uint64 { return b.preloadGen.Add(1) }

// Preload prepares page as the next track, owned by ctx:
// opened, with half a second of its sound read, and armed if g is still
// current, a track plays and nothing else is armed.
func (b *backend) Preload(ctx context.Context, page string, known time.Duration, g uint64) error {
	ctx = b.with(ctx)
	t, err := b.openTrack(ctx, page, known, 0)
	if err != nil {
		return err
	}
	if err := t.prime(ctx); err != nil {
		t.close()
		return err
	}
	return b.arm(ctx, t, g)
}

// arm registers t as the next track for preload g, under mu: if g is still
// current, ctx has not ended, a track plays and nothing else is armed.
func (b *backend) arm(ctx context.Context, t *track, g uint64) error {
	b.mu.Lock()
	err := ctx.Err()
	if err == nil && (b.preloadGen.Load() != g || b.cur == nil || b.next != nil) {
		err = errors.New("preload superseded")
	}
	if err != nil {
		b.mu.Unlock()
		go t.close()
		return err
	}
	b.next, b.nextPreload = t, g
	t.token = b.gapless.Arm(t, g)
	b.mu.Unlock()
	t.measure(0) // known before its first sound
	return nil
}

func (b *backend) CancelPreload(g uint64) (Transition, bool) {
	if g == 0 {
		return Transition{}, false
	}
	b.mu.Lock()
	b.preloadGen.CompareAndSwap(g, g+1)
	next := b.next
	if next == nil || b.nextPreload != g {
		b.mu.Unlock()
		if t, ok := b.gapless.Record(); ok && t.Preload == g {
			return t, true
		}
		return Transition{}, false
	}
	if t, ok := b.gapless.Unarm(next.token); ok {
		b.mu.Unlock() // the switch won; swapped promotes it
		return t, true
	}
	b.next, b.nextPreload = nil, 0
	b.mu.Unlock()
	go next.close()
	return Transition{}, false
}

func (b *backend) LastTransition() (Transition, bool) { return b.gapless.Record() }

func (b *backend) Stop() {
	b.life.Lock()
	ended := b.retireOutput()
	b.mu.Lock()
	cur := b.cur
	b.mu.Unlock()
	if cur != nil {
		b.gapless.Arm(nil, 0)
		cur.interrupt()
	}
	b.out.mu.Lock()
	b.gapless.Replace(nil)
	b.chain.eq.reset()
	b.mu.Lock()
	old, oldNext := b.cur, b.next
	b.cur, b.next, b.nextPreload = nil, nil, 0
	b.playing.Store(false)
	b.paused.Store(false)
	b.mu.Unlock()
	b.out.mu.Unlock()
	b.fence(ended)
	b.life.Unlock()
	closeTracks(old, oldNext)
}

func (b *backend) Close() {
	b.closeLookAhead()
	b.closePoised()
	b.Stop()
	b.out.Close()
}

// TogglePause pauses, which discards what the output buffered, or resumes
// through a fresh player.
func (b *backend) TogglePause() {
	g := b.playGen.Load()
	if paused := !b.paused.Load(); paused {
		b.paused.Store(true)
		b.out.Suspend()
	} else {
		b.paused.Store(false)
		b.out.Resume(func() bool { return b.playGen.Load() == g && !b.paused.Load() && b.playing.Load() })
	}
}

func (b *backend) SetPauseWanted(p bool) { b.pauseWanted.Store(p) }
func (b *backend) OutputErr() error      { return b.out.Err() }
func (b *backend) IsPlaying() bool       { return b.playing.Load() }
func (b *backend) IsPaused() bool        { return b.paused.Load() }
func (b *backend) Drained() bool         { return b.gapless.drained.Load() }

// seekRun is a running Seek: stop ends its replacement's context, done
// closes when it has returned.
type seekRun struct {
	stop context.CancelFunc
	done chan struct{}
}

// Seek moves the current track by d: it stops the playing run, then opens
// the track at the target and swaps it in once it sounds; the track is
// silent meanwhile, and stays so if the seek fails or is superseded. A
// failing seek tries again: the target on the track's address, then on two
// fresh ones, then the place heard on two fresh ones. The replacement lives
// on the load's context; ctx stops it only until it is swapped in. A newer
// seek supersedes this one, which then returns nil.
func (b *backend) Seek(ctx context.Context, d time.Duration) error {
	run := &seekRun{done: make(chan struct{})}
	b.mu.Lock()
	gen := b.seekGen.Add(1)
	prev := b.seekRun
	b.seekRun = run
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		if b.seekRun == run {
			b.seekRun = nil
		}
		b.mu.Unlock()
		close(run.done)
	}()
	if prev != nil {
		b.mu.Lock()
		stop := prev.stop
		b.mu.Unlock()
		if stop != nil {
			stop()
		}
		<-prev.done
	}
	b.out.mu.Lock()
	b.mu.Lock()
	cur := b.cur
	b.mu.Unlock()
	if cur == nil || b.seekGen.Load() != gen {
		b.out.mu.Unlock()
		return nil
	}
	heard := cur.position()
	b.gapless.Replace(nil)
	b.out.mu.Unlock()
	cur.close() // never two decoders: the playing one is reaped first

	target := max(heard+d, 0)
	if length := cur.length(); length > 0 && target >= length {
		target = max(length-time.Second, 0)
	}
	sctx, release := context.WithCancel(cur.load)
	detach := context.AfterFunc(ctx, release)
	b.mu.Lock()
	if b.seekGen.Load() != gen {
		b.mu.Unlock()
		release()
		return nil
	}
	run.stop = release
	b.mu.Unlock()
	src := cur.source()
	var t *track
	var err error
	for i, at := range []time.Duration{target, target, target, heard, heard} {
		if i > 0 && (sctx.Err() != nil || b.seekGen.Load() != gen) {
			break
		}
		if i > 0 {
			if src, err = b.resolve(sctx, cur.page); err != nil {
				continue
			}
		}
		t = b.newTrack(sctx, cur.load, cur.page, cur.known, src, at)
		t.release = release
		if t.r, err = t.start(t.ctx, at); err == nil {
			break
		}
		t.cancel()
	}
	if err != nil {
		release()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if b.seekGen.Load() != gen {
			return nil
		}
		return fmt.Errorf("stream seek: %w", err)
	}
	b.out.mu.Lock()
	b.mu.Lock()
	if b.seekGen.Load() != gen || b.cur != cur || !detach() {
		b.mu.Unlock()
		b.out.mu.Unlock()
		t.close()
		return ctx.Err()
	}
	b.gapless.Replace(t)
	oldNext := b.next
	b.cur, b.next, b.nextPreload = t, nil, 0
	b.mu.Unlock()
	b.out.mu.Unlock()
	t.measure(evenWait)
	closeTracks(oldNext)
	return nil
}

func (b *backend) PositionAndDuration() (time.Duration, time.Duration) {
	b.mu.Lock()
	cur := b.cur
	b.mu.Unlock()
	if cur == nil {
		return 0, 0
	}
	return cur.position(), cur.length()
}

func (b *backend) StreamErr() error {
	b.mu.Lock()
	cur := b.cur
	b.mu.Unlock()
	if cur == nil {
		return nil
	}
	return cur.Err()
}

// SetVolume sets the volume in dB, clamped to MinVolume..MaxVolume.
func (b *backend) SetVolume(db float64) {
	b.volume.Store(math.Float64bits(min(MaxVolume, max(MinVolume, db))))
}

func (b *backend) Volume() float64 { return math.Float64frombits(b.volume.Load()) }

// SetEQBand sets one band's gain in dB, clamped to ±12.
func (b *backend) SetEQBand(band int, db float64) {
	if band >= 0 && band < len(b.eqBands) {
		b.eqBands[band].Store(math.Float64bits(min(12, max(-12, db))))
	}
}

// lookAhead is a running lookup of the following page (cancel is set) or
// its outcome. lookMu guards it; done closes after its helpers are reaped.
type lookAhead struct {
	done   chan struct{}
	cancel context.CancelFunc
	src    *source
	at     time.Time
	failed bool
}

// lookAheadLifetime is how long a held address is used: SoundCloud's signed
// addresses were refused from about 24 minutes after the lookup.
const lookAheadLifetime = 15 * time.Minute

func (l *lookAhead) usable() bool { return l.src != nil && time.Since(l.at) <= lookAheadLifetime }

// LookAhead looks the following page up in the background; an empty
// page clears it. One lookup runs at a time: a changed page waits for the
// running one to end.
func (b *backend) LookAhead(page string) {
	b.lookMu.Lock()
	defer b.lookMu.Unlock()
	if b.lookClosed {
		return
	}
	l := b.look
	if l != nil && page == b.lookPage && (l.cancel != nil || l.failed || l.usable()) {
		return
	}
	b.lookPage = page
	if l != nil && l.cancel != nil {
		l.cancel() // its end starts the latest page
		return
	}
	b.startLookAhead()
}

// startLookAhead runs with lookMu held and no lookup running.
func (b *backend) startLookAhead() {
	page := b.lookPage
	if page == "" {
		b.look = nil
		return
	}
	ctx, cancel := context.WithCancel(b.with(context.Background()))
	l := &lookAhead{done: make(chan struct{}), cancel: cancel}
	b.look = l
	go func() {
		its := bounded(ctx, page)
		src, err := b.resolve(its, page)
		b.lookMu.Lock()
		defer b.lookMu.Unlock()
		l.cancel = nil
		if ctx.Err() != nil {
			b.startLookAhead()
		} else {
			// One that was let go (Commands.Within) may be asked for again.
			l.src, l.at, l.failed = src, time.Now(), err != nil && its.Err() == nil
		}
		cancel()
		close(l.done)
	}()
}

// takeLookAhead hands the held stream to an open of page, waiting for a
// lookup of it that runs (cancellably, without ending it). One older than
// lookAheadLifetime is not used.
func (b *backend) takeLookAhead(ctx context.Context, page string) *source {
	for {
		b.lookMu.Lock()
		l := b.look
		if b.lookPage != page || l == nil || ctx.Err() != nil {
			b.lookMu.Unlock()
			return nil
		}
		if l.cancel == nil {
			var src *source
			if l.usable() {
				src = l.src
			} else if l.src != nil {
				b.forget(page)
			}
			l.src = nil
			b.lookMu.Unlock()
			return src
		}
		b.lookMu.Unlock()
		select {
		case <-l.done:
		case <-ctx.Done():
			return nil
		}
	}
}

func (b *backend) closeLookAhead() {
	b.lookMu.Lock()
	b.lookClosed, b.lookPage = true, ""
	l := b.look
	if l != nil && l.cancel != nil {
		l.cancel()
	} else {
		b.look = nil
	}
	b.lookMu.Unlock()
	if l != nil {
		<-l.done
	}
}
