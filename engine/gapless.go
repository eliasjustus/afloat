package engine

import (
	"context"
	"time"
)

// Gapless preparation. The caller publishes what follows the current load
// at its natural end (Prepare), and publishes again whenever that changes.
// A preparation runs idle → preparing → armed → switched:
//
//   - preparing: from prepLead before a known end, read from the backend,
//     while the load plays, unpaused and not seeking, the plan's source is
//     opened under a context of its own, which owns its processes from then
//     on. Only one preparation is in the backend at a time; one dropped
//     must have returned before the next begins.
//   - armed: the backend holds it ready and switches to it, without a gap,
//     when the current stream runs out cleanly.
//   - switched: the adapter adopts it as the current load, with a new
//     generation and the preparation's context, and reports one Advanced
//     event.
//
// A new plan, a load, stop, close, pause or seek drops the preparation: it
// is withdrawn from the backend at once (no samples of it play after that),
// unless the switch has already happened; then the switch stands and is
// adopted (a load, stop or close ends it instead). A resume or a seek that
// lands lets the next poll prepare again. A failed preparation is not
// retried for the same plan, and is never reported: at the end the stream
// runs out as before, and the caller opens what follows. Unknown lengths
// are never prepared for.

// prepLead is how long before a known end the next track is prepared.
const prepLead = 5 * time.Second

// Plan is what follows load Gen at its natural end: Entry, the caller's
// identity for it, playing Src.
type Plan struct {
	Gen   uint64
	Entry uint64
	Src   Source
}

// prepJob is one preparation.
type prepJob struct {
	plan   Plan
	ctx    context.Context // owns the prepared stream; the load's, once it is adopted
	cancel context.CancelFunc
	token  uint64 // the backend's preload generation, once known
}

// LookAhead publishes the window's next-key destination for a playing
// generation. Gapless preparation may already be opening the same page if
// the track started close to its end.
func (p *Player) LookAhead(gen uint64, page string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || gen != p.gen || !p.started || p.paused {
		return false
	}
	if (p.prep != nil && p.prep.plan.Src.Location == page) ||
		(p.failedAt.Gen == gen && p.failedAt.Src.Location == page) {
		page = ""
	}
	p.setLookAhead(page)
	return true
}

// Poise opens src for a Load from its start that may come, as the listener
// points at it: that one is heard at once. Only one is; the zero Source lets
// go of it. The locations near it are only looked up. What plays goes on
// untouched.
func (p *Player) Poise(src Source, near ...string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.b.Poise(src.Location, src.Duration, near...)
	}
}

// setLookAhead is called with mu held. Only a caller that publishes a page
// has a lookup to clear on stop or close.
func (p *Player) setLookAhead(page string) {
	if page != "" || p.lookingAhead {
		p.b.LookAhead(page)
		p.lookingAhead = page != ""
	}
}

// Prepare publishes plan (nil: nothing follows). A preparation of anything
// else is dropped. If the switch to it has already happened, the switch is
// adopted and its Advanced event is returned, and not sent: the caller
// handles it now, before anything else.
func (p *Player) Prepare(plan *Plan) (Event, bool) {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return Event{}, false
	}
	if plan != nil {
		c := *plan
		plan = &c
	}
	p.plan = plan
	if p.prep == nil || (plan != nil && p.prep.plan == *plan) {
		p.poke() // a plan already within prepLead is prepared now
		p.mu.Unlock()
		return Event{}, false
	}
	job, tok := p.takePrep(true)
	p.mu.Unlock()
	ev, next, kick, ok := p.endPrep(job, tok, true)
	p.mu.Lock()
	p.holds--
	p.poke()
	p.mu.Unlock()
	if ok {
		go p.watch(next, kick)
	}
	return ev, ok
}

// takePrep takes the preparation away, for endPrep to finish; called with
// mu held. With hold, none begins until the caller lets it (holds).
func (p *Player) takePrep(hold bool) (*prepJob, uint64) {
	job := p.prep
	if job == nil {
		return nil, 0
	}
	p.prep = nil
	if hold {
		p.holds++
	}
	return job, job.token
}

