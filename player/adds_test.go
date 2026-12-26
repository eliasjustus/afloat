package player

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"afloat/internal/testpath"
	"afloat/source"
)

func (v *view) source(name string) toldSource {
	synctest.Wait()
	for _, s := range v.sources {
		if s.Name == name {
			return s
		}
	}
	return toldSource{}
}

func (v *view) lastSaid() string {
	synctest.Wait()
	if len(v.said) == 0 {
		return ""
	}
	return v.said[len(v.said)-1]
}

// A source that Afloat knows by name comes with one ask, and goes on coming
// when the window is closed meanwhile.
func TestWindowAddsAKnownSource(t *testing.T) {
	at(t, func(d *desk) {
		n := d.empties()
		n.from, n.waits = "https://example.org/a/soundcloud.list", make(chan struct{}, 9)
		v := d.window(nil, nil)
		if s := v.source("SoundCloud"); !s.Missing || s.AddOn != (toldAddOn{Can: true, From: "example.org"}) || !v.more.Can {
			t.Fatalf("told %+v, %+v", s, v.more)
		}
		v.ask(ask{Do: "addsource", Text: "soundcloud"})
		v.ask(ask{Do: "addsource", Text: "soundcloud"}) // twice is once
		if s := v.source("SoundCloud"); s.AddOn.Busy != "adding" || !s.Missing {
			t.Errorf("under way: %+v", s)
		}
		v.conn.Close()
		n.waits <- struct{}{}
		synctest.Wait()
		v = d.window(nil, nil)
		if s := v.source("SoundCloud"); s.Missing || !s.On || !s.Asked || s.AddOn != (toldAddOn{Can: true, Here: true, From: "example.org"}) {
			t.Errorf("added: %+v", s)
		}
		v.ask(ask{Do: "addsource", Text: "soundcloud"}) // it is here
		for _, what := range []string{"youtube", "file", "server", "nobody", ""} {
			v.ask(ask{Do: "addsource", Text: what})
		}
		if synctest.Wait(); !slices.Equal(n.asked, []string{n.from}) {
			t.Error("fetched", n.asked)
		}
		// The same word still puts a song behind this one.
		places, k := some(1)
		d.has(places)
		v.ask(ask{Do: "add", Keys: k})
		if synctest.Wait(); len(v.queue.Keys) != 1 {
			t.Error("no song was added to the queue")
		}
	})
}

// Why it was in vain stands there until the next try.
func TestWindowSaysWhyNothingCame(t *testing.T) {
	at(t, func(d *desk) {
		n := d.empties()
		v := d.window(nil, nil)
		v.ask(ask{Do: "addsource", Text: "soundcloud"})
		if s := v.source("SoundCloud"); !strings.Contains(s.AddOn.Note, "doesn't know where SoundCloud can be fetched") || s.AddOn.Busy != "" || len(n.asked) != 0 {
			t.Errorf("without an address: %+v, %v", s, n.asked)
		}
		n.from, n.fails = "https://example.org/a.list", errors.New("nothing usable came from there. Is the computer connected?")
		v.ask(ask{Do: "addsource", Text: "soundcloud"})
		if s := v.source("SoundCloud"); !s.Missing || s.AddOn.Note != "SoundCloud isn't added: nothing usable came from there. Is the computer connected?" {
			t.Errorf("told %+v", s)
		}
		n.fails, n.waits = nil, make(chan struct{}, 1)
		v.ask(ask{Do: "addsource", Text: "soundcloud"})
		if s := v.source("SoundCloud"); s.AddOn.Note != "" || s.AddOn.Busy != "adding" {
			t.Errorf("tried again: %+v", s)
		}
		n.waits <- struct{}{}
		if s := v.source("SoundCloud"); s.Missing || v.lastSaid() != "SoundCloud is added" {
			t.Errorf("told %+v, said %q", s, v.said)
		}
	})
}

// Removing says why it can't be, and what is damaged can be added anew.
func TestWindowRemovesASource(t *testing.T) {
	at(t, func(d *desk) {
		n := d.empties()
		n.from = "https://example.org/a.list"
		v := d.window(nil, nil)
		v.ask(ask{Do: "removesource", Text: "soundcloud"}) // it isn't here
		v.ask(ask{Do: "addsource", Text: "soundcloud"})
		full := errors.New("no space left on device")
		d.on(func() (string, error) { d.Saved = func() error { return full }; return "", nil })
		v.ask(ask{Do: "removesource", Text: "soundcloud"})
		if s := v.source("SoundCloud"); s.Missing || !strings.HasPrefix(s.AddOn.Note, "SoundCloud isn't gone: nothing can be saved") || s.AddOn.Busy != "" {
			t.Errorf("told %+v", s)
		}
		d.on(func() (string, error) { full = nil; return "", nil })
		v.ask(ask{Do: "removesource", Text: "soundcloud"})
		if s := v.source("SoundCloud"); !s.Missing || s.AddOn != (toldAddOn{Can: true, From: "example.org"}) || v.lastSaid() != "SoundCloud is gone from here. Its songs stay in your lists" {
			t.Errorf("told %+v, said %q", s, v.said)
		}
		n.damaged = true
		d.shelf.Reshelve()
		if s := v.source("SoundCloud"); !s.AddOn.Damaged || !s.AddOn.Can || s.Asked {
			t.Errorf("damaged: %+v", s)
		}
		n.damaged = false
		n.slot.Put(nil)
	})
}

