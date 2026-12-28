// Package player is Afloat without a window: it plays the queue, passes
// from a place that fails to another one of the same song, keeps music
// coming, and remembers where it was. What it does is asked of it through
// Control, by commands and the window.
package player

import (
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"afloat/engine"
	"afloat/library"
	"afloat/source"
	"afloat/state"
)

// Sound is the part of the engine that is used (engine.Player).
type Sound interface {
	Load(engine.Source, time.Duration, bool) uint64
	LoadAfterEnd(engine.Source, bool) uint64
	Prepare(*engine.Plan) (engine.Event, bool)
	LookAhead(uint64, string) bool
	Poise(src engine.Source, near ...string)
	TakeSwitch(uint64) (engine.Event, bool)
	SetPaused(bool)
	SeekTo(uint64, time.Duration) bool
	Heard() engine.Reading
	Settle(time.Duration) engine.Reading
	Duration() time.Duration
	Stop()
	Close()
}

// Outside is what is asked of the sources while music plays. Its calls may
// take long; they run beside the player.
type Outside interface {
	// After gives what plays after a song at one place, in order.
	After(ctx context.Context, p library.Place) ([]library.Place, error)
	// Further gives what comes behind what it, or After, gave last. None:
	// there is no more.
	Further(ctx context.Context, p library.Place) ([]library.Place, error)
	// Find looks for the same recording at other sources. same is the one
	// of them that is it by its sound, where names didn't say so.
	Find(ctx context.Context, p library.Place) (places []library.Place, same library.Key, err error)
	// Seek looks for a song that is known by name only, at one source after
	// another until enough says so of what one has.
	Seek(ctx context.Context, name library.Place, enough func([]library.Place) bool) ([]library.Place, error)
	// Ask reads anew what its source says of a place.
	Ask(ctx context.Context, p library.Place) ([]library.Place, error)
	// Source is the one of that name, if it is here.
	Source(id library.Source) (source.Source, bool)
}

const (
	historyWindow = 200              // the newest plays that autoplay avoids
	refillWait    = 30 * time.Second // after the sources could not be reached, doubled each time
	refillTries   = 5
	findsAMinute  = 6 // searches for other places that nobody asked for
	hiddenKept    = 200 * time.Millisecond
	quietFor      = 10 * time.Minute // after a source asked for it
	lockedFor     = 30 * 24 * time.Hour
	soughtFor     = 24 * time.Hour   // a song that is known by name only is found nowhere
	keepPlace     = 30 * time.Second // how often the place in a song is saved while it plays
	keepLibrary   = 2 * time.Second  // changes to the library are saved together
	keepRead      = 20 * time.Second // so is what files say of themselves, which can be read again
)

// A song that no place gives for want of a connection is tried again after
// these waits, then every retryEvery. Once that went on for retryFor it stops,
// and playing is the listener's again: nobody expects music after so long.
var retryWaits = []time.Duration{3 * time.Second, 12 * time.Second}

const (
	retryEvery = 20 * time.Second
	retryFor   = 10 * time.Minute
)

// Player holds the queue and what plays. All its methods belong to one
// goroutine, the one Post runs functions on.
type Player struct {
	Library *library.Library
	Queue   *library.Queue

	ctx   context.Context
	sound Sound
	out   Outside
	post  func(func()) // runs a function on the player's goroutine, soon
	save  func(part string, raw []byte)
	log   *slog.Logger

	gen             uint64 // the engine's load, 0 while nothing is loaded
	at              library.Key
	started, paused bool
	atEnd           bool
	position        time.Duration
	length          time.Duration
	try             *try
	refill          *refill
	refilled        map[uint64]bool // entries that were asked for more already
	near            near
	aside           []library.Key            // similar songs that wait while the list begins anew
	noMoreFiles     uint64                   // the entry behind which no other file was found
	silent          func(library.Place) bool // of a file: it is known to have no sound
	kit             func() source.Tool       // the program that is kept up to date
	waiting         bool                     // the queue has run out and more is asked for
	asks            int                      // how often in a row that failed
	gaveUp          error                    // why it isn't asked for any more
	quiet           time.Time                // nor before then
	back            backPlace
	note            string
	unplayable      unplayable
	Heard           func(time.Duration)    // music that was listened to
	missing         map[string]bool        // folders that weren't there when playing stopped for one
	looking         map[string]chan string // the folders whose drive hasn't answered yet, and where it will

	heardAt   time.Duration
	heardTime time.Time
	still     bool // nothing more of the song comes, though it was to play
	listened  time.Duration
	counted   bool
	afterSeek bool

	stood     standing // when the next song was last thought of
	prepared  *engine.Plan
	lookahead string
	finding   map[library.Key]bool      // songs whose other places are looked for now
	found     map[library.Key]time.Time // and were looked for: not again before then
	finds     []time.Time               // the last searches
	looks     int                       // how many of these are over
	turned    int                       // how often a source was turned on
	noFinds   time.Time                 // none before then: a source asked for quiet
	nobody    time.Time                 // none before then: every source is turned off
	over      int                       // songs passed over since music was last heard
	savedAt   time.Time
	kept      string // the mark of the queue that was saved last, "" before one was
	unsaved   dirty
	saving    func() // stops the timer to save the library
	savesAt   time.Time
	soon      bool // songs that may not be named any more are counted in a moment
	settings  func() ([]byte, error)
	telling   map[*telling]bool
	closed    bool

	changes uint64 // of the library, counted for windows
}

// try is one song being opened: which of its places refused, and what is
// waited for. Work under way for it ends with it.
type try struct {
	entry   uint64
	part    library.Key // the place that turned out to give only an excerpt
	partly  bool        // it is what is left
	chosen  bool        // by the listener: then an excerpt plays, and a locked place is tried again
	tried   map[library.Key]bool
	again   map[library.Key]bool
	broken  error  // some place could not be reached
	lacks   string // the program that some place needs and that isn't here
	down    string // what a source from outside has against it: "X can't be reached"
	refused bool   // some source answered that it doesn't give the song: there is a connection
	denied  bool   // one of them for other reasons than that it is locked
	waits   int
	since   time.Time // when the first of them began, by the clock on the wall: a computer that slept counts as away
	broke   int       // how often it began to play and broke off at once
	lost    int       // places that were found for it and are gone
	looking bool      // for other places
	probed  bool      // a source was asked whether it is there, in this round
	probing bool
	asked   bool          // they were looked for in this round
	from    time.Duration // where the last load began
	ctx     context.Context
	stop    func()
}

// gone is for how long there has been no connection for it.
func (t *try) gone() time.Duration { return time.Now().Round(0).Sub(t.since.Round(0)) }

// telling is something under way that names the song at k outside.
type telling struct {
	k    library.Key
	stop func()
}

// backPlace is where the song left by a step back was. When nothing earlier
// opens it goes on from there.
type backPlace struct {
	at, listened time.Duration
	counted      bool
}

type refill struct {
	stop  func()
	err   error     // the last source that could not be reached
	until time.Time // the sources could not be reached: not before then
}

