// Package source is what the player knows of a place that songs come from:
// one contract for YouTube, SoundCloud, a home server and any other. The
// listener's own files are read by package files.
package source

import (
	"context"
	"errors"
	"slices"
	"time"

	"afloat/library"
)

// Source is one of them. What it doesn't offer is nil.
type Source struct {
	ID   library.Source
	Name string // for the listener

	Switch *Switch // nil: it is always on
	// Ready says that there is anything to ask, as a home server that is
	// connected. nil: always.
	Ready func() bool
	Late  bool     // it may take long to answer, or be away: the others' answers don't wait for it
	Needs []string // programs that its songs don't play without

	Pictures []string // sites, with all below them, that its covers are on

	// Takes says that text is an address of its own. It asks nobody: an
	// address can hold a secret.
	Takes  func(text string) bool
	Search func(ctx context.Context, words string) ([]library.Place, error)
	// Open reads the song or the list at an address it takes. For a song the
	// list has no ID.
	Open func(ctx context.Context, address string) (library.List, []library.Place, error)
	// After gives what plays after a song of its own, in order.
	After func(ctx context.Context, p library.Place) ([]library.Place, error)
	// Further gives what comes behind what After, or it, gave for that song
	// last. None: there is no more.
	Further func(ctx context.Context, p library.Place) ([]library.Place, error)
	// Ask reads anew what it says of a song of its own: that one, or an error.
	Ask func(ctx context.Context, p library.Place) ([]library.Place, error)
	// Stream finds where the sound of a page is. An error of the kind Odd
	// leaves the page to yt-dlp.
	Stream func(ctx context.Context, w Want) (Stream, error)
	// Again is told what found a stream that didn't open, or found none (its
	// By), in which way it was asked, and why. It gives the way in which to ask
	// once more, or an error where that is no use. Played is told of one that
	// gave sound. nil: neither matters to it.
	Again  func(ctx context.Context, by, way string, failed error) (string, error)
	Played func(ctx context.Context, by, way string) error
	// Drawn is the picture of a song's sound, evenly along it.
	Drawn func(ctx context.Context, p library.Place) ([]float64, error)
	// Songs reads songs by its own numbers. A file's name can hold one.
	Songs func(ctx context.Context, numbers []string) ([]library.Place, error)
	// Lists finds public lists, without their songs.
	Lists func(ctx context.Context, words string) ([]FoundList, error)
	// Artist is the list of the songs of whoever a public song is from, by the
	// song's address, and ArtistList is it by its ID. Neither asks anybody;
	// they have no songs.
	Artist     func(address string) (library.List, bool)
	ArtistList func(id string) (library.List, bool)

	Account *Account // where likes and lists can be read from
}

// On says that the listener hasn't turned it off.
func (o Source) On() bool { return o.Switch.On() }

// Asks says that what is searched for goes there now.
func (o Source) Asks() bool { return o.there() && o.On() }

// Off says that it would, had the listener not turned it off.
func (o Source) Off() bool { return o.there() && !o.On() }

func (o Source) there() bool { return o.Search != nil && (o.Ready == nil || o.Ready()) }

// Account is what a source knows of people and of what they like.
type Account struct {
	Page    func(text string) (string, bool) // of a person, from its address or their name
	People  func(ctx context.Context, text string) ([]Person, error)
	Profile func(ctx context.Context, page string) (id int64, name string, err error)
	// Library reads somebody's likes and lists; see soundcloud.Client.Library.
	Library func(ctx context.Context, profile int64, signed bool, first func(library.Part, []library.Place), step func(what string, at, of int)) ([]library.Part, []library.Place, error)
	SignIn  *SigningIn // nil: nobody signs in there
}

// SigningIn is how the listener signs in there. The source alone keeps what that
// takes, and renews it. State asks nobody. Everything else may wait for the
// source, so it is asked outside the player's loop.
type SigningIn struct {
	Page  SignInPage
	State func() Signed
	// Who says whose values are, as a browser held them or as they were pasted.
	// Nothing is done with them until Take.
	Who func(ctx context.Context, values []string) (id int64, name string, err error)
	// Take makes the values that Who was given last the sign-in, if they are
	// that account's. pasted: whoever else has them must not use them any more.
	Take func(ctx context.Context, id int64, pasted bool) error
	Out  func(ctx context.Context) error // erases it, whatever comes of asking
	// Settle waits until what can't be repeated is finished and saved.
	Settle func()
}

// SignInPage is where a browser signs in, and which cookies hold it then.
type SignInPage struct {
	Page    string   `json:"page"`
	Site    string   `json:"site"`
	Cookies []string `json:"cookies"`
}

