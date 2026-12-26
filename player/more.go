package player

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"afloat/library"
)

// What follows by itself: songs near the single song that the listener chose,
// or near several of the list that has ended.

const (
	pagesOn   = 4    // further answers for one song, one after another, until one has something new
	inVain    = 2    // refusals in a row, then it is left for this song
	filesOn   = 2000 // files looked at for one that isn't there yet
	nearestOn = 3    // songs that came by themselves, asked about one after another
	several   = 3    // songs of a list, asked about together
)

// near is what was asked about for what plays now.
type near struct {
	first map[library.Key]bool // places whose first songs came
	all   map[library.Key]bool // and those that have no more
}

// round are places asked about together. Those of one place that lie further
// are asked for once its first are here.
type round struct {
	seeds   []library.Place
	further bool
}

// anew forgets what was asked: something else was started.
func (p *Player) anew() {
	p.cancelRefill()
	clear(p.refilled)
	p.near = near{map[library.Key]bool{}, map[library.Key]bool{}}
	p.aside, p.noMoreFiles = nil, 0
}

// autoplay asks for more when it is time.
func (p *Player) autoplay() {
	switch {
	case !p.started || p.paused || !p.Queue.Wants():
	case p.addFiles():
		p.unsaved.queue = true
	default:
		p.askMore()
	}
}

// askMore asks for songs that go with what was started. It reports whether an
// answer is awaited.
func (p *Player) askMore() bool {
	if !p.Queue.Autoplay || p.closed || time.Now().Before(p.quiet) || p.gaveUp != nil && classify(p.gaveUp) == limited {
		return false
	}
	if p.refill != nil && (p.refill.until.IsZero() || time.Now().Before(p.refill.until)) {
		return true // on its way, or to be asked for again
	}
	e, ok := p.Queue.Current()
	if !ok || p.refill == nil && p.refilled[e.ID] {
		return false
	}
	rounds := p.rounds()
	if len(rounds) == 0 {
		return false
	}
	p.refilled[e.ID] = true
	p.askRounds(rounds)
	return true
}

// addFiles goes on with other files of this computer, where what was started
// is there alone. Nobody is asked.
func (p *Player) addFiles() bool {
	at := p.current().ID
	if !p.Queue.Autoplay || p.closed || p.noMoreFiles == at {
		return false
	}
	file := func(k library.Key) bool {
		return slices.ContainsFunc(p.Library.Places(k), func(o library.Key) bool { return o.Source() == library.File })
	}
	started := p.Queue.Since(library.Chosen)
	if !slices.ContainsFunc(started, file) || slices.ContainsFunc(started, func(k library.Key) bool { return len(p.seeds(k)) > 0 }) {
		return false
	}
	keys := p.moreFiles(started)
	p.Queue.AddSimilar(keys...)
	if len(keys) == 0 { // it isn't looked for with every tick
		p.noMoreFiles = at
	}
	return len(keys) > 0
}

// seeds are the places of the song at k whose sources can be asked about it.
// What a file is called stays here, and a name alone is no place.
func (p *Player) seeds(k library.Key) (out []library.Place) {
	for _, o := range p.Library.Places(k) {
		if s := o.Source(); s != library.File && s != library.Name && !p.off(o) {
			out = append(out, p.Library.Place(o))
		}
	}
	return out
}