// New returns a player that stands still at the queue's place.
func New(ctx context.Context, sound Sound, out Outside, l *library.Library, q *library.Queue, offset time.Duration,
	post func(func()), save func(string, []byte), log *slog.Logger) *Player {
	p := &Player{Library: l, Queue: q, ctx: ctx, sound: sound, out: out, post: post, save: save, log: log,
		paused: true, position: max(0, offset), finding: map[library.Key]bool{}, found: map[library.Key]time.Time{}, refilled: map[uint64]bool{}, missing: map[string]bool{}, looking: map[string]chan string{}, telling: map[*telling]bool{}}
	p.anew()
	l.Unlock(time.Now().Add(-lockedFor))
	if e, ok := q.Current(); ok {
		p.length = listed(l.Place(e.Key).Length, p.position)
	}
	return p
}

// listed is a length as a list gives it. A song can turn out to be longer.
func listed(length, position time.Duration) time.Duration {
	if length > 0 {
		return max(length, position)
	}
	return 0
}

// --- what the listener does ---

// PlayAll plays keys, the list of, from the one at i. A song alone that is of
// no list is as with PlayNow.
func (p *Player) PlayAll(keys []library.Key, i int, of library.Origin) {
	if i < 0 || i >= len(keys) || !p.Library.Has(keys[i]) {
		return
	}
	if len(keys) == 1 && of.ID == "" && of.Name == "" {
		p.PlayNow(keys[0])
		return
	}
	var known []library.Key
	at := 0
	for j, k := range keys {
		if j == i {
			at = len(known)
		}
		if p.Library.Has(k) {
			known = append(known, k)
		}
	}
	p.anew()
	p.Queue.Replace(known, at, of, p.leaving())
	p.begin(0, false, true, false)
}

// settleSong follows a switch that the sound has made but not told us
// about yet, even if it happened while we waited for the position.
func (p *Player) settleSong() {
	p.account(p.sound.Settle)
	if p.takeSwitch() {
		p.account(p.sound.Settle)
	}
}

// leaving is where the song stands that is left now, below zero where the
// queue is over.
func (p *Player) leaving() time.Duration {
	p.settleSong()
	over := p.Queue.Left() == 0 && p.length > 0 && p.position >= p.length-time.Second // as after a restart
	if p.atEnd || p.waiting || over {
		return -1
	}
	return p.position
}

// Jump plays the queue's entry at i.
func (p *Player) Jump(i int) bool {
	p.account(p.sound.Settle)
	if !p.Queue.Jump(i) {
		return false
	}
	p.begin(0, false, true, false)
	return true
}

// PlayNow plays a single song at once. What was added follows, then songs like
// it. A list that is left for it can be gone back to.
func (p *Player) PlayNow(k library.Key) {
	if !p.Library.Has(k) {
		return
	}
	p.anew()
	p.Queue.PlayNow(k, p.leaving())
	p.begin(0, false, true, false)
}

// Point has the song at k opened, as the listener points at it: a press then
// has its sound at once, and those near it looked up. Nothing is looked for or
// said about them otherwise, and where a press would first have to find the
// song nothing is done.
func (p *Player) Point(k library.Key, near ...library.Key) {
	if p.closed || p.gen != 0 && k == p.current().Key { // it is in hand by itself where the queue is shown
		return
	}
	if time.Now().Before(p.quiet) || time.Now().Before(p.noFinds) { // a source asked for it
		return
	}
	opens := func(k library.Key) (src engine.Source) {
		if !p.Library.Has(k) || p.gen != 0 && k == p.current().Key {
			return src
		}
		if at := p.places(k, true); len(at) > 0 {
			if o := p.Library.Place(at[0]); o.Whole() {
				src = engine.Source{Location: where(o), Duration: o.Length}
			}
		}
		return src
	}
	var others []string
	for _, k := range near[:min(len(near), 3)] {
		if src := opens(k); src.Location != "" {
			others = append(others, src.Location)
		}
	}
	if src := opens(k); src.Location != "" || len(others) > 0 {
		p.sound.Poise(src, others...)
	}
}

// Back goes on in the list that was left, where it was left.
func (p *Player) Back() bool {
	offset, ok := p.Queue.Back(p.leaving(), p.Library.Has)
	if !ok {
		return false
	}
	p.anew()
	p.begin(offset, false, true, false)
	return true
}

// Forget takes the way back to the list that was left, also off the disk.
func (p *Player) Forget() {
	if p.Queue.Away() != nil {
		p.Queue.Forget()
		p.unsaved.queue = true
	}
}

// Hide has change take from the library what an account showed. If the list that
// plays goes with it, the queue doesn't keep its name either.
func (p *Player) Hide(change func(*library.Library)) {
	id := p.Queue.Origin().ID
	_, was := p.Library.List(id)
	change(p.Library)
	if _, is := p.Library.List(id); was && !is {
		p.Queue.Unname()
		p.unsaved.queue = true
	}
}

// Add puts songs behind the list, or next: ahead of all others, behind those
// that were put there before.
func (p *Player) Add(keys []library.Key, next bool) {
	keys = slices.DeleteFunc(slices.Clone(keys), func(k library.Key) bool { return !p.Library.Has(k) })
	if next {
		p.Queue.Add(keys...)
	} else {
		p.Queue.Append(keys...)
	}
	if p.waiting && p.Queue.Left() > 0 { // what it waited for is here
		p.cancelRefill()
		p.finishRefill()
	}
	if p.atEnd && p.Queue.Left() > 0 { // the queue had ended: it goes on with these
		p.Queue.Stand()
		p.atEnd, p.position, p.length, p.note = false, 0, 0, ""
	}
	if e, ok := p.Queue.Current(); ok && p.length == 0 && p.gen == 0 {
		p.length = listed(p.Library.Place(e.Key).Length, p.position)
	}
	p.unsaved.queue = true
}

// Remove takes the entry at i out of the queue; the current one stays.
func (p *Player) Remove(i int) bool {
	if !p.Queue.Remove(i) {
		return false
	}
	p.unsaved.queue = true
	return true
}

// Toggle pauses or goes on.
func (p *Player) Toggle() {
	if p.paused {
		p.Play()
	} else {
		p.Pause()
	}
}

// Play goes on, from the start where the queue has ended.
func (p *Player) Play() {
	if !p.paused || p.closed {
		return
	}
	switch {
	case p.gen != 0:
		p.askAgain()
		p.sound.SetPaused(false)
		if p.takeSwitch() { // which can open another song, as things were
			p.sound.SetPaused(false)
		}
		p.paused, p.heardTime = false, time.Now()
	case p.waiting:
		p.paused = false
		p.askMore()
	case p.try != nil:
		p.paused = false
	case p.atEnd && p.gaveUp != nil && !time.Now().Before(p.quiet):
		p.follow(library.Refill, false, false)
	case p.atEnd:
		p.follow(p.Queue.Restart(), false, false)
	case p.Queue.Len() > 0:
		p.Queue.ClearBudget()
		p.begin(p.position, false, true, false)
	}
}

const trying = ". Trying again…" // what a note ends with while that is so

// Pause stands still. A song that is only waited for is not tried further.
func (p *Player) Pause() {
	if p.paused || p.closed {
		return
	}
	switch {
	case p.gen != 0:
		p.account(p.sound.Settle)
		p.sound.SetPaused(true)
		if p.takeSwitch() {
			p.sound.SetPaused(true)
		}
		p.paused = true
		p.unsaved.queue = true
	case p.try != nil && !p.try.looking:
		p.stop()
	default:
		p.paused = true
	}
	if strings.HasSuffix(p.note, trying) { // nothing is any more
		p.note = ""
	}
}

