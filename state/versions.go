package state

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"afloat/internal/version"
	"afloat/library"
)

// Before a newer version first touches them, library and queue are copied for
// the one that wrote them last: whoever goes back to that one has at least
// what there was then. A sign-in is never copied, as it can be used once.

const beforePrefix = "before-"

// ErrNewer says that a file was written by a newer version, in a form that
// this one doesn't read.
var ErrNewer = errors.New("a newer Afloat wrote it")

func (d Dirs) writer() string { return filepath.Join(d.State, "written-by") }

// Enter is said before anything is read, by the version of that number. One
// that was built from source has none, and copies nothing. An older one than
// the last isn't noted before Settle.
func (d Dirs) Enter(number string) error {
	if !version.Is(number) {
		return nil
	}
	raw, err := os.ReadFile(d.writer())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	was := strings.TrimSpace(string(raw))
	if was == number || version.Newer(was, number) {
		return nil
	}
	var failed error
	if version.Newer(number, was) {
		failed = d.keep(was)
	}
	// Noted even so: a later copy would hold what this version wrote.
	return errors.Join(failed, d.note(number))
}

func (d Dirs) note(number string) error { return WriteAtomic(d.writer(), []byte(number+"\n")) }

// Settle is said once library and queue were read, with what the reading
// said. Only here what a newer version wrote gives way to what is there now:
// stopped before that, or without room, the next start finds it all as it was.
// The queue goes first. It holds its songs' places, and the newer library must
// still be there to say which of them are private. Even in the current
// format the queue may hold the only record that a song is private.
// Save that in the library before letting the player replace the queue.
func (d Dirs) Settle(number string, l *library.Library, q *library.Queue, offset time.Duration, said ...error) error {
	newer := false
	for _, err := range said {
		var b *Broken
		newer = newer || errors.As(err, &b) && b.Err == ErrNewer
	}
	if newer || l != nil && l.QueueRestricted() {
		saved := q.Save()
		if newer {
			raw, err := EncodeQueue(l, saved, offset)
			if err == nil {
				err = WriteAtomic(d.QueueFile(), raw)
			}
			if err != nil {
				return err
			}
		}
		raw, err := l.Encode(saved.All())
		if err == nil {
			err = WriteAtomic(d.LibraryFile(), raw)
		}
		if err != nil {
			return err // nor is it noted: the copy for this version must not be made anew
		}
	}
	if raw, err := os.ReadFile(d.writer()); !version.Is(number) || err != nil || strings.TrimSpace(string(raw)) == number {
		return nil
	}
	return d.note(number)
}

// beside puts what a newer version wrote beside the file, which stays, and
// returns where it is. The same isn't put there twice.
func beside(file string, raw []byte) (string, error) {
	all, _ := os.ReadDir(filepath.Dir(file))
	for _, e := range all {
		if !strings.HasPrefix(e.Name(), filepath.Base(file)+".broken-") || !e.Type().IsRegular() {
			continue
		}
		there := filepath.Join(filepath.Dir(file), e.Name())
		if is, err := os.ReadFile(there); err == nil && bytes.Equal(is, raw) {
			return there, nil
		}
	}
	return setAside(file, func(_, to string) error {
		if os.Link(file, to) == nil { // needs no room
			return nil
		}
		return WriteAtomic(to, raw)
	})
}

// keep makes the copy for the version was, in the place of older ones.
func (d Dirs) keep(was string) error {
	dir := filepath.Join(d.State, beforePrefix+was)
	part := dir + ".part"
	if err := errors.Join(os.RemoveAll(part), os.MkdirAll(part, 0o700)); err != nil {
		return err
	}
	for _, file := range []string{d.LibraryFile(), d.QueueFile()} {
		raw, err := os.ReadFile(file)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err == nil {
			err = WriteAtomic(filepath.Join(part, filepath.Base(file)), raw)
		}
		if err != nil {
			os.RemoveAll(part)
			return err
		}
	}
	if err := errors.Join(os.RemoveAll(dir), os.Rename(part, dir)); err != nil {
		return err
	}
	for _, other := range d.kept() {
		if other != was {
			os.RemoveAll(filepath.Join(d.State, beforePrefix+other))
		}
	}
	return nil
}

