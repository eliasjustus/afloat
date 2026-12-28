package engine

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// poiseLifetime is how long a song stands opened for a press that may
	// not come: its decoder waits, and so does the other side.
	poiseLifetime = time.Minute
	// So many lookups at once, and then one in every poiseEvery, are made
	// for songs that nobody asked for yet. A source that is asked too often
	// answers nobody, also not for the song that is wanted.
	poiseLookups = 12
	nearLookups  = 6 // of them at most for songs beside the one pointed at
	poiseEvery   = 30 * time.Second
	poiseQuiet   = 10 * time.Minute // after a source asked for it
	// poiseEnds is how long the one before may take to end. A decoder on a
	// drive that dies may stay for good.
	poiseEnds = time.Second
	// recentSources are the most addresses remembered.
	recentSources = 32
)

// poised is a song that is likely to be asked for next, opened before it is:
// the listener points at it. Its goroutine holds the track until it is taken,
// let go or too old. The backend's poiseMu guards t.
type poised struct {
	page   string
	early  atomic.Bool // nobody asked for it yet (Want.Early)
	ctx    context.Context
	cancel context.CancelFunc
	ready  chan struct{} // it is opened, or that failed
	taken  chan struct{} // it is a Play's now
	gone   chan struct{} // its goroutine holds nothing any more
	t      *track
}

type earlyKey struct{} // holds whether what is looked up is only poised

func early(ctx context.Context) bool {
	if ctx == nil { // a track on its own
		return false
	}
	e, _ := ctx.Value(earlyKey{}).(*atomic.Bool)
	return e != nil && e.Load()
}

// Poise opens page so far that Play has its sound at once, and lets go of
// what was poised before; an empty page only lets go. The pages near it, the
// likeliest first, are looked up after it, but not opened. What fails says
// nothing: Play finds out itself.
func (b *backend) Poise(page string, known time.Duration, near ...string) {
	b.poiseMu.Lock()
	defer b.poiseMu.Unlock()
	defer b.lookNear(page, near) // behind the one poised now
	was := b.poise
	if b.poiseClosed || was != nil && was.page == page && was.ctx.Err() == nil {
		return
	}
	b.poise = nil
	if was != nil {
		was.cancel()
	}
	if page == "" {
		return
	}
	p := &poised{page: page, ready: make(chan struct{}), taken: make(chan struct{}), gone: make(chan struct{})}
	p.early.Store(true)
	p.ctx, p.cancel = context.WithCancel(context.WithValue(b.with(context.Background()), earlyKey{}, &p.early))
	b.poise = p
	b.poisers.Add(1)
	go b.hold(p, was, known)
}

func (b *backend) hold(p, was *poised, known time.Duration) {
	defer b.poisers.Done()
	defer close(p.gone)
	var t *track
	free := was == nil || was.ends(poiseEnds)
	if free {
		t = b.openAhead(p, known)
	}
	b.poiseMu.Lock()
	p.t = t
	b.poiseMu.Unlock()
	close(p.ready)
	if !free { // one at a time; a press on this one doesn't wait for that
		<-was.gone
		p.cancel() // it may be poised again
	}
	timer := time.NewTimer(poiseLifetime)
	defer timer.Stop()
	select {
	case <-p.taken:
		return
	case <-p.ctx.Done():
	case <-timer.C:
	}
	b.poiseMu.Lock()
	t, p.t = p.t, nil
	if b.poise == p {
		b.poise = nil // it may be poised again
	}
	b.poiseMu.Unlock()
	if t != nil {
		t.close()
	}
	if p.early.Load() { // else it was taken in that very moment
		p.cancel()
	}
}

// ends waits so long until nothing is held any more, and says whether that is so.
func (p *poised) ends(most time.Duration) bool {
	select {
	case <-p.gone:
		return true
	case <-time.After(most):
		return false
	}
}

func (b *backend) openAhead(p *poised, known time.Duration) *track {
	b.awaitNear(p.ctx, p.page)
	if p.ctx.Err() != nil || !b.mayPoise(p.page, poiseLookups) {
		return nil
	}
	t, err := b.openOnce(p.ctx, p.page, known, 0, &atomic.Pointer[string]{})
	if err != nil {
		return nil
	}
	if t.prime(p.ctx) != nil || t.Err() != nil {
		t.close()
		return nil
	}
	return t
}