// Next and Previous are the steps through the queue.
func (p *Player) Next() {
	p.settleSong()
	p.note, p.over = "", 0
	p.follow(p.Queue.Next(), p.waiting && p.paused, false)
}

func (p *Player) Previous() {
	p.settleSong()
	p.note, p.over = "", 0
	p.back = backPlace{p.position, p.listened, p.counted}
	if p.listened > 3*time.Second { // also where it was sought back since
		p.Queue.Heard()
	}
	p.follow(p.Queue.Previous(p.position), false, false)
}

// Seek goes to a place in the song.
func (p *Player) Seek(to time.Duration) {
	if p.Queue.Len() == 0 {
		return
	}
	p.account(p.sound.Settle)
	if p.length > 0 {
		to = min(to, p.length)
	}
	to = max(0, to)
	if p.gen != 0 && !p.sound.SeekTo(p.gen, to) {
		p.takeSwitch()
		return
	}
	p.atEnd, p.note = false, ""
	p.position, p.heardAt, p.heardTime, p.afterSeek = to, to, time.Now(), true
	p.unsaved.queue = true
}

// SetShuffle, SetRepeat and SetAutoplay set how the queue goes on.
func (p *Player) SetShuffle(on bool) {
	p.Queue.SetShuffle(on)
	p.unsaved.queue = true
}

func (p *Player) SetRepeat(r library.Repeat) {
	p.takeSwitch() // the sound may be at a song already that goes now
	p.Queue.Repeat = r
	// Behind a list that begins anew nothing else comes. What was there already
	// is back once it doesn't.
	switch loops := p.Queue.Loops(); {
	case loops && !p.waiting:
		if p.refill != nil {
			p.cancelRefill()
			delete(p.refilled, p.current().ID)
		}
		p.aside = append(p.aside, p.Queue.DropSimilar()...)
	case loops: // it has run out: anew at once, nothing else is waited for
		p.cancelRefill()
		p.waiting, p.note = false, ""
		p.follow(p.Queue.Next(), p.paused, false)
	case !loops && len(p.aside) > 0:
		there := p.there(false)
		p.Queue.AddSimilar(slices.DeleteFunc(p.aside, func(k library.Key) bool { return !p.Library.Has(k) || there(k) })...)
		p.aside = nil
	}
	p.unsaved.queue = true
}

func (p *Player) SetAutoplay(on bool) {
	p.takeSwitch()
	p.Queue.Autoplay = on
	if on {
		clear(p.refilled)
	} else {
		p.gaveUp = nil
		p.anew()
		p.Queue.DropSimilar()
		if p.waiting {
			p.finishRefill()
		}
	}
	p.unsaved.queue = true
}

// Changed is called after a change to the library: it is saved soon.
func (p *Player) Changed() {
	p.changed()
	p.saveWithin(keepLibrary)
}

// saveWithin has the library saved after that while, or sooner if it was to be.
func (p *Player) saveWithin(wait time.Duration) {
	at := time.Now().Add(wait)
	if p.closed || p.saving != nil && !at.Before(p.savesAt) {
		return
	}
	if p.saving != nil {
		p.saving()
	}
	p.saving, p.savesAt = p.after(p.ctx, wait, func() { p.unsaved.library = true }), at
}

// Asked is Changed for what the listener did: it is saved with this turn.
func (p *Player) Asked() {
	p.changed()
	p.unsaved.library = true
}

// hidden is Changed for a song that may not be named any more. What names it
// stops now. The rest, which looks through all songs, is done in a moment, once
// for all that come together: there can be thousands.
func (p *Player) hidden() {
	p.untell()
	if !p.soon {
		p.soon = true
		p.after(p.ctx, hiddenKept, func() { p.soon = false; p.Asked() })
	}
}

// changed counts a change of the library.
func (p *Player) changed() {
	p.changes++
	p.untell()
}

// untell stops whatever names a song outside that may not be named any more.
// EndTurn does so, too: the library can learn it in many ways.
func (p *Player) untell() {
	for t := range p.telling {
		if _, ok := p.Library.Name(t.k); !ok {
			t.stop()
		}
	}
}

// tells gives what names the song at k outside a context that ends once it may
// not any more. done is called when it is over.
func (p *Player) tells(ctx context.Context, k library.Key) (its context.Context, done func()) {
	t := &telling{k: k}
	its, t.stop = context.WithCancel(ctx)
	p.telling[t] = true
	return its, func() { t.stop(); delete(p.telling, t) }
}

// --- the end of a turn ---

// dirty says what this turn has changed.
type dirty struct{ queue, place, library, settings bool }

// EndTurn is called on the loop after all that is done there. What follows
// from a change is done here and nowhere else: the next song is made ready,
// more are asked for and what has changed is saved, once.
func (p *Player) EndTurn() {
	p.untell()
	if p.closed {
		return
	}
	if now := p.standing(); now != p.stood { // looking ahead can ask outside: not for nothing
		p.stood = now
		p.autoplay()
		p.prepare()
	}
	p.store()
}

// standing is what the next songs depend on.
type standing struct {
	load            uint64
	started, paused bool
	queue           uint64
	at              int
	repeat          library.Repeat
	autoplay        bool
	library         uint64
	looks           int
}

func (p *Player) standing() standing {
	return standing{p.gen, p.started, p.paused, p.Queue.Version(), p.Queue.Pos(), p.Queue.Repeat, p.Queue.Autoplay, p.changes, p.looks}
}

// store saves what has changed.
func (p *Player) store() {
	if p.unsaved.library {
		if p.saving != nil {
			p.saving()
			p.saving = nil
		}
		raw, err := p.Library.Encode(p.Queue.Save().All())
		p.write("library", raw, err)
	}
	if p.unsaved.queue || p.unsaved.place && p.kept == "" {
		p.savedAt = time.Now()
		raw, err := state.EncodeQueue(p.Library, p.Queue.Save(), p.position)
		p.write("queue", raw, err)
		if p.kept = ""; err == nil {
			p.kept = state.Mark(raw)
		}
	} else if p.unsaved.place {
		p.savedAt = time.Now()
		raw, err := state.EncodePlace(p.kept, p.position)
		p.write("place", raw, err)
	}
	if p.unsaved.settings {
		raw, err := p.settings()
		p.write("settings", raw, err)
	}
	p.unsaved = dirty{}
}

func (p *Player) write(part string, raw []byte, err error) {
	if err != nil {
		p.log.Error("could not save", "part", part, "err", err)
		return
	}
	p.save(part, raw)
}

// --- opening a song ---

