package player

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"afloat/engine"
	"afloat/library"
	"afloat/soundcloud"
	"afloat/source"
	"afloat/state"
	"afloat/youtube"

	"afloat/internal/testpath"
)

type load struct {
	at     string
	from   time.Duration
	paused bool
	after  bool // a natural end
}

// A folder that isn't there stops the music once. Whoever goes on from there
// goes past all that was in it.
func TestFolderAwayStopsOnce(t *testing.T) {
	in(t, 0, func(r *room) {
		dir := t.TempDir()
		var keys []library.Key
		for _, path := range []string{testpath.Of("/nowhere/drive/a/1.mp3"), testpath.Of("/nowhere/drive/b/2.mp3"), testpath.Of("/nowhere/drive/3.mp3"), dir + "/4.mp3", testpath.Of("/nowhere/drive/5.mp3")} {
			keys = append(keys, r.Library.Put(place(library.KeyOf(library.File, path), path))...)
		}
		fail := func() { // whatever is loaded, as long as it is one of the folder
			for i := 0; i < 20 && r.gen != 0 && r.Queue.Pos() != 3; i++ {
				r.fails(garbled)
			}
		}
		r.PlayAll(keys, 0, library.Origin{})
		fail()
		if s := r.Now(); r.Queue.Pos() != 0 || !r.paused || !strings.HasPrefix(s.Note, "The file isn't there") {
			t.Fatalf("at %d: %+v", r.Queue.Pos(), s)
		}
		r.Play() // the listener wants this one
		fail()
		if r.Queue.Pos() != 0 || !r.paused {
			t.Fatalf("play: at %d", r.Queue.Pos())
		}
		r.Next()
		fail()
		if r.Queue.Pos() != 3 || r.paused {
			t.Fatalf("next: at %d, paused %v, %q", r.Queue.Pos(), r.paused, r.note)
		}
		r.starts()
		other := r.Library.Put(place(library.KeyOf(library.File, testpath.Of("/elsewhere/6.mp3")), "Six"), place(library.KeyOf(library.File, testpath.Of("/nowhere/drive/7.mp3")), "Seven"),
			place(library.KeyOf(library.File, testpath.Of("/elsewhere/8.mp3")), "Eight"), place(library.KeyOf(library.File, dir+"/9.mp3"), "Nine"))
		r.Add(other, false)
		r.Next() // past 5, to the first of another folder: once more
		for i := 0; i < 20 && r.gen != 0; i++ {
			r.fails(garbled)
		}
		if r.Queue.Pos() != 5 || !r.paused {
			t.Fatalf("another folder: at %d", r.Queue.Pos())
		}
		r.Next()
		for i := 0; i < 20 && r.gen != 0 && r.Queue.Pos() != 8; i++ {
			r.fails(garbled)
		}
		if r.Queue.Pos() != 8 || r.paused {
			t.Fatalf("two folders in turn: at %d, %q", r.Queue.Pos(), r.note)
		}
		r.Jump(4) // chosen
		for i := 0; i < 4 && r.gen != 0; i++ {
			r.fails(garbled)
		}
		if s := r.Now(); r.Queue.Pos() != 4 || !strings.HasPrefix(s.Note, "The file isn't there") {
			t.Fatalf("chosen: at %d: %+v", r.Queue.Pos(), s)
		}
	})
}

// sound stands in for the engine: it notes what it is told.
type sound struct {
	gen    uint64
	loads  []load
	plan   *engine.Plan
	ahead  string
	poised []string
	pos    time.Duration
	length time.Duration
	sw     *engine.Event // a switch made and not told yet
	paused bool
	closed bool
	still  time.Duration
	loaded func(gen uint64)
}

func (s *sound) load(src engine.Source, from time.Duration, paused, after bool) uint64 {
	s.gen++
	s.loads = append(s.loads, load{src.Location, from, paused, after})
	s.pos, s.length, s.plan, s.paused = from, src.Duration, nil, paused
	if s.loaded != nil {
		s.loaded(s.gen)
	}
	return s.gen
}
func (s *sound) Load(src engine.Source, from time.Duration, paused bool) uint64 {
	return s.load(src, from, paused, false)
}
func (s *sound) LoadAfterEnd(src engine.Source, paused bool) uint64 {
	return s.load(src, 0, paused, true)
}
func (s *sound) Prepare(p *engine.Plan) (engine.Event, bool) {
	if s.sw != nil {
		return s.TakeSwitch(0)
	}
	s.plan = p
	return engine.Event{}, false
}
func (s *sound) LookAhead(_ uint64, page string) bool { s.ahead = page; return true }
func (s *sound) Poise(src engine.Source, near ...string) {
	s.poised = append(append(s.poised, src.Location), near...)
}
func (s *sound) TakeSwitch(uint64) (engine.Event, bool) {
	if s.sw == nil {
		return engine.Event{}, false
	}
	ev := *s.sw
	s.sw = nil
	return ev, true
}
func (s *sound) SetPaused(p bool) { s.paused = p }
func (s *sound) SeekTo(_ uint64, to time.Duration) bool {
	if s.sw != nil {
		return false
	}
	s.pos = to
	return true
}
func (s *sound) Heard() engine.Reading               { return engine.Reading{Gen: s.gen, Pos: s.pos, Still: s.still} }
func (s *sound) Settle(time.Duration) engine.Reading { return s.Heard() }
func (s *sound) Duration() time.Duration             { return s.length }
func (s *sound) Stop()                               {}
func (s *sound) Close()                              { s.closed = true }

type outside struct {
	further func(library.Place) ([]library.Place, error)
	after   func(library.Place) ([]library.Place, error)
	find    func(library.Place) ([]library.Place, error)
	ask     func(library.Place) ([]library.Place, error)
	seek    func(library.Place) ([]library.Place, error)
	same    library.Key
	asked   []string
	mu      sync.Mutex
}

func (o *outside) note(s string) { o.mu.Lock(); o.asked = append(o.asked, s); o.mu.Unlock() }
func (o *outside) After(_ context.Context, p library.Place) ([]library.Place, error) {
	o.note("after " + string(p.Key))
	if o.after == nil {
		return nil, nil
	}
	return o.after(p)
}
func (o *outside) Further(_ context.Context, p library.Place) ([]library.Place, error) {
	if o.further == nil {
		return nil, nil
	}
	o.note("further " + string(p.Key))
	return o.further(p)
}
func (o *outside) Ask(_ context.Context, p library.Place) ([]library.Place, error) {
	o.note("ask " + string(p.Key))
	if o.ask == nil {
		return nil, soundcloud.ErrNotFound
	}
	return o.ask(p)
}
func (o *outside) Find(_ context.Context, p library.Place) ([]library.Place, library.Key, error) {
	o.note("find " + string(p.Key))
	if o.find == nil {
		return nil, "", nil
	}
	got, err := o.find(p)
	return got, o.same, err
}

func (o *outside) Seek(_ context.Context, name library.Place, enough func([]library.Place) bool) ([]library.Place, error) {
	o.note("seek " + library.Words(name))
	if o.seek == nil {
		return nil, nil
	}
	got, err := o.seek(name)
	if enough(got) {
		return got, nil
	}
	return got, err
}

func (o *outside) Source(id library.Source) (source.Source, bool) {
	s := source.Source{ID: id}
	if id == library.SoundCloud {
		s.Ask = o.Ask
	}
	return s, !library.Outside(id)
}

type room struct {
	*Player
	t     *testing.T
	s     *sound
	out   *outside
	saved map[string][]byte
	mu    sync.Mutex
	jobs  []func()
}

