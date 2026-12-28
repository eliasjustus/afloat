package outside

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"afloat/internal/fetch"
	"afloat/internal/paths"
	"afloat/library"
	"afloat/source"
	"afloat/state"
)

// Shelf is the folder with the sources that were added. Each has one of its
// own: note.json says which program runs, program/<version>/ holds those, and
// kept/ is the source's own. What note.json doesn't name isn't there.
type Shelf struct {
	folder string
	ours   string // the key of Afloat's makers, base64; "": nobody's
	// try starts a program once, with empty folders, and says whether it is
	// that source.
	try    func(ctx context.Context, id library.Source, program string) error
	log    *slog.Logger
	client *http.Client
	now    func() time.Time
	alone  bool // nobody else changes it

	changing sync.Mutex // one change at a time, and what it fetches
	mu       sync.Mutex
	notes    map[library.Source]*note
}

type note struct {
	Name   string    `json:"name"`
	Key    string    `json:"key"`
	From   string    `json:"from,omitempty"`
	Now    *program  `json:"now,omitempty"`
	Before *program  `json:"before,omitempty"`
	Next   *program  `json:"next,omitempty"` // it runs from Afloat's next start on
	Trial  bool      `json:"trial,omitempty"`
	Seen   string    `json:"seen"`             // the newest version there ever was here
	Passed []string  `json:"passed,omitempty"` // sums of those that didn't start
	Late   string    `json:"late,omitempty"`   // the sum of one that didn't start in time once
	Looked time.Time `json:"looked,omitzero"`  // when it was last asked for a newer one
	Heard  time.Time `json:"heard,omitzero"`   // and there was an answer

	Said json.RawMessage `json:"said,omitempty"` // who the program said it is when it last ran
}

type program struct {
	Version string `json:"version"`
	Sum     string `json:"sum"`
}

// Added is a source that is here.
type Added struct {
	ID      library.Source
	Name    string
	Version string // "": its program is broken
	Next    string // the version that is there from the next start on
	Ours    bool   // it is from Afloat's makers
	Said    []byte
	OnTrial bool
	From    string // the site where newer ones are; "": it doesn't say
}

const nap = 20 * time.Second // that nothing may come while it is fetched

// Open reads what is in folder, takes the newer programs that wait there, and
// removes what is left of anything that was stopped.
func Open(ctx context.Context, folder, ours string, try func(context.Context, library.Source, string) error, log *slog.Logger) (*Shelf, error) {
	s := &Shelf{folder: folder, ours: ours, try: try, log: log, client: fetch.Client(), now: time.Now, notes: map[library.Source]*note{}}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return s, err
	}
	err := source.Alone(ctx, filepath.Join(folder, "lock"), time.Second)
	s.alone = err == nil
	all, _ := os.ReadDir(folder)
	for _, e := range all {
		id := library.Source(e.Name())
		if strings.HasPrefix(e.Name(), ".") && s.alone {
			os.RemoveAll(filepath.Join(folder, e.Name()))
			continue
		}
		if !e.IsDir() || !sourceID(id) {
			continue
		}
		raw, err := os.ReadFile(s.path(id, "note.json"))
		n := &note{}
		if err == nil {
			err = json.Unmarshal(raw, n)
		}
		if _, kept := os.Stat(s.path(id, "kept")); errors.Is(err, os.ErrNotExist) && errors.Is(kept, os.ErrNotExist) && s.alone {
			os.RemoveAll(s.path(id)) // it was stopped while it was added
			continue
		}
		if err != nil || n.Key == "" { // it is there as a damaged one, to be taken off or added again
			log.Error("what is known of a source can't be read", "of", id, "err", err)
			s.notes[id] = &note{Name: string(id)}
			continue
		}
		if s.theirs(id, n.Key) {
			log.Error("a source is left alone: it isn't from who may give it out", "of", id)
			continue
		}
		s.notes[id] = n
		if s.alone {
			s.settle(id, n)
		}
	}
	if err != nil {
		return s, ErrBusy
	}
	return s, nil
}

// theirs says that only Afloat's makers may give out id, and key isn't theirs.
func (s *Shelf) theirs(id library.Source, key string) bool {
	return !library.Outside(id) && (s.ours == "" || key != s.ours)
}

func (s *Shelf) path(id library.Source, of ...string) string {
	return filepath.Join(append([]string{s.folder, string(id)}, of...)...)
}

func (s *Shelf) file(id library.Source, version string) string {
	return s.path(id, "program", version, fileOf(id))
}

func fileOf(id library.Source) string { return "afloat-" + string(id) + paths.Exe }