// follow goes where a step through the queue led.
func (p *Player) follow(o library.Outcome, paused, natural bool) {
	// The next song may find a connection again. Where a source asked for
	// quiet only the listener asks once more.
	if o == library.Refill && (!natural || classify(p.gaveUp) != limited) {
		p.askAgain()
	}
	p.noMoreFiles = 0
	switch {
	case o == library.Play:
		// A step doesn't choose a song: one that can't play is passed over.
		// Played again, a chosen one is still chosen.
		again := p.try != nil && p.try.entry == p.current().ID && p.try.chosen
		p.begin(0, paused, again, natural)
	case o == library.Refill && p.addFiles():
		p.follow(p.Queue.Continue(), paused, natural)
	case o == library.Refill && p.askMore():
		p.awaitMore(paused)
	default:
		p.atEnd = p.Queue.Len() > 0 && o != library.NothingPlayable
		if p.atEnd {
			switch {
			case p.gaveUp == nil:
			case classify(p.gaveUp) == limited:
				p.note = "The source asks us to wait."
			default:
				p.note = "No connection."
			}
			if p.note != "" && !strings.HasSuffix(p.note, ".") {
				p.note += "."
			}
			p.note = strings.TrimPrefix(p.note+" The queue has ended.", " ")
		}
		p.stop()
	}
}

// askAgain lets more songs be asked for after that was given up, unless a
// source still has its quiet.
func (p *Player) askAgain() {
	if p.gaveUp != nil && !time.Now().Before(p.quiet) {
		p.gaveUp, p.asks = nil, 0
		delete(p.refilled, p.current().ID)
	}
}

// begin opens the queue's current song at offset.
func (p *Player) begin(offset time.Duration, paused, chosen, natural bool) {
	e, ok := p.Queue.Current()
	if !ok {
		return
	}
	if chosen {
		p.note, p.over = "", 0
		if !natural {
			p.askAgain()
		}
	}
	p.endTry()
	p.Queue.Begun()
	p.position, p.length = offset, listed(p.Library.Place(e.Key).Length, offset)
	p.heardAt, p.heardTime, p.listened, p.counted, p.afterSeek = offset, time.Now(), 0, false, false
	p.paused, p.started, p.atEnd, p.waiting = paused, false, false, false
	p.try = &try{entry: e.ID, chosen: chosen, tried: map[library.Key]bool{}, again: map[library.Key]bool{}}
	p.try.ctx, p.try.stop = context.WithCancel(p.ctx)
	p.open(natural)
}

func (p *Player) endTry() {
	if p.try != nil {
		p.try.stop()
		p.try = nil
	}
}

// open plays the current song at the next of its places that hasn't refused.
func (p *Player) open(natural bool) {
	t := p.try
	e, _ := p.Queue.Current()
	for _, k := range p.places(e.Key, t.chosen) {
		if t.tried[k] {
			continue
		}
		p.at = k
		src := engine.Source{Location: where(p.Library.Place(k)), Duration: p.Library.Place(k).Length}
		if natural {
			p.gen = p.sound.LoadAfterEnd(src, p.paused)
		} else {
			p.gen = p.sound.Load(src, p.position, p.paused)
		}
		p.prepared, p.started, p.lookahead, t.from = nil, false, "", p.position
		p.unsaved.queue = true
		return
	}
	p.drop()
	if !t.asked {
		how := ahead // one known not to play is passed as easily as it would be ahead
		if t.chosen || t.waits > 0 {
			how = wanted
		} else if _, named := p.nameOnly(e.Key); named || t.refused {
			how = due
		}
		if p.find(e.Key, how) {
			t.looking = true
			p.unsaved.queue = true
			return
		}
		_, ok := p.Library.Name(e.Key)
		if !ok {
			_, ok = p.Library.Unsure(e.Key)
		}
		if ok && t.refused && t.broken == nil && !time.Now().Before(p.found[e.Key]) {
			t.broken = errLater
		}
		if t.broken == nil && p.unsought(e.Key) { // it isn't passed by
			t.broken = errLater
			if time.Now().Before(p.nobody) {
				t.broken = errNobody
			}
		}
	}
	if k := t.part; k != "" && t.chosen && !t.partly { // better than nothing
		t.partly = true
		delete(t.tried, k)
		p.open(natural)
		return
	}
	if _, named := p.nameOnly(e.Key); named && t.broken != nil && classify(t.broken) != passing && !p.paused && (!errors.Is(t.broken, errLater) || time.Now().Before(p.noFinds)) {
		// Nobody can be asked for it now. Those behind it that have a place play.
		if p.beyond("") {
			p.pass()
		} else {
			p.hold(t.broken)
		}
		return
	}
	switch at, locked := p.locked(e.Key); {
	case t.broken == nil:
		p.pass()
	case locked && !t.refused && !t.probed && !t.tried[at.Key] && !p.paused:
		p.probe(t, at)
	case !t.chosen && p.passOver(t):
	default:
		p.unsaved.queue = true
		p.retry(t)
	}
}

// locked is a place of the song that its source was found not to give.
func (p *Player) locked(k library.Key) (library.Place, bool) {
	for _, o := range p.Library.Places(k) {
		if at := p.Library.Place(o); !at.Whole() && p.answers(o) {
			return at, true
		}
	}
	return library.Place{}, false
}

// Switched is told once a source was turned on or off. A song of one that is
// off goes on at another place, or ends.
func (p *Player) Switched(id library.Source, on bool) {
	if on {
		// What was found nowhere may be there.
		clear(p.found)
		p.Library.SoughtAgain()
		p.turned++
		p.nobody = time.Time{}
		clear(p.refilled)
		p.lookahead = "let go" // no page: what follows is told to the engine again
		p.askAgain()
		p.Changed()
		return
	}
	if t := p.try; t != nil && p.gen != 0 && p.at.Source() == id {
		p.account(p.sound.Settle)
		if p.paused { // it keeps its place
			p.stop()
		} else {
			t.chosen, t.asked, t.broken, t.down = false, false, nil, ""
			p.open(false)
		}
	}
	if p.refill != nil { // others may know how to go on
		p.cancelRefill()
		delete(p.refilled, p.current().ID)
		if p.waiting && !p.askMore() {
			p.finishRefill()
		}
	}
	p.Changed()
}

// off says that a song's source is turned off.
func (p *Player) off(k library.Key) bool {
	o, _ := p.out.Source(k.Source())
	return !o.On()
}

// answers says that a song's source can be asked about it.
func (p *Player) answers(k library.Key) bool {
	o, _ := p.out.Source(k.Source())
	return o.Ask != nil && o.On()
}

// here says that a song's source is, and is turned on, and one from outside
// only for a page that it still takes: nobody else is asked for it.
func (p *Player) here(k library.Key) bool {
	if k.Source() == library.Name {
		return false
	}
	o, ok := p.out.Source(k.Source())
	return ok && o.On() && (!library.Outside(k.Source()) || o.Takes != nil && o.Takes(p.Library.Place(k).Address))
}

// probe asks the source that doesn't give the song about it, to know whether
// there is a connection at all, or whether the song is still public.
func (p *Player) probe(t *try, at library.Place) {
	t.probed, t.probing, t.looking = true, true, true
	p.unsaved.queue = true
	go func() {
		got, err := p.out.Ask(t.ctx, at)
		p.post(func() {
			if p.closed || p.try != t {
				return
			}
			t.probing, t.looking = false, false
			if c := classify(err); err == nil || c != passing && c != limited {
				t.refused = true
			}
			if err == nil || source.KindOf(err) == source.Missing { // no other answer says anything of the song
				p.Library.Answered(at.Key, got)
				p.Changed()
				if now := p.Library.Place(at.Key); now.Public && now.Address != at.Address { // it moved
					delete(t.tried, at.Key)
				}
			}
			p.open(false)
		})
	}()
}