func place(k library.Key, title string) library.Place {
	p := library.Place{Key: k, Title: title, Artist: "Someone", Length: 200 * time.Second, Public: true}
	switch k.Source() {
	case library.SoundCloud:
		p.Address = "https://soundcloud.com/someone/" + k.ID()
	case library.YouTube:
		p.Address = "https://www.youtube.com/watch?v=" + k.ID()
	case library.File:
		p.Address, p.Public = string(k), false
	}
	return p
}

func sc(n int) library.Key { return library.KeyOf(library.SoundCloud, fmt.Sprint(n)) }
func yt(n int) library.Key { return library.KeyOf(library.YouTube, fmt.Sprint("v", n)) }
func page(k library.Key) string {
	return place(k, "").Address
}

// in runs f in a room whose clock runs only while everything waits.
func in(t *testing.T, songs int, f func(r *room)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		l := library.New()
		var keys []library.Key
		for i := 1; i <= songs; i++ {
			keys = append(keys, l.Put(place(sc(i), fmt.Sprint("Song ", i)))...)
		}
		r := &room{t: t, s: &sound{}, out: &outside{}, saved: map[string][]byte{}}
		q := library.NewQueue()
		q.Append(keys...)
		q.Autoplay = false
		r.Player = New(t.Context(), r.s, r.out, l, q, 0, func(f func()) { r.mu.Lock(); r.jobs = append(r.jobs, f); r.mu.Unlock() },
			func(part string, raw []byte) { r.saved[part] = raw }, slog.New(slog.DiscardHandler))
		f(r)
		r.Close()
		r.run()
	})
}

// run ends the turn and does what is waiting to be done, until nothing is.
func (r *room) run() {
	for {
		r.EndTurn()
		synctest.Wait()
		r.mu.Lock()
		jobs := r.jobs
		r.jobs = nil
		r.mu.Unlock()
		if len(jobs) == 0 {
			return
		}
		for _, f := range jobs {
			f()
		}
	}
}

func (r *room) wait(d time.Duration) { r.run(); time.Sleep(d); r.run() }

func (r *room) starts() { r.Event(engine.Event{Kind: engine.Started, Gen: r.gen}); r.run() }

func (r *room) plays(d time.Duration) { // music plays for d
	for ; d > 0; d -= time.Second {
		time.Sleep(time.Second)
		r.s.pos += time.Second
		r.Tick()
		r.run()
	}
}

func (r *room) fails(err error) {
	r.Event(engine.Event{Kind: engine.Failed, Gen: r.gen, Err: err})
	r.run()
}

func (r *room) ends(err error) {
	r.Event(engine.Event{Kind: engine.Ended, Gen: r.gen, Err: err, Final: r.s.pos, Length: r.s.length})
	r.run()
}

func (r *room) at(n int, loads ...string) {
	r.t.Helper()
	var got []string
	for _, l := range r.s.loads {
		got = append(got, l.at)
	}
	if r.Queue.Pos() != n || !slices.Equal(got, loads) {
		r.t.Fatalf("at %d after opening %v; want %d after %v (note %q)", r.Queue.Pos(), got, n, loads, r.note)
	}
}

func (r *room) last() load { return r.s.loads[len(r.s.loads)-1] }

var (
	gone      = errors.New("SoundCloud lookup: HTTP Error 404: the track is not available")
	offline   = errors.New("SoundCloud lookup: the connection failed or timed out")
	isLocked  = fmt.Errorf("lookup: %w", soundcloud.ErrLocked)
	garbled   = errors.New("Invalid data found when processing input")
	tooMany   = errors.New("SoundCloud lookup: HTTP Error 429: rate limited, try later")
	outputErr = fmt.Errorf("alsa: %w", engine.ErrOutputLost)
	noProgram = fmt.Errorf("opening: %w", engine.Missing{Program: "yt-dlp"})
)

func TestClassify(t *testing.T) {
	for _, c := range []struct {
		err  error
		want failure
	}{
		{gone, refused}, {offline, passing}, {isLocked, locked}, {garbled, unclear}, {tooMany, limited}, {outputErr, silent}, {nil, unclear}, {noProgram, lacking},
		{fmt.Errorf("x: %w", youtube.ErrNetwork), passing}, {&soundcloud.HTTPError{Status: 503}, passing}, {io.EOF, unclear},
		{errors.New("yt-dlp: exit status 1: ERROR: [youtube] x: Video unavailable"), refused},
		{errors.New("yt-dlp: exit status 1: HTTP error 429: video unavailable: try again"), limited}, {errors.New("yt-dlp: exit status 1: HTTP error 429: not a bot"), limited},
		{errors.New("yt-dlp: <urlopen error [Errno 101] Network is unreachable>"), passing},
		{fmt.Errorf("stream seek: %w", engine.Fail(engine.Passing, "stream: HTTP error 403")), passing}, // the address ran out
		{engine.Fail(engine.Gone, "x"), refused}, {engine.Fail(engine.Refused, "x"), refused}, {engine.Fail(engine.Limited, "x"), limited}, {engine.Fail(engine.Locked, "x"), locked}, {engine.Fail(engine.Unclear, "x"), unclear},
	} {
		if got := classify(c.err); got != c.want {
			t.Errorf("%v: %d, want %d", c.err, got, c.want)
		}
	}
}

func TestStartsSilentAndKeepsItsPlace(t *testing.T) {
	in(t, 3, func(r *room) {
		r.position = 40 * time.Second // as it was saved
		if s := r.Now(); s.Playing || s.Waiting || s.Song.Key != sc(1) || len(r.s.loads) != 0 {
			t.Fatalf("%+v", s)
		}
		r.Play()
		if l := r.last(); l.from != 40*time.Second || l.at != page(sc(1)) {
			t.Fatalf("%+v", l)
		}
		r.starts()
		r.plays(35 * time.Second)
		_, offset, err := read(t, r.saved["queue"], r.saved["place"])
		if err != nil || offset < 65*time.Second {
			t.Fatalf("saved at %v while it plays, %v", offset, err)
		}
		r.Pause()
		r.run()
		if _, offset, _ = read(t, r.saved["queue"]); offset != 75*time.Second || !r.s.paused {
			t.Fatalf("paused at %v", offset)
		}
		r.Toggle()
		if r.s.paused || len(r.s.loads) != 1 {
			t.Fatal("didn't go on")
		}
	})
}

// read reads a saved queue as the next start would, without its library.
func read(t *testing.T, raw []byte, place ...[]byte) (*library.Queue, time.Duration, error) {
	t.Helper()
	d := state.Dirs{State: t.TempDir()}
	if err := state.WriteAtomic(d.QueueFile(), raw); err != nil {
		t.Fatal(err)
	}
	for _, raw := range place {
		if err := state.WriteAtomic(d.PlaceFile(), raw); err != nil {
			t.Fatal(err)
		}
	}
	return d.LoadQueue(library.New())
}

// The queue can be megabytes: while a song plays only the place in it is written.
func TestThePlaceIsKeptWithoutTheQueue(t *testing.T) {
	in(t, 3, func(r *room) {
		r.Play()
		r.starts()
		queues, places := 0, 0
		save := r.save
		r.save = func(part string, raw []byte) {
			switch part {
			case "queue":
				queues++
			case "place":
				places++
			}
			save(part, raw)
		}
		r.plays(150 * time.Second)
		if queues > 1 || places < 3 {
			t.Fatalf("written while it plays: the queue %d times, the place %d times", queues, places)
		}
		if q, at, err := read(t, r.saved["queue"], r.saved["place"]); err != nil || q.Pos() != 0 || at < 115*time.Second || at > 150*time.Second {
			t.Fatalf("after a crash: song %d at %v, %v", q.Pos(), at, err)
		}
		r.Next() // the place of the song before doesn't count for this one
		r.starts()
		r.run()
		if q, at, err := read(t, r.saved["queue"], r.saved["place"]); err != nil || q.Pos() != 1 || at > time.Second {
			t.Fatalf("after a step: song %d at %v, %v", q.Pos(), at, err)
		}
	})
	// Nor does an earlier hearing's place count for a song that was begun again.
	for how, again := range map[string]func(r *room){
		"from its start": func(r *room) { r.Previous(); r.starts() },
		"by a seek":      func(r *room) { r.Seek(0) },
		"and stopped":    func(r *room) { r.Pause(); r.Seek(0) },
	} {
		in(t, 1, func(r *room) {
			r.Play()
			r.starts()
			r.plays(150 * time.Second)
			again(r)
			r.run()
			if _, at, err := read(t, r.saved["queue"], r.saved["place"]); err != nil || at > 2*time.Second {
				t.Errorf("begun again %s: at %v, %v", how, at, err)
			}
		})
	}
}

