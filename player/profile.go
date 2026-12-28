package player

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"afloat/library"
	"afloat/source"
)

// reader reads the likes and lists of the profile at SoundCloud, or of whoever
// is signed in there.
type reader struct {
	*Control
	changing chan struct{} // keep profile changes out of a removal, even while signing out
	now      *reading      // under way, or nil
	broken   bool          // the last one ended early, by what may be over soon
	again    nudge         // broken was set, or it is another profile
}

func (rd *reader) begin(c *Control) {
	rd.Control, rd.again = c, make(nudge, 1)
	rd.changing = make(chan struct{}, 1)
}

func (rd *reader) profile(ctx context.Context, what string) (string, error) {
	if what == "" {
		return rd.on(func() (string, error) {
			if s := rd.signedIn(); s.ID != 0 && s.Ended {
				return signInEnded + " You were " + s.Name + ".", nil
			} else if s.ID != 0 {
				return "Signed in at SoundCloud as " + s.Name, nil
			}
			if rd.set.Profile.ID == 0 {
				return "No profile. Give its address on SoundCloud.", nil
			}
			return "Profile: " + rd.set.Profile.Name, nil
		})
	}
	return rd.chooseProfile(ctx, what, rd.profiles.asked.Add(1))
}

func (rd *reader) chooseProfile(ctx context.Context, what string, n uint64) (string, error) {
	if what == "off" { // and signed out, if they are in
		rd.changing <- struct{}{}
		defer func() { <-rd.changing }()
		if n < rd.profiles.chosen {
			return "", context.Canceled
		}
		rd.door.callOff()
		signed := false
		if _, err := rd.on(func() (string, error) {
			rd.profiles.chosen = n
			rd.set.Profile = Profile{}
			rd.Control.keep()
			signed = rd.signedIn().ID != 0
			return "", nil
		}); err != nil {
			return "", err
		}
		var left error
		if signed {
			if _, left = rd.door.letGo(false); errors.Is(left, errUnsaved) {
				return "", left
			}
		}
		return rd.on(func() (string, error) {
			rd.stop()
			gone := func(l *library.Library) {
				l.Leave(rd.from.account().ID, func(library.Part) bool { return true })
			}
			rd.leaves(gone)
			note := rd.inCopies(gone)
			rd.Asked()
			if left != nil {
				return "", &trouble{"The profile's likes and playlists are gone from here, but " + stillThere(left) + note, left}
			}
			return "The profile's likes and playlists are gone from here. Your own stay." + note, nil
		})
	}
	page, ok := rd.from.account().Account.Page(what)
	if opensAccount(what) {
		return "", errKey
	}
	if !ok {
		return "", problem("That isn't the address of a " + rd.from.account().Name + " profile.")
	}
	id, who, err := rd.from.account().Account.Profile(ctx, page)
	if err != nil {
		return "", say(rd.from.account().Name, err)
	}
	select {
	case rd.changing <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	_, err = rd.on(func() (string, error) {
		if ctx.Err() != nil || n < rd.profiles.chosen {
			return "", context.Canceled
		}
		if s := rd.signedIn(); s.ID != 0 && s.ID != id {
			return "", problem("You are signed in as " + s.Name + ". Sign out first.")
		}
		rd.profiles.chosen = n
		if rd.now != nil && rd.now.of.ID != id {
			rd.stop()
		}
		rd.set.Profile = Profile{ID: id, Name: who}
		rd.Control.keep()
		return "", nil
	})
	<-rd.changing
	if err != nil {
		return "", err
	}
	return rd.sync(ctx)
}

// reading is one reading of a profile. It belongs to nobody who asked for it:
// they wait for it, and it goes on when they don't any more.
type reading struct {
	of     Profile
	signed bool        // with the sign-in
	far    toldReading // how far it is
	waited bool        // somebody waits for it: nothing of the profile has been read to its end before
	stop   context.CancelFunc
	over   chan struct{}
	answer string // once it is over
	err    error
}

// sync reads the profile's likes and playlists, or waits for the reading that
// is under way. A part that can't be read stays as it was.
func (rd *reader) sync(ctx context.Context) (string, error) {
	var r *reading
	if _, err := rd.on(func() (string, error) {
		of, signed := rd.account()
		if of.ID == 0 {
			return "", problem("No profile. Give its address on SoundCloud: afloat profile <address>")
		}
		if signed && rd.signedIn().Ended {
			return "", problem(signInEnded)
		}
		if signed && rd.signedIn().Held {
			return "", problem(signInHeld)
		}
		if o := rd.from.account(); !o.On() {
			return "", problem(o.Away())
		}
		if rd.now == nil || rd.now.of.ID != of.ID || rd.now.signed != signed {
			rd.stop()
			rd.now = &reading{of: of, signed: signed, over: make(chan struct{})}
			rd.now.waited = !slices.ContainsFunc(rd.mirrored(of), func(p library.Part) bool { return !p.Fetched.IsZero() && p.SignedIn == signed })
			rd.Library.ReadingBegins()
			var its context.Context
			its, rd.now.stop = context.WithCancel(rd.ctx)
			go rd.read(its, rd.now)
		}
		r = rd.now
		return "", nil
	}); err != nil {
		return "", err
	}
	select {
	case <-r.over:
		return r.answer, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// stop ends the reading under way: its profile isn't wanted any more.
func (rd *reader) stop() {
	if rd.now != nil {
		rd.now.stop()
		rd.now = nil
	}
}

func (rd *reader) read(ctx context.Context, r *reading) {
	defer close(r.over)
	defer r.stop()
	// What is there is shown before all is read, which can take minutes.
	first := func(part library.Part, places []library.Place) {
		rd.on(func() (string, error) {
			if rd.now != r {
				return "", nil
			}
			parts := []library.Part{part}
			if slices.ContainsFunc(rd.mirrored(r.of), func(p library.Part) bool { // read before, or more of it in a reading that was broken off
				return p.Name == part.Name && (!p.Fetched.IsZero() || len(p.Lists) >= max(1, len(part.Lists)))
			}) {
				parts = nil // its songs all the same: a later list may be the first to be shown
			}
			rd.Library.MirrorSoFar(rd.from.account().ID, r.of.ID, parts, places)
			rd.untell()
			if parts != nil {
				rd.Changed()
			}
			return "", nil
		})
	}
	step := func(what string, at, of int) {
		rd.on(func() (string, error) {
			r.far = toldReading{What: what, At: at, Of: of}
			return "", nil
		})
	}
	parts, places, failed := rd.from.account().Account.Library(ctx, r.of.ID, r.signed, first, step)
	other := false
	defer func() { // the source may take its time to let it go
		if other {
			rd.door.letGo(true)
			rd.door.shut(notTheirs)
		}
	}()
	r.answer, r.err = rd.on(func() (string, error) {
		if rd.now != r {
			if o := rd.from.account(); !o.On() {
				return "", problem(o.Away())
			}
			return "", problem("The profile was changed meanwhile.")
		}
		rd.now = nil
		mirror := rd.Library.Mirror
		if failed != nil {
			mirror = rd.Library.MirrorSoFar
		}
		if rd.broken = source.Soon(failed); rd.broken { // the rest comes soon
			rd.again.now()
		}
		if len(parts) > 0 {
			mirror(rd.from.account().ID, r.of.ID, parts, places)
			rd.Asked()
		}
		if other = source.Has(failed, source.Other); other { // it isn't theirs
			return "", problem(notTheirs)
		}
		likes, lists := 0, 0
		for _, p := range parts {
			likes, lists = likes+len(p.Likes), lists+len(p.Lists)
		}
		answer := fmt.Sprintf("%s: %d likes and %d playlists.", r.of.Name, likes, lists)
		if failed != nil {
			rd.log.Info("the profile was not read whole", "parts", len(parts), "err", failed)
			if len(parts) == 0 {
				return "", say(rd.from.account().Name, failed)
			}
			answer = "Only a part could be read; the other stays as it was. " + answer
		}
		return answer, nil
	})
}

const notTheirs = "The sign-in was another account's. Sign in again."

// mirrored are the parts of that profile that are here.
func (rd *reader) mirrored(from Profile) []library.Part {
	return slices.DeleteFunc(rd.Library.Parts(), func(p library.Part) bool {
		return p.From != rd.from.account().ID || p.Account != from.ID
	})
}

// keep reads the profile again and again until ctx ends.
func (rd *reader) keep(ctx context.Context) {
	wait, again := 20*time.Second, readAgain // the start is the music's
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-rd.again:
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Minute):
			}
		}
		var due time.Duration
		if _, err := rd.on(func() (string, error) { due = rd.due(); return "", nil }); err != nil {
			return
		}
		if wait = min(max(due, readAgain), readEvery); due > 0 {
			again = readAgain
			continue
		}
		wait, again = again, min(2*again, readEvery) // longer each time, if it goes on failing
		if _, err := rd.sync(ctx); err != nil && ctx.Err() == nil {
			rd.log.Info("the profile was not read", "err", err)
		}
		select {
		case <-rd.again: // by this one: it has its wait
		default:
		}
	}
}