// passOver goes past a song that one source doesn't give while the other can't
// be asked: the songs after it are likely to play. After a few without music
// it is better to wait.
func (p *Player) passOver(t *try) bool {
	most := map[failure]int{passing: 3, limited: 10}[classify(t.broken)]
	if !t.refused || p.paused || p.over >= most {
		return false
	}
	p.over++
	p.pass()
	return true
}

// places are where to try a song, in order: from its file, then at the place it
// was chosen at, then at its others. Those that can't play the whole of it come last, and
// only when the listener chose the song.
func (p *Player) places(k library.Key, chosen bool) (out []library.Key) {
	var rest []library.Key
	for _, o := range p.Library.Places(k) {
		switch at := p.Library.Place(o); {
		case !p.here(o):
		case at.Whole():
			out = append(out, o)
		case chosen && !at.Blocked:
			rest = append(rest, o)
		}
	}
	out = append(out, rest...)
	// What is on this computer needs no connection, and what is on the
	// listener's own server is the file itself.
	near := func(k library.Key) int {
		if !p.Library.Place(k).Whole() {
			return 2
		}
		return map[library.Source]int{library.File: 0, library.Server: 1}[k.Source()] + 2*rank(k.Source() == library.File || k.Source() == library.Server)
	}
	slices.SortStableFunc(out, func(a, b library.Key) int { return cmp.Compare(near(a), near(b)) })
	return out
}

func where(at library.Place) string {
	if at.Key.Source() == library.File {
		return at.Key.ID()
	}
	return at.Address
}

// urgency is how much a search for a song's other places matters.
type urgency int

const (
	ahead  urgency = iota // it may play next
	due                   // it was to play just now
	wanted                // the listener chose it, or it is tried again
)

// find looks for a song's other places, if it may be named outside. Where that
// isn't sure yet, because a profile is still read, its source is asked first.
// It reports whether they are looked for now. Unless the listener wants this
// song they aren't looked for again soon, and only a few songs' are in a
// minute.
func (p *Player) find(k library.Key, how urgency) bool {
	name, ok := p.Library.Name(k)
	unsure, ask := p.Library.Unsure(k)
	at, named := p.nameOnly(k)
	switch {
	case p.finding[k]:
		return true
	case !ok && !ask || how < wanted && (time.Now().Before(p.found[k]) || named && p.soughtLately(k, at) || p.busyFinding(how)):
		return false
	}
	p.finds = append(p.finds, time.Now())
	p.finding[k] = true
	if ok {
		p.search(k, name)
	} else {
		p.ask(k, unsure)
	}
	return true
}

// searched says that the search for k's other places is over.
func (p *Player) searched(k library.Key) {
	delete(p.finding, k)
	p.looks++
}

// busyFinding reports whether no more searches of that urgency may go now.
func (p *Player) busyFinding(how urgency) bool {
	now, most := time.Now(), findsAMinute
	if how == due {
		most *= 2
	}
	p.finds = slices.DeleteFunc(p.finds, func(t time.Time) bool { return now.Sub(t) >= time.Minute })
	return now.Before(p.noFinds) || now.Before(p.nobody) || len(p.finds) >= most
}

// ask asks a source about one place of the song at k, and looks for others
// once the song may be named.
func (p *Player) ask(k library.Key, at library.Place) {
	go func() {
		got, err := p.out.Ask(p.ctx, at)
		p.post(func() {
			if p.closed {
				return
			}
			if err == nil || source.KindOf(err) == source.Missing {
				p.Library.Answered(at.Key, got)
				p.Changed()
				if name, ok := p.Library.Name(k); ok {
					p.search(k, name)
					return
				}
				if next, ok := p.Library.Unsure(k); ok && next.Key != at.Key {
					p.ask(k, next)
					return
				}
			}
			p.searched(k)
			p.found[k] = time.Now().Add(refillWait)
			if err != nil {
				p.notFound(k, err)
			}
			p.looked(k, err)
		})
	}()
}

// nameOnly gives the name of a song that no place is known for where it could
// play now.
func (p *Player) nameOnly(k library.Key) (library.Place, bool) {
	name, named := p.Library.NameOf(k)
	return name, named && len(p.places(k, false)) == 0
}

// soughtLately says that a song which is known by name was looked for
// everywhere not long ago, in vain.
func (p *Player) soughtLately(k library.Key, name library.Place) bool {
	since := time.Since(name.Sought)
	return since >= 0 && since < soughtFor || time.Now().Before(p.found[k])
}

// unsought says that a song which is known by name may be looked for, and
// wasn't lately: whether it plays isn't known.
func (p *Player) unsought(k library.Key) bool {
	at, named := p.nameOnly(k)
	_, ok := p.Library.Name(k)
	return named && ok && !p.soughtLately(k, at)
}

// seek looks for a song that is known by name only.
func (p *Player) seek(k library.Key, name library.Place) {
	ctx, done := p.tells(p.ctx, k)
	not := p.Library.Without(k)
	for _, o := range p.Library.Places(k) { // it can't play there
		not[o] = true
	}
	fitting := func(got []library.Place) []library.Place {
		return slices.DeleteFunc(library.Fitting(name, got), func(o library.Place) bool { return not[o.Key] })
	}
	turned := p.turned
	go func() {
		got, err := p.out.Seek(ctx, name, func(got []library.Place) bool { return len(fitting(got)) > 0 })
		p.post(func() {
			done()
			if p.closed {
				return
			}
			p.searched(k)
			var fit []library.Key
			if p.Library.Has(k) {
				fit = p.Library.Put(fitting(got)...)
			}
			switch _, met := p.Library.MeetFound(k, fit); {
			case met:
				delete(p.found, k)
				p.Library.SoughtAt(k, time.Time{})
				p.Changed()
				err = nil
			case errors.Is(err, errNobody):
				p.nobody = time.Now().Add(refillWait)
			case err != nil:
				p.notFound(k, err)
			case turned != p.turned && p.Library.Has(k): // it wasn't asked everywhere: once more
				if at, ok := p.Library.Name(k); ok {
					p.finding[k] = true
					p.search(k, at)
					return
				}
			default:
				p.Library.SoughtAt(k, time.Now())
				p.Changed()
			}
			p.looked(k, err)
		})
	}()
}

func (p *Player) search(k library.Key, name library.Place) {
	if _, named := p.nameOnly(k); named && name.Key.Source() == library.Name {
		p.seek(k, name)
		return
	}
	ctx, done := p.tells(p.ctx, k)
	go func() {
		got, same, err := p.out.Find(ctx, name)
		p.post(func() {
			done()
			if p.closed {
				return
			}
			p.searched(k)
			p.found[k] = time.Now().Add(lockedFor)
			if err != nil {
				p.notFound(k, err)
			}
			// Those that are the same recording by name join by themselves.
			if len(p.Library.Put(got...)) > 0 {
				if same != "" {
					p.Library.Join(k, same)
				}
				p.Changed()
			}
			p.looked(k, err)
		})
	}()
}