// whole says that a program is there as it was signed.
func (s *Shelf) whole(id library.Source, p *program) bool {
	if p == nil || numbers(p.Version) == nil {
		return false
	}
	b, err := os.ReadFile(s.file(id, p.Version))
	if err != nil || !fetch.SumsTo(b, p.Sum) {
		return false
	}
	return os.Chmod(s.file(id, p.Version), 0o700) == nil // a copied folder may have lost that
}

// settle readies a source at Afloat's start: the next one is taken, a broken
// one left out, and what nothing names is removed.
func (s *Shelf) settle(id library.Source, n *note) {
	was, _ := json.Marshal(n)
	if n.Next != nil {
		if s.whole(id, n.Next) {
			if !n.Trial { // else that one never answered
				n.Before = n.Now
			}
			n.Now, n.Trial = n.Next, true
		}
		n.Next = nil
	}
	if !s.whole(id, n.Before) {
		n.Before = nil
	}
	if !s.whole(id, n.Now) {
		s.log.Error("a source's program is broken", "of", id)
		n.Now, n.Before, n.Trial = n.Before, nil, false
	}
	if is, _ := json.Marshal(n); string(is) != string(was) {
		if err := s.save(id, n); err != nil {
			s.log.Error("what is known of a source wasn't kept", "of", id, "err", err)
			return
		}
	}
	s.tidy(id, n)
}

func (s *Shelf) tidy(id library.Source, n *note) {
	all, _ := os.ReadDir(s.path(id, "program"))
	for _, e := range all {
		if !slices.ContainsFunc([]*program{n.Now, n.Before, n.Next}, func(p *program) bool { return p != nil && p.Version == e.Name() }) {
			os.RemoveAll(s.path(id, "program", e.Name()))
		}
	}
}

func (s *Shelf) save(id library.Source, n *note) error {
	raw, err := json.Marshal(n)
	if err != nil {
		return err
	}
	return state.WriteAtomic(s.path(id, "note.json"), raw)
}

// change has f change what is known of id, and keeps that. Where it can't be
// kept nothing has changed.
func (s *Shelf) change(id library.Source, f func(n *note)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	was, ok := s.notes[id]
	if !ok {
		return ErrNot
	}
	n := *was
	n.Passed = slices.Clone(was.Passed)
	if f(&n); !s.alone {
		return ErrBusy
	}
	if err := s.save(id, &n); err != nil {
		return err
	}
	s.notes[id] = &n
	return nil
}

// All are the sources that are here, by ID.
func (s *Shelf) All() (all []Added) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, n := range s.notes {
		a := Added{ID: id, Name: n.Name, Ours: s.ours != "" && n.Key == s.ours, Said: n.Said, OnTrial: n.Trial}
		if at, err := url.Parse(n.From); err == nil {
			a.From = at.Hostname()
		}
		if n.Now != nil {
			a.Version = n.Now.Version
		}
		if n.Next != nil {
			a.Next = n.Next.Version
		}
		all = append(all, a)
	}
	slices.SortFunc(all, func(a, b Added) int { return strings.Compare(string(a.ID), string(b.ID)) })
	return all
}

// Here is the one of that ID.
func (s *Shelf) Here(id library.Source) (Added, bool) {
	all := s.All()
	i := slices.IndexFunc(all, func(a Added) bool { return a.ID == id })
	if i < 0 {
		return Added{}, false
	}
	return all[i], true
}

// Program is the file that runs for id, "" where there is none, and Kept is the
// folder that is its own.
func (s *Shelf) Program(id library.Source) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n := s.notes[id]; n != nil && n.Now != nil {
		return s.file(id, n.Now.Version)
	}
	return ""
}

func (s *Shelf) Kept(id library.Source) string { return s.path(id, "kept") }

const (
	daily  = 24 * time.Hour
	sooner = 6 * time.Hour // where nobody answered
)

// Due is how long it is until id is to be asked for a newer one without the
// listener. ok says that there is somebody to ask.
func (s *Shelf) Due(id library.Source) (in time.Duration, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.notes[id]
	if n == nil || n.From == "" || !s.alone {
		return 0, false
	}
	usual := daily
	if n.Heard.Before(n.Looked) {
		usual = sooner
	}
	since := s.now().Round(0).Sub(n.Looked) // by the clock on the wall
	if since < 0 {                          // which was wrong, then or now
		return 0, true
	}
	return usual - since, true
}

// Answered is told that id's program runs, and who it said it is.
func (s *Shelf) Answered(id library.Source, said []byte) {
	if a, ok := s.Here(id); ok && (a.OnTrial || string(a.Said) != string(said)) && s.alone {
		if err := s.change(id, func(n *note) { n.Trial, n.Said = false, said }); err != nil {
			s.log.Error("what is known of a source wasn't kept", "of", id, "err", err)
		}
	}
}