func TestStepsThroughTheQueue(t *testing.T) {
	in(t, 3, func(r *room) {
		r.PlayAll([]library.Key{sc(1), sc(2), sc(3)}, 1, library.Origin{})
		r.starts()
		if r.s.plan == nil || r.s.plan.Src.Location != page(sc(3)) || r.s.ahead != page(sc(3)) {
			t.Fatalf("the next one isn't prepared: %+v, %q", r.s.plan, r.s.ahead)
		}
		r.plays(5 * time.Second)
		r.Previous() // more than three seconds in: from the start
		r.at(1, page(sc(2)), page(sc(2)))
		r.starts()
		r.Previous()
		r.at(0, page(sc(2)), page(sc(2)), page(sc(1)))
		r.starts()
		r.Next()
		r.Next()
		r.starts()
		r.Next()
		if s := r.Now(); r.Queue.Pos() != 2 || s.Playing || s.Note != "The queue has ended." {
			t.Fatalf("at the end: %+v", s)
		}
		r.Add([]library.Key{sc(1)}, false)
		r.Play()
		if r.Queue.Pos() != 3 || r.last().at != page(sc(1)) {
			t.Fatalf("what was added after the end isn't played: %d", r.Queue.Pos())
		}
	})
}

func TestFollowsWithoutAGap(t *testing.T) {
	in(t, 3, func(r *room) {
		r.Play()
		r.starts()
		r.plays(120 * time.Second)
		plan := *r.s.plan
		r.Event(engine.Event{Kind: engine.Advanced, From: r.gen, Gen: r.gen + 1, Plan: plan, Final: 200 * time.Second, Length: 200 * time.Second})
		r.s.gen, r.s.pos = r.gen, 0
		r.run()
		if s := r.Now(); r.Queue.Pos() != 1 || !s.Playing || s.At != sc(2) || len(r.s.loads) != 1 || r.s.plan.Src.Location != page(sc(3)) {
			t.Fatalf("%+v, prepared %+v", s, r.s.plan)
		}
		if h := r.Library.History(); len(h) != 1 || h[0].Key != sc(1) {
			t.Fatalf("history %v", h)
		}
		// The engine went on and nobody was told yet: the listener's step counts from there.
		r.s.sw = &engine.Event{Kind: engine.Advanced, From: r.gen, Gen: r.gen + 1, Plan: *r.s.plan, Final: 200 * time.Second}
		r.s.gen++
		r.Pause()
		if r.Queue.Pos() != 2 || !r.paused {
			t.Fatalf("at %d", r.Queue.Pos())
		}
	})
}

// A song that one place doesn't give plays from another place it has.
func TestGoesToAnotherPlaceOfTheSong(t *testing.T) {
	for name, err := range map[string]error{"locked": isLocked, "gone": gone, "not reached": offline, "limited": tooMany} {
		in(t, 2, func(r *room) {
			r.Library.Put(place(yt(1), "Song 1"))
			r.Play()
			r.starts()
			r.plays(30 * time.Second)
			r.ends(err)
			r.at(0, page(sc(1)), page(yt(1)))
			if l := r.last(); l.from != 30*time.Second {
				t.Fatalf("%s: from %v", name, l.from)
			}
			r.starts()
			if s := r.Now(); s.Song.Key != sc(1) || s.At != yt(1) || s.Note != "" {
				t.Fatalf("%s: %+v", name, s)
			}
			if known := !r.Library.Place(sc(1)).Locked.IsZero(); known != (name == "locked") {
				t.Fatalf("%s: remembered as locked: %v", name, known)
			}
		})
	}
}

// A program that isn't there is named, and the songs that do without it play.
func TestMissingProgram(t *testing.T) {
	in(t, 2, func(r *room) {
		r.Library.Put(place(yt(7), "Seven"), place(yt(8), "Eight"))
		r.PlayAll([]library.Key{yt(7), yt(8), sc(1), yt(7)}, 0, library.Origin{})
		r.run()
		for r.Queue.Pos() < 2 {
			r.fails(noProgram)
		}
		r.at(2, page(yt(7)), page(yt(8)), page(sc(1)))
		r.starts()
		if s := r.Now(); !s.Playing || s.Note != "Skipped, yt-dlp isn't installed: Eight, Seven" {
			t.Errorf("%+v", s)
		}

		r.Next()
		r.fails(noProgram)
		if s := r.Now(); s.Playing || s.Waiting || s.Note != "Could not play, yt-dlp isn't installed: Seven" {
			t.Errorf("at the end: %+v", s)
		}
	})
	// It is kept up to date, and why there is none is known: that is said.
	for trouble, says := range map[string]string{
		"The newest yt-dlp doesn't run here: it needs Python 3.11 or newer.":      "Could not play, the newest yt-dlp doesn't run here, it needs Python 3.11 or newer: Seven",
		"Afloat can't fetch a newer yt-dlp. Install one yourself and it is used.": "Could not play, Afloat can't fetch a newer yt-dlp: Seven",
		"": "Could not play, yt-dlp isn't installed: Seven",
	} {
		in(t, 1, func(r *room) {
			r.Library.Put(place(yt(7), "Seven"))
			r.kit = func() source.Tool { return source.Tool{Program: "yt-dlp", Kept: true, Trouble: trouble} }
			r.PlayAll([]library.Key{yt(7)}, 0, library.Origin{})
			r.run()

			r.fails(noProgram)
			if s := r.Now(); s.Playing || s.Note != says {
				t.Errorf("%q, not %q", s.Note, says)
			}
		})
	}
}

// A song offered only encrypted is looked for elsewhere, once, and what is
// found is remembered with the song.
func TestLockedSongIsFoundElsewhere(t *testing.T) {
	in(t, 2, func(r *room) {
		r.out.find = func(p library.Place) ([]library.Place, error) {
			time.Sleep(time.Second)
			return []library.Place{place(yt(9), "Another one"), place(yt(1), p.Title)}, nil
		}
		r.Play()
		r.fails(isLocked)
		if s := r.Now(); !s.Waiting || s.Song.Key != sc(1) {
			t.Fatalf("while it looks: %+v", s)
		}
		r.wait(2 * time.Second)
		r.at(0, page(sc(1)), page(yt(1)))
		r.starts()
		r.wait(3 * time.Second)
		l, err := library.Decode(r.saved["library"])
		if err != nil || !l.Same(sc(1), yt(1)) || l.Has(yt(9)) || l.PlayAt(sc(1)) != yt(1) {
			t.Fatalf("saved: %v", err)
		}
		if !slices.Equal(r.out.asked, []string{"find soundcloud:1"}) {
			t.Fatalf("asked %v", r.out.asked)
		}
	})
}