// rounds are what to ask about, in order, until something new comes.
func (p *Player) rounds() (out []round) {
	planned := map[library.Key]bool{}
	first := func(places ...library.Place) (some []library.Place) {
		for _, at := range places {
			if !planned[at.Key] && !p.near.first[at.Key] {
				planned[at.Key] = true
				some = append(some, at)
			}
		}
		return some
	}
	ask := func(some []library.Place) {
		if len(some) > 0 {
			out = append(out, round{seeds: some})
		}
	}
	further := func(some ...library.Place) {
		some = slices.DeleteFunc(slices.Clone(some), func(at library.Place) bool {
			return p.near.all[at.Key] || !p.near.first[at.Key] && !planned[at.Key]
		})
		for range pagesOn {
			if some = spread(some, several); len(some) > 0 {
				out = append(out, round{some, true})
			}
		}
	}
	var songs, one []library.Place
	for _, k := range p.Queue.Since(library.Chosen) {
		if one = p.seeds(k); len(one) > 0 {
			songs = append(songs, one[0])
		}
	}
	if p.Queue.Origin().One {
		for _, at := range one { // the song's places
			ask(first(at))
			further(at)
		}
	} else {
		left := slices.DeleteFunc(slices.Clone(songs), func(at library.Place) bool { return p.near.first[at.Key] })
		ask(first(spread(left, several)...))
		if len(left) <= several {
			further(songs...)
		}
	}
	n := 0
	for _, k := range p.Queue.Since(library.Similar) {
		if some := first(p.seeds(k)...); len(some) > 0 && n < nearestOn {
			ask(some[:1])
			n++
		}
	}
	for i := p.Queue.Pos(); i >= max(0, p.Queue.Pos()-1); i-- {
		for _, at := range p.seeds(p.Queue.At(i).Key) {
			ask(first(at))
		}
	}
	return out
}

// spread are n of all that lie far apart, the last first: it was heard last.
func spread(all []library.Place, n int) []library.Place {
	if len(all) <= n {
		all = slices.Clone(all)
		slices.Reverse(all)
		return all
	}
	var out []library.Place
	for i := range n {
		out = append(out, all[(n-1-i)*(len(all)-1)/(n-1)])
	}
	return out
}

// answer is what came for one place.
type answer struct {
	seed library.Place
	got  []library.Place
	err  error
}

func (p *Player) askRounds(rounds []round) {
	p.cancelRefill()
	ctx, stop := context.WithCancel(p.ctx)
	r := &refill{stop: stop}
	p.refill = r
	go func() {
		over := map[library.Key]bool{}    // no more of it now
		away := map[library.Source]bool{} // it can't be reached now
		vain := map[library.Source]int{}  // of each: one that refuses leaves the others
		for _, of := range rounds {
			var all []answer
			for _, seed := range of.seeds {
				from := seed.Key.Source()
				if of.further && over[seed.Key] || away[from] || vain[from] == inVain {
					continue
				}
				ask := p.out.After
				if of.further {
					ask = p.out.Further
				}
				got, err := ask(ctx, seed)
				if ctx.Err() != nil {
					return
				}
				all = append(all, answer{seed, got, err})
				over[seed.Key] = over[seed.Key] || err != nil || of.further && len(got) == 0
				if vain[from]++; err == nil {
					vain[from] = 0
				} else {
					if class := classify(err); class == limited {
						break // no further request
					} else if class == passing { // nor to it, now
						away[from] = true
					}
				}
			}
			if len(all) == 0 {
				continue
			}
			more := make(chan bool, 1)
			p.post(func() { more <- p.gotMore(r, of.further, all) })
			select {
			case again := <-more:
				if !again {
					return
				}
			case <-ctx.Done():
				return
			}
		}
		p.post(func() { p.noMore(r) })
	}()
}

// gotMore takes what came. It reports whether to ask on.
func (p *Player) gotMore(r *refill, further bool, all []answer) bool {
	if p.refill != r || p.closed {
		return false
	}
	quiet := false
	var got [][]library.Key
	for _, a := range all {
		k := a.seed.Key
		if a.err != nil {
			p.log.Info("nothing to go on with", "after", k, "err", a.err)
			switch classify(a.err) {
			case limited:
				quiet, r.err = true, a.err
				continue
			case passing:
				r.err = a.err
				continue
			}
		}
		p.near.first[k] = true
		p.near.all[k] = p.near.all[k] || a.err != nil || further && len(a.got) == 0
		got = append(got, p.Library.Put(a.got...))
	}
	keys := p.Library.Pick(p.Library.Shared(got), all[0].seed.Key, p.there(true))
	if len(keys) == 0 {
		p.Changed() // the songs here may have other places now
		if quiet {
			p.noMore(r)
		}
		return !quiet
	}
	p.Queue.AddSimilar(keys...)
	p.cancelRefill()
	p.asks, p.gaveUp = 0, nil
	if quiet {
		p.quiet = time.Now().Add(quietFor)
	}
	p.Changed()
	p.unsaved.queue = true
	if p.waiting {
		p.finishRefill()
	}
	return false
}