// Failed is told that it doesn't start, or late: not in the time it had. true:
// the one before runs now. A busy computer may be to blame for being late once,
// so such a one can come again.
func (s *Shelf) Failed(id library.Source, late bool) bool {
	back := false
	goBack := func(n *note) {
		if back = n.Trial && n.Before != nil && n.Now != nil; back {
			s.log.Error("a source's new program doesn't start, so the one before stays", "of", id, "version", n.Now.Version, "before", n.Before.Version)
			if late && n.Late != n.Now.Sum {
				n.Late = n.Now.Sum
			} else {
				n.Passed = append(n.Passed, n.Now.Sum)
			}
			n.Now, n.Before, n.Trial = n.Before, nil, false
		}
	}
	if err := s.change(id, goBack); err != nil && back { // the next start finds that out again
		s.log.Error("what is known of a source wasn't kept", "of", id, "err", err)
		s.mu.Lock()
		defer s.mu.Unlock()
		if n := s.notes[id]; n != nil {
			is := *n
			is.Passed = slices.Clone(n.Passed)
			goBack(&is)
			s.notes[id] = &is
		}
	}
	return back
}

// Broken is told that id's only program, given just now, doesn't start: it is
// there as a damaged one again.
func (s *Shelf) Broken(id library.Source) {
	err := s.change(id, func(n *note) {
		if n.Now != nil {
			n.Passed = append(n.Passed, n.Now.Sum)
		}
		n.Now, n.Trial = nil, false
	})
	if err != nil {
		s.log.Error("what is known of a source wasn't kept", "of", id, "err", err)
	}
}

// Got is the file of a source, whose signature is good. It isn't here yet.
type Got struct {
	*opened
	Ours bool // it is from Afloat's makers
}

// Get reads a source from a file, or from the https address of its file or of
// its list.
func (s *Shelf) Get(ctx context.Context, from string, read func(path string) ([]byte, error)) (Got, error) {
	far := strings.HasPrefix(strings.ToLower(from), "https://")
	if far {
		read = func(address string) ([]byte, error) {
			return fetch.Get(ctx, s.client, address, fileLimit+headLimit, nap)
		}
	}
	b, err := read(from)
	if err != nil {
		return Got{}, err
	}
	o, err := open(b)
	if err == nil && o.program == nil {
		if err = ErrNot; far {
			o, err = s.behind(ctx, o, from)
		}
	}
	if err != nil {
		return Got{}, err
	}
	if s.theirs(o.ID, o.key) {
		return Got{}, ErrTheirs
	}
	return Got{o, s.ours != "" && o.key == s.ours}, nil
}

// Add takes in a source. One that is here already gets that as its next
// version.
func (s *Shelf) Add(ctx context.Context, o Got) (Added, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	return s.add(ctx, o.opened)
}

func (s *Shelf) add(ctx context.Context, o *opened) (Added, error) {
	if !s.alone {
		return Added{}, ErrBusy
	}
	if s.theirs(o.ID, o.key) {
		return Added{}, ErrTheirs
	}
	s.mu.Lock()
	n := s.notes[o.ID]
	var before note
	if n != nil {
		before = *n
	}
	s.mu.Unlock()
	broken := n != nil && before.Now == nil
	switch {
	case n != nil && before.Key != o.key && (before.Key != "" || library.Outside(o.ID)): // else only one can have made it
		return Added{}, ErrMaker
	case n != nil && !broken && (!newer(o.Version, before.Now.Version) || before.Next != nil && !newer(o.Version, before.Next.Version)):
		return Added{}, ErrHere
	case n == nil:
		if _, err := os.Stat(s.path(o.ID)); err == nil && library.Outside(o.ID) { // of nobody knows whom
			return Added{}, fmt.Errorf("%w: what is in %s can't be read", ErrMaker, s.path(o.ID))
		}
	}
	// It is written beside its place, tried there, and only then has its name.
	part, err := s.lay(o)
	if err != nil {
		return Added{}, fmt.Errorf("it can't be written down: %w", err)
	}
	defer os.RemoveAll(part)
	if err := s.try(ctx, o.ID, filepath.Join(part, fileOf(o.ID))); err != nil {
		if ctx.Err() != nil {
			return Added{}, ctx.Err()
		}
		s.log.Error("a source wasn't taken", "of", o.ID, "version", o.Version, "err", err)
		if errors.Is(err, ErrOther) {
			return Added{}, ErrOther
		}
		return Added{}, ErrMute
	}
	at := s.path(o.ID, "program", o.Version)
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		return Added{}, fmt.Errorf("it can't be written down: %w", err)
	}
	os.RemoveAll(at)
	if err := os.Rename(part, at); err != nil {
		return Added{}, fmt.Errorf("it can't be written down: %w", err)
	}
	state.SyncFolder(filepath.Dir(at))
	is := &program{o.Version, o.Sum}
	s.mu.Lock()
	if n == nil {
		s.notes[o.ID] = &note{Key: o.key}
	}
	s.mu.Unlock()
	err = s.change(o.ID, func(n *note) {
		if n.Name == "" || n.Key != o.key || o.key == s.ours { // else it could take another's by an update
			n.Name = o.Name
		}
		if n.Key, n.From = o.key, o.From; n.Seen == "" || newer(o.Version, n.Seen) {
			n.Seen = o.Version
		}
		if n.Now == nil {
			n.Now, n.Trial = is, false
		} else {
			n.Next = is
		}
	})
	if err != nil {
		s.mu.Lock()
		if n == nil {
			delete(s.notes, o.ID)
		}
		s.mu.Unlock()
		os.RemoveAll(at)
		return Added{}, fmt.Errorf("it can't be written down: %w", err)
	}
	added, _ := s.Here(o.ID)
	return added, nil
}