// notFound has a song looked for again only after a while.
func (p *Player) notFound(k library.Key, err error) {
	p.log.Info("could not look for another place", "song", k, "err", err)
	p.found[k] = time.Now().Add(refillWait)
	if classify(err) == limited {
		p.noFinds = time.Now().Add(quietFor)
	}
}

// looked goes on with the song at k, if other places for it were waited for.
func (p *Player) looked(k library.Key, err error) {
	if t := p.try; t != nil && t.looking && !t.probing && p.Library.Same(p.current().Key, k) {
		t.looking, t.asked = false, true
		if c := classify(err); c == passing || c == limited || errors.Is(err, errNobody) {
			t.broken = err
		}
		p.open(false)
	}
}

func (p *Player) current() library.Entry {
	e, _ := p.Queue.Current()
	return e
}

// retry waits and tries all places again. When that has gone on for retryFor,
// or where a source asks for quiet, the song keeps its place and playing stops.
// If another source did answer, the songs after it are likely to play: then it
// is passed over after the first waits.
func (p *Player) retry(t *try) {
	if now := time.Now(); errors.Is(t.broken, errLater) && !p.paused && !now.Before(p.noFinds) {
		// No source asked for quiet: it is looked for as soon as the minute allows.
		wait, note := time.Second, p.note
		if i := len(p.finds) - 2*findsAMinute; i >= 0 {
			wait = p.finds[i].Add(time.Minute).Sub(now)
		}
		p.note = "Looking for the next song…"
		p.after(t.ctx, wait, func() {
			if p.try == t {
				t.broken, p.note = nil, note
				p.open(false)
			}
		})
		return
	}
	if t.waits == 0 {
		t.since = time.Now()
	}
	wait := retryEvery
	if t.waits < len(retryWaits) {
		wait = retryWaits[t.waits]
	}
	passes := !p.paused && classify(t.broken) == passing
	if !passes || t.waits >= len(retryWaits) {
		if p.passOver(t) {
			return
		}
		if !passes || t.broke > len(retryWaits) || t.gone()+wait > retryFor {
			p.hold(t.broken)
			return
		}
	}
	t.waits++
	p.note = cmp.Or(t.down, "No connection") + trying
	broken, down := t.broken, t.down
	t.broken, t.down = nil, ""
	p.after(t.ctx, wait, func() {
		if p.try == t && !p.paused && t.gone() > retryFor { // the computer slept meanwhile
			t.broken, t.down = broken, down
			p.hold(broken)
		} else if p.try == t {
			clear(t.tried)
			t.asked, t.refused, t.probed, p.note = false, false, false, ""
			p.open(false)
		}
	})
}

// hold stops at the song's place and says why.
func (p *Player) hold(err error) {
	switch class := classify(err); {
	case (class == passing || class == limited) && p.try != nil && p.try.down != "":
		p.note = p.try.down + ". Play goes on from here."
	case class == silent:
		p.note = "There is no sound output. Play goes on from here."
	case class == full:
		p.note = "This computer's disk or memory is full, so no song can be opened. Play goes on from here."
	case class == away:
		p.note = "The file isn't there. Is its drive connected? Play goes on from here."
	case errors.Is(err, errLater) && !time.Now().Before(p.noFinds): // it stands still, and is looked for once it is to play
	case errors.Is(err, errNobody):
		p.note = "Nowhere to look for this song: add or turn on YouTube or SoundCloud."
	case class == limited:
		p.note = "The source asks us to wait. Play goes on from here later."
	default:
		p.note = "No connection. Play goes on from here."
	}
	p.stop()
}

// unplayable is the last song that plays nowhere although nothing is known to
// be in its way, and how many there were. denied: some place said no. It can
// have become private, so its name stays here.
type unplayable struct {
	n      int
	k      library.Key
	denied bool
}

// pass goes on to the next song in the direction of the opening, past one
// that plays nowhere.
func (p *Player) pass() {
	e := p.current()
	at := p.Library.Place(e.Key)
	why := ""
	if p.try != nil && p.try.lacks != "" {
		why = ", " + p.without(p.try.lacks)
	} else if p.try != nil && p.try.down != "" {
		why = ", " + p.try.down
	} else if !at.Locked.IsZero() {
		why = ", only encrypted"
	} else if e.Key.Source() == library.Name {
		why = ", not found"
		if p.try != nil && p.try.broken != nil {
			why = ", it couldn't be looked for now"
		}
	} else if !p.here(e.Key) {
		why = ", " + string(e.Key.Source()) + " isn't here"
		if o, ok := p.out.Source(e.Key.Source()); ok && !o.On() {
			why = ", " + strings.TrimSuffix(o.Away(), ".")
		}
	}
	// Worth a word to Afloat's makers is what nothing explains that will be over or that the listener can change.
	if t := p.try; t != nil && t.broken == nil && t.down == "" && t.lacks == "" && (why == "" || why == ", only encrypted") && p.folderGone(e.Key) == "" {
		p.unplayable = unplayable{p.unplayable.n + 1, e.Key, t.denied}
	}
	couldNot := "Could not play" + why + ": "
	why = "Skipped" + why + ": "
	note := why + at.Title
	if more, same := strings.CutPrefix(p.note, why); same {
		note += ", " + more
	} else if strings.HasPrefix(p.note, "Skipped") {
		note += " · " + p.note
	}
	p.note = library.Short(note)
	wasBack := p.Queue.Backtracking()
	switch o := p.Queue.Failed(); {
	case o == library.Play && wasBack && !p.Queue.Backtracking():
		note := p.note
		p.begin(p.back.at, p.paused, true, false)
		p.note, p.listened, p.counted = note, p.back.listened, p.back.counted
	case o == library.Play:
		p.begin(0, p.paused, false, false)
	case o == library.Refill && p.askMore():
		p.awaitMore(p.paused)
	default:
		p.note = library.Short(couldNot + at.Title)
		p.stop()
	}
}

// without says why a program that a place needs isn't here, as part of a
// sentence.
func (p *Player) without(program string) string {
	if p.kit != nil {
		if t := p.kit(); t.Program == program && t.Kept && t.Trouble != "" { // the rest stands with its source
			why, _, _ := strings.Cut(strings.TrimSuffix(t.Trouble, "."), ". ")
			if rest, the := strings.CutPrefix(why, "The "); the {
				why = "the " + rest
			}
			return strings.ReplaceAll(why, ": ", ", ")
		}
	}
	return program + " isn't installed"
}

