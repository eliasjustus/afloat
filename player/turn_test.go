package player

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"afloat/engine"
	"afloat/library"
	"afloat/signin"
	"afloat/state"
)

// Many changes in one turn are saved once, as they are in the end.
func TestATurnSavesOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, q := library.New(), library.NewQueue()
		saves := map[string]int{}
		last := map[string][]byte{}
		loop := NewLoop()
		p := New(t.Context(), &sound{}, &outside{}, l, q, 0, loop.Post, func(part string, raw []byte) { saves[part]++; last[part] = raw }, slog.New(slog.DiscardHandler))
		stop, over := make(chan struct{}), make(chan struct{})
		go func() { defer close(over); loop.Run(stop, p.Busy, p.Tick, p.EndTurn) }()
		saved := func(part string) (n int) {
			synctest.Wait()
			loop.Do(func() { n = saves[part] })
			return n
		}
		loop.Do(func() {
			p.PlayAll(l.Put(place(sc(1), "One"), place(sc(2), "Two"), place(sc(3), "Three")), 0, library.Origin{})
			p.Asked()
			p.SetShuffle(true)
			p.SetShuffle(false)
			p.Remove(1)
			p.Changed()
			p.Asked()
			p.Seek(40 * time.Second)
		})
		if q, l, s := saved("queue"), saved("library"), saved("settings"); q != 1 || l != 1 || s != 0 {
			t.Fatal(q, l, s)
		}
		if got, at, err := read(t, last["queue"]); err != nil || got.Len() != 2 || at != 40*time.Second {
			t.Fatalf("%d songs at %v, %v", got.Len(), at, err)
		}
		time.Sleep(time.Minute) // what was asked for took along what was to be saved soon
		if saved("library") != 1 {
			t.Fatal("saved twice")
		}
		loop.Do(func() { p.Changed() })
		loop.Do(func() { p.Changed() })
		if saved("library") != 1 {
			t.Fatal("it doesn't wait for more")
		}
		time.Sleep(keepLibrary)
		if saved("library") != 2 {
			t.Fatal("nor is it saved later")
		}
		loop.Do(func() { p.Changed(); p.Library.Put(place(sc(9), "Nine")); p.Queue.Append(sc(9)) })
		close(stop)
		<-over
		p.Close()
		if !strings.Contains(string(last["library"]), "Nine") || !strings.Contains(string(last["queue"]), "Nine") {
			t.Fatal("the end lost what waited")
		}
	})
}

// What can wait long doesn't hold up what waits for a moment only.
func TestTheSoonerSaveCounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		saves := 0
		loop := NewLoop()
		p := New(t.Context(), &sound{}, &outside{}, library.New(), library.NewQueue(), 0, loop.Post, func(part string, _ []byte) {
			if part == "library" {
				saves++
			}
		}, slog.New(slog.DiscardHandler))
		stop, over := make(chan struct{}), make(chan struct{})
		go func() { defer close(over); loop.Run(stop, p.Busy, p.Tick, p.EndTurn) }()
		is := func(what string, want int) {
			t.Helper()
			synctest.Wait()
			got := 0
			loop.Do(func() { got = saves })
			if got != want {
				t.Errorf("%s: saved %d times, not %d", what, got, want)
			}
		}
		for range 5 { // one row of files after another
			loop.Do(func() { p.saveWithin(keepRead) })
			time.Sleep(3 * time.Second)
		}
		is("files that are read", 0)
		time.Sleep(6 * time.Second)
		is("files that were read", 1)
		loop.Do(func() { p.saveWithin(keepRead) })
		loop.Do(func() { p.Changed() })
		time.Sleep(keepLibrary + time.Millisecond)
		is("a song that was played meanwhile", 2)
		time.Sleep(time.Minute)
		is("once for both", 2)
		close(stop)
		<-over
	})
}

// Settings that change in the last turn are saved, too.
func TestTheEndSavesSettings(t *testing.T) {
	at(t, func(d *desk) {
		d.on(func() (string, error) { d.loud.setVolume(41); d.Close(); return "", nil })
		if s := d.settings(); s.Volume != 41 {
			t.Fatalf("%d", s.Volume)
		}
	})
}