// While a profile is read for the first time none of its songs is known to be
// public. SoundCloud is asked about the one that is needed; its name goes to
// another source only if the answer is that it is.
func TestUnsureSongIsAskedAbout(t *testing.T) {
	for _, says := range []string{"public", "private", "gone", "private meanwhile", "refused"} {
		t.Run(says, func(t *testing.T) {
			in(t, 1, func(r *room) {
				p := r.Library.Place(sc(1))
				p.Public, p.Unsure = false, true
				r.Library.Mirror(library.SoundCloud, 7, nil, []library.Place{p})
				r.out.ask = func(p library.Place) ([]library.Place, error) {
					time.Sleep(time.Second)
					switch says {
					case "gone":
						return nil, soundcloud.ErrNotFound
					case "refused":
						return nil, &soundcloud.HTTPError{Status: 429}
					}
					p.Public, p.Unsure = says != "private", false
					return []library.Place{p}, nil
				}
				r.out.find = func(p library.Place) ([]library.Place, error) {
					return []library.Place{place(yt(1), p.Title)}, nil
				}
				r.Play()
				r.fails(isLocked)
				if s := r.Now(); !s.Waiting {
					t.Fatalf("while it asks: %+v", s)
				}
				if says == "private meanwhile" {
					r.Library.Hide([]library.Key{sc(1)})
				}
				r.wait(3 * time.Second)
				r.run()
				named := slices.Contains(r.out.asked, "find "+string(sc(1)))
				if named != (says == "public") {
					t.Errorf("asked %v", r.out.asked)
				}
				if named {
					r.at(0, page(sc(1)), page(yt(1)))
				}
				r.wait(20 * time.Second)
				n := 0
				for _, a := range r.out.asked {
					if strings.HasPrefix(a, "ask ") {
						n++
					}
				}
				if n > 2 {
					t.Errorf("asked %d times", n)
				}
			})
		})
	}
}

// reach is what can be reached. The engine and both sources go by it.
type reach struct {
	mu                  sync.Mutex
	soundcloud, youtube error
}

func (n *reach) set(soundcloud, youtube error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.soundcloud, n.youtube = soundcloud, youtube
}

func (n *reach) now() (soundcloud, youtube error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.soundcloud, n.youtube
}

// reaches has both sources answer as long as they can be reached.
func (r *room) reaches() *reach {
	n := &reach{}
	r.out.ask = func(p library.Place) ([]library.Place, error) {
		if err, _ := n.now(); err != nil {
			return nil, err
		}
		p.Public, p.Unsure = true, false
		return []library.Place{p}, nil
	}
	r.out.find = func(p library.Place) ([]library.Place, error) {
		time.Sleep(500 * time.Millisecond)
		if _, err := n.now(); err != nil {
			return nil, err
		}
		i, _ := strconv.Atoi(p.Key.ID())
		return []library.Place{place(yt(i), p.Title)}, nil
	}
	return n
}

// lives lets the time pass in which songs are opened as net says, half a second
// each: those of SoundCloud that locked names are offered only encrypted.
func (r *room) lives(d time.Duration, n *reach, locked func(library.Key) bool) {
	r.t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); r.wait(500 * time.Millisecond) {
		if r.gen == 0 || r.started || r.paused {
			continue
		}
		soundcloud, youtube := n.now()
		switch at := r.Player.at; {
		case at.Source() == library.YouTube && youtube != nil:
			r.fails(youtube)
		case at.Source() == library.YouTube:
			r.starts()
		case soundcloud != nil:
			r.fails(soundcloud)
		case locked(at):
			r.fails(isLocked)
		default:
			r.starts()
		}
	}
}

// SoundCloud offers songs only encrypted, and the other source can't be reached
// or wants quiet: the music goes on with the next song, whatever was known of
// the first before. Without any connection the song keeps its place.
func TestLockedSongDoesNotStopTheMusic(t *testing.T) {
	second := func(k library.Key) bool { return k == sc(2) }
	for _, known := range []string{"nothing", "locked", "another place", "both"} {
		for _, chosen := range []bool{false, true} {
			for name, away := range map[string][2]error{"away": {nil, offline}, "wants quiet": {nil, tooMany}, "no connection": {offline, offline}} {
				t.Run(fmt.Sprint(known, "/", chosen, "/", name), func(t *testing.T) {
					in(t, 3, func(r *room) {
						if known == "another place" || known == "both" {
							r.Library.Put(place(yt(2), "Song 2"))
						}
						if known == "locked" || known == "both" {
							r.Library.SetLocked(sc(2), time.Now())
						}
						n := r.reaches()
						r.Play()
						r.lives(time.Minute, n, second)
						if known == "nothing" || known == "locked" { // looked for ahead: forget what was found
							r.Library.Split(yt(2))
							clear(r.found)
						}
						n.set(away[0], away[1])
						if chosen {
							r.PlayAll([]library.Key{sc(1), sc(2), sc(3)}, 1, library.Origin{})
						} else {
							r.Next()
						}
						r.lives(2*time.Minute, n, second)
						s := r.Now()
						if away[0] != nil {
							if s.Song.Key != sc(2) || s.Playing || !strings.HasPrefix(s.Note, "No connection") {
								t.Errorf("%+v", s)
							}
						} else if s.Song.Key != sc(3) || !s.Playing || !strings.HasPrefix(s.Note, "Skipped, only encrypted: Song 2") {
							t.Errorf("%+v", s)
						}
					})
				})
			}
		}
	}
}

// A queue of songs only encrypted, and the other source is away for a moment:
// a few are passed over, not all of them.
func TestMomentWithoutTheOtherSource(t *testing.T) {
	for _, away := range []time.Duration{0, 10 * time.Second, 30 * time.Second} {
		in(t, 100, func(r *room) {
			all := func(library.Key) bool { return true }
			n := r.reaches()
			r.Play()
			r.lives(10*time.Second, n, all)
			if away > 0 {
				n.set(nil, offline)
			}
			clear(r.found)
			r.Next()
			r.lives(max(away, time.Second), n, all)
			n.set(nil, nil)
			r.lives(time.Minute, n, all)
			if i := r.Queue.Pos(); i > 5 || away < 30*time.Second && !r.started {
				t.Errorf("away for %v: at song %d, %+v", away, i+1, r.Now())
			}
		})
	}
}

// Many songs only encrypted, one after another, that the other source, which
// answers, doesn't have. A few searches go in a minute; the music waits for
// them, and nobody is said to have asked for quiet.
func TestLongRunThatNobodyHas(t *testing.T) {
	in(t, 60, func(r *room) {
		n := r.reaches()
		r.out.find = func(library.Place) ([]library.Place, error) { time.Sleep(500 * time.Millisecond); return nil, nil }
		r.Play()
		for range 10 * 60 {
			r.lives(time.Second, n, func(k library.Key) bool { return k != sc(60) })
			if note := r.Now().Note; strings.Contains(note, "asks us") {
				t.Fatalf("at song %d: %s", r.Queue.Pos()+1, note)
			}
		}
		if r.Queue.Pos() != 59 || !r.started {
			t.Errorf("at song %d, %+v", r.Queue.Pos()+1, r.Now())
		}
		if len(r.out.asked) > 60 {
			t.Errorf("%d searches", len(r.out.asked))
		}
	})
}

// An answer that says nothing of the song takes no public song its name.
func TestOddAnswerSaysNothingOfTheSong(t *testing.T) {
	for name, c := range map[string]struct {
		err   error
		named bool
	}{"refused": {&soundcloud.HTTPError{Status: 403}, true}, "unreadable": {garbled, true}, "gone": {soundcloud.ErrNotFound, false}} {
		in(t, 3, func(r *room) {
			n := r.reaches()
			r.out.ask = func(library.Place) ([]library.Place, error) { return nil, c.err }
			n.set(nil, offline)
			r.Library.SetLocked(sc(2), time.Now())
			second := func(k library.Key) bool { return k == sc(2) }
			r.Play()
			r.lives(time.Minute, n, second)
			r.Next()
			r.lives(time.Minute, n, second)
			if _, named := r.Library.Name(sc(2)); named != c.named || !slices.Contains(r.out.asked, "ask soundcloud:2") {
				t.Errorf("%s: named %v, asked %v", name, named, r.out.asked)
			}
			if s := r.Now(); s.Song.Key != sc(3) || !s.Playing {
				t.Errorf("%s: %+v", name, s)
			}
		})
	}
}

