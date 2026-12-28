package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"afloat/internal/fetch"
	"afloat/internal/outside"
	"afloat/library"
	"afloat/player"
	"afloat/source"
	"afloat/state"
)

// makers is the key of whoever gives out SoundCloud and YouTube for Afloat,
// set when it is built. Without it neither can be added.
var makers = ""

// given is the https address of the folder where they give those out, set when
// it is built. Without it each can only be added from its file.
var given = ""

const (
	startIn = 5 * time.Second // that Afloat waits at its start for one that it knows from before
	callIn  = 10 * time.Second
	leaveIn = 20 * time.Second // that one may take to finish what can't be repeated
)

// outsiders are the sources that the listener added, and their programs.
type outsiders struct {
	ctx     context.Context
	dirs    state.Dirs
	shelf   *outside.Shelf
	log     *slog.Logger
	changed func()

	changing sync.Mutex // one comes or goes at a time
	mu       sync.Mutex
	known    map[library.Source]known
	others   map[library.Source]*source.Slot // of somebody else's that are there since the start
	run      map[library.Source]*source.Program
	keepTool bool
	closed   bool

	wanted  int                // changes by the listener that are done or wait
	callOff context.CancelFunc // ends the update that nobody asked for, if there is one
	leave   bool               // newer ones aren't looked for
	wake    chan struct{}
	shown   shown // the last of somebody else's that the listener was asked about
}

// shown is what a yes is for: that program under that name, and no other.
type shown struct {
	id        library.Source
	name, sum string
}

// known is one that has a fixed place among the sources.
type known struct {
	*source.Known
	slot  *source.Slot
	name  string
	usual []byte // who it says it is, where that isn't remembered
}

// openOutsiders reads which there are. None runs yet.
func openOutsiders(ctx context.Context, dirs state.Dirs, keepTool bool, changed func(), log *slog.Logger) *outsiders {
	o := &outsiders{ctx: ctx, dirs: dirs, log: log, changed: changed, keepTool: keepTool, known: map[library.Source]known{}, others: map[library.Source]*source.Slot{}, run: map[library.Source]*source.Program{}, wake: make(chan struct{}, 1)}
	var err error
	if o.shelf, err = outside.Open(ctx, dirs.SourcesFolder(), makers, o.try, log); err != nil {
		log.Error("the sources that were added can't be changed", "err", err)
	}
	return o
}

// place is a fixed place for one that Afloat knows. as is what holds whether
// or not it is there; see source.Slot.
func (o *outsiders) place(k *source.Known, as source.Source, can ...string) source.Source {
	slot := &source.Slot{}
	o.known[k.ID] = known{k, slot, as.Name, as.Says(can...)}
	return slot.Source(as, can...)
}

// program is one that is started as id's. Its folders are its own.
func (o *outsiders) program(id library.Source, path, cache, kept string, more ...string) *source.Program {
	p := &source.Program{Wait: callIn, Grace: leaveIn, Idle: 15 * time.Minute, Known: o.known[id].Known, Changed: o.changed,
		Log: func(_ library.Source, line string) { o.log.Info("add-on", "of", id, "says", line) },
		Command: func() *exec.Cmd {
			c := exec.Command(path)
			c.Env = append(append(os.Environ(), "AFLOAT_CACHE="+cache, "AFLOAT_KEPT="+kept, "AFLOAT_SONGS="+strconv.Itoa(source.SongsMax)), more...)
			return c
		}}
	return p
}

