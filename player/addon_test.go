package player

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"afloat/internal/testpath"
	"afloat/library"
	"afloat/source"
)

// place where the listener's sources come and go.
type counter struct {
	slot  *source.Slot
	is    source.Source
	asked []string
	fails error
	next  bool

	damaged  bool
	stranger *Added
	left     bool // a sign-in without its source
	from     string
	site     string        // of the newer ones
	renews   []bool        // what was said of them
	waits    chan struct{} // adding and removing wait for it, if there is one
}

func (c *counter) Left(library.Source) bool { return c.left }
func (c *counter) From(id library.Source) (string, bool) {
	return c.from, id == library.SoundCloud
}
func (c *counter) Renew(on bool)               { c.renews = append(c.renews, on) }
func (c *counter) Forget(library.Source) error { c.left = c.fails != nil; return c.fails }

func (c *counter) Added() []Added {
	if c.stranger != nil {
		return []Added{*c.stranger}
	}
	if c.damaged {
		return []Added{{ID: library.SoundCloud, Name: "SoundCloud"}}
	}
	if !c.slot.There() {
		return nil
	}
	return []Added{{ID: library.SoundCloud, Name: "SoundCloud", Version: "0.1", From: c.site}}
}

func (c *counter) Add(_ context.Context, from string, sure bool) (Added, error) {
	c.asked = append(c.asked, from)
	if c.waits != nil {
		<-c.waits
	}
	if c.fails != nil {
		return Added{}, c.fails
	}
	if strings.Contains(from, "stranger") && !sure {
		return Added{Name: "Another"}, ErrStranger
	}
	if strings.Contains(from, "stranger") || c.next {
		return Added{ID: "another", Name: "Another", Next: "2.0"}, nil
	}
	c.slot.Put(&c.is)
	return c.Added()[0], nil
}

func (c *counter) Fetch(ctx context.Context, _ library.Source) (Added, error) {
	return c.Add(ctx, c.from, false)
}
func (c *counter) Update(context.Context, library.Source) (Added, error) {
	if c.next {
		return Added{Name: "SoundCloud", Version: "0.1", Next: "0.2"}, c.fails
	}
	return Added{Name: "SoundCloud", Version: "0.1"}, c.fails
}

func (c *counter) Remove(library.Source) error {
	if c.waits != nil {
		<-c.waits
	}
	c.slot.Put(nil)
	return c.fails
}

// empties has SoundCloud's place empty, as in an Afloat that doesn't bring it.
func (d *desk) empties() *counter {
	was := d.from.All[0]
	n := &counter{slot: &source.Slot{}, is: was}
	d.from.All[0] = n.slot.Source(source.Source{ID: was.ID, Name: was.Name, Pictures: was.Pictures, Takes: was.Takes, Artist: was.Artist, ArtistList: was.ArtistList, Account: was.Account},
		"search", "open", "after", "ask", "stream", "drawn", "songs", "lists", "library")
	d.AddOns = n
	return n
}

func TestSourceComesAndGoes(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(2)
		d.w.sc = places
		n := d.empties()
		d.has(places)
		v := d.window(nil, nil)
		defer reads(d)()
		d.want(`(?s)SoundCloud +not added.*YouTube +on`, "sources")
		if s := v.sources[1]; !s.Missing || s.On || s.Asked {
			t.Errorf("told %+v", s)
		}
		v.ask(ask{Do: "play", Keys: k}) // so the window knows them
		d.rest(time.Second)
		if !v.songs[k[0]].Away {
			t.Error("a song that can't play from there isn't marked")
		}
		// Whatever needs it says which is missing, and nobody else is asked.
		d.w.forget()
		for _, what := range []string{"play https://soundcloud.com/a/one", "profile https://soundcloud.com/bert", "sources soundcloud on", "sources soundcloud off"} {
			d.want("^no: SoundCloud isn't added to Afloat.$", what)
		}
		if got := d.w.all(); len(got) != 0 {
			t.Error("asked", got)
		}
		d.want("^no: No source of that name was added", "sources remove soundcloud")
		d.want("^no: Which one", "sources add")
		d.want("^no: Only from an address with https", "sources add http://example.org/a.afloat")
		n.fails = errors.New("it isn't as its maker made it")
		d.want("^no: Not added: it isn't as its maker made it.$", "sources add a.afloat")
		n.fails, n.asked = nil, nil
		d.want("^SoundCloud is added.$", "sources add my source.afloat")
		if !slices.Equal(n.asked, []string{testpath.Of("/songs/my source.afloat")}) {
			t.Error(n.asked)
		}
		synctest.Wait()
		if s := v.sources[1]; s.Missing || !s.On || !s.Asked || v.songs[k[0]].Away {
			t.Errorf("told %+v, %+v", s, v.songs[k[0]])
		}
		d.want("anna", "profile https://soundcloud.com/anna")
		d.want("▶ Song A", "play Song A")
		d.want("^SoundCloud 0.1 is the newest.$", "sources update soundcloud")
		n.next = true
		d.want("^SoundCloud 0.2 is here. It is used once Afloat is started again.$", "sources update soundcloud")
		n.fails = errors.New("nothing usable came from there")
		d.want("^no: No newer SoundCloud: nothing usable came from there.$", "sources update soundcloud")
		n.fails = nil
		d.want("^SoundCloud is gone from here. Its songs stay in your lists.$", "sources remove SoundCloud")
		if s := v.sources[1]; !s.Missing || !v.songs[k[0]].Away || !d.Library.Has(k[0]) {
			t.Errorf("told %+v, %+v", s, v.songs[k[0]])
		}
	})
}