// An answer that can't be used isn't asked for again and again.
func TestUselessAnswerIsAskedForOnce(t *testing.T) {
	in(t, 2, func(r *room) {
		p := r.Library.Place(sc(1))
		p.Public, p.Unsure = false, true
		r.Library.Mirror(library.SoundCloud, 7, nil, []library.Place{p})
		r.out.ask = func(p library.Place) ([]library.Place, error) {
			p.Address, p.Public, p.Unsure = "https://soundcloud.com/someone/%zz", true, false
			return []library.Place{p}, nil
		}
		r.Play()
		r.fails(isLocked)
		r.wait(20 * time.Second)
		if n := len(r.out.asked); n > 2 || r.Now().Song.Key != sc(2) {
			t.Errorf("asked %d times, at %s", n, r.Now().Song.Key)
		}
	})
}

// A page that isn't there for us was taken away or made private: which, nobody
// says, so the name stays here. A place known already is used all the same.
func TestSongThatIsNotThereIsNotNamed(t *testing.T) {
	in(t, 2, func(r *room) {
		r.Play()
		r.fails(gone)
		r.wait(time.Minute)
		if _, ok := r.Library.Name(sc(1)); ok || slices.Contains(r.out.asked, "find soundcloud:1") {
			t.Errorf("named %v, asked %v", ok, r.out.asked)
		}
	})
}

// One that only its sound says is the song is joined to it too.
func TestFoundByItsSound(t *testing.T) {
	in(t, 1, func(r *room) {
		r.out.find = func(library.Place) ([]library.Place, error) {
			return []library.Place{place(yt(8), "Another one"), place(yt(9), "Written otherwise")}, nil
		}
		r.out.same = yt(9)
		r.Play()
		r.fails(isLocked)
		r.at(0, page(sc(1)), page(yt(9)))
		if r.Library.Same(sc(1), yt(8)) {
			t.Error("the other one too")
		}
	})
}

// The place of the next song is settled while this one plays.
func TestNextLockedSongIsFoundAhead(t *testing.T) {
	in(t, 3, func(r *room) {
		r.out.find = func(p library.Place) ([]library.Place, error) {
			if p.Key == sc(2) {
				return nil, nil // nowhere else
			}
			return []library.Place{place(yt(3), p.Title)}, nil
		}
		r.Play()
		r.starts()
		r.NotWhole(page(sc(2)), false)
		r.run()
		if r.s.plan == nil || r.s.plan.Src.Location != page(sc(3)) {
			t.Fatalf("prepared %+v", r.s.plan)
		}
		r.NotWhole(page(sc(3)), false)
		r.run()
		if r.s.plan == nil || r.s.plan.Src.Location != page(yt(3)) || r.s.ahead != page(yt(3)) {
			t.Fatalf("prepared %+v, ahead %q", r.s.plan, r.s.ahead)
		}
	})
}

// Of a song that was whole only an excerpt is offered now. The whole one is
// looked for elsewhere, and where there is none, only a listener who chose it
// hears the excerpt.
func TestOnlyAnExcerptNow(t *testing.T) {
	short := fmt.Errorf("lookup: %w", source.ErrExcerpt)
	for name, c := range map[string]struct {
		found, chosen bool
		at            int
		loads         []string
	}{
		"it is elsewhere":              {true, true, 0, []string{page(sc(1)), page(yt(1))}},
		"it is nowhere, and chosen":    {false, true, 0, []string{page(sc(1)), page(sc(1))}},
		"it is elsewhere, and is next": {true, false, 1, []string{page(sc(1)), page(sc(2)), page(yt(1))}},
		"it is nowhere, and is next":   {false, false, 2, []string{page(sc(1)), page(sc(2)), page(sc(3))}},
	} {
		t.Run(name, func(t *testing.T) {
			in(t, 3, func(r *room) {
				r.out.find = func(p library.Place) ([]library.Place, error) {
					if !c.found {
						return nil, nil
					}
					return []library.Place{place(yt(1), p.Title)}, nil
				}
				r.Play()
				k := sc(1)
				if !c.chosen {
					r.starts()
					r.wait(time.Second)
					r.ends(nil)
					k = sc(2)
				}
				r.fails(short)
				r.wait(2 * time.Second)
				r.at(c.at, c.loads...)
				if !r.Library.Place(k).Preview {
					t.Error("it still counts as whole")
				}
				if r.fails(short); r.gen != 0 && r.last().at == page(k) {
					t.Error("it is tried again and again")
				}
			})
		})
	}
}

// An artist goes by another name now: at its old address the song isn't found,
// by its number it is.
func TestSongOfARenamedArtist(t *testing.T) {
	const now = "https://soundcloud.com/another/one"
	for name, public := range map[string]bool{"renamed": true, "private": false} {
		t.Run(name, func(t *testing.T) {
			in(t, 2, func(r *room) {
				r.out.ask = func(p library.Place) ([]library.Place, error) {
					if time.Sleep(time.Second); !public {
						return nil, fmt.Errorf("soundcloud: %w", source.Fail(source.Missing, "not there"))
					}
					p.Address, p.Public, p.Unsure = now, true, false
					return []library.Place{p}, nil
				}
				r.Play()
				r.fails(gone)
				if _, named := r.Library.Name(sc(1)); named {
					t.Error("it may be named before it is known to be public")
				}
				r.wait(2 * time.Second)
				_, named := r.Library.Name(sc(1))
				if public {
					r.at(0, page(sc(1)), now)
					r.starts()
				} else {
					r.at(1, page(sc(1)), page(sc(2)))
				}
				if named != public || slices.ContainsFunc(r.out.asked, func(a string) bool { return strings.HasPrefix(a, "find ") }) {
					t.Errorf("named %v, asked %v", named, r.out.asked)
				}
				// It ends also where the new address leads nowhere.
				if public {
					r.wait(time.Second)
					r.fails(gone)
					r.wait(2 * time.Second)
					if r.Queue.Pos() != 1 {
						t.Errorf("asked %v", r.out.asked)
					}
				}
			})
		})
	}
}

// What stays here isn't looked for outside.
func TestPrivateSongIsNotLookedFor(t *testing.T) {
	in(t, 2, func(r *room) {
		secret := place(sc(7), "Unreleased")
		secret.Public = false
		r.Library.Put(secret)
		r.PlayAll([]library.Key{sc(7), sc(1)}, 0, library.Origin{})
		r.fails(isLocked)
		r.at(1, page(sc(7)), page(sc(1)))
		if len(r.out.asked) != 0 {
			t.Fatalf("asked %v", r.out.asked)
		}
	})
}

func TestSongThatPlaysNowhereIsPassedOver(t *testing.T) {
	in(t, 3, func(r *room) {
		r.Play()
		r.fails(gone)
		r.at(1, page(sc(1)), page(sc(2)))
		r.fails(gone)
		r.starts()
		if r.at(2, page(sc(1)), page(sc(2)), page(sc(3))); r.Now().Note != "Skipped: Song 2, Song 1" {
			t.Fatalf("note %q", r.note)
		}
		r.Next()
		r.Jump(2)
		r.fails(gone)
		if s := r.Now(); s.Playing || s.Waiting || s.Note != "Could not play: Song 3" || r.Queue.Pos() != 2 {
			t.Fatalf("%+v", s)
		}
	})
}

