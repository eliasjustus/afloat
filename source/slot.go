package source

import (
	"context"
	"encoding/json"
	"sync"

	"afloat/library"
)

// Slot is the place of a source that Afloat knows but doesn't bring along:
// empty until the listener adds it, and again once they take it off.
type Slot struct {
	mu  sync.RWMutex
	now *Source
	its *Switch
}

// ErrEmpty says that nobody answers there, which is as if it were turned off.
var ErrEmpty = Fail(Off, "it isn't added")

// Put has o answer there from now on, or nobody. What is under way with the
// one before ends.
func (s *Slot) Put(o *Source) {
	s.mu.Lock()
	s.now = o
	its := s.its
	s.mu.Unlock()
	its.anew()
}

// There says that somebody answers.
func (s *Slot) There() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.now != nil
}

func (s *Slot) here() (Source, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.now == nil {
		return Source{}, ErrEmpty
	}
	return *s.now, nil
}

// lacks is said by one that can't do what its place is known for.
func (s *Slot) lacks(o Source) error { return Fail(Unclear, string(o.ID)+": it can't do that") }

// capabilities lists source operations. The server advertises account
// operations separately, while Place keeps the account it was given.
func (o Source) capabilities() []string {
	var can []string
	for _, w := range []struct {
		word string
		does bool
	}{{"search", o.Search != nil}, {"open", o.Open != nil}, {"after", o.After != nil}, {"further", o.Further != nil}, {"ask", o.Ask != nil}, {"stream", o.Stream != nil},
		{"again", o.Again != nil}, {"played", o.Played != nil}, {"songs", o.Songs != nil}, {"drawn", o.Drawn != nil}, {"lists", o.Lists != nil}} {
		if w.does {
			can = append(can, w.word)
		}
	}
	return can
}

// Place is a place for o, who answers there until somebody else is put there.
func Place(o Source) (*Slot, Source) {
	s := &Slot{}
	at := s.Source(o, o.capabilities()...)
	s.Put(&o)
	return s, at
}

// Says is what a program that Afloat knows says who it is, for one that
// didn't yet or whose word is lost; see Program.As.
func (o Source) Says(can ...string) []byte {
	h := hello{Afloat: Line, ID: string(o.ID), Name: o.Name, Pictures: o.Pictures, Needs: o.Needs, Can: can}
	if o.Account != nil && o.Account.SignIn != nil {
		h.SignIn = &o.Account.SignIn.Page
	}
	raw, _ := json.Marshal(h)
	return raw
}