// With the source goes the sign-in there and what only that showed.
func TestSourceGoesWithItsSignIn(t *testing.T) {
	for _, public := range []bool{false, true} {
		at(t, func(d *desk) {
			o := signs(d)
			n := d.empties()
			n.slot.Put(&n.is)
			synctest.Wait()
			v := d.window(nil, nil)
			d.w.parts = []library.Part{{Name: "likes"}, {Name: "playlists"}}
			if public {
				d.w.profile = 7
				d.want("nna", "profile https://soundcloud.com/anna")
			}
			o.left <- struct{}{}
			if _, err := o.here(); err != nil {
				t.Fatal(err)
			}
			d.rest(time.Second)
			if !o.kept() || d.signedIn().ID != 7 {
				t.Fatal("not signed in")
			}
			// What only the sign-in showed is off the disk before the sign-in is.
			var saves []string
			d.Saved = func() error {
				d.on(func() (string, error) {
					saves = append(saves, fmt.Sprintf("kept %v, private %v", o.kept(), (len(d.Library.Parts()) != 0) != public))
					return "", nil
				})
				return nil
			}
			want := "You are signed out here, and the likes and playlists that came with that are gone, too. SoundCloud ends"
			if public {
				want = "You are signed out here. SoundCloud ends"
			}
			d.want(want, "sources remove soundcloud")
			d.rest(time.Second)
			if o.kept() || d.signedIn().ID != 0 || (len(d.Library.Parts()) != 0) != public {
				t.Errorf("public %v: kept %v, %+v, %v", public, o.kept(), d.signedIn(), d.Library.Parts())
			}
			if len(saves) < 2 || saves[0] != "kept true, private false" || saves[len(saves)-1] != "kept false, private false" {
				t.Errorf("public %v: saved %q", public, saves)
			}
			d.want("^no: You aren't signed in", "signout")
			if _, err := d.door.here(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "isn't added to Afloat") {
				t.Error(err)
			}
			o.nothing(v)
		})
	}
}

// Somebody else's is taken only once the listener has heard what it may do.
func TestStrangerIsToldOf(t *testing.T) {
	at(t, func(d *desk) {
		d.want("^no: This Afloat takes no other sources", "sources add a.afloat")
		d.empties()
		d.want("(?s)^no: This source isn't from Afloat's makers. It is a program.*whatever you can.*search for.*Say yes.*It calls itself: Another$", "sources add https://stranger.example/a.afloat")
		d.want("^Another 2.0 is here. It is used once Afloat is started again.$", "sources add https://stranger.example/a.afloat yes")
	})
}

// No other source there at all is said as it is.
func TestNoneAddedIsSaidOfASearch(t *testing.T) {
	at(t, func(d *desk) {
		n := d.empties()
		d.want("turned off", "sources youtube off")
		d.want("no other source is added and turned on", "search something")
		d.want("^no: No source that opens addresses is there and turned on.$", "play https://soundclout.example/a/one")
		d.want("^no: Keep which playlist. Give its address at its source, or", "keep something")
		n.stranger = &Added{ID: "another", Name: "Another"}
		d.want("Another +damaged. Remove it, or add it again", "sources")
		n.stranger.Version = "1.0"
		if got := d.want("Another +used once Afloat is started again", "sources"); strings.Count(got, "Another") != 1 {
			t.Errorf("told twice: %s", got)
		}
		n.stranger, n.damaged = nil, true
		d.want("SoundCloud +damaged. Remove it, or add it again", "sources")
	})
}

// A SoundCloud whose program is damaged can't say who is signed in. What came
// with that goes all the same when it is taken off.
func TestDamagedSourceGoesWithWhatItShowed(t *testing.T) {
	at(t, func(d *desk) {
		o := signs(d)
		n := d.empties()
		n.slot.Put(&n.is)
		synctest.Wait()
		d.w.parts = []library.Part{{Name: "likes"}, {Name: "playlists"}}
		o.left <- struct{}{}
		if _, err := o.here(); err != nil {
			t.Fatal(err)
		}
		d.rest(time.Second)
		if len(d.Library.Parts()) == 0 {
			t.Fatal("nothing was read")
		}
		n.slot.Put(nil)
		n.damaged = true
		d.want("^SoundCloud is gone from here", "sources remove soundcloud")
		if got := d.Library.Parts(); len(got) != 0 {
			t.Error("left:", got)
		}
	})
}