// All fail in a queue that repeats: it stops after a while.
func TestFailuresEnd(t *testing.T) {
	in(t, 4, func(r *room) {
		r.Queue.Repeat = library.RepeatAll
		r.Play()
		for i := 0; i < 100 && r.gen != 0; i++ {
			r.fails(gone)
		}
		if r.gen != 0 || !r.paused || len(r.s.loads) > 4+library.RefillBatch {
			t.Fatalf("%d openings, paused %v", len(r.s.loads), r.paused)
		}
	})
}

// Going back past songs that don't play leads back to where it was left.
func TestBackPastFailuresReturns(t *testing.T) {
	in(t, 3, func(r *room) {
		r.Jump(2)
		r.starts()
		r.plays(2 * time.Second)
		r.Previous()
		r.fails(gone)
		r.fails(gone)
		if l := r.last(); r.Queue.Pos() != 2 || l.at != page(sc(3)) || l.from != 2*time.Second {
			t.Fatalf("at %d, %+v", r.Queue.Pos(), l)
		}
	})
}

// Without a connection the song keeps its place and is tried again for ten
// minutes. After that it starts only when the listener says so.
func TestNoConnection(t *testing.T) {
	in(t, 2, func(r *room) {
		r.Play()
		r.starts()
		r.plays(30 * time.Second)
		r.ends(offline)
		if s := r.Now(); !s.Waiting || s.Note != "No connection. Trying again…" || len(r.s.loads) != 1 {
			t.Fatalf("%+v", s)
		}
		r.wait(4 * time.Second)
		r.fails(offline)
		r.wait(13 * time.Second)
		if len(r.s.loads) != 3 || r.last().from != 30*time.Second {
			t.Fatalf("%+v", r.s.loads)
		}
		began := time.Now()
		for r.gen != 0 && time.Since(began) < time.Hour {
			r.fails(offline)
			if s := r.Now(); !r.paused && (!s.Waiting || s.Note != "No connection. Trying again…") {
				t.Fatalf("%+v", s)
			}
			r.wait(21 * time.Second)
		}
		if d := time.Since(began); d < 9*time.Minute || d > 11*time.Minute {
			t.Fatalf("tried for %v", d)
		}
		if s := r.Now(); s.Waiting || s.Position != 30*time.Second || s.Note != "No connection. Play goes on from here." || r.Queue.Pos() != 0 {
			t.Fatalf("%+v", s)
		}
		n := len(r.s.loads)
		r.wait(time.Hour)
		if len(r.s.loads) != n {
			t.Fatal("started by itself")
		}
		r.s.loads = r.s.loads[:3] // as many as before
		r.Play()
		r.starts()
		if s := r.Now(); !s.Playing || r.last().from != 30*time.Second || s.Note != "" {
			t.Fatalf("%+v", s)
		}
		// A pause while it waits ends the waiting.
		r.ends(offline)
		r.Pause()
		r.wait(time.Minute)
		if len(r.s.loads) != 4 || !r.paused {
			t.Fatalf("%d openings", len(r.s.loads))
		}
		// Too many requests: it isn't asked again by itself.
		r.Play()
		r.fails(tooMany)
		r.wait(time.Minute)
		if len(r.s.loads) != 5 || !strings.HasPrefix(r.note, "The source asks us to wait.") {
			t.Fatalf("%d openings, %q", len(r.s.loads), r.note)
		}
	})
}

// The connection comes back after some minutes: the music goes on where it was.
func TestConnectionComesBack(t *testing.T) {
	in(t, 2, func(r *room) {
		r.Play()
		r.starts()
		r.plays(30 * time.Second)
		r.ends(offline)
		r.wait(4 * time.Second)
		for range 12 {
			r.fails(offline)
			r.wait(21 * time.Second)
		}
		r.starts()
		if s := r.Now(); !s.Playing || r.last().from != 30*time.Second || s.Note != "" || r.Queue.Pos() != 0 {
			t.Fatalf("%+v", s)
		}
		// The next time it is gone counts anew.
		r.plays(time.Minute)
		r.ends(offline)
		r.wait(4 * time.Second)
		for range 20 {
			r.fails(offline)
			r.wait(21 * time.Second)
		}
		if s := r.Now(); !s.Waiting || r.paused {
			t.Fatalf("%+v", s)
		}
		// A pause in the middle of it holds.
		r.fails(offline)
		r.Pause()
		n := len(r.s.loads)
		r.wait(5 * time.Minute)
		if len(r.s.loads) != n || !r.paused {
			t.Fatal("went on although it was paused")
		}
	})
}

// A computer that slept while it waited doesn't start to play once it wakes.
func TestNoMusicAfterSleep(t *testing.T) {
	in(t, 1, func(r *room) {
		r.Play()
		r.starts()
		r.plays(30 * time.Second)
		r.ends(offline)
		r.try.since = r.try.since.Add(-8 * time.Hour) // its timers stand still meanwhile
		n := len(r.s.loads)
		r.wait(time.Minute)
		if s := r.Now(); len(r.s.loads) != n || !r.paused || s.Note != "No connection. Play goes on from here." || s.Position != 30*time.Second {
			t.Fatalf("%+v", s)
		}
	})
}

// A stream that breaks again and again without getting further ends it.
func TestStreamThatStartsAndBreaks(t *testing.T) {
	in(t, 1, func(r *room) {
		r.Play()
		for range 20 {
			if r.gen == 0 {
				break
			}
			r.starts()
			r.plays(time.Second)
			r.ends(offline)
			r.wait(20 * time.Second)
		}
		if r.gen != 0 || len(r.s.loads) > 4 {
			t.Fatalf("%d openings and no end", len(r.s.loads))
		}
	})
}

func TestUnclearFailureIsTriedOnceMore(t *testing.T) {
	in(t, 2, func(r *room) {
		r.Play()
		r.starts()
		r.plays(4 * time.Second)
		r.ends(garbled)
		if l := r.last(); len(r.s.loads) != 2 || l.from != 4*time.Second {
			t.Fatalf("%+v", r.s.loads)
		}
		r.fails(garbled)
		r.at(1, page(sc(1)), page(sc(1)), page(sc(2)))
	})
}

// A song that turns out to be over where it was left has ended.
func TestSongThatIsOver(t *testing.T) {
	in(t, 2, func(r *room) {
		r.position = 199 * time.Second
		r.Play()
		r.fails(io.EOF)
		r.fails(io.EOF)
		if r.at(1, page(sc(1)), page(sc(1)), page(sc(2))); r.note != "" {
			t.Fatalf("note %q", r.note)
		}
	})
}

func TestNoSoundOutputKeepsThePlace(t *testing.T) {
	in(t, 2, func(r *room) {
		r.Library.Put(place(yt(1), "Song 1"))
		r.Play()
		r.starts()
		r.plays(8 * time.Second)
		r.Event(engine.Event{Kind: engine.Failed, Gen: r.gen, Err: outputErr, Final: 8 * time.Second})
		r.wait(time.Minute)
		if s := r.Now(); len(r.s.loads) != 1 || s.Position != 8*time.Second || s.Waiting || !strings.HasPrefix(s.Note, "There is no sound output.") {
			t.Fatalf("%+v", s)
		}
	})
}