// failed goes on after the place that was loaded gave nothing, or no more.
func (p *Player) failed(err error) {
	t, k := p.try, p.at
	class := classify(err)
	if p.position > t.from+10*time.Second { // it played well until here
		clear(t.tried)
		clear(t.again)
		t.waits, t.broke, t.refused = 0, 0, false
	} else if p.started {
		t.broke++
	}
	p.log.Info("a place failed", "place", k, "at", p.position, "err", err)
	if class == silent || class == full { // the next one would do no better
		p.hold(err)
		return
	}
	if gone := p.folderGone(k); gone != "" {
		// Once is enough: a listener who went on doesn't want to stop at
		// every song of it.
		if err, class = errAway, away; p.missing[gone] && !t.chosen {
			class = refused
		}
		p.missing[gone] = true
	}
	over := errors.Is(err, io.EOF) && p.position > 0 // it has no more than was heard
	switch {
	case errors.Is(err, source.ErrExcerpt) && t.part == "": // the whole song may be elsewhere
		p.Library.SetPreview(k, true)
		p.Changed()
		t.tried[k], t.again[k], t.refused, t.part = true, true, true, k
	case (over && class != away || class == unclear) && !t.again[k]:
		t.again[k] = true
	case over && class != away:
		p.follow(p.Queue.Ended(), p.paused, false)
		return
	case (class == passing || class == limited) && library.Outside(k.Source()):
		// Trouble at a source from outside is its own: the others' songs play on.
		if class == passing && !t.again[k] {
			t.again[k] = true
			break
		}
		t.tried[k], t.down = true, p.trouble(k.Source(), class)
		if !p.beyond(k.Source()) {
			t.broken = err
		}
	case class == passing || class == limited || class == away:
		t.tried[k], t.broken, t.down = true, err, ""
	case class == lacking:
		var m engine.Missing
		errors.As(err, &m)
		t.tried[k], t.lacks = true, m.Program
	case class == locked:
		p.Library.SetLocked(k, time.Now())
		p.Changed()
		if t.tried[k], t.refused = true, true; t.lost < 3 && p.Library.FoundFor(k) {
			// Another that fits may play.
			t.lost, t.asked = t.lost+1, false
			delete(p.found, p.current().Key)
			p.Library.SoughtAt(p.current().Key, time.Time{})
		}
	case class == refused && vanished(err) && t.lost < 3 && p.Library.Lose(k):
		// It was found for a song that is known by name: there may be another.
		t.lost, t.asked = t.lost+1, false
		delete(p.found, p.current().Key)
		p.Library.SoughtAt(p.current().Key, time.Time{})
		p.Changed()
	default:
		t.tried[k], t.refused = true, t.refused || class == refused && k.Source() != library.File
		t.denied = t.denied || class == refused
		if class == refused && p.answers(k) && notThere(err) { // or private by now
			if p.Library.Doubt(k) && !t.probed { // or its artist goes by another name
				p.hidden()
				p.probe(t, p.Library.Place(k))
				return
			}
			p.Library.Answered(k, nil)
			p.hidden()
		}
	}
	p.open(false)
}

// trouble is what keeps a source from playing, for the listener.
func (p *Player) trouble(id library.Source, class failure) string {
	o, _ := p.out.Source(id)
	if class == limited {
		return o.Name + " asks us to wait"
	}
	return o.Name + " can't be reached"
}

// beyond says that a song after this one can play without that source.
func (p *Player) beyond(id library.Source) bool {
	q := p.Queue.Copy()
	for o := q.Failed(); o == library.Play; o = q.Failed() {
		e, _ := q.Current()
		if slices.ContainsFunc(p.places(e.Key, false), func(k library.Key) bool { return k.Source() != id }) {
			return true
		}
	}
	return false
}

const driveAnswers = 500 * time.Millisecond // what it is asked for else is long known to the system

// stat may never come back, from a network drive that went away say.
var stat = os.Stat

// folderGone is the uppermost folder on the way to a file that isn't there,
// or nothing while the file's own folder is. One whose drive doesn't answer
// isn't there: all of the player waits here meanwhile.
func (p *Player) folderGone(k library.Key) string {
	if k.Source() != library.File {
		return ""
	}
	its := filepath.Dir(k.ID())
	is := p.looking[its]
	if is == nil || len(is) > 0 { // what came too late may be long over
		is = make(chan string, 1)
		go func() {
			gone := ""
			for dir := its; ; dir = filepath.Dir(dir) {
				if _, err := stat(dir); !errors.Is(err, fs.ErrNotExist) {
					is <- gone
					return
				}
				gone = dir
			}
		}()
	}
	select {
	case gone := <-is:
		delete(p.looking, its)
		return gone
	case <-time.After(driveAnswers):
	}
	p.looking[its] = is
	for other, is := range p.looking { // most likely on the same drive
		if len(is) == 0 && p.missing[other] {
			return other
		}
	}
	return its
}

// NotWhole is told when a page turned out to be offered only encrypted, or only
// an excerpt of it, also where only the next song was looked up.
func (p *Player) NotWhole(page string, excerpt bool) {
	for _, e := range p.Queue.Entries()[max(0, p.Queue.Pos()):] {
		for _, k := range p.Library.Places(e.Key) { // a name plays at another one
			if at := p.Library.Place(k); at.Address == page && at.Whole() {
				if excerpt {
					p.Library.SetPreview(k, true)
				} else {
					p.Library.SetLocked(k, time.Now())
				}
				p.Changed()
				return
			}
		}
	}
}

// --- what the engine says ---

// Event takes an engine event.
func (p *Player) Event(ev engine.Event) {
	switch {
	case p.closed || p.gen == 0:
	case ev.Kind == engine.Advanced:
		p.advanced(ev)
	case ev.Gen != p.gen:
	case ev.Kind == engine.Started:
		p.nowPlays()
	case ev.Kind == engine.Failed && p.started && classify(ev.Err) != silent:
		// Only a seek fails once a song plays. It keeps the place heard.
		p.account(p.sound.Settle)
		p.afterSeek = false
		p.failed(ev.Err)
	case ev.Kind == engine.Failed:
		if ev.Final > 0 {
			p.ended(ev)
		}
		p.failed(ev.Err)
	case ev.Kind == engine.Ended:
		p.account(p.sound.Settle)
		p.ended(ev)
		if ev.Err != nil {
			p.failed(ev.Err)
			return
		}
		p.note = ""
		p.follow(p.Queue.Ended(), p.paused, true)
	}
}

// ended takes the place where a song ran out.
func (p *Player) ended(ev engine.Event) {
	if ev.Length > 0 {
		p.length = ev.Length
	}
	if ev.Final > 0 {
		p.position = ev.Final
		p.hear(ev.Final)
	}
}

func (p *Player) nowPlays() {
	p.started, p.over = true, 0
	p.Queue.Opened()
	if p.at.Source() == library.File { // its folder is there again
		maps.DeleteFunc(p.missing, func(gone string, _ bool) bool { return strings.HasPrefix(p.at.ID(), gone+string(filepath.Separator)) })
	}
	if p.try != nil {
		p.try.broken = nil
	}
	if at := p.Library.Place(p.at); !at.Locked.IsZero() {
		p.Library.SetLocked(p.at, time.Time{}) // it is offered again
		p.Changed()
	}
	p.updateLength()
}

// opening says that a song is being opened, and hasn't sounded yet.
func (p *Player) opening() bool { return p.gen != 0 && !p.started && !p.paused }

// Busy says that Tick has something to do.
func (p *Player) Busy() bool { return !p.closed && !p.paused && (p.started || p.waiting) }

// Tick keeps the place and the listening up to date; it is called about once
// a second while music plays.
func (p *Player) Tick() {
	if p.started && !p.paused {
		p.account(func(time.Duration) engine.Reading { return p.sound.Heard() })
		if time.Since(p.savedAt) >= keepPlace {
			p.unsaved.place = true
		}
		p.autoplay() // a source may have had its quiet
	}
	if p.waiting && !p.paused {
		p.askMore()
	}
}

