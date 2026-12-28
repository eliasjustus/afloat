package player

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"afloat/engine"
	"afloat/files"
	"afloat/library"
	"afloat/lyrics"
	"afloat/recording"
	"afloat/source"
)

// Sources are all of them as one.
type Sources struct {
	All    []source.Source // in the order they are asked
	Files  files.Local     // what is on this computer
	Peaks  func(ctx context.Context, src engine.Source, rate int) ([]float32, error)
	Words  func(ctx context.Context, song lyrics.Song) (lyrics.Found, error)
	Shelf  *lyrics.Shelf                             // of words, or nil
	Choose func(ctx context.Context) (string, error) // has the listener choose a file of words; "": none
	Folder func(ctx context.Context) (string, error) // and a folder of music
	Lists  func(ctx context.Context) (string, error) // and a file with playlists
	AddOn  func(ctx context.Context) (string, error) // and the file of another source
}

// Source is the one of that name, if it is here.
func (s Sources) Source(id library.Source) (source.Source, bool) {
	return s.first(func(o source.Source) bool { return o.ID == id })
}

// source is that of a song.
func (c *Control) source(k library.Key) source.Source { o, _ := c.from.Source(k.Source()); return o }

func (s Sources) first(is func(source.Source) bool) (source.Source, bool) {
	if i := slices.IndexFunc(s.All, is); i >= 0 {
		return s.All[i], true
	}
	return source.Source{}, false
}

// account is the source that likes and lists are read from. Where none is
// here, it is one that knows nobody.
func (s Sources) account() source.Source {
	o, ok := s.first(func(o source.Source) bool { return o.Account != nil })
	if !ok {
		none := source.Fail(source.Missing, "no source here has accounts")
		o = source.Source{Name: "SoundCloud", Account: &source.Account{
			Page:    func(string) (string, bool) { return "", false },
			People:  func(context.Context, string) ([]source.Person, error) { return nil, none },
			Profile: func(context.Context, string) (int64, string, error) { return 0, "", none },
			Library: func(context.Context, int64, bool, func(library.Part, []library.Place), func(string, int, int)) ([]library.Part, []library.Place, error) {
				return nil, nil, none
			},
		}}
	}
	return o
}

// Pictures says whether covers may be fetched from a site: not from that of a
// source that is turned off.
func (s Sources) Pictures(site string) bool {
	return !slices.ContainsFunc(s.All, func(o source.Source) bool {
		return !o.On() && slices.ContainsFunc(o.Pictures, func(p string) bool { return site == p || strings.HasSuffix(site, "."+p) })
	})
}

// name is what the listener knows a source by, also one that isn't here.
func (s Sources) name(id library.Source) string {
	if o, ok := s.Source(id); ok {
		return o.Name
	}
	if id == library.Name {
		return "not found yet"
	}
	return string(id) + " (not here)"
}

// likeStays says where a like is undone that the account of that source holds.
// More than 46 letters are cut in the smallest window.
func (s Sources) likeStays(id library.Source) string {
	if o, ok := s.Source(id); ok && len([]rune(o.Name)) <= 14 {
		return "You can only undo this like on " + o.Name + "."
	}
	return "You can only undo this like in its account."
}

// open are the names of those that open addresses: "one or another".
func (s Sources) open() string {
	var names []string
	for _, o := range s.All {
		if o.Open != nil && o.On() {
			names = append(names, o.Name)
		}
	}
	return strings.Join(names, " or ")
}

var errNobody = source.Fail(source.Unclear, "there is no source to ask")

// After gives what plays after a song.
func (s Sources) After(ctx context.Context, p library.Place) ([]library.Place, error) {
	if o, _ := s.Source(p.Key.Source()); o.After != nil {
		got, err := o.After(ctx, p)
		if source.Has(err, source.Off) { // by now
			err = nil
		}
		return got, only(o, err)
	}
	return nil, nil
}

// Further gives what comes behind what After, or it, gave last.
func (s Sources) Further(ctx context.Context, p library.Place) ([]library.Place, error) {
	if o, _ := s.Source(p.Key.Source()); o.Further != nil {
		got, err := o.Further(ctx, p)
		if source.Has(err, source.Off) { // by now
			err = nil
		}
		return got, only(o, err)
	}
	return nil, nil
}

// Ask reads anew what a song's own source says of it: that one, or an error.
func (s Sources) Ask(ctx context.Context, p library.Place) ([]library.Place, error) {
	if o, _ := s.Source(p.Key.Source()); o.Ask != nil {
		got, err := o.Ask(ctx, p)
		return got, only(o, err)
	}
	return nil, errNobody
}