// SoundCloud is gone with its folder, and the sign-in is still there: it can be
// signed out, with what came with that.
func TestSignOutWithoutTheSource(t *testing.T) {
	at(t, func(d *desk) {
		o := signs(d)
		n := d.empties()
		n.slot.Put(&n.is)
		synctest.Wait()
		d.w.parts = []library.Part{{Name: "likes"}, {Name: "playlists"}}
		o.left <- struct{}{}
		if _, err := o.here(); err != nil {
			t.Fatal(err)
		}
		d.rest(time.Second)
		n.slot.Put(nil)
		n.left, n.fails = true, errors.New("the file with the sign-in can't be erased")
		d.want("^no: You aren't signed out: the file with the sign-in can't be erased.$", "signout")
		n.fails = nil
		d.want("^You are signed out here. SoundCloud ends it", "signout")
		if got := d.Library.Parts(); len(got) != 0 || n.left {
			t.Error("left:", got, n.left)
		}
		d.want("^no: You aren't signed in", "signout")
	})
}

// Where the library can't be saved, what is private would come back at the next
// start. So nobody is signed out and nothing goes, and that is said.
func TestSignOutThatCannotBeSaved(t *testing.T) {
	at(t, func(d *desk) {
		o := signs(d)
		n := d.empties()
		n.slot.Put(&n.is)
		synctest.Wait()
		d.w.parts = []library.Part{{Name: "likes"}, {Name: "playlists"}}
		o.left <- struct{}{}
		if _, err := o.here(); err != nil {
			t.Fatal(err)
		}
		d.rest(time.Second)
		full := errors.New("no space left on device")
		d.Saved = func() error { return full }
		for what, want := range map[string]string{"signout": "You aren't signed out", "profile off": "You aren't signed out", "sources remove soundcloud": "SoundCloud isn't gone"} {
			d.want("^no: "+want+": nothing can be saved right now.*The disk may be full", what)
			d.rest(time.Second)
			if !o.kept() || d.signedIn().ID != 7 || !n.slot.There() || len(d.Library.Parts()) == 0 {
				t.Errorf("%s: kept %v, %+v, there %v, %v", what, o.kept(), d.signedIn(), n.slot.There(), d.Library.Parts())
			}
		}
		full = nil
		d.want("^SoundCloud is gone from here.*You are signed out here", "sources remove soundcloud")
		if o.kept() || len(d.Library.Parts()) != 0 {
			t.Error("left", d.Library.Parts())
		}
		full = errors.New("no space left on device")
		n.left = true
		if d.want("^no: You aren't signed out: nothing can be saved", "signout"); !n.left {
			t.Error("erased all the same")
		}
	})
}

// Whoever goes back to an older Afloat finds nothing in its copy of the library
// that only the sign-in showed, whichever way the source or the sign-in went.
// Where the copy can't be changed, that is said and nothing goes.
func TestSourceGoesFromTheCopiesToo(t *testing.T) {
	for way, what := range map[string]string{"whole": "sources remove soundcloud", "damaged": "sources remove soundcloud", "gone": "signout"} {
		at(t, func(d *desk) {
			o := signs(d)
			n := d.empties()
			n.slot.Put(&n.is)
			synctest.Wait()
			d.w.parts = []library.Part{{Name: "likes"}, {Name: "playlists"}}
			o.left <- struct{}{}
			if _, err := o.here(); err != nil {
				t.Fatal(err)
			}
			d.rest(time.Second)
			places, keys := some(1)
			copy := library.New()
			copy.Mirror(library.SoundCloud, 7, []library.Part{{Name: "likes", SignedIn: true, Likes: []library.Like{{Key: keys[0]}}}}, places)
			full := errors.New("no space left on device")
			d.Copies = func(change func(*library.Library)) error {
				if full == nil {
					change(copy)
				}
				return full
			}
			switch way {
			case "damaged":
				n.slot.Put(nil)
				n.damaged = true
			case "gone":
				n.slot.Put(nil)
				n.left = true
			}
			d.want("^no: .*nothing can be saved right now", what)
			d.rest(time.Second)
			if len(copy.Parts()) == 0 || !o.kept() || way == "gone" && !n.left {
				t.Errorf("%s: something went all the same", way)
			}
			full = nil
			d.want("^(SoundCloud is gone from here|You are signed out here)", what)
			if got := copy.Parts(); len(got) != 0 {
				t.Errorf("%s: the copy still holds %v", way, got)
			}
		})
	}
}