// endPrep withdraws job, taken with takePrep, from the backend and ends its
// context. If the switch to it has already happened (the backend returns
// its record with it) and adopt is set, it is adopted instead, if its load
// is still current: it returns the Advanced event, and the new load and its
// kick for its watcher, which the caller starts once the event is on its
// way. It never waits.
func (p *Player) endPrep(job *prepJob, tok uint64, adopt bool) (Event, uint64, chan struct{}, bool) {
	if job == nil {
		return Event{}, 0, nil, false
	}
	var t Transition
	switched := false
	if tok != 0 {
		t, switched = p.b.CancelPreload(tok)
	}
	if !switched || !adopt {
		job.cancel()
		return Event{}, 0, nil, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || job.plan.Gen != p.gen || !p.started {
		job.cancel()
		return Event{}, 0, nil, false
	}
	ev, next, kick := p.adopt(job, t)
	return ev, next, kick, true
}

// afterCapture, when set (tests), runs in TakeSwitch between reading the
// preparation and taking it, where the watcher may adopt it first.
var afterCapture func()

// TakeSwitch returns the Advanced event of a switch away from load from
// that has happened: adopted already (by the watcher, or an earlier call),
// or made by the backend and adopted now. Exactly one of TakeSwitch and the
// watcher adopts it; either way the same event comes back. The caller
// handles it now (the watcher's event may still come, for a load no longer
// current).
func (p *Player) TakeSwitch(from uint64) (Event, bool) {
	p.mu.Lock()
	if ev, ok := p.adopted(from); ok {
		p.mu.Unlock()
		return ev, true
	}
	job := p.prep
	if job == nil || job.token == 0 || job.plan.Gen != from || p.gen != from || p.closed {
		p.mu.Unlock()
		return Event{}, false
	}
	tok := job.token
	p.mu.Unlock()
	if afterCapture != nil {
		afterCapture()
	}
	t, ok := p.b.LastTransition()
	p.mu.Lock()
	if ev, done := p.adopted(from); done { // the watcher was first
		p.mu.Unlock()
		return ev, true
	}
	if !ok || t.Preload != tok || p.prep != job || p.gen != from || p.closed {
		p.mu.Unlock()
		return Event{}, false
	}
	p.prep = nil
	ev, next, kick := p.adopt(job, t)
	p.mu.Unlock()
	go p.watch(next, kick)
	return ev, true
}

// adopted returns the switch away from load from, if one was adopted;
// called with mu held.
func (p *Player) adopted(from uint64) (Event, bool) {
	return p.adv, p.adv.Kind == Advanced && p.adv.From == from
}

// drop ends a preparation taken without a hold, when nothing can follow.
func (p *Player) drop(job *prepJob, tok uint64) { p.endPrep(job, tok, false) }

// withdraw drops the preparation for a pause or seek; called without mu,
// right after taking it. A switch that has already happened is adopted and
// reported.
func (p *Player) withdraw(job *prepJob, tok uint64) {
	ev, next, kick, ok := p.endPrep(job, tok, true)
	if ok {
		go func() {
			p.notify(ev)
			p.watch(next, kick)
		}()
	}
}

// switched returns the backend's switch to the preparation, if it has
// happened.
func (p *Player) switched() *Transition {
	p.mu.Lock()
	var tok uint64
	if p.prep != nil {
		tok = p.prep.token
	}
	p.mu.Unlock()
	if tok == 0 {
		return nil
	}
	if t, ok := p.b.LastTransition(); ok && t.Preload == tok {
		return &t
	}
	return nil
}

// adopt makes job, which the backend switched to as t, the current load;
// called with mu held. The old load's context ends: its stream is done.
func (p *Player) adopt(job *prepJob, t Transition) (Event, uint64, chan struct{}) {
	from := p.gen
	p.gen++
	p.endLoad()
	p.load, p.endLoad = job.ctx, job.cancel
	p.plan = nil
	p.src, p.opening, p.started = job.plan.Src, false, true
	p.hasSeek, p.seeking = false, false
	p.pos, p.dur, p.posAt, p.movedAt, p.shown = 0, job.plan.Src.Duration, p.clk.Now(), p.clk.Now(), 0
	p.moving = !p.paused
	p.posSeq++
	kick := make(chan struct{}, 1)
	p.kick = kick
	p.adv = Event{Gen: p.gen, Kind: Advanced, From: from, Plan: job.plan, Final: t.Final, Length: t.Length}
	return p.adv, p.gen, kick
}

// considerPrep starts preparing the plan for load gen if its time has come:
// the load plays (by the backend, which read pos of dur, and by the wanted
// state), within prepLead of a known end; called with mu held.
func (p *Player) considerPrep(gen uint64, playing bool, pos, dur time.Duration) {
	plan := p.plan
	if plan == nil || plan.Gen != gen || gen != p.gen || p.closed || p.prep != nil || p.prepRun > 0 || p.holds > 0 ||
		!playing || !p.started || p.paused || p.seeking || p.hasSeek || dur <= 0 || dur-pos > prepLead ||
		*plan == p.failedAt {
		return
	}
	job := &prepJob{plan: *plan}
	job.ctx, job.cancel = context.WithCancel(context.Background())
	p.prep = job
	p.prepRun++
	p.preps.Add(1)
	go p.prepare(job)
}

// prepare runs job in the backend.
func (p *Player) prepare(job *prepJob) {
	defer p.preps.Done()
	defer func() {
		p.mu.Lock()
		p.prepRun--
		if p.prep != job {
			p.poke() // dropped: the next may begin
		}
		p.mu.Unlock()
	}()
	tok := p.b.BeginPreload()
	p.mu.Lock()
	if p.prep != job { // dropped meanwhile, before it could be withdrawn
		p.mu.Unlock()
		job.cancel()
		return
	}
	job.token = tok
	p.mu.Unlock()
	src := job.plan.Src
	err := p.b.Preload(job.ctx, src.Location, src.Duration, tok)
	p.mu.Lock()
	if p.prep != job || err == nil { // dropped (and withdrawn) or adopted meanwhile, or armed
		p.mu.Unlock()
		return
	}
	p.prep = nil
	p.failedAt = job.plan
	p.mu.Unlock()
	job.cancel()
}