// only keeps what a source from outside says of itself from quieting the
// others: that it wants to be asked no more just now holds for it alone.
func only(o source.Source, err error) error {
	if library.Outside(o.ID) && classify(err) == limited {
		return source.Fail(source.Unclear, err.Error())
	}
	return err
}

// Find looks for a song at the first source that it isn't from, and at those
// from outside where that has none. Where the names there don't tell, a song
// can be known by the picture of its sound.
func (s Sources) Find(ctx context.Context, p library.Place) (found []library.Place, same library.Key, err error) {
	words := p.Title
	if !strings.Contains(strings.ToLower(p.Title), strings.ToLower(p.Artist)) {
		words = p.Artist + " " + p.Title
	}
	own, _ := s.Source(p.Key.Source())
	asked := false
	for _, o := range s.All {
		if !maySearch(p, o) || o.ID == own.ID || asked && !library.Outside(o.ID) {
			continue
		}
		got, failed := o.Search(ctx, words)
		if source.Has(failed, source.Off) { // by now
			continue
		}
		failed = only(o, failed)
		if failed == nil && own.Drawn != nil {
			same, failed = s.hear(ctx, own, p, got)
		}
		found = append(found, got...)
		if !asked {
			err = failed
		}
		if asked = true; ctx.Err() != nil || same != "" || slices.ContainsFunc(got, func(f library.Place) bool { return library.SameRecording(p, f) && f.Whole() }) {
			break
		}
	}
	return found, same, err
}

// A playlist import permits automatic matching only at the two sites
// named in the confirmation. An explicit search has its own recipients.
func maySearch(p library.Place, o source.Source) bool {
	if p.Key.Source() == library.Name && (!p.Public || o.ID != library.YouTube && o.ID != library.SoundCloud) {
		return false
	}
	return o.Asks()
}

// Seek tries YouTube then SoundCloud for a song known by name only.
func (s Sources) Seek(ctx context.Context, name library.Place, enough func([]library.Place) bool) (found []library.Place, err error) {
	all := slices.Clone(s.All)
	slices.SortStableFunc(all, func(a, b source.Source) int {
		return cmp.Compare(rank(a.ID == library.YouTube), rank(b.ID == library.YouTube))
	})
	asked := false
	for _, o := range all {
		if !maySearch(name, o) {
			continue
		}
		got, failed := o.Search(ctx, library.Words(name))
		if source.Has(failed, source.Off) { // by now
			continue
		}
		asked, found = true, append(found, got...)
		if enough(got) {
			return found, nil
		}
		if failed = only(o, failed); failed != nil && (err == nil || classify(failed) == limited) {
			err = failed
		}
		if ctx.Err() != nil {
			return found, ctx.Err()
		}
	}
	if !asked {
		return nil, errNobody
	}
	return found, err
}

const hearings = 2 // songs read whole to find one

// hear compares the likeliest of the places found by their sound. It gives
// none where one is the song by its name already.
func (s Sources) hear(ctx context.Context, own source.Source, p library.Place, found []library.Place) (library.Key, error) {
	var maybe []library.Place
	for _, f := range found {
		if library.SameRecording(p, f) && f.Whole() {
			return "", nil
		}
		if f.Whole() && recording.Comparable(p.Length, f.Length) && library.Alike(p, f) >= .5 && !library.OtherVersion(p, f) {
			maybe = append(maybe, f)
		}
	}
	if len(maybe) == 0 || p.Waveform == "" || s.Peaks == nil {
		return "", nil
	}
	slices.SortStableFunc(maybe, func(a, b library.Place) int {
		return cmp.Or(cmp.Compare(library.Alike(p, b), library.Alike(p, a)), cmp.Compare((a.Length-p.Length).Abs(), (b.Length-p.Length).Abs()))
	})
	drawn, err := own.Drawn(ctx, p)
	if err != nil {
		return "", nil // it was worth a try
	}
	for _, f := range maybe[:min(hearings, len(maybe))] {
		peaks, err := s.Peaks(ctx, engine.Source{Location: where(f), Duration: f.Length}, recording.Rate)
		if classify(err) == limited {
			return "", err
		}
		if err == nil && recording.Same(drawn, p.Length, peaks) {
			return f.Key, nil
		}
	}
	return "", nil
}

const (
	allOff  = "Only what is in your library was searched: every other source is turned off."
	noneYet = "Only what is in your library was searched: no other source is added and turned on."
)

// off says that there are sources to search, and all are turned off or not
// added.
func (s Sources) off() bool {
	return slices.ContainsFunc(s.All, func(o source.Source) bool { return o.Off() || o.Empty() && o.Search != nil }) && !slices.ContainsFunc(s.All, source.Source.Asks)
}