// Source is as the player has it, whether or not somebody answers. known is
// what holds either way: its ID, name, pictures, needs and addresses, and the
// page of its accounts. It can do what the words of can say, as an add-on's do.
func (s *Slot) Source(known Source, can ...string) Source {
	o := known
	o.Ready = s.There
	for _, word := range can {
		switch word {
		case "search":
			o.Search = func(ctx context.Context, words string) ([]library.Place, error) {
				is, err := s.here()
				if err == nil && is.Search == nil {
					err = s.lacks(is)
				}
				if err != nil {
					return nil, err
				}
				return is.Search(ctx, words)
			}
		case "open":
			o.Open = func(ctx context.Context, address string) (library.List, []library.Place, error) {
				is, err := s.here()
				if err == nil && is.Open == nil {
					err = s.lacks(is)
				}
				if err != nil {
					return library.List{}, nil, err
				}
				return is.Open(ctx, address)
			}
		case "after":
			o.After = func(ctx context.Context, p library.Place) ([]library.Place, error) {
				is, err := s.here()
				if err == nil && is.After == nil {
					err = s.lacks(is)
				}
				if err != nil {
					return nil, err
				}
				return is.After(ctx, p)
			}
		case "further":
			o.Further = func(ctx context.Context, p library.Place) ([]library.Place, error) {
				is, err := s.here()
				if err != nil || is.Further == nil { // an older one: it has given all
					return nil, err
				}
				return is.Further(ctx, p)
			}
		case "ask":
			o.Ask = func(ctx context.Context, p library.Place) ([]library.Place, error) {
				is, err := s.here()
				if err == nil && is.Ask == nil {
					err = s.lacks(is)
				}
				if err != nil {
					return nil, err
				}
				return is.Ask(ctx, p)
			}
		case "stream":
			o.Stream = func(ctx context.Context, w Want) (Stream, error) {
				is, err := s.here()
				if err == nil && is.Stream == nil {
					err = s.lacks(is)
				}
				if err != nil {
					return Stream{}, err
				}
				return is.Stream(ctx, w)
			}
		case "again":
			o.Again = func(ctx context.Context, by, way string, failed error) (string, error) {
				is, err := s.here()
				if err == nil && is.Again == nil {
					err = ErrNoUse
				}
				if err != nil {
					return "", err
				}
				return is.Again(ctx, by, way, failed)
			}
		case "played":
			o.Played = func(ctx context.Context, by, way string) error {
				is, err := s.here()
				if err != nil || is.Played == nil {
					return err
				}
				return is.Played(ctx, by, way)
			}
		case "drawn":
			o.Drawn = func(ctx context.Context, p library.Place) ([]float64, error) {
				is, err := s.here()
				if err == nil && is.Drawn == nil {
					err = s.lacks(is)
				}
				if err != nil {
					return nil, err
				}
				return is.Drawn(ctx, p)
			}
		case "songs":
			o.Songs = func(ctx context.Context, numbers []string) ([]library.Place, error) {
				is, err := s.here()
				if err == nil && is.Songs == nil {
					err = s.lacks(is)
				}
				if err != nil {
					return nil, err
				}
				return is.Songs(ctx, numbers)
			}
		case "lists":
			o.Lists = func(ctx context.Context, words string) ([]FoundList, error) {
				is, err := s.here()
				if err == nil && is.Lists == nil {
					err = s.lacks(is)
				}
				if err != nil {
					return nil, err
				}
				return is.Lists(ctx, words)
			}
		case "library":
			o.Account = s.account(o.Account)
		}
	}
	o = Switched(o)
	o.Switch.there = s.There
	s.mu.Lock()
	s.its = o.Switch
	s.mu.Unlock()
	return o
}

func (s *Slot) account(known *Account) *Account {
	its := func() (*Account, error) {
		is, err := s.here()
		if err == nil && is.Account == nil {
			err = s.lacks(is)
		}
		return is.Account, err
	}
	signing := func() (*SigningIn, error) {
		a, err := its()
		if err == nil && a.SignIn == nil {
			err = Fail(Unclear, "nobody signs in there")
		}
		if err != nil {
			return nil, err
		}
		return a.SignIn, nil
	}
	o := *known
	o.People = func(ctx context.Context, text string) ([]Person, error) {
		a, err := its()
		if err != nil {
			return nil, err
		}
		return a.People(ctx, text)
	}
	o.Profile = func(ctx context.Context, page string) (int64, string, error) {
		a, err := its()
		if err != nil {
			return 0, "", err
		}
		return a.Profile(ctx, page)
	}
	o.Library = func(ctx context.Context, profile int64, signed bool, first func(library.Part, []library.Place), step func(string, int, int)) ([]library.Part, []library.Place, error) {
		a, err := its()
		if err != nil {
			return nil, nil, err
		}
		return a.Library(ctx, profile, signed, first, step)
	}
	if known.SignIn == nil {
		return &o
	}
	o.SignIn = &SigningIn{Page: known.SignIn.Page,
		State: func() Signed {
			in, err := signing()
			if err != nil {
				return Signed{}
			}
			return in.State()
		},
		Who: func(ctx context.Context, values []string) (int64, string, error) {
			in, err := signing()
			if err != nil {
				return 0, "", err
			}
			return in.Who(ctx, values)
		},
		Take: func(ctx context.Context, id int64, pasted bool) error {
			in, err := signing()
			if err != nil {
				return err
			}
			return in.Take(ctx, id, pasted)
		},
		Out: func(ctx context.Context) error {
			in, err := signing()
			if err != nil {
				return err
			}
			return in.Out(ctx)
		},
		Settle: func() {
			if in, err := signing(); err == nil {
				in.Settle()
			}
		},
	}
	return &o
}

// Empty says that it is a place where nobody answers.
func (o Source) Empty() bool {
	return o.Switch != nil && o.Switch.there != nil && !o.Switch.there()
}

// Away says why a source that isn't on isn't, for the listener.
func (o Source) Away() string {
	if o.Empty() {
		return o.Name + " isn't added to Afloat."
	}
	return o.Name + " is turned off."
}