// Where the disk or the memory is full no song can be opened: the queue stays
// where it is instead of running through.
func TestFullComputerKeepsThePlace(t *testing.T) {
	for _, says := range []string{"yt-dlp: it could not be started: no space left on device", "ffmpeg: helper: it could not be started: cannot allocate memory", "yt-dlp: exit status 255: could not create temporary directory"} {
		in(t, 3, func(r *room) {
			r.Play()
			r.run()
			r.fails(errors.New(says))
			r.wait(time.Minute)
			if s := r.Now(); len(r.s.loads) != 1 || r.Queue.Pos() != 0 || s.Playing || s.Waiting || s.Note != "This computer's disk or memory is full, so no song can be opened. Play goes on from here." {
				t.Fatalf("%s: song %d, %d loads, %+v", says, r.Queue.Pos(), len(r.s.loads), s)
			}
			r.Play() // there is room again
			r.starts()
			if s := r.Now(); !s.Playing || s.Note != "" || r.Queue.Pos() != 0 {
				t.Fatalf("%+v", s)
			}
		})
	}
}

// An excerpt or a blocked song plays elsewhere if it can, an excerpt also
// where the listener chose it.
func TestExcerpts(t *testing.T) {
	in(t, 1, func(r *room) {
		short, blocked := place(sc(5), "Excerpt"), place(sc(6), "Blocked")
		short.Preview, blocked.Blocked = true, true
		r.Library.Put(short, blocked)
		r.PlayAll([]library.Key{sc(5), sc(5), sc(6), sc(1)}, 0, library.Origin{})
		r.run()
		r.at(0, page(sc(5)))
		r.starts()
		if r.s.plan == nil || r.s.plan.Src.Location != page(sc(1)) {
			t.Fatalf("prepared %+v", r.s.plan)
		}
		r.Next()
		r.run()
		r.at(3, page(sc(5)), page(sc(1)))
		r.SetRepeat(library.RepeatOne)
		r.Jump(0)
		r.starts()
		r.ends(nil)
		if r.Queue.Pos() != 0 || r.last().at != page(sc(5)) || len(r.s.loads) != 4 {
			t.Fatalf("a chosen excerpt isn't repeated: %d, %+v", r.Queue.Pos(), r.s.loads)
		}
	})
}

func TestMusicGoesOn(t *testing.T) {
	in(t, 2, func(r *room) {
		r.out.after = func(p library.Place) ([]library.Place, error) {
			if p.Key == sc(2) {
				return nil, nil
			}
			return []library.Place{place(sc(2), "Song 2"), place(sc(11), "More"), place(sc(12), "Even more")}, nil
		}
		r.SetAutoplay(true)
		r.Jump(1)
		r.starts()
		if r.Queue.Len() != 4 || !slices.Equal(r.out.asked, []string{"after soundcloud:2", "after soundcloud:1"}) {
			t.Fatalf("%d songs, asked %v", r.Queue.Len(), r.out.asked)
		}
		if r.s.plan == nil || r.s.plan.Src.Location != page(sc(11)) {
			t.Fatalf("prepared %+v", r.s.plan)
		}
	})
}

// The queue runs out before there is an answer: it waits, and tells so.
func TestWaitsForMore(t *testing.T) {
	in(t, 1, func(r *room) {
		down := true
		r.out.after = func(library.Place) ([]library.Place, error) {
			if down {
				return nil, youtube.ErrNetwork
			}
			return []library.Place{place(sc(11), "More")}, nil
		}
		r.SetAutoplay(true)
		r.Play()
		r.starts()
		r.ends(nil)
		if s := r.Now(); !s.Waiting || s.Note != "No connection. Waiting for more music…" {
			t.Fatalf("%+v", s)
		}
		down = false
		for range 40 {
			r.wait(time.Second)
			r.Tick()
		}
		r.run()
		if r.Queue.Pos() != 1 || r.last().at != page(sc(11)) || r.paused {
			t.Fatalf("at %d, %+v", r.Queue.Pos(), r.last())
		}
		r.starts()
		r.ends(nil) // nothing new comes: it ends
		if s := r.Now(); s.Waiting || !strings.HasSuffix(s.Note, "The queue has ended.") {
			t.Fatalf("%+v", s)
		}
	})
}

func TestHistoryCountsListening(t *testing.T) {
	in(t, 1, func(r *room) {
		r.Play()
		r.starts()
		r.plays(20 * time.Second)
		r.Seek(150 * time.Second)
		r.plays(40 * time.Second)
		if n := len(r.Library.History()); n != 0 {
			t.Fatal("skipping ahead counted as listening")
		}
		r.Seek(0)
		r.plays(45 * time.Second)
		if h := r.Library.History(); len(h) != 1 || h[0].Key != sc(1) {
			t.Fatalf("%v", h)
		}
	})
}

// Nothing that is still under way does anything after the end.
func TestClosedStaysClosed(t *testing.T) {
	in(t, 2, func(r *room) {
		r.out.find = func(library.Place) ([]library.Place, error) { time.Sleep(time.Minute); return nil, offline }
		r.Play()
		r.fails(isLocked)
		r.Close()
		r.saved = nil // a write would panic
		r.wait(time.Hour)
		r.Play()
		r.Pause()
		if len(r.s.loads) != 1 || !r.s.closed {
			t.Fatal("went on")
		}
	})
}

// Songs found nowhere don't lead to a flood of searches, neither ahead nor
// one after the other, and a source that asks for quiet gets it.
func TestSearchesKeepAPace(t *testing.T) {
	for _, fail := range []error{nil, tooMany} {
		in(t, 1, func(r *room) {
			r.out.find = func(library.Place) ([]library.Place, error) { time.Sleep(100 * time.Millisecond); return nil, fail }
			keys := []library.Key{sc(1)}
			for i := 100; i < 400; i++ {
				p := place(sc(i), fmt.Sprint("Gone ", i))
				p.Blocked = true
				keys = append(keys, r.Library.Put(p)...)
			}
			keys = append(keys, r.Library.Put(place(sc(500), "Last"))...)
			r.PlayAll(keys, 0, library.Origin{})
			r.starts()
			for range 50 {
				r.wait(100 * time.Millisecond)
			}
			most := findsAMinute
			if fail != nil {
				most = 1
			}
			if n := len(r.out.asked); n != most {
				t.Fatalf("%v: %d searches", fail, n)
			}
			if r.s.plan == nil || r.s.plan.Src.Location != page(sc(500)) {
				t.Fatalf("%v: prepared %+v", fail, r.s.plan)
			}
			r.ends(nil)
			r.wait(5 * time.Second)
			if n := len(r.out.asked); n != most || r.last().at != page(sc(500)) {
				t.Fatalf("%v: %d searches, plays %s", fail, n, r.last().at)
			}
		})
	}
}

// Asking for more music ends some time, and with a pause; a source that asks
// for quiet isn't asked again by itself.
func TestAskingForMoreEnds(t *testing.T) {
	for name, c := range map[string]struct {
		err   error
		pause bool
		most  int
	}{"no connection": {youtube.ErrNetwork, false, 5}, "paused": {youtube.ErrNetwork, true, 1}, "limited": {tooMany, false, 1}} {
		in(t, 1, func(r *room) {
			r.out.after = func(library.Place) ([]library.Place, error) { return nil, c.err }
			r.SetAutoplay(true)
			r.Play()
			r.starts()
			r.ends(nil)
			if c.pause {
				r.Pause()
			}
			for range 3600 {
				r.wait(time.Second)
				if r.Busy() {
					r.Tick()
				}
			}
			if n := len(r.out.asked); n != c.most || r.Busy() || !r.paused {
				t.Fatalf("%s: asked %d times, busy %v", name, n, r.Busy())
			}
			// Much later there is an answer again: nothing starts by itself.
			r.out.after = func(library.Place) ([]library.Place, error) { return []library.Place{place(sc(9), "More")}, nil }
			loads := len(r.s.loads)
			r.wait(8 * time.Hour)
			if len(r.s.loads) != loads {
				t.Fatalf("%s: music started by itself", name)
			}
			r.Play()
			r.run()
			if r.last().at != page(sc(9)) {
				t.Fatalf("%s: plays %s", name, r.last().at)
			}
		})
	}
}