// try starts a program that isn't here yet, with empty folders, to see that it
// runs and is who it says.
func (o *outsiders) try(ctx context.Context, id library.Source, path string) error {
	at, err := os.MkdirTemp("", "afloat-try-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(at)
	p := o.program(id, path, filepath.Join(at, "cache"), filepath.Join(at, "kept"))
	defer p.Close()
	for n := 0; ; n++ {
		is, err := p.Load(ctx)
		if err == nil && is.ID != id {
			return outside.ErrOther
		}
		if err == nil || n == 2 {
			return err
		}
		time.Sleep(200 * time.Millisecond) // whoever is started just now may still hold the file open
	}
}

// slot is where id answers, nil where it has no place before the next start.
func (o *outsiders) slot(id library.Source) *source.Slot {
	o.mu.Lock()
	defer o.mu.Unlock()
	if k := o.known[id]; k.slot != nil {
		return k.slot
	}
	return o.others[id]
}

// cache is a folder that is id's alone.
func (o *outsiders) cache(id library.Source) string {
	return filepath.Join(o.dirs.Cache, "sources", string(id))
}

// remembered is the file that says who is signed in at id while that doesn't run.
func remembered(dirs state.Dirs, id library.Source) string {
	return filepath.Join(dirs.State, "sources", string(id)+".json")
}

// start has id answer. One that doesn't start in that time, or is damaged, is
// there as it was last time, and is started when it is asked. ran says whether
// it did.
func (o *outsiders) start(id library.Source, wait time.Duration) (s source.Source, ran bool, err error) {
	for {
		path := o.shelf.Program(id) // "": it is damaged, but who is signed in there can still sign out
		var more []string
		if id == library.SoundCloud {
			more = append(more, "AFLOAT_ACCOUNT="+o.dirs.AccountFile(), "AFLOAT_LENT="+o.cache(library.YouTube))
		}
		p := o.program(id, path, o.cache(id), o.shelf.Kept(id), more...)
		if k := o.known[id]; k.Known != nil {
			if raw, err := os.ReadFile(remembered(o.dirs, id)); err == nil && json.Unmarshal(raw, &p.Was) != nil {
				p.Was = source.Remembered{}
			}
			p.Remember = func(now source.Remembered) error {
				raw, _ := json.Marshal(now)
				err := state.WriteAtomic(remembered(o.dirs, id), raw)
				if err != nil {
					o.log.Error("who is signed in can't be noted", "err", err)
				}
				return err
			}
		}
		o.mu.Lock()
		p.Let(o.keepTool)
		o.mu.Unlock()
		here, _ := o.shelf.Here(id)
		ctx, stop := context.WithTimeout(o.ctx, wait)
		s, err = p.Load(ctx)
		late := ctx.Err() != nil
		stop()
		if err != nil && o.ctx.Err() != nil { // Afloat ends, which says nothing of the program
			p.Close()
			return source.Source{}, false, context.Canceled
		}
		if ran = err == nil; ran {
			o.shelf.Answered(id, p.Said())
		} else if o.log.Error("a source doesn't start", "of", id, "err", err); o.shelf.Failed(id, late) {
			p.Close()
			continue
		} else if s, err = p.As(here.Said); err != nil {
			if s, err = p.As(o.known[id].usual); err != nil {
				p.Close()
				return source.Source{}, false, errors.New("its program doesn't start")
			}
		}
		o.mu.Lock()
		if o.closed {
			o.mu.Unlock()
			p.Close()
			return source.Source{}, false, context.Canceled
		}
		before := o.run[id] // of one that was damaged
		o.run[id] = p
		o.mu.Unlock()
		if before != nil {
			before.Close()
		}
		s.Name = here.Name // as it was signed, not as it calls itself now
		if slot := o.slot(id); slot != nil {
			slot.Put(&s)
		}
		return s, ran, nil
	}
}

// startAll starts all that are here, side by side, and gives those that have
// no place yet. note is what the listener should hear.
func (o *outsiders) startAll() (others []source.Source, note string) {
	var all sync.WaitGroup
	var mu sync.Mutex
	for _, a := range o.shelf.All() {
		all.Go(func() {
			s, _, err := o.start(a.ID, startIn)
			mu.Lock()
			defer mu.Unlock()
			if err == nil && a.Version == "" {
				note += a.Name + " can't be asked: its program is damaged. Add it again. "
			}
			if err != nil {
				note += a.Name + " isn't here just now: " + err.Error() + ". "
			} else if o.known[a.ID].slot == nil {
				slot, at := source.Place(s)
				o.mu.Lock()
				o.others[a.ID] = slot
				o.mu.Unlock()
				others = append(others, at)
			}
		})
	}
	all.Wait()
	return others, note
}

// State is what is known of the program that one of them needs.
func (o *outsiders) State() source.Tool {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, p := range o.run {
		if t := p.State(); t.Program != "" {
			return t
		}
	}
	return source.Tool{}
}

// Let says whether that may be kept up to date.
func (o *outsiders) Let(on bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.keepTool = on
	for _, p := range o.run {
		p.Let(on)
	}
}

// Close ends all, side by side.
func (o *outsiders) Close() {
	o.mu.Lock()
	o.closed = true
	var all sync.WaitGroup
	for _, p := range o.run {
		all.Go(p.Close)
	}
	o.mu.Unlock()
	all.Wait()
}

func (o *outsiders) told(a outside.Added) player.Added {
	if k := o.known[a.ID]; k.name != "" {
		a.Name = k.name
	}
	return player.Added{ID: a.ID, Name: a.Name, Version: a.Version, Next: a.Next, From: a.From}
}

func (o *outsiders) Added() (all []player.Added) {
	for _, a := range o.shelf.All() {
		all = append(all, o.told(a))
	}
	return all
}

const fileLimit = 80 << 20

// Fetch takes in one that Afloat knows by name, and nothing else.
func (o *outsiders) Fetch(ctx context.Context, id library.Source) (player.Added, error) {
	defer o.change()()
	from, _ := o.From(id)
	if from == "" {
		return player.Added{}, errors.New("this Afloat doesn't know where it can be fetched")
	}
	got, err := o.shelf.Get(ctx, from, nil)
	if err != nil {
		return player.Added{}, inWords(err)
	}
	if got.ID != id { // whoever gives them out has mixed them up
		return player.Added{}, errors.New("what came from there is another source")
	}
	return o.take(ctx, got)
}

// Add takes in a source from a file or an https address. Somebody else's only
// if sure, and if it is what the listener was asked about last.
func (o *outsiders) Add(ctx context.Context, from string, sure bool) (player.Added, error) {
	defer o.change()()
	got, err := o.shelf.Get(ctx, from, func(path string) ([]byte, error) {
		is, err := os.Stat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("there is no such file")
		} else if err != nil {
			return nil, errors.New("that file can't be read")
		} else if !is.Mode().IsRegular() || is.Size() > fileLimit {
			return nil, outside.ErrNot
		}
		return os.ReadFile(path)
	})
	if err != nil {
		return player.Added{}, inWords(err)
	}
	if !got.Ours {
		if err := o.taken(got.ID, got.Name); err != nil {
			return player.Added{}, err
		}
	}
	if _, here := o.shelf.Here(got.ID); !got.Ours && !here {
		is := shown{got.ID, got.Name, got.Sum}
		if !sure || o.shown != is {
			o.shown = is
			return player.Added{Name: got.Name}, player.ErrStranger
		}
		o.shown = shown{}
	}
	return o.take(ctx, got)
}