// heed has nothing looked up ahead for a while once a source wants quiet.
func (b *backend) heed(err error) {
	if wantsQuiet(err) {
		b.quieten()
	}
}

func (b *backend) quieten() {
	b.poiseMu.Lock()
	defer b.poiseMu.Unlock()
	b.poiseFull = time.Now().Add(poiseLookups*poiseEvery + poiseQuiet)
}

// wantsQuiet says that a source has enough of being asked, YouTube in words of
// its own.
func wantsQuiet(err error) bool {
	s := strings.ToLower(err.Error())
	return WhyOf(err) == Limited || strings.Contains(s, "http error 429") || strings.Contains(s, "not a bot") || strings.Contains(s, "asked for quiet")
}

// mayPoise says whether page may be opened though nobody asked for it, and
// counts the lookup that this takes, one of at most so many at once.
func (b *backend) mayPoise(page string, most time.Duration) bool {
	if filepath.IsAbs(page) || b.recall(page) != nil {
		return true
	}
	b.lookMu.Lock()
	ahead := b.lookPage == page && b.look != nil && (b.look.cancel != nil || b.look.usable())
	b.lookMu.Unlock()
	if ahead {
		return true
	}
	return b.spend(most)
}

// spend counts one lookup that nobody asked for, or says that it may not be.
func (b *backend) spend(most time.Duration) bool {
	b.poiseMu.Lock()
	defer b.poiseMu.Unlock()
	now := time.Now()
	if b.poiseFull.Before(now) {
		b.poiseFull = now
	}
	if b.poiseFull.Sub(now) > (most-1)*poiseEvery {
		return false
	}
	b.poiseFull = b.poiseFull.Add(poiseEvery)
	return true
}

// nearby is the lookup of one page near the one pointed at.
type nearby struct {
	page   string
	cancel context.CancelFunc
	begun  bool // it asks; before, it waits for the one pointed at. poiseMu guards it
	done   chan struct{}
}

// lookNear has the pages looked up, one after another. One that is being
// looked up goes on if it is among them, or is the one pointed at now. It
// runs with poiseMu held.
func (b *backend) lookNear(page string, pages []string) {
	b.nearNext = pages
	if n := b.near; n != nil {
		if n.page != page && !slices.Contains(pages, n.page) {
			n.cancel() // its end goes on with the others
		}
		return
	}
	b.nextNear()
}

// nextNear runs with poiseMu held and no such lookup running.
func (b *backend) nextNear() {
	b.near = nil
	if len(b.nearNext) == 0 || b.poiseClosed {
		return
	}
	var e atomic.Bool
	e.Store(true)
	n := &nearby{page: b.nearNext[0], done: make(chan struct{})}
	b.nearNext = b.nearNext[1:]
	first := b.poise
	ctx, cancel := context.WithCancel(context.WithValue(b.with(context.Background()), earlyKey{}, &e))
	n.cancel = cancel
	b.near = n
	b.poisers.Add(1)
	go func() {
		defer b.poisers.Done()
		defer cancel()
		if first != nil {
			select {
			case <-first.ready:
			case <-ctx.Done():
			}
		}
		b.poiseMu.Lock()
		n.begun = ctx.Err() == nil
		b.poiseMu.Unlock()
		if n.begun && !filepath.IsAbs(n.page) && b.recall(n.page) == nil && b.mayPoise(n.page, nearLookups) {
			b.resolve(ctx, n.page)
		}
		b.poiseMu.Lock()
		defer b.poiseMu.Unlock()
		close(n.done)
		b.nextNear()
	}()
}

// awaitNear waits for a lookup of page that is under way, so that it isn't
// made twice. One that only waits itself is called off: what it waits for may
// take long, or be whoever asks here.
func (b *backend) awaitNear(ctx context.Context, page string) {
	b.poiseMu.Lock()
	n := b.near
	waits := n != nil && n.page == page && n.begun
	if n != nil && n.page == page && !n.begun {
		n.cancel()
	}
	b.poiseMu.Unlock()
	if !waits {
		return
	}
	select {
	case <-n.done:
	case <-ctx.Done():
	}
}