// patience is how long a search waits for a source that may be late, once the
// others have found something.
const patience = time.Second

// Search asks all sources and puts what they find in turns. An error comes
// with what the others found.
//
// Nothing that was found waits long for a source that may be late. With early
// it is told there and then, and what comes later is put behind it. Without,
// the source is given up soon.
func (s Sources) Search(ctx context.Context, words string, early func([]library.Place)) ([]library.Place, error) {
	if s.off() {
		if slices.ContainsFunc(s.All, source.Source.Empty) {
			return nil, problem(noneYet)
		}
		return nil, problem(allOff)
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	type answer struct {
		of    int
		found []library.Place
		err   error
	}
	soon, late := make(chan answer, len(s.All)), make(chan answer, len(s.All))
	others, waiting := 0, map[int]bool{}
	began := time.Now()
	for i, o := range s.All {
		if !o.Asks() {
			continue
		}
		to := soon
		if o.Late {
			to, waiting[i] = late, true
		} else {
			others++
		}
		go func() {
			found, err := o.Search(ctx, words)
			to <- answer{i, found, say(o.Name, err)}
		}()
	}
	found, errs := make([][]library.Place, len(s.All)), make([]error, len(s.All))
	put := func(a answer) {
		found[a.of], errs[a.of] = a.found, a.err
		delete(waiting, a.of)
	}
	for others > 0 {
		select {
		case a := <-soon:
			put(a)
			others--
		case a := <-late:
			put(a)
		}
	}
	var out []library.Place
	var enough <-chan time.Time
	if any := inTurns(found); len(waiting) > 0 && len(any) > 0 {
		if early != nil {
			early(any)
			out, found = any, make([][]library.Place, len(s.All))
		} else {
			enough = time.After(patience - time.Since(began))
		}
	}
	for len(waiting) > 0 {
		select {
		case a := <-late:
			put(a)
		case <-enough:
			for i := range waiting {
				put(answer{i, nil, problem(s.All[i].Name + " takes too long to answer.")})
			}
		}
	}
	return append(out, inTurns(found)...), errors.Join(errs...)
}

func inTurns(found [][]library.Place) (out []library.Place) {
	most := 0
	for _, f := range found {
		most = max(most, len(f))
	}
	for i := range most {
		for _, f := range found {
			if i < len(f) {
				out = append(out, f[i])
			}
		}
	}
	return out
}

// takes gives the source whose address text is, if Open takes it.
func (s Sources) takes(text string) (source.Source, bool) {
	return s.first(func(o source.Source) bool { return o.Open != nil && o.Takes(text) })
}

// Open reads the song or the list at an address. For a song the list has no ID.
func (s Sources) Open(ctx context.Context, address string) (library.List, []library.Place, error) {
	o, ok := s.takes(address)
	if !ok {
		return library.List{}, nil, problem("No source here opens that address.")
	}
	l, places, err := o.Open(ctx, address)
	return l, places, say(o.Name, err)
}

// lists finds lists by words. The songs matter more: no error is told.
func (s Sources) lists(ctx context.Context, words string) (out []source.FoundList) {
	for _, o := range s.All {
		if o.Lists != nil {
			got, _ := o.Lists(ctx, words)
			out = append(out, got...)
		}
	}
	return out
}

// artistList is the list of an artist's songs by its ID, without them.
func (s Sources) artistList(id string) (l library.List, ok bool) {
	for _, o := range s.All {
		if o.ArtistList != nil && !ok {
			l, ok = o.ArtistList(id)
		}
	}
	return l, ok
}

// say puts a source's failure in plain words.
func say(name string, err error) error {
	switch class := classify(err); {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return err
	case errors.Is(err, source.ErrEmpty):
		return &trouble{name + " isn't added to Afloat.", err}
	case source.Has(err, source.Off):
		return &trouble{name + " is turned off.", err}
	case source.Has(err, source.Missing):
		return &trouble{name + " has nothing there, or keeps it private.", err}
	case source.Has(err, source.SignIn):
		return &trouble{name + " doesn't take your sign-in just now.", err}
	case class == limited:
		return &trouble{name + " asks us to wait. Try again later.", err}
	case class == passing:
		return &trouble{name + " can't be reached.", err}
	}
	return &trouble{name + " gave no usable answer.", err}
}

// trouble is an error in words for the listener.
type trouble struct {
	words string
	err   error
}

func (t *trouble) Error() string { return t.words }
func (t *trouble) Unwrap() error { return t.err }