func (o *outsiders) take(ctx context.Context, got outside.Got) (player.Added, error) {
	_, was := o.shelf.Here(got.ID)
	a, err := o.shelf.Add(ctx, got)
	if err != nil {
		return player.Added{}, inWords(err)
	}
	return o.begin(a, !was)
}

// begin starts one that was taken just now, if it has a place. anew: it wasn't
// here in any way before, and isn't if it doesn't start.
func (o *outsiders) begin(a outside.Added, anew bool) (player.Added, error) {
	if a.Next != "" {
		return o.told(a), nil
	}
	if o.slot(a.ID) == nil {
		a.Next, a.Version = a.Version, ""
		return o.told(a), nil
	}
	if _, ran, err := o.start(a.ID, callIn); !ran {
		o.log.Error("a source that was added doesn't start", "of", a.ID, "err", err)
		if anew {
			o.end(a.ID)
			if err := o.shelf.Remove(a.ID); err != nil {
				o.log.Error("it isn't gone", "of", a.ID, "err", err)
			}
			os.RemoveAll(o.cache(a.ID))
		} else { // it was damaged, and still is
			o.shelf.Broken(a.ID)
			o.start(a.ID, startIn)
		}
		return player.Added{}, inWords(outside.ErrMute)
	}
	return o.told(a), nil
}

// From is where the two are fetched that Afloat knows by name.
func (o *outsiders) From(id library.Source) (address string, known bool) {
	if _, known = o.known[id]; !known || given == "" {
		return "", known
	}
	_, list := outside.About{ID: id, System: outside.System}.Files()
	address, err := url.JoinPath(given, list)
	if err != nil || !strings.HasPrefix(address, "https://") {
		return "", true
	}
	return address, true
}

// taken says why the listener couldn't tell that name from another source's.
func (o *outsiders) taken(id library.Source, called string) error {
	names := []string{"Your music", "music", "Home server", "Another source", "yt-dlp", "add", "remove", "update"}
	for of, k := range o.known {
		names = append(names, k.name, string(of))
	}
	for _, a := range o.shelf.All() {
		if a.ID != id {
			names = append(names, a.Name, string(a.ID))
		}
	}
	name, latin := seen(called)
	if latin && strings.ContainsFunc(name, func(r rune) bool {
		return unicode.In(r, unicode.Cyrillic, unicode.Greek, unicode.Armenian, unicode.Cherokee)
	}) {
		return errors.New("its name, " + called + ", mixes letters of different alphabets, which can look like another source's")
	}
	own, _ := seen("Afloat")
	if strings.HasPrefix(name, own) || slices.ContainsFunc(strings.FieldsFunc(called, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), func(word string) bool {
		word, _ = seen(word)
		return strings.HasPrefix(word, own)
	}) {
		return errors.New("its name says that it is Afloat's own, and it isn't")
	}
	if is, _ := seen(string(id)); slices.ContainsFunc(names, func(n string) bool { n, _ = seen(n); return n == name || n == is }) {
		return errors.New("it calls itself " + called + ", and there is another of that name")
	}
	return nil
}