// Signed is who is signed in, as far as it is told. ID is 0 where nobody is.
type Signed struct {
	ID    int64  `json:"id"`
	Name  string `json:"name,omitempty"`
	Ended bool   `json:"ended,omitempty"` // or refused again and again: signing in again helps
	Held  bool   `json:"held,omitempty"`  // another Afloat has it just now
	Kept  bool   `json:"kept,omitempty"`  // nobody is, and the sign-in of a newer Afloat is kept for that
	Why   string `json:"why,omitempty"`   // nobody is signed in though somebody was
}

// Tool is a program that sources need, and what is known of it.
type Tool struct {
	Program string
	Version string // of the one that runs, "" if that isn't known
	Here    bool   // one can run
	Ours    bool   // it is Afloat's own
	Kept    bool   // Afloat may keep it up to date
	Fetched bool   // a song waits until one is fetched
	Trouble string // why there is no newer one
}

// Person is somebody found.
type Person struct {
	ID           int64
	Name         string
	Address      string // of their page
	Picture      string
	Likes, Lists int // that are public
}

// FoundList is a list as a search tells of it: without its songs.
type FoundList struct {
	library.List
	By    string // who made it
	Songs int
	Cover string
}

// Want is the page whose sound is asked for.
type Want struct {
	Address string
	CutOff  bool   // the last stream was refused in the middle, and so was a fresh one
	Way     string // as Again gave it, "" at first
	Early   bool   // nobody asked for it yet: one try is enough
}

// Stream is where a song's sound is, and what fetching it takes.
type Stream struct {
	URL     string // https
	Plain   bool   // or http
	Headers map[string]string
	Cookies string // "name=value; Domain=d; Path=p; ..." for each
	By      string // what found it, or tried to: for Again and Played
	// Lend is for a source that hands out the song itself, in place of a URL:
	// an address on this computer, good while ctx lasts, which gives any part
	// of the file, and what went wrong there.
	Lend   func(ctx context.Context) (address string, failed func() error, err error)
	HLS    bool
	Length time.Duration // 0: unknown
	// Excerpt says that only a part of the song is offered now.
	Excerpt bool
	Quiet   bool // it was found, but wants to be asked less
}

// ErrExcerpt says that of a song's sound only a part is offered.
var ErrExcerpt = Fail(Unclear, "only an excerpt is offered")

// Kind is why a source gave no answer, as far as it matters to what is done
// then.
type Kind int

const (
	Unclear Kind = iota // nothing more is known
	Passing             // it can't be reached, or is in trouble: that may be over soon
	Limited             // it asks for quiet
	Missing             // it has no such thing, or not for us
	Locked              // it offers the song only encrypted
	SignIn              // it doesn't take the sign-in
	Other               // the sign-in is another account's than was thought
	Odd                 // its answer isn't understood
	Off                 // the listener has turned it off
	Plain               // it is only reached without encryption
	Unfit               // what was given can't be a sign-in there
)

// ErrLater says that a sign-in couldn't be erased yet, but will be before it is
// used again.
var ErrLater = errors.New("the source doesn't answer")

// ErrNoUse says that asking once more is no use.
var ErrNoUse = errors.New("no use asking again")

// Fail is an error of that kind.
func Fail(kind Kind, text string) error { return &failure{kind, text} }

type failure struct {
	kind Kind
	text string
}

func (f *failure) Error() string { return f.text }
func (f *failure) Kind() Kind    { return f.kind }

// KindOf is the kind of the first error in err's tree that has one. Where
// several failed, what may be over soon comes before what a source refused.
func KindOf(err error) Kind {
	all := allKinds(err)
	if i := slices.IndexFunc(all, func(k Kind) bool { return k == Passing || k == Limited || k == Unclear || k == Off }); i >= 0 {
		return all[i]
	}
	if len(all) > 0 {
		return all[0]
	}
	return Unclear
}

// Has says that one of the errors in err's tree is of that kind.
func Has(err error, kind Kind) bool { return slices.Contains(allKinds(err), kind) }

func allKinds(err error) []Kind {
	switch e := err.(type) {
	case nil:
		return nil
	case interface{ Kind() Kind }:
		return []Kind{e.Kind()}
	case interface{ Unwrap() error }:
		return allKinds(e.Unwrap())
	case interface{ Unwrap() []error }:
		var all []Kind
		for _, o := range e.Unwrap() {
			all = append(all, allKinds(o)...)
		}
		return all
	}
	return nil
}

// Soon says that it may be worth asking again in a while.
func Soon(err error) bool { k := KindOf(err); return k == Passing || k == Limited }