// chosen has only page go on being looked up ahead: the others weren't it.
func (b *backend) chosen(page string) {
	b.poiseMu.Lock()
	defer b.poiseMu.Unlock()
	b.lookNear(page, nil)
}

// takePoised hands the track poised for page to a Play under ctx, which owns
// it from then on, waiting for one that is being opened. Nil: there is none.
func (b *backend) takePoised(ctx context.Context, page string, known time.Duration) *track {
	b.poiseMu.Lock()
	p := b.poise
	b.poiseMu.Unlock()
	if p == nil || p.page != page {
		return nil
	}
	select {
	case <-p.ready:
	case <-ctx.Done():
		return nil
	}
	b.poiseMu.Lock()
	t := p.t
	p.t = nil
	if t != nil {
		p.early.Store(false)
		close(p.taken)
		if b.poise == p {
			b.poise = nil
		}
	} // else its goroutine still has an end to wait for
	b.poiseMu.Unlock()
	if t == nil {
		p.cancel()
		return nil
	}
	if t.ctx.Err() != nil { // its source was turned off, or somebody else signed in
		p.cancel()
		t.close()
		return nil
	}
	forget := context.AfterFunc(ctx, p.cancel)
	t.release = func() { forget(); p.cancel() }
	t.load, t.known = ctx, known
	t.aimLevel()
	return t
}

func (b *backend) closePoised() {
	b.poiseMu.Lock()
	b.poiseClosed = true
	b.lookNear("", nil)
	if b.poise != nil {
		b.poise.cancel()
		b.poise = nil
	}
	b.poiseMu.Unlock()
	b.poisers.Wait()
	b.recentMu.Lock()
	defer b.recentMu.Unlock()
	for page := range b.recent {
		b.forgets(page)
	}
}

// recentSource is a page's stream as it was looked up a while ago. ctx ends
// once the page may be asked for no more (Commands.Within).
type recentSource struct {
	src *source
	at  time.Time
	ctx context.Context
	end context.CancelFunc
}

func (r *recentSource) usable() bool {
	return r.ctx.Err() == nil && time.Since(r.at) <= lookAheadLifetime
}

// recall is page's stream if it was looked up lately: going back to a song,
// or to one that was pointed at, asks for nothing twice.
func (b *backend) recall(page string) *source {
	b.recentMu.Lock()
	defer b.recentMu.Unlock()
	r := b.recent[page]
	if r == nil {
		return nil
	}
	if !r.usable() {
		b.forgets(page)
		return nil
	}
	return r.src
}

func (b *backend) forget(page string) {
	b.recentMu.Lock()
	defer b.recentMu.Unlock()
	b.forgets(page)
}

// forgets runs with recentMu held.
func (b *backend) forgets(page string) {
	if r := b.recent[page]; r != nil {
		r.end()
		delete(b.recent, page)
	}
}

// remember keeps src for page. What lies on this computer needs no lookup,
// and what is lent is lent once.
func (b *backend) remember(ctx context.Context, end context.CancelFunc, page string, src *source) {
	if src.file != "" || src.relay != nil {
		end()
		return
	}
	b.recentMu.Lock()
	defer b.recentMu.Unlock()
	b.forgets(page)
	if len(b.recent) >= recentSources {
		oldest := ""
		for p, r := range b.recent {
			if oldest == "" || r.at.Before(b.recent[oldest].at) {
				oldest = p
			}
		}
		b.forgets(oldest)
	}
	if b.recent == nil {
		b.recent = map[string]*recentSource{}
	}
	b.recent[page] = &recentSource{src: src, at: time.Now(), ctx: ctx, end: end}
}

type poising struct {
	poiseMu     sync.Mutex
	poise       *poised
	poiseClosed bool
	poiseFull   time.Time // until then the lookups made ahead count
	near        *nearby   // being looked up
	nearNext    []string  // and after it
	poisers     sync.WaitGroup

	recentMu sync.Mutex
	recent   map[string]*recentSource
}