// lay writes a program into a folder that has no name yet.
func (s *Shelf) lay(o *opened) (string, error) {
	part, err := os.MkdirTemp(s.folder, ".new-")
	if err != nil {
		return "", err
	}
	to := filepath.Join(part, fileOf(o.ID))
	err = state.WriteAtomic(to, o.program)
	if err == nil {
		err = os.Chmod(to, 0o700)
	}
	if err != nil {
		os.RemoveAll(part)
		return "", err
	}
	return part, nil
}

// Remove takes a source off with all it kept. It mustn't run any more.
func (s *Shelf) Remove(id library.Source) error {
	s.changing.Lock()
	defer s.changing.Unlock()
	if !s.alone {
		return ErrBusy
	}
	gone, err := os.MkdirTemp(s.folder, ".gone-")
	if err != nil {
		return err
	}
	s.mu.Lock()
	err = os.Rename(s.path(id), filepath.Join(gone, "it"))
	if err == nil {
		delete(s.notes, id)
	}
	s.mu.Unlock()
	if err != nil {
		os.Remove(gone)
		return err
	}
	state.SyncFolder(s.folder)
	if err := os.RemoveAll(gone); err != nil { // the next start tries again
		s.log.Error("what is left of a source can't be erased", "of", id, "err", err)
	}
	return nil
}

// behind is the file that a list is of. It lies beside that, which is at the
// address at: the list itself may name another for the next time, which nobody
// was told yet.
func (s *Shelf) behind(ctx context.Context, list *opened, at string) (*opened, error) {
	beside, err := url.Parse(at)
	if err != nil {
		return nil, ErrNowhere
	}
	name, _ := list.Files()
	b, err := fetch.Get(ctx, s.client, beside.ResolveReference(&url.URL{Path: name}).String(), list.Size+headLimit, nap)
	if err != nil {
		return nil, err
	}
	o, err := open(b)
	if err != nil {
		return nil, err
	}
	if o.program == nil || string(o.head) != string(list.head) {
		return nil, ErrAltered
	}
	return o, nil
}

// Update looks whether there is a newer version of id, and fetches it: it runs
// from Afloat's next start on. ErrHere: there is none.
func (s *Shelf) Update(ctx context.Context, id library.Source) (Added, error) {
	s.changing.Lock()
	defer s.changing.Unlock()
	s.mu.Lock()
	var n note
	is := s.notes[id]
	if is != nil {
		n = *is
	}
	s.mu.Unlock()
	switch {
	case is == nil:
		return Added{}, ErrNot
	case !s.alone:
		return Added{}, ErrBusy
	case n.From == "":
		return Added{}, ErrNowhere
	}
	heard := false
	defer func() {
		if errors.Is(ctx.Err(), context.Canceled) { // it was called off, and says nothing
			return
		}
		s.change(id, func(n *note) {
			if n.Looked = s.now(); heard {
				n.Heard = n.Looked
			}
		})
	}()
	_, name := About{ID: id, System: System}.Files()
	address, err := url.JoinPath(n.From, name)
	if err != nil {
		return Added{}, ErrNowhere
	}
	b, err := fetch.Get(ctx, s.client, address, headLimit, nap)
	if err != nil {
		return Added{}, err
	}
	list, err := open(b)
	if err != nil {
		return Added{}, err
	}
	if list.key != n.Key || list.ID != id {
		return Added{}, ErrMaker
	}
	heard = true
	here := cmp.Or(n.Next, n.Now)
	switch {
	case here != nil && !newer(list.Version, here.Version):
		return Added{}, ErrHere
	case slices.Contains(n.Passed, list.Sum):
		return Added{}, ErrPassed
	case n.Seen != "" && newer(n.Seen, list.Version):
		return Added{}, ErrOld
	}
	o, err := s.behind(ctx, list, address)
	if err != nil {
		return Added{}, err
	}
	return s.add(ctx, o)
}
