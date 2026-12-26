package state

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"afloat/internal/testpath"
	"afloat/library"
)

const one, two library.Key = "soundcloud:1", "soundcloud:2"

// save writes a library with one like and a queue of two songs.
func save(t *testing.T, d Dirs) {
	t.Helper()
	l := library.New()
	l.Put(library.Place{Key: one, Address: "https://soundcloud.com/a/one", Title: "one"},
		library.Place{Key: two, Address: "https://soundcloud.com/a/two", Title: "two"})
	l.SetLiked(one, true, time.Now())
	q := library.NewQueue()
	q.Append(one, two)
	q.Jump(1)
	raw, err := l.Encode(q.Save().Songs)
	if err == nil {
		err = WriteAtomic(d.LibraryFile(), raw)
	}
	if err == nil {
		raw, err = EncodeQueue(l, q.Save(), 42*time.Second)
	}
	if err == nil {
		err = WriteAtomic(d.QueueFile(), raw)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func TestSavedAndReadAgain(t *testing.T) {
	d := Dirs{State: filepath.Join(t.TempDir(), "state")}
	l, err := d.LoadLibrary()
	if err != nil || len(l.Likes()) != 0 {
		t.Fatalf("first start: %v", err)
	}
	if q, offset, err := d.LoadQueue(l); err != nil || q.Len() != 0 || offset != 0 || !q.Autoplay {
		t.Fatalf("first start: %v", err)
	}
	save(t, d)
	l, err = d.LoadLibrary()
	if err != nil || len(l.Likes()) != 1 {
		t.Fatalf("library: %v, %v", l.Likes(), err)
	}
	q, offset, err := d.LoadQueue(l)
	if err != nil || q.Len() != 2 || q.Pos() != 1 || offset != 42*time.Second {
		t.Fatalf("queue: %d at %d, %v, %v", q.Len(), q.Pos(), offset, err)
	}
	for file, want := range map[string]os.FileMode{d.State: 0o700, d.LibraryFile(): 0o600, d.QueueFile(): 0o600} {
		if info, err := os.Stat(file); err != nil || !testpath.Has(info, want) {
			t.Errorf("%s can be read by others: %v", file, info.Mode())
		}
	}
}

// A broken file is set aside and stays whole; the other one is read.
func TestBrokenFilesAreSetAsideAlone(t *testing.T) {
	now = func() time.Time { return time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC) }
	t.Cleanup(func() { now = time.Now })
	const junk = "{\x00 not what it should be"
	aside := func(file string, err error, suffix string) {
		t.Helper()
		var b *Broken
		if !errors.As(err, &b) || b.Moved != file+".broken-20300102T030405Z"+suffix {
			t.Fatalf("%v", err)
		}
		if raw, _ := os.ReadFile(b.Moved); string(raw) != junk {
			t.Fatalf("the broken file holds %q", raw)
		}
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatal("still in place")
		}
	}
	d := Dirs{State: t.TempDir()}
	save(t, d)
	os.WriteFile(d.QueueFile(), []byte(junk), 0o600)
	l, err := d.LoadLibrary()
	if err != nil || len(l.Likes()) != 1 {
		t.Fatalf("library: %v", err)
	}
	q, offset, err := d.LoadQueue(l)
	aside(d.QueueFile(), err, "")
	if q.Len() != 0 || offset != 0 {
		t.Fatal("something of the broken queue was used")
	}
	for _, suffix := range []string{"", "-2"} { // twice within a second: both are kept
		save(t, d)
		os.WriteFile(d.LibraryFile(), []byte(junk), 0o600)
		l, err = d.LoadLibrary()
		aside(d.LibraryFile(), err, suffix)
	}
}

func TestInconsistentQueueIsBroken(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	for name, body := range map[string]string{
		"position past the end":     `{"version":1,"queue":{"songs":["soundcloud:1"],"pos":3,"repeat":"off"}}`,
		"another version":           `{"version":2,"queue":{"songs":null,"pos":-1,"repeat":"off"}}`,
		"trailing data":             `{"version":1,"queue":{"songs":null,"pos":-1,"repeat":"off"}} {}`,
		"negative offset":           `{"version":1,"offset_ms":-5,"queue":{"songs":null,"pos":-1,"repeat":"off"}}`,
		"a song it says nothing of": `{"version":1,"places":[],"queue":{"songs":["soundcloud:1"],"pos":0,"repeat":"off"}}`,
		"a place of no use":         `{"version":1,"places":[{"key":"soundcloud:1","address":"ftp://x"}],"queue":{"songs":["soundcloud:1"],"pos":0,"repeat":"off"}}`,
		"unknown repeat":            `{"version":1,"queue":{"songs":null,"pos":-1,"repeat":"twice"}}`,
	} {
		os.WriteFile(d.QueueFile(), []byte(body), 0o600)
		var b *Broken
		if q, _, err := d.LoadQueue(library.New()); !errors.As(err, &b) || q.Len() != 0 {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The queue needs no library to be read: a broken one doesn't take it along.
func TestQueueOutlivesItsLibrary(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	save(t, d)
	os.WriteFile(d.LibraryFile(), []byte("{"), 0o600)
	l, err := d.LoadLibrary()
	if err == nil {
		t.Fatal("read a broken library")
	}
	q, offset, err := d.LoadQueue(l)
	if err != nil || q.Len() != 2 || q.Pos() != 1 || offset != 42*time.Second || l.Place(two).Title != "two" {
		t.Fatalf("%d songs at %d, %v, %v, %+v", q.Len(), q.Pos(), offset, err, l.Place(two))
	}
}

// The list to go back to is kept with the queue, its songs too. Where that part
// is of no use only the way back is gone.
func TestWayBackIsKept(t *testing.T) {
	l := library.New()
	l.Put(library.Place{Key: one, Address: "https://soundcloud.com/a/one", Title: "one"}, library.Place{Key: two, Address: "https://soundcloud.com/a/two", Title: "two"})
	q := library.NewQueue()
	q.Replace([]library.Key{one}, 0, library.Origin{ID: "l", Name: "Evening"}, 0)
	q.PlayNow(two, 5*time.Second)
	raw, err := EncodeQueue(l, q.Save(), 0)
	if err != nil {
		t.Fatal(err)
	}
	for change, stays := range map[[2]string]bool{{"", ""}: true, {`"offset":5`, `"offset":-5`}: false, {`"away":{"id":"l","name":"Evening","songs":["` + string(one), `"away":{"id":"l","name":"Evening","songs":["soundcloud:77`}: false} {
		d := Dirs{State: t.TempDir()}
		text := strings.Replace(string(raw), change[0], change[1], 1)
		if change[0] != "" && text == string(raw) {
			t.Fatalf("no %s in %s", change[0], raw)
		}
		os.WriteFile(d.QueueFile(), []byte(text), 0o600)
		fresh := library.New()
		q, _, err := d.LoadQueue(fresh)
		if err != nil || q.Len() != 2 || q.Pos() != 1 || (q.Away() != nil) != stays || stays && fresh.Place(one).Title != "one" {
			t.Errorf("%v: %+v, %v", change, q.Save(), err)
		}
	}
}

// What the library knows of a song counts, not the queue's older copy.
func TestQueueDoesNotOverruleTheLibrary(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	save(t, d)
	l := library.New()
	l.Put(library.Place{Key: one, Address: "https://soundcloud.com/a/one", Title: "renamed"})
	if _, _, err := d.LoadQueue(l); err != nil || l.Place(one).Title != "renamed" || l.Place(two).Title != "two" {
		t.Fatalf("%v: %+v, %+v", err, l.Place(one), l.Place(two))
	}
}
