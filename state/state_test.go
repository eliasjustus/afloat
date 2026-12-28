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
		"oversized offset":          `{"version":1,"offset_ms":9223372036855,"queue":{"songs":null,"pos":-1,"repeat":"off"}}`,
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

// How far a song has played is kept beside the queue, and counts for that very
// queue only.
func TestThePlaceBesideTheQueue(t *testing.T) {
	d := Dirs{State: filepath.Join(t.TempDir(), "state")}
	save(t, d) // at 42 s
	queue, err := os.ReadFile(d.QueueFile())
	if err != nil {
		t.Fatal(err)
	}
	l, _ := d.LoadLibrary()
	is := func(what string, want time.Duration) {
		t.Helper()
		q, offset, err := d.LoadQueue(l)
		if err != nil || q.Len() != 2 || q.Pos() != 1 || offset != want {
			t.Errorf("%s: %d at %d, %v, %v", what, q.Len(), q.Pos(), offset, err)
		}
	}
	put := func(raw []byte, err error) {
		t.Helper()
		if err == nil {
			err = WriteAtomic(d.PlaceFile(), raw)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	is("without one", 42*time.Second)
	put(EncodePlace(Mark(queue), 95*time.Second))
	is("its own", 95*time.Second)
	put(EncodePlace(Mark(queue), -time.Second))
	is("before the start", 0)
	put(EncodePlace(Mark([]byte("another")), 95*time.Second))
	is("another queue's", 42*time.Second)
	for _, junk := range []string{"", "junk", "[]", "null", `{"offset_ms":7000}`, `{"queue":"` + Mark(queue) + `","offset_ms":-5}`, `{"queue":"` + Mark(queue) + `","offset_ms":9223372036855}`, `{"queue":"` + Mark(queue) + `","offset_ms":"7"}`} {
		put([]byte(junk), nil)
		is(junk, 42*time.Second)
	}
	os.Remove(d.PlaceFile())
	os.Mkdir(d.PlaceFile(), 0o700)
	is("a folder", 42*time.Second)
	if all, _ := filepath.Glob(filepath.Join(d.State, "*.broken-*")); len(all) != 0 {
		t.Error("set aside:", all)
	}
}

func TestBrokenSaveLeavesLibraryAlone(t *testing.T) {
	for _, suffix := range []string{"]", "  }", ""} {
		d := Dirs{State: t.TempDir()}
		save(t, d)
		for _, file := range []string{d.QueueFile(), d.LibraryFile()} {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			bad := string(raw) + suffix
			if suffix == "" {
				if file == d.LibraryFile() {
					continue
				}
				bad = strings.Replace(bad, `"songs":["soundcloud:1"`, `"songs":["soundcloud:77"`, 1)
				if bad == string(raw) {
					t.Fatal("no song to replace")
				}
			}
			if err = WriteAtomic(file, []byte(bad)); err != nil {
				t.Fatal(err)
			}
			var broken *Broken
			l := library.New()
			if file == d.QueueFile() {
				_, _, err = d.LoadQueue(l)
			} else {
				l, err = d.LoadLibrary()
			}
			if !errors.As(err, &broken) || l.Has(two) {
				t.Errorf("%s suffix %q: adopted %v, err %v", file, suffix, l.Has(two), err)
				continue
			}
			if copy, err := os.ReadFile(broken.Moved); err != nil || string(copy) != bad {
				t.Errorf("bad save not preserved: %v", err)
			}
		}
	}
}

func TestQueueCannotRestorePublicNameAfterBrokenLibrary(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	saved(t, d)
	if err := WriteAtomic(d.LibraryFile(), []byte(`{"version":1,"private":["soundcloud:2"]}]`)); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		l, aside := d.LoadLibrary()
		if (aside != nil) != (i == 0) {
			t.Fatalf("restart %d: %v", i, aside)
		}
		q, _, err := d.LoadQueue(l)
		if err != nil || q.Len() != 1 {
			t.Fatalf("queue: %v", err)
		}
		Doubt(l, aside)
		if _, ok := l.Name("soundcloud:2"); ok {
			t.Errorf("restart %d: stale queue authorizes a name", i)
		}
		// Interrupted startup: the next start has only that queue.
	}
}

func TestQueueDoesNotReauthorizePrivateTitle(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	saved(t, d)
	l, err := d.LoadLibrary()
	if err != nil {
		t.Fatal(err)
	}
	raw := read(d.QueueFile())
	bad := strings.Replace(raw, `"public":true`, `"public":false`, 1)
	if raw == bad {
		t.Fatal("no public place")
	}
	rejected := strings.Replace(bad, `"songs":["soundcloud:2"]`, `"songs":["soundcloud:2","soundcloud:77"]`, 1)
	if err := WriteAtomic(d.QueueFile(), []byte(rejected)); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.LoadQueue(l); err == nil || !l.Place(two).Public {
		t.Fatal("rejected queue changed the library")
	}
	if err := WriteAtomic(d.QueueFile(), []byte(bad)); err != nil {
		t.Fatal(err)
	}
	q, offset, err := d.LoadQueue(l)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := l.Name(two); ok {
		t.Error("name made public despite private queue")
	}
	l.Put(public...)
	if _, ok := l.Name(two); ok {
		t.Error("search made a private title public")
	}
	if err := d.Settle("", l, q, offset); err != nil {
		t.Fatal(err)
	}
	// The next queue no longer contains this song. Interrupt before Close.
	if err := os.Remove(d.QueueFile()); err != nil {
		t.Fatal(err)
	}
	restarted, err := d.LoadLibrary()
	if err != nil {
		t.Fatal(err)
	}
	restarted.Put(public...)
	if _, ok := restarted.Name(two); ok {
		t.Error("lost the restriction on restart")
	}
	restarted.ReadingBegins()
	restarted.Mirror(library.SoundCloud, 1, nil, public)
	if _, ok := restarted.Name(two); !ok {
		t.Error("a full reading cannot clear the restriction")
	}
}

func TestPrivatePlaceWithoutASeparateNotice(t *testing.T) {
	for _, where := range []string{"library", "queue with damaged address", "account"} {
		t.Run(where, func(t *testing.T) {
			d := Dirs{State: t.TempDir()}
			saved(t, d)
			switch where {
			case "library":
				raw := strings.ReplaceAll(read(d.LibraryFile()), `"public":true`, `"public":false`)
				if err := WriteAtomic(d.LibraryFile(), []byte(raw)); err != nil {
					t.Fatal(err)
				}
			case "queue with damaged address":
				raw := strings.NewReplacer(`"public":true`, `"public":false`, public[1].Address, "").Replace(read(d.QueueFile()))
				if err := WriteAtomic(d.QueueFile(), []byte(raw)); err != nil {
					t.Fatal(err)
				}
			}
			l, q, err, _ := begin(t, d, "", true)
			if err != nil || q.Len() != 1 {
				t.Fatalf("restore: %v, %d songs", err, q.Len())
			}
			if where == "account" {
				p := public[1]
				p.Public = false
				l.Mirror(library.SoundCloud, 1, nil, []library.Place{p})
			}
			if _, ok := l.Name(two); ok {
				t.Error("nameable before removal")
			}
			raw, err := l.Encode(nil)
			if err != nil {
				t.Fatal(err)
			}
			l, err = library.Decode(raw)
			if err != nil || l.Has(two) {
				t.Fatalf("expected the unreferenced place to be dropped: %v", err)
			}
			l.Put(public...)
			if _, ok := l.Name(two); ok {
				t.Error("private notice lost with last reference")
			}
		})
	}
}

func TestPrivatePlaceFollowedByUncertainResult(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	saved(t, d)
	raw := strings.ReplaceAll(read(d.LibraryFile()), `"public":true`, `"public":false`)
	l, err := library.Decode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	p := public[0]
	p.Public, p.Unsure = false, true
	l.Put(p)
	kept, err := l.Encode(nil)
	if err != nil {
		t.Fatal(err)
	}
	l, err = library.Decode(kept)
	if err != nil {
		t.Fatal(err)
	}
	l.Put(public...)
	if _, ok := l.Name(one); ok {
		t.Error("uncertain result erased a private notice")
	}
}