// there says of a song that it is there already, also from elsewhere: since
// something was started or, with played, in the queue at all and lately.
func (p *Player) there(played bool) func(library.Key) bool {
	keys := map[library.Key]bool{}
	var those library.Those
	add := func(k library.Key) {
		if !keys[k] {
			keys[k] = true
			those.Add(p.Library.Place(k))
		}
	}
	for _, k := range p.Queue.Since(library.Chosen, library.Added, library.Passed, library.Similar) {
		add(k)
	}
	if h := p.Library.History(); played {
		for _, e := range p.Queue.Entries() {
			add(e.Key)
		}
		for _, one := range h[:min(historyWindow, len(h))] {
			add(one.Key)
		}
	}
	return func(k library.Key) bool {
		return slices.ContainsFunc(p.Library.Places(k), func(o library.Key) bool { return keys[o] }) || those.Again(p.Library.Place(k))
	}
}

// moreFiles are others on this computer: of the same artists first.
func (p *Player) moreFiles(started []library.Key) []library.Key {
	if !p.here(library.KeyOf(library.File, "")) {
		return nil
	}
	artists, here := map[string]bool{}, map[library.Key]bool{}
	for _, k := range p.Queue.Since(library.Chosen, library.Added, library.Passed, library.Similar) {
		here[k] = true
	}
	for _, k := range started {
		artists[strings.ToLower(p.Library.Place(k).Artist)] = true
	}
	delete(artists, "")
	var theirs, others []library.Key
	for _, at := range p.Library.At(library.File) {
		if !lasts(at) || p.silent != nil && p.silent(at) || slices.ContainsFunc(p.Library.Places(at.Key), func(o library.Key) bool { return here[o] }) {
			continue
		}
		if artists[strings.ToLower(at.Artist)] {
			theirs = append(theirs, at.Key)
		} else {
			others = append(others, at.Key)
		}
	}
	for _, some := range [][]library.Key{theirs, others} {
		rand.Shuffle(len(some), func(i, j int) { some[i], some[j] = some[j], some[i] })
	}
	all := append(theirs, others...)
	all = all[:min(filesOn, len(all))] // nothing else goes on meanwhile
	keys := p.Library.Pick(all, "", p.there(true))
	if len(keys) == 0 { // rather one again than silence
		keys = p.Library.Pick(all, "", p.there(false))
	}
	return keys
}

// awaitMore stands at the end of the queue until more songs come.
func (p *Player) awaitMore(paused bool) {
	p.release()
	p.waiting, p.paused = true, paused
	p.tellWaiting()
	p.unsaved.queue = true
}

func (p *Player) tellWaiting() {
	if p.waiting && p.refill != nil && !p.refill.until.IsZero() {
		p.note = "No connection. Waiting for more music…"
	}
}

func (p *Player) noMore(r *refill) {
	switch {
	case p.refill != r || p.closed:
	case r.err != nil && p.asks+1 < refillTries && classify(r.err) != limited:
		r.until = time.Now().Add(refillWait << p.asks)
		p.asks++
		p.tellWaiting()
	case r.err != nil: // enough: the listener may ask again
		p.gaveUp = r.err
		if classify(r.err) == limited {
			p.quiet = time.Now().Add(quietFor)
		}
		p.cancelRefill()
		if p.waiting {
			p.finishRefill()
		}
	default:
		p.cancelRefill()
		if p.waiting {
			p.finishRefill()
		}
	}
}

func (p *Player) cancelRefill() {
	if p.refill != nil {
		p.refill.stop()
		p.refill = nil
	}
}

func (p *Player) finishRefill() {
	if p.waiting = false; !strings.HasPrefix(p.note, "Skipped") { // why a song didn't play is still true
		p.note = ""
	}
	p.follow(p.Queue.Continue(), p.paused, true)
}