// seen is a name without what is hard to see or to tell apart, to compare it.
// latin says that it has Latin letters.
func seen(name string) (letters string, latin bool) {
	return strings.Map(func(r rune) rune {
		if latin = latin || unicode.Is(unicode.Latin, r); unicode.IsLetter(r) || unicode.IsDigit(r) {
			switch r = unicode.ToLower(r); r {
			case 'i', '1', '\u0131':
				return 'l'
			case '0':
				return 'o'
			}
			return r
		}
		if r == '|' {
			return 'l'
		}
		return -1
	}, norm.NFKC.String(name)), latin
}

// end has nobody answer as id any more, and its program end.
func (o *outsiders) end(id library.Source) {
	if slot := o.slot(id); slot != nil {
		slot.Put(nil)
	}
	o.mu.Lock()
	p := o.run[id]
	delete(o.run, id)
	o.mu.Unlock()
	if p != nil {
		p.Close()
	}
}

// Update fetches a newer one, for Afloat's next start.
func (o *outsiders) Update(ctx context.Context, id library.Source) (player.Added, error) {
	defer o.change()()
	return o.update(ctx, id)
}

// update is called with o.changing held.
func (o *outsiders) update(ctx context.Context, id library.Source) (player.Added, error) {
	was, _ := o.shelf.Here(id)
	a, err := o.shelf.Update(ctx, id)
	if err != nil {
		if here, _ := o.shelf.Here(id); errors.Is(err, outside.ErrHere) {
			return o.told(here), nil
		}
		return player.Added{}, inWords(err)
	}
	if was.Version == "" && a.Next == "" { // it was damaged
		return o.begin(a, false)
	}
	return o.told(a), nil
}

// Remove takes one off, with all that it kept here, a sign-in, too. That goes
// first: stopped anywhere, the source is still there, and can be taken off.
func (o *outsiders) Remove(id library.Source) error {
	defer o.change()()
	if _, ok := o.shelf.Here(id); !ok {
		return errors.New("it isn't added")
	}
	o.end(id)
	back := func(err error) error {
		if o.slot(id) != nil {
			o.start(id, startIn)
		}
		return err
	}
	if err := o.Forget(id); err != nil {
		return back(err)
	}
	if err := o.shelf.Remove(id); err != nil {
		return back(inWords(err))
	}
	os.RemoveAll(o.cache(id))
	return nil
}

// signIns are the files that hold id's sign-in, or part of it.
func (o *outsiders) signIns(id library.Source) (all []string) {
	if id != library.SoundCloud {
		return nil
	}
	all, _ = filepath.Glob(filepath.Join(filepath.Dir(o.dirs.AccountFile()), ".account.json.*.tmp"))
	if _, err := os.Lstat(o.dirs.AccountFile()); !errors.Is(err, os.ErrNotExist) {
		all = append(all, o.dirs.AccountFile())
	}
	return all
}

// Left says that there is a sign-in at id, whether or not that is here.
func (o *outsiders) Left(id library.Source) bool { return len(o.signIns(id)) != 0 }

// Forget erases it, and who it was. Nobody may use it any more.
func (o *outsiders) Forget(id library.Source) error {
	for _, f := range o.signIns(id) {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return errors.New("the file with the sign-in can't be erased")
		}
	}
	state.SyncFolder(filepath.Dir(o.dirs.AccountFile()))
	if err := os.Remove(remembered(o.dirs, id)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("who was signed in can't be erased")
	}
	return nil
}

// finishSignOut does in an Afloat that brings SoundCloud along what was still to
// be done when it came from outside. Left, the note would later erase a sign-in
// that is made here.
func finishSignOut(dirs state.Dirs, signOut func() error, log *slog.Logger) {
	note := remembered(dirs, library.SoundCloud)
	var was source.Remembered
	if raw, err := os.ReadFile(note); err != nil || json.Unmarshal(raw, &was) != nil || !was.Out {
		return
	}
	err := signOut()
	if err == nil {
		err = os.Remove(note)
	}
	if err != nil {
		log.Error("a sign-out from before isn't finished", "err", err)
	}
}

// inWords says for the listener why a source isn't taken.
func inWords(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return err
	case isFull(err):
		return errors.New("the disk is full")
	case errors.Is(err, fetch.ErrGone):
		return errors.New("nothing usable is at that address")
	case errors.Is(err, fetch.ErrAnswer):
		return errors.New("nothing usable came from there. Is the computer connected?")
	}
	if at := (*fs.PathError)(nil); errors.As(err, &at) { // the path says nothing to the listener
		return errors.New("it can't be written down: " + at.Err.Error())
	}
	return err
}