// The way to the disk that signing out waits for takes along what a turn that
// isn't over has changed.
func TestSavedTakesTheTurnAlong(t *testing.T) {
	at(t, func(d *desk) {
		d.on(func() (string, error) { d.slow = time.Second; return "", nil })
		n := 0
		d.Saved = func() error {
			if n++; !strings.Contains(d.saved["library"], "Hidden") {
				return errors.New("not there yet")
			}
			return nil
		}
		hold := make(chan struct{})
		go func() {
			d.on(func() (string, error) {
				d.Library.Put(place(sc(5), "Hidden"))
				d.Library.SetLiked(sc(5), true, time.Now())
				d.Asked()
				return "", nil
			})
			err := d.Control.saved(library.SoundCloud, true)
			if err != nil {
				t.Error(err)
			}
			close(hold)
		}()
		<-hold
		if n != 1 {
			t.Fatalf("asked %d times", n)
		}
	})
}

// A song that was taken out in the moment the sound went on to it is left, and
// the one before it is heard to its end.
func TestTakenOutAsItBegins(t *testing.T) {
	in(t, 4, func(r *room) {
		r.Play()
		r.starts()
		r.plays(150 * time.Second)
		plan := *r.s.plan
		r.s.gen++
		r.s.pos = 0
		ev := engine.Event{Kind: engine.Advanced, From: r.gen, Gen: r.s.gen, Plan: plan, Final: 200 * time.Second, Length: 200 * time.Second}
		if !r.Remove(1) {
			t.Fatal("it stays")
		}
		r.Event(ev)
		r.run()
		if r.last().at != page(sc(3)) || r.Queue.Pos() != 1 || r.gen != r.s.gen {
			t.Fatalf("at %d, plays %s", r.Queue.Pos(), r.last().at)
		}
		if h := r.Library.History(); len(h) != 1 || h[0].Key != sc(1) {
			t.Fatalf("%v", h)
		}
	})
	in(t, 4, func(r *room) { // as it is told while the next is made ready
		r.Play()
		r.starts()
		ev := engine.Event{Kind: engine.Advanced, From: r.gen, Gen: r.gen + 1, Plan: *r.s.plan, Final: 200 * time.Second, Length: 200 * time.Second}
		r.s.gen, r.s.sw = r.gen+1, &ev
		r.Remove(1)
		r.run()
		if r.last().at != page(sc(3)) || r.Queue.Pos() != 1 || r.gen != r.s.gen {
			t.Fatalf("at %d, plays %s", r.Queue.Pos(), r.last().at)
		}
	})
}

// Before the loop runs there are no turns: what is left off then is saved at once.
func TestLeftOffBeforeTheLoopRuns(t *testing.T) {
	saved := map[string]string{}
	p := New(t.Context(), &sound{}, &outside{}, library.New(), library.NewQueue(), 0, func(func()) {}, func(part string, raw []byte) { saved[part] = string(raw) }, slog.New(slog.DiscardHandler))
	NewControl(p, NewLoop(), Sources{}, &level{}, UsualSettings(), nil, p.log).LeaveSelf()
	if !strings.Contains(saved["settings"], `"leaveSelf": true`) {
		t.Errorf("%q", saved["settings"])
	}
}

// While a song plays on, nobody looks ahead again.
func TestLooksAheadOnlyForAReason(t *testing.T) {
	in(t, 3, func(r *room) {
		r.Library.SetLocked(sc(2), time.Now())
		r.out.find = func(library.Place) ([]library.Place, error) { return nil, offline }
		r.Play()
		r.starts()
		r.plays(90 * time.Second) // before it counts as heard
		if n := len(r.out.asked); n != 1 {
			t.Fatalf("asked %d times: %v", n, r.out.asked)
		}
	})
}

// A single song with repeat all: whether it begins again or similar songs
// follow is autoplay's to say, so what is made ready has to change with it.
func TestAutoplayAndWhatFollows(t *testing.T) {
	in(t, 0, func(r *room) {
		k := r.Library.Put(place(sc(1), "One"))
		r.out.after = func(library.Place) ([]library.Place, error) { time.Sleep(20 * time.Second); return nil, offline } // a slow answer
		r.SetRepeat(library.RepeatAll)
		r.PlayNow(k[0])
		r.SetAutoplay(false)
		r.run()
		r.starts()
		if r.s.plan == nil {
			t.Fatal("setup: it should begin again")
		}
		r.SetAutoplay(true)
		r.run()
		if r.s.plan != nil {
			t.Errorf("autoplay on: %s is still ready to begin again without a gap", r.s.plan.Src.Location)
		}
		time.Sleep(30 * time.Second)
		r.run()
		if r.s.plan != nil {
			t.Error("and after the answer, too")
		}
	})
	in(t, 0, func(r *room) {
		k := r.Library.Put(place(sc(1), "One"))
		r.SetAutoplay(true)
		r.SetRepeat(library.RepeatAll)
		r.PlayNow(k[0])
		r.run()
		r.starts()
		if r.s.plan != nil {
			t.Fatal("setup: nothing should be ready")
		}
		r.SetAutoplay(false)
		r.run()
		if r.s.plan == nil {
			t.Error("autoplay off: nothing is made ready, the song that begins again has a gap before it")
		}
	})
}