// due is how long until the profile is to be read again.
func (rd *reader) due() time.Duration {
	of, signed := rd.account()
	if of.ID == 0 || signed && (rd.signedIn().Ended || rd.signedIn().Held) || !rd.from.account().On() {
		return readEvery
	}
	if rd.broken {
		return 0
	}
	due, parts := readEvery, 0
	for _, p := range rd.Library.Parts() {
		if p.From == rd.from.account().ID && p.Account == of.ID && p.SignedIn == signed {
			// A clock that was set back doesn't put it off.
			due, parts = min(due, max(0, readEvery-time.Since(p.Fetched).Abs())), parts+1
		}
	}
	if parts < 2 {
		return 0
	}
	return due
}

// readNow reads the account and tells the windows what came of it.
func (rd *reader) readNow() {
	text, err := rd.sync(rd.ctx)
	if errors.Is(err, context.Canceled) {
		return
	}
	if err != nil {
		text = err.Error()
	}
	rd.on(func() (string, error) {
		rd.windows.sayAll(message{Read: &toldRead{text, err == nil}})
		return "", nil
	})
}

// toldReading is how far the first reading of an account is: "likes",
// "playlists" or "mixes", and so many of them are read, of 0 while it isn't
// known how many there are.
type toldReading struct {
	What string `json:"what"` // "": none that anybody waits for
	At   int    `json:"at,omitempty"`
	Of   int    `json:"of,omitempty"`
}

// told leaves out the readings that only bring what is new: they come
// by themselves every now and then.
func (rd *reader) told() toldReading {
	if r := rd.now; r != nil && r.waited {
		return r.far
	}
	return toldReading{}
}