// Somebody else's comes only after a yes, given once it was said whose it is.
func TestWindowAsksBeforeAStranger(t *testing.T) {
	at(t, func(d *desk) {
		n := d.empties()
		chosen := ""
		d.from.AddOn = func(context.Context) (string, error) { return chosen, nil }
		v := d.window(nil, nil)
		v.ask(ask{Do: "anotheryes", On: true}) // to nothing
		v.ask(ask{Do: "another"})              // and nothing was chosen
		v.ask(ask{Do: "another", Text: "http://example.org/a.afloat"})
		if synctest.Wait(); v.more != (toldMore{Can: true, Note: "Only from an address with https."}) || len(n.asked) != 0 {
			t.Errorf("told %+v, asked %v", v.more, n.asked)
		}
		v.ask(ask{Do: "another", Text: "stranger.example/a.afloat"})
		if synctest.Wait(); v.more != (toldMore{Can: true, Asks: "Another"}) {
			t.Fatalf("told %+v", v.more)
		}
		v.ask(ask{Do: "anotheryes"})
		if synctest.Wait(); v.more != (toldMore{Can: true}) || len(n.asked) != 1 {
			t.Errorf("after a no: %+v, asked %v", v.more, n.asked)
		}
		v.ask(ask{Do: "anotheryes", On: true}) // the no holds
		chosen = testpath.Of("/songs/stranger.afloat")
		v.ask(ask{Do: "another"})
		synctest.Wait()
		n.stranger = &Added{ID: "another", Name: "Another", Version: "2.0"} // which has no place yet
		v.ask(ask{Do: "anotheryes", On: true})
		if synctest.Wait(); v.more != (toldMore{Can: true}) || v.lastSaid() != "Another is used once Afloat is started again" {
			t.Errorf("after a yes: %+v, said %q", v.more, v.said)
		}
		if want := []string{"https://stranger.example/a.afloat", chosen, chosen}; !slices.Equal(n.asked, want) {
			t.Errorf("asked %v, want %v", n.asked, want)
		}
		if s := v.source("Another"); s.On || s.Missing || s.AddOn != (toldAddOn{Here: true, Later: true}) {
			t.Errorf("told %+v", s)
		}
		n.stranger = nil
		n.fails = errors.New("it isn't as its maker made it")
		v.ask(ask{Do: "another", Text: testpath.Of("/songs/b.afloat")})
		if synctest.Wait(); v.more.Note != "Not added: it isn't as its maker made it." {
			t.Errorf("told %+v", v.more)
		}
	})
}

// An Afloat that brings its sources along shows nothing of all this.
func TestWindowWithoutAddOns(t *testing.T) {
	at(t, func(d *desk) {
		v := d.window(nil, nil)
		for _, a := range []ask{{Do: "addsource", Text: "soundcloud"}, {Do: "removesource", Text: "soundcloud"}, {Do: "another", Text: "/a.afloat"}, {Do: "anotheryes", On: true}} {
			v.ask(a)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		for _, s := range v.sources {
			if s.Missing || s.AddOn != (toldAddOn{}) {
				t.Errorf("told %+v", s)
			}
		}
		if v.more != (toldMore{}) || v.over {
			t.Errorf("told %+v, over %v", v.more, v.over)
		}
	})
}

// A sign-in that a newer Afloat left goes with its source, and that is said.
func TestRemovingSaysThatAKeptSignInGoes(t *testing.T) {
	at(t, func(d *desk) {
		n := d.empties()
		out := false
		is := n.is
		was := *is.Account
		was.SignIn = &source.SigningIn{State: func() source.Signed { return source.Signed{Kept: !out} }, Out: func(context.Context) error { out = true; return nil }, Settle: func() {}}
		is.Account = &was
		n.is = is
		d.from.account().Account.SignIn = was.SignIn
		n.slot.Put(&n.is)
		synctest.Wait()
		d.want("The sign-in that a newer Afloat kept is gone, too", "sources remove soundcloud")
		if !out {
			t.Error("it is still there")
		}
	})
}