// Taken out and paused in one turn, in the moment the sound went on to it.
func TestRemoveAndPauseInOneTurn(t *testing.T) {
	in(t, 4, func(r *room) {
		r.Play()
		r.starts()
		ev := engine.Event{Kind: engine.Advanced, From: r.gen, Gen: r.gen + 1, Plan: *r.s.plan, Final: 200 * time.Second, Length: 200 * time.Second}
		r.s.gen, r.s.sw = r.gen+1, &ev
		r.Remove(1)
		r.Pause()
		r.run()
		if r.gen != r.s.gen {
			t.Errorf("the player is at load %d, the sound at %d", r.gen, r.s.gen)
		}
		if r.paused != r.s.paused {
			t.Errorf("the player says paused=%v, the sound paused=%v, at %s", r.paused, r.s.paused, r.last().at)
		}
	})
}

// Signing out as Afloat ends: the sign-in goes only once what it showed is
// off the disk. Here the disk takes nothing any more.
func TestSignOutAsItEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := slog.New(slog.DiscardHandler)
		loop := NewLoop()
		waits := false // something was handed to the writer and isn't on the disk
		w := &web{}
		from := Sources{All: sides(w)}
		l := library.New()
		l.Put(place(sc(1), "Hidden"))
		p := New(t.Context(), &sound{}, from, l, library.NewQueue(), 0, loop.Post, func(string, []byte) { waits = true }, log)
		c := NewControl(p, loop, from, &level{}, UsualSettings(), nil, log)
		c.Saved = func() error { // as state.Writer.Wait on a full disk
			if waits {
				return errors.New("no space left on device")
			}
			return nil
		}
		stop, over := make(chan struct{}), make(chan struct{})
		go func() { defer close(over); loop.Run(stop, p.Busy, p.Tick, c.EndTurn) }()
		synctest.Wait()
		waits = false
		close(stop)                                                // quit
		c.on(func() (string, error) { c.Asked(); return "", nil }) // what signing out hides, in the last turn
		if err := c.saved(library.SoundCloud, false); err == nil {
			t.Error("it says that it is saved, and the sign-in would go: nothing was handed to the writer yet")
		}
		<-over
		p.Close()
	})
}

// The same on a good disk, but the loop has ended just before anything is hidden.
// It must not be that the sign-in is gone and what only it showed is still there.
func TestSignOutAfterTheLoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		log := slog.New(slog.DiscardHandler)
		dir := filepath.Join(t.TempDir(), "state")
		os.Mkdir(dir, 0o700)
		file := filepath.Join(dir, "library.json")
		writer := state.NewWriter(log)
		loop, w := NewLoop(), &web{}
		l := library.New()
		from := Sources{All: sides(w)}
		p := New(t.Context(), &sound{}, from, l, library.NewQueue(), 0, loop.Post, func(part string, raw []byte) { writer.Save(filepath.Join(dir, part+".json"), raw) }, log)
		c := NewControl(p, loop, from, &level{}, UsualSettings(), writer.Err, log)
		c.Saved = writer.Wait
		d := &desk{Control: c, t: t, w: w, level: &level{}, saved: map[string]string{}}
		o := signs(d)
		if err := o.keeper.Take(7, "Anna", signin.Pair{Access: "invented-7", Refresh: "invented-next-7", Client: "client", Ends: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		l.Mirror(library.SoundCloud, 7, []library.Part{{Name: "likes", Account: 7, SignedIn: true, Fetched: time.Now(), Likes: []library.Like{{Key: sc(5), At: time.Now()}}}}, []library.Place{place(sc(5), "Private like")})
		stop, over := make(chan struct{}), make(chan struct{})
		go func() { defer close(over); loop.Run(stop, p.Busy, p.Tick, c.EndTurn) }()
		loop.Do(c.Asked)
		loop.Do(func() {})
		if err := writer.Wait(); err != nil {
			t.Fatal(err)
		}
		loop.Post(func() { close(stop) })
		<-over
		gone := make(chan struct{})
		go func() { c.door.letGo(false); close(gone) }()
		p.Close()
		writer.Close()
		<-gone
		c.last.Wait()
		raw, _ := os.ReadFile(file)
		if !o.kept() && strings.Contains(string(raw), "Private like") {
			t.Error("the sign-in is gone, and what only it showed is still on the disk")
		}
	})
}