// Once a source has asked for quiet, neither the next song nor its end asks
// again by itself, and the round isn't finished with another request.
func TestQuietIsKept(t *testing.T) {
	in(t, 3, func(r *room) {
		r.out.after = func(library.Place) ([]library.Place, error) { return nil, tooMany }
		r.SetAutoplay(true)
		r.PlayAll([]library.Key{sc(1), sc(2), sc(3)}, 1, library.Origin{})
		r.starts()
		r.plays(5 * time.Second)
		if n := len(r.out.asked); n != 1 {
			t.Fatalf("asked %d times at once", n)
		}
		r.ends(nil)
		r.starts()
		r.plays(20 * time.Minute) // a long song: the quiet is over before its end
		r.ends(nil)
		r.wait(time.Hour)
		if n := len(r.out.asked); n != 1 || r.Busy() {
			t.Fatalf("asked %d times, busy %v", n, r.Busy())
		}
		r.out.after = func(library.Place) ([]library.Place, error) { return []library.Place{place(sc(9), "More")}, nil }
		r.Play()
		r.run()
		if r.last().at != page(sc(9)) {
			t.Fatalf("plays %s", r.last().at)
		}
	})
}

// Without autoplay the end of the queue is only an end: play starts it over,
// also after asking for more was given up, and while a source has its quiet.
func TestPlayAtTheEndAfterGivingUp(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		wait time.Duration
		off  bool
	}{"autoplay off": {youtube.ErrNetwork, 20 * time.Minute, true}, "in the quiet": {tooMany, time.Minute, false}} {
		in(t, 2, func(r *room) {
			r.out.after = func(library.Place) ([]library.Place, error) { return nil, c.err }
			r.SetAutoplay(true)
			r.PlayAll([]library.Key{sc(1), sc(2)}, 1, library.Origin{})
			r.starts()
			r.ends(nil)
			for at := time.Duration(0); at < c.wait; at += time.Second {
				r.wait(time.Second)
				r.Tick()
			}
			if c.off {
				r.SetAutoplay(false)
			}
			asked := len(r.out.asked)
			r.Play()
			r.starts()
			if r.last().at != page(sc(1)) || !r.Busy() || len(r.out.asked) != asked {
				t.Fatalf("%s: plays %s, asked %d more", name, r.last().at, len(r.out.asked)-asked)
			}
		})
	}
}

// A song added while the end of the queue waits for more plays at once.
func TestAddedWhileWaiting(t *testing.T) {
	in(t, 1, func(r *room) {
		r.out.after = func(library.Place) ([]library.Place, error) { return nil, youtube.ErrNetwork }
		r.SetAutoplay(true)
		r.Play()
		r.starts()
		r.ends(nil)
		r.Add(r.Library.Put(place(sc(4), "Added")), false)
		if s := r.Now(); r.Queue.Pos() != 1 || r.last().at != page(sc(4)) || r.paused {
			t.Fatalf("%+v", s)
		}
	})
}

// Files whose folder isn't there, on a drive that isn't connected say, keep
// their place in the queue. A file that is gone by itself is passed over.
func TestFilesAway(t *testing.T) {
	in(t, 0, func(r *room) {
		dir := t.TempDir()
		at := func(path string) library.Key {
			p := place(library.KeyOf(library.File, path), path)
			return r.Library.Put(p)[0]
		}
		away := []library.Key{at(testpath.Of("/nowhere/drive/1.mp3")), at(testpath.Of("/nowhere/drive/2.mp3"))}
		r.PlayAll(away, 0, library.Origin{})
		r.starts()
		r.plays(5 * time.Second)
		r.ends(garbled)
		r.fails(garbled)
		if s := r.Now(); r.Queue.Pos() != 0 || s.Position != 5*time.Second || !strings.HasPrefix(s.Note, "The file isn't there") || s.Waiting {
			t.Fatalf("at %d: %+v", r.Queue.Pos(), s)
		}
		r.PlayAll([]library.Key{at(dir + "/gone.mp3"), at(dir + "/2.mp3")}, 0, library.Origin{})
		r.fails(garbled)
		r.fails(garbled)
		if r.Queue.Pos() != 1 {
			t.Fatalf("at %d", r.Queue.Pos())
		}
	})
}

// Why the last song didn't play is still said once nothing more comes.
func TestLackIsSaidAtTheEnd(t *testing.T) {
	in(t, 1, func(r *room) {
		r.out.after = func(library.Place) ([]library.Place, error) { return nil, nil }
		r.SetAutoplay(true)
		r.Play()
		r.fails(noProgram)
		r.wait(time.Second)
		if s := r.Now(); s.Playing || s.Waiting || s.Note != "Skipped, yt-dlp isn't installed: Song 1. The queue has ended." {
			t.Fatalf("%+v", s)
		}
	})
}

// Paused while the connection is tried again: nothing is tried any more, so
// nothing may say that it is.
func TestNoteAfterPause(t *testing.T) {
	in(t, 2, func(r *room) {
		r.Play()
		r.starts()
		r.plays(30 * time.Second)
		r.ends(offline)
		if s := r.Now(); s.Note != "No connection. Trying again…" {
			t.Fatalf("before: %+v", s)
		}
		r.Pause()
		n := len(r.s.loads)
		r.wait(time.Hour)
		if len(r.s.loads) != n {
			t.Errorf("retried while paused: %v", r.s.loads[n:])
		}
		if s := r.Now(); s.Note == "No connection. Trying again…" {
			t.Errorf("an hour after the pause, with nothing tried, it still says %q (playing %v, waiting %v)", s.Note, s.Playing, s.Waiting)
		}
	})
}

// The connection froze in the middle of a song: what was fetched has played,
// and nothing more is heard. It is said that it waits, until it goes on.
func TestStandsStill(t *testing.T) {
	in(t, 2, func(r *room) {
		r.Play()
		r.starts()
		r.plays(30 * time.Second)
		is := func(when string, still time.Duration, waits bool) {
			t.Helper()
			r.s.still = still
			r.Tick()
			r.run()
			if s := r.Now(); s.Playing == waits || s.Waiting != waits || (s.Note != "") != waits || s.Position != r.s.pos {
				t.Errorf("%s: %+v", when, s)
			}
		}
		is("it plays", 400*time.Millisecond, false)
		is("it stands still", 4*time.Second, true)
		is("it goes on", 0, false)
		is("it stands still again", 4*time.Second, true)
		if n := len(r.s.loads); n != 1 || r.paused {
			t.Errorf("%d loads, paused %v", n, r.paused)
		}
		r.Pause()
		if s := r.Now(); s.Playing || s.Waiting || s.Note != "" {
			t.Errorf("paused: %+v", s)
		}
	})
}

// A song of which only an excerpt was offered once is whole again: heard so
// where it was chosen, no list steps over it any more.
func TestExcerptIsWholeAgain(t *testing.T) {
	in(t, 3, func(r *room) {
		r.out.find = func(library.Place) ([]library.Place, error) { return nil, nil }
		again := func(d time.Duration) {
			r.Jump(1)
			r.run()
			r.starts()
			r.plays(d)
		}
		r.Play()
		r.starts()
		r.ends(nil)
		r.fails(fmt.Errorf("lookup: %w", source.ErrExcerpt)) // song 2
		if again(30 * time.Second); !r.Library.Place(sc(2)).Preview {
			t.Error("an excerpt that was chosen counts as the song")
		}
		if again(70 * time.Second); r.Library.Place(sc(2)).Preview {
			t.Error("the whole song still counts as an excerpt")
		}
	})
}
