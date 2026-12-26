package player

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"afloat/library"
	"afloat/source"
)

// Added is a source that isn't Afloat's own and was added by the listener.
type Added struct {
	ID      library.Source
	Name    string
	Version string // that runs; "": none yet
	Next    string // that does from Afloat's next start on
	From    string // the site that is asked for newer ones; "": none
}

// AddOns has sources come and go.
type AddOns interface {
	Added() []Added
	// Add takes one in from a file or an https address. Somebody else's than
	// Afloat's makers' only if sure and if it is what ErrStranger was last said of,
	// else ErrStranger.
	Add(ctx context.Context, from string, sure bool) (Added, error)
	// Fetch takes in one that Afloat knows by name, from where it is given out.
	Fetch(ctx context.Context, id library.Source) (Added, error)
	Update(ctx context.Context, id library.Source) (Added, error)
	// Remove takes one off with all it kept.
	Remove(id library.Source) error
	// Left says that a sign-in is there though its source isn't, and Forget
	// erases that.
	Left(id library.Source) bool
	Forget(id library.Source) error
	// From is where one is fetched that Afloat knows by name, as an https
	// address; "": this Afloat wasn't told.
	From(id library.Source) (address string, known bool)
	// Renew says whether newer ones may be looked for without the listener.
	Renew(on bool)
}

// ErrStranger says that a source is somebody else's, and the listener hasn't
// heard yet what adding it means.
var ErrStranger = errors.New("it is somebody else's")

// stranger comes before its name, which is somebody else's words and could make
// another sentence of this.
const stranger = "This source isn't from Afloat's makers. It is a program: once added, it can do on this computer whatever you can, and what you search for goes to it. Say yes behind it to add it only if you trust its maker. It calls itself: "

// add is "sources add <file or address>", with "yes" behind it once the
// listener knows whose it is.
func (s *shelf) add(ctx context.Context, folder, from string) (string, error) {
	if s.AddOns == nil {
		return "", problem("This Afloat takes no other sources.")
	}
	from, sure := strings.CutSuffix(from, " yes")
	if from = strings.TrimSpace(from); from == "" {
		return "", problem("Which one? Give its file or its address: afloat sources add <file>.")
	}
	if low := strings.ToLower(from); strings.HasPrefix(low, "http://") {
		return "", problem("Only from an address with https.")
	} else if !strings.HasPrefix(low, "https://") && !filepath.IsAbs(from) {
		from = filepath.Join(folder, from)
	}
	a, err := s.takeIn(ctx, from, sure)
	switch {
	case errors.Is(err, ErrStranger):
		return "", problem(stranger + a.Name)
	case errors.Is(err, context.Canceled):
		return "", err
	case err != nil:
		return "", &trouble{"Not added: " + inFull(err), err}
	case a.Next != "":
		return a.Name + " " + a.Next + " is here. It is used once Afloat is started again.", nil
	}
	return a.Name + " is added.", nil
}

// takeIn has one come. Where Next is there, that waits for the next start.
func (s *shelf) takeIn(ctx context.Context, from string, sure bool) (Added, error) {
	return s.taken(s.AddOns.Add(ctx, from, sure))
}

func (s *shelf) taken(a Added, err error) (Added, error) {
	s.again()
	if err == nil && a.Next == "" {
		s.on(func() (string, error) { s.came(a.ID); return "", nil })
	}
	return a, err
}

// came is told that a source is there that wasn't.
func (s *shelf) came(id library.Source) {
	o, ok := s.from.Source(id)
	if !ok || !o.On() {
		return
	}
	if o.Songs != nil {
		s.music.changed.now() // files can hold its numbers
	}
	if o.Account != nil {
		s.reader.stop()
		s.reader.again.now()
	}
	s.seekPrograms()
	s.Switched(id, true)
}

// remove is "sources remove <name>". What came from it stays, but for
// what only its sign-in showed.
func (s *shelf) remove(ctx context.Context, name string) (string, error) {
	defer s.again()
	a, err := s.find(name)
	if err != nil {
		return "", err
	}
	o, _ := s.from.Source(a.ID)
	was, stays, kept := false, false, false
	if o.Account != nil && s.signedIn().Held {
		return "", problem(signInHeld)
	}
	if o.Account != nil {
		s.door.callOff()
		in := s.signedIn()
		kept = in.Kept
		if was = in.ID != 0 || kept; was {
			stays, err = s.door.letGo(false)
			if errors.Is(err, errUnsaved) {
				return "", &trouble{unsaved(a.Name).Error() + rereads, errUnsaved}
			} else if err != nil && !errors.Is(err, source.ErrLater) { // its file goes with it
				s.log.Info("signing out before a source goes", "err", err)
			}
		}
	}
	public := stays
	s.on(func() (string, error) {
		if o.Account != nil {
			s.reader.stop()
			if !was { // what is left of a sign-in that was damaged, say
				public = s.set.Profile.ID != 0
				s.Hide(func(l *library.Library) { l.SignedOut(a.ID, public) })
				s.Forget()
				s.Asked()
			}
		}
		return "", nil
	})
	if o.Account != nil && s.saved(a.ID, public) != nil {
		return "", unsaved(a.Name)
	}
	if err := s.AddOns.Remove(a.ID); err != nil {
		return "", &trouble{a.Name + " isn't gone: " + err.Error() + ".", err}
	}
	return s.on(func() (string, error) {
		s.Switched(a.ID, false)
		answer := a.Name + goneFromHere + "."
		if kept {
			answer += " The sign-in that a newer Afloat kept is gone, too."
		} else if was {
			answer += " You are signed out here"
			if !stays {
				answer += ", and the likes and playlists that came with that are gone, too"
			}
			answer += ". " + a.Name + " ends the sign-in for good in its own settings."
		}
		return answer, nil
	})
}

const goneFromHere = " is gone from here. Its songs stay in your lists"

func unsaved(name string) error {
	return problem(name + " isn't gone: nothing can be saved right now, so your private likes would come back. The disk may be full or read-only. Try again once there is room.")
}

// update is "sources update <name>".
func (s *shelf) update(ctx context.Context, name string) (string, error) {
	defer s.again()
	a, err := s.find(name)
	if err != nil {
		return "", err
	}
	got, err := s.AddOns.Update(ctx, a.ID)
	switch {
	case errors.Is(err, context.Canceled):
		return "", err
	case err != nil:
		return "", &trouble{"No newer " + a.Name + ": " + inFull(err), err}
	case got.Next != "":
		return got.Name + " " + got.Next + " is here. It is used once Afloat is started again.", nil
	case a.Version == "": // it was damaged
		return s.on(func() (string, error) { s.came(a.ID); return got.Name + " " + got.Version + " is here.", nil })
	}
	return got.Name + " " + got.Version + " is the newest.", nil
}

// inFull is why, as the end of a sentence.
func inFull(err error) string {
	if s := err.Error(); strings.HasSuffix(s, "?") {
		return s
	}
	return err.Error() + "."
}

func (s *shelf) find(name string) (Added, error) {
	if s.AddOns != nil {
		for _, a := range s.AddOns.Added() {
			if strings.EqualFold(a.Name, name) || strings.EqualFold(string(a.ID), name) {
				return a, nil
			}
		}
	}
	return Added{}, problem("No source of that name was added.")
}