func (p *Player) account(read func(time.Duration) engine.Reading) {
	if p.gen == 0 {
		return
	}
	if r := read(20 * time.Millisecond); r.Gen == p.gen {
		p.still = r.Still >= standsStill
		p.updateLength()
		p.position = max(0, r.Pos)
		if p.length > 0 {
			p.position = min(p.position, p.length)
		}
		p.hear(r.Pos)
	}
}

func (p *Player) updateLength() {
	if d := p.sound.Duration(); d > 0 {
		p.length = listed(d, p.position)
	}
}

// hear counts what was listened to, and puts the song in history.
func (p *Player) hear(pos time.Duration) {
	if !p.started || p.paused {
		return
	}
	now := time.Now()
	// A seek isn't listening: a step larger than the time that passed isn't counted.
	if d := pos - p.heardAt; d > 0 && (!p.afterSeek || d <= now.Sub(p.heardTime)+time.Second) {
		p.listened += d
		if pos > time.Minute && p.Library.Place(p.at).Preview { // no excerpt is that long: all of it is offered again
			p.Library.SetPreview(p.at, false)
			p.Changed()
		}
		if p.Heard != nil {
			p.Heard(d)
		}
	}
	if pos != p.heardAt {
		p.afterSeek = false
	}
	p.heardAt, p.heardTime = pos, now
	if !p.counted && p.listened > 0 && library.Listened(p.listened, p.length) {
		p.counted = true
		p.Library.Played(p.current().Key, now)
		p.Changed()
	}
}

// --- the next song, ready ahead ---

// following is the entry the queue would reach next, past songs that no
// known place plays whole. The queue stays as it is.
func (p *Player) following(natural bool) (library.Entry, library.Key, bool) {
	q := p.Queue.Copy()
	var o library.Outcome
	if natural {
		o = q.Ended()
	} else {
		o = q.Next()
	}
	for ; o == library.Play; o = q.Failed() {
		e, _ := q.Current()
		if places := p.places(e.Key, false); len(places) > 0 {
			return e, places[0], true
		}
		if p.find(e.Key, ahead) || p.unsought(e.Key) && !time.Now().Before(p.noFinds) && !time.Now().Before(p.nobody) {
			break // ask for the one after it once this is known
		}
	}
	return library.Entry{}, "", false
}

// prepare has the engine open what follows ahead of time.
func (p *Player) prepare() {
	for p.gen != 0 && !p.closed {
		if p.started && !p.paused {
			page := ""
			if _, k, ok := p.following(false); ok {
				page = where(p.Library.Place(k))
			}
			if page != p.lookahead && p.sound.LookAhead(p.gen, page) {
				p.lookahead = page
			}
		}
		var plan *engine.Plan
		if !p.paused {
			if e, k, ok := p.following(true); ok {
				at := p.Library.Place(k)
				plan = &engine.Plan{Gen: p.gen, Entry: e.ID, Src: engine.Source{Location: where(at), Duration: at.Length}}
			}
		}
		if plan == nil && p.prepared == nil || plan != nil && p.prepared != nil && *plan == *p.prepared {
			return
		}
		// The engine may have gone on to the old one already.
		if ev, ok := p.sound.Prepare(plan); ok && p.advanced(ev) || p.takeSwitch() {
			continue
		}
		p.prepared = plan
		return
	}
}

func (p *Player) takeSwitch() bool {
	if p.prepared == nil {
		return false
	}
	ev, ok := p.sound.TakeSwitch(p.gen)
	return ok && p.advanced(ev)
}

// advanced follows the engine to the song it went on to without a gap.
func (p *Player) advanced(ev engine.Event) bool {
	if ev.From != p.gen || ev.Gen <= p.gen || p.prepared == nil || ev.Plan != *p.prepared {
		return false
	}
	p.started = true
	p.ended(ev)
	if p.Queue.Index(ev.Plan.Entry) < 0 { // taken out in that very moment
		p.follow(p.Queue.Ended(), p.paused, false)
		return true
	}
	p.Queue.Went(ev.Plan.Entry)
	p.endTry()
	e := p.current()
	p.gen, p.prepared, p.lookahead, p.note = ev.Gen, nil, "", ""
	p.position, p.heardAt, p.heardTime, p.listened, p.counted, p.afterSeek = 0, 0, time.Now(), 0, false, false
	p.length = listed(p.Library.Place(e.Key).Length, 0)
	p.at = e.Key
	for _, k := range p.Library.Places(e.Key) {
		if where(p.Library.Place(k)) == ev.Plan.Src.Location {
			p.at = k
		}
	}
	p.try = &try{entry: e.ID, tried: map[library.Key]bool{}, again: map[library.Key]bool{}}
	p.try.ctx, p.try.stop = context.WithCancel(p.ctx)
	p.nowPlays()
	p.unsaved.queue = true
	return true
}

// --- standing still ---

// drop lets the engine's load go.
func (p *Player) drop() {
	if p.gen != 0 {
		p.sound.Stop()
	}
	p.gen, p.started, p.prepared, p.lookahead = 0, false, nil, ""
}

func (p *Player) release() {
	p.endTry()
	p.drop()
}

func (p *Player) stop() {
	p.cancelRefill()
	p.release()
	p.paused, p.waiting = true, false
	p.unsaved.queue = true
}

// Close stops and saves everything.
func (p *Player) Close() {
	if p.closed {
		return
	}
	if p.gen != 0 {
		p.sound.SetPaused(true)
		p.takeSwitch()
		p.account(p.sound.Settle)
	}
	p.cancelRefill()
	p.endTry()
	p.unsaved.library, p.unsaved.queue = true, true
	p.store()
	p.closed = true
	p.sound.Close()
}

// after runs f on the player's goroutine after a while, unless ctx ends.
func (p *Player) after(ctx context.Context, wait time.Duration, f func()) (stop func()) {
	t := time.AfterFunc(wait, func() {
		p.post(func() {
			if ctx.Err() == nil && !p.closed {
				f()
			}
		})
	})
	return func() { t.Stop() }
}

// --- what is shown ---

// Status is what the player does now.
type Status struct {
	Song     library.Place // where it was chosen
	At       library.Key   // where it plays
	Playing  bool
	Waiting  bool // it wants to play and nothing is heard yet
	Position time.Duration
	Length   time.Duration
	Note     string
}

// standsStill is how long nothing new of a song may come before that is said.
const standsStill = 3 * time.Second

// Now reports it.
func (p *Player) Now() Status {
	if p.started && !p.paused {
		p.account(func(time.Duration) engine.Reading { return p.sound.Heard() })
	}
	s := Status{Playing: p.started && !p.paused, Waiting: !p.paused && !p.started, Position: p.position, Length: p.length, Note: p.note}
	if s.Playing && p.still {
		s.Playing, s.Waiting = false, true
		if s.Note == "" {
			s.Note = "Waiting for the rest of the song…"
		}
	}
	if e, ok := p.Queue.Current(); ok {
		s.Song = p.Library.Place(e.Key)
		if s.At = p.at; p.gen == 0 {
			if s.At = e.Key; e.Key.Source() == library.Name { // a name plays where it was found
				s.At = p.Library.PlayAt(e.Key)
			}
		}
	}
	return s
}