// kept are the versions that there is a copy for.
func (d Dirs) kept() []string {
	all, _ := os.ReadDir(d.State)
	var out []string
	for _, e := range all {
		if v, ok := strings.CutPrefix(e.Name(), beforePrefix); ok && e.IsDir() && version.Is(v) {
			out = append(out, v)
		}
	}
	return out
}

// older reads the copy of a file with decode, and says when it was made: the
// zero time if there is none that this version can read.
func (d Dirs) older(file string, decode func([]byte) error) time.Time {
	best := ""
	for _, v := range d.kept() {
		if best == "" || version.Newer(v, best) {
			best = v
		}
	}
	if best == "" {
		return time.Time{}
	}
	file = filepath.Join(d.State, beforePrefix+best, filepath.Base(file))
	is, err := os.Stat(file)
	if err != nil {
		return time.Time{}
	}
	if raw, err := os.ReadFile(file); err != nil || decode(raw) != nil {
		return time.Time{}
	}
	return is.ModTime()
}

// InCopies has the copies changed as the library was, where something must be
// gone for whoever goes back a version, too: what only a sign-in showed, say.
// One that can't be read goes.
func (d Dirs) InCopies(change func(*library.Library)) error {
	var errs []error
	for _, v := range d.kept() {
		dir := filepath.Join(d.State, beforePrefix+v)
		var q queueFile
		queue := filepath.Join(dir, filepath.Base(d.QueueFile()))
		if raw, err := os.ReadFile(queue); err == nil {
			json.Unmarshal(raw, &q)
		}
		id, left := q.Queue.Origin.ID, q.Queue.Away != nil
		q.Queue.Away = nil // it could hold what must be gone
		gone := id != ""   // the list that plays, as far as is known; then its name goes, too
		write, err := inLibrary(filepath.Join(dir, filepath.Base(d.LibraryFile())), func(l *library.Library) []library.Key {
			_, was := l.List(id)
			change(l)
			_, is := l.List(id)
			gone = was && !is
			return q.Queue.All()
		})
		if gone {
			q.Queue.Origin = library.Origin{}
		}
		if err == nil && (gone || left) {
			err = q.rewrite(queue)
		}
		if err == nil { // the queue first: what goes from it is known by the library as it was
			err = write()
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// inLibrary changes the copy of a library that is in that file, which write
// then does; change gives the songs that the queue beside it needs.
func inLibrary(file string, change func(*library.Library) []library.Key) (write func() error, err error) {
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return func() error { return nil }, nil
	}
	l, bad := library.Decode(raw)
	if err != nil || bad != nil {
		return func() error { return os.Remove(file) }, nil
	}
	now, err := l.Encode(change(l))
	return func() error {
		if bytes.Equal(now, raw) {
			return nil
		}
		at, _ := os.Stat(file)
		err := WriteAtomic(file, now)
		if err == nil && at != nil {
			os.Chtimes(file, at.ModTime(), at.ModTime()) // still the day it is from
		}
		return err
	}, err
}

// rewrite writes the queue into that file, with the places of its songs alone.
func (q *queueFile) rewrite(file string) error {
	stays := map[library.Key]bool{}
	for _, k := range q.Queue.Songs {
		stays[k] = true
	}
	q.Places = slices.DeleteFunc(q.Places, func(p library.Place) bool { return !stays[p.Key] })
	raw, err := json.Marshal(q)
	if err != nil {
		return err
	}
	at, _ := os.Stat(file)
	if err = WriteAtomic(file, raw); err == nil && at != nil {
		os.Chtimes(file, at.ModTime(), at.ModTime())
	}
	return err
}

// hide has l take over what a newer version's library knew to be private, and
// says whether that could be read.
func hide(l *library.Library, newer []byte) bool {
	var f struct {
		Private *[]library.Key `json:"private"`
	}
	if json.Unmarshal(newer, &f) != nil || f.Private == nil {
		return false
	}
	l.Hide(*f.Private)
	return true
}

// Doubt has no song of SoundCloud count as public until that was asked again,
// where err says that what a newer version knew of them couldn't be read: a
// song's name leaves the computer only if SoundCloud calls it public.
func Doubt(l *library.Library, err error) {
	var b *Broken
	if !errors.As(err, &b) || !b.doubt {
		return
	}
	var all []library.Key
	for _, p := range l.At(library.SoundCloud) {
		all = append(all, p.Key)
	}
	l.Hide(all)
}
