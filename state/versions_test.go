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

// public are songs of SoundCloud, called public here.
var public = []library.Place{{Key: "soundcloud:1", Address: "https://soundcloud.com/ana/one", Title: "One", Public: true},
	{Key: "soundcloud:2", Address: "https://soundcloud.com/ana/two", Title: "Two", Public: true}}

func saved(t *testing.T, d Dirs) {
	t.Helper()
	l, q := library.New(), library.NewQueue()
	keys := l.Put(public...)
	l.SetLiked(keys[0], true, time.Now())
	q.Append(keys[1])
	raw, err := l.Encode(keys)
	if err != nil {
		t.Fatal(err)
	}
	WriteAtomic(d.LibraryFile(), raw)
	if raw, err = EncodeQueue(l, q.Save(), 0); err != nil {
		t.Fatal(err)
	}
	WriteAtomic(d.QueueFile(), raw)
}

func read(file string) string { raw, _ := os.ReadFile(file); return string(raw) }

func enter(t *testing.T, d Dirs, v string) {
	t.Helper()
	if err := d.Enter(v); err != nil {
		t.Errorf("%s: %v", v, err)
	}
	if err := d.Settle(v, nil, nil, 0); err != nil { // nothing newer was read
		t.Errorf("%s: %v", v, err)
	}
}

// Going back finds what there was, and what became private since stays so.
func TestGoingBack(t *testing.T) {
	for name, c := range map[string]struct {
		newer   string
		private []bool // of the two songs, afterwards
	}{
		"one is private since": {`{"version":2,"private":["soundcloud:2"],"places":{"another":"form"}}`, []bool{false, true}},
		"it can't be known":    {`{"version":2,"hidden":["2"]}`, []bool{true, true}},
		"in another form":      {`{"version":2,"private":{"soundcloud:2":true}}`, []bool{true, true}},
	} {
		d := Dirs{State: t.TempDir()}
		enter(t, d, "1.0")
		saved(t, d)
		for file, text := range map[string]string{d.AccountFile(): "sign-in", d.ServerFile(): "server"} {
			os.WriteFile(file, []byte(text), 0o600)
		}
		was := read(d.LibraryFile())
		enter(t, d, "1.1")
		enter(t, d, "1.1") // its second start
		os.WriteFile(d.LibraryFile(), []byte(c.newer), 0o600)
		os.WriteFile(d.QueueFile(), []byte(`{"version":2,"queue":7}`), 0o600)
		filepath.WalkDir(filepath.Join(d.State, "before-1.0"), func(path string, e os.DirEntry, err error) error {
			if name := e.Name(); name == "account.json" || name == "server.json" {
				t.Errorf("%s was copied", name)
			}
			if info, _ := e.Info(); info.Mode().Perm()&0o077 != 0 && !testpath.Has(info, 0) {
				t.Errorf("%s can be read by others", path)
			}
			return nil
		})

		d.Enter("1.0")
		if read(filepath.Join(d.State, "before-1.0", "library.json")) != was {
			t.Fatalf("%s: the copy is another now", name)
		}
		l, err := d.LoadLibrary()
		var b *Broken
		if !errors.As(err, &b) || b.Err != ErrNewer || time.Since(b.Back) > time.Minute || read(b.Moved) != c.newer {
			t.Fatalf("%s: %v", name, err)
		}
		q, _, qerr := d.LoadQueue(l)
		if !errors.As(qerr, &b) || b.Back.IsZero() || q.Len() != 1 {
			t.Fatalf("%s: queue of %d, %v", name, q.Len(), qerr)
		}
		Doubt(l, err)
		for i, p := range public {
			if got := l.Place(p.Key); got.Title != p.Title || got.Public == c.private[i] {
				t.Errorf("%s: %+v", name, got)
			}
		}
	}
}

// begin is a start of version v: what it finds, what it says of the library,
// and how many files that were set aside there are. settles says whether anything
// can be written once it was read.
func begin(t *testing.T, d Dirs, v string, settles bool) (l *library.Library, q *library.Queue, said error, aside int) {
	t.Helper()
	if err := d.Enter(v); err != nil {
		t.Errorf("%s: %v", v, err)
	}
	l, said = d.LoadLibrary()
	q, offset, qsaid := d.LoadQueue(l)
	Doubt(l, said)
	if settles {
		if err := d.Settle(v, l, q, offset, said, qsaid); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	all, _ := filepath.Glob(filepath.Join(d.State, "*.broken-*"))
	return l, q, said, len(all)
}

// Wherever a start is cut off after going back, the next one finds the songs
// and what is private, and says it again until it is saved.
func TestGoingBackCutOff(t *testing.T) {
	const newer, queue = `{"version":2,"private":["soundcloud:2"]}`, `{"version":2,"queue":7}`
	d := Dirs{State: t.TempDir()}
	enter(t, d, "1.0")
	saved(t, d)
	first := read(d.LibraryFile())
	enter(t, d, "1.1")
	os.WriteFile(d.LibraryFile(), []byte(newer), 0o600)
	os.WriteFile(d.QueueFile(), []byte(queue), 0o600)
	good := func(when string, l *library.Library, q *library.Queue) {
		t.Helper()
		if q.Len() != 1 || l.Place("soundcloud:1").Title != "One" || !l.Place("soundcloud:1").Public || l.Place("soundcloud:2").Title != "Two" || l.Place("soundcloud:2").Public {
			t.Errorf("%s: queue of %d, %+v", when, q.Len(), l.At(library.SoundCloud))
		}
	}
	for range 3 {
		l, q, said, aside := begin(t, d, "1.0", false)
		good("before anything was saved", l, q)
		if said == nil || aside != 2 || read(d.LibraryFile()) != newer || read(d.QueueFile()) != queue {
			t.Fatalf("%v, %d set aside, library %s", said, aside, read(d.LibraryFile()))
		}
	}
	// Back at the newer one after that: the copy isn't made anew of its own.
	enter(t, d, "1.1")
	if read(filepath.Join(d.State, "before-1.0", "library.json")) != first {
		t.Fatal("the copy is lost")
	}
	// Only the queue was saved.
	l, q, _, _ := begin(t, d, "1.0", false)
	raw, _ := EncodeQueue(l, q.Save(), 0)
	WriteAtomic(d.QueueFile(), raw)
	l, q, _, _ = begin(t, d, "1.0", false)
	good("after the queue", l, q)

	begin(t, d, "1.0", true)
	l, q, said, aside := begin(t, d, "1.0", false)
	good("after all", l, q)
	if said != nil || aside != 2 {
		t.Errorf("%v, %d set aside", said, aside)
	}
	is := read(d.LibraryFile())
	enter(t, d, "1.1")
	if read(filepath.Join(d.State, "before-1.0", "library.json")) != is {
		t.Error("no copy of what 1.0 had last")
	}
}

// Signed out, and back a version after that: what only the sign-in showed
// doesn't come again, and the listener's own does.
func TestSignedOutInTheCopies(t *testing.T) {
	for _, stays := range []bool{false, true} {
		out := func(l *library.Library) { l.SignedOut(library.SoundCloud, stays) }
		d := Dirs{State: t.TempDir()}
		enter(t, d, "1.0")
		l := library.New()
		private := library.Place{Key: "soundcloud:3", Address: "https://soundcloud.com/ana/three", Title: "Three"}
		at := time.Now()
		l.SetLiked(l.Put(public...)[0], true, at)
		l.Mirror(library.SoundCloud, 7, []library.Part{{Name: "likes", SignedIn: true, Likes: []library.Like{{Key: "soundcloud:2", At: at}, {Key: "soundcloud:3", At: at}}},
			{Name: "together", SignedIn: true, Lists: []library.List{{ID: "soundcloud:mix", Title: "Mix", Kind: "mix", Songs: []library.Key{"soundcloud:2"}}}}}, append([]library.Place{private}, public...))
		raw, _ := l.Encode(nil)
		WriteAtomic(d.LibraryFile(), raw)
		enter(t, d, "1.1")
		file := filepath.Join(d.State, "before-1.0", "library.json")
		if !strings.Contains(read(file), "Three") {
			t.Fatal("no copy")
		}
		was, _ := os.Stat(file)
		if err := d.InCopies(out); err != nil {
			t.Error(err)
		}
		if is, _ := os.Stat(file); !is.ModTime().Equal(was.ModTime()) || is.Mode() != was.Mode() {
			t.Error("it says that it is of today")
		}
		os.WriteFile(d.LibraryFile(), []byte(`{"version":2,"private":[]}`), 0o600)
		l, _, _, _ = begin(t, d, "1.0", true)
		want := map[bool]int{false: 1, true: 2}[stays]
		if n := len(l.Likes()); n != want || len(l.Lists()) != 0 || strings.Contains(read(file), "Three") {
			t.Errorf("stays %v: %d likes, want %d; %d lists; %s", stays, n, want, len(l.Lists()), read(file))
		}
		os.WriteFile(file, []byte("{"), 0o600)
		if err := d.InCopies(out); err != nil || read(file) != "" {
			t.Errorf("one that can't be read: %v, %q", err, read(file))
		}
	}
	if err := (Dirs{State: t.TempDir()}).InCopies(func(*library.Library) {}); err != nil {
		t.Error("without copies:", err)
	}
}

// The copy of the queue holds no list to go back to then: it could keep what
// must be gone. The queue itself stays.
func TestNoWayBackInTheCopies(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	enter(t, d, "1.0")
	l := library.New()
	k := l.Put(library.Place{Key: "soundcloud:3", Address: "https://soundcloud.com/ana/three", Title: "Three"}, library.Place{Key: "soundcloud:4", Address: "https://soundcloud.com/ana/four", Title: "Four"})
	q := library.NewQueue()
	q.Replace(k[:1], 0, library.Origin{ID: "likes", Name: "Likes"}, 0)
	q.PlayNow(k[1], time.Second)
	saved := q.Save()
	saved.Songs, saved.Pos, saved.Start = saved.Songs[1:], 0, 0
	old, _ := EncodeQueue(l, saved, 0)
	WriteAtomic(d.QueueFile(), old)
	raw, _ := l.Encode(saved.All())
	WriteAtomic(d.LibraryFile(), raw)
	enter(t, d, "1.1")
	dir := filepath.Join(d.State, "before-1.0")
	if err := d.InCopies(func(l *library.Library) { l.SignedOut(library.SoundCloud, false) }); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"queue.json", "library.json"} {
		if raw := read(filepath.Join(dir, name)); strings.Contains(raw, "Three") || !strings.Contains(raw, "Four") {
			t.Errorf("%s: %s", name, raw)
		}
	}
	// Without a library beside it too.
	WriteAtomic(filepath.Join(dir, "queue.json"), old)
	os.Remove(filepath.Join(dir, "library.json"))
	if err := d.InCopies(func(*library.Library) {}); err != nil || strings.Contains(read(filepath.Join(dir, "queue.json")), "Three") {
		t.Errorf("without a library: %v", err)
	}
	if q, _, err := (Dirs{State: dir}).LoadQueue(library.New()); err != nil || q.Len() != 1 || q.Away() != nil {
		t.Errorf("%+v, %v", q.Save(), err)
	}
}

// Nor the name of a list that plays and must be gone; another one's stays.
func TestNoHiddenNameInTheCopies(t *testing.T) {
	for _, private := range []bool{true, false} {
		d := Dirs{State: t.TempDir()}
		enter(t, d, "1.0")
		l := library.New()
		k := l.Put(library.Place{Key: "soundcloud:3", Address: "https://soundcloud.com/ana/three", Title: "Three", Public: true})
		l.Mirror(library.SoundCloud, 7, []library.Part{{Name: "playlists", SignedIn: true, Lists: []library.List{{ID: "9", Title: "Evening", Private: private, Songs: k}}}}, nil)
		q := library.NewQueue()
		q.Replace(k, 0, library.Origin{ID: l.Lists()[0].ID, Name: "Evening"}, 0)
		saved, _ := EncodeQueue(l, q.Save(), 0)
		WriteAtomic(d.QueueFile(), saved)
		raw, _ := l.Encode(k)
		WriteAtomic(d.LibraryFile(), raw)
		enter(t, d, "1.1")
		file := filepath.Join(d.State, "before-1.0", "queue.json")
		out := func(l *library.Library) { l.SignedOut(library.SoundCloud, true) }
		// The queue can't be written: the library waits, so that the next time knows the list still.
		beside := filepath.Join(d.State, "before-1.0", "library.json")
		if was, queue := read(beside), read(file); private {
			err := d.InCopies(func(l *library.Library) {
				os.Remove(file)
				os.MkdirAll(filepath.Join(file, "in the way"), 0o700)
				out(l)
			})
			if err == nil || read(beside) != was {
				t.Errorf("not said (%v), or the library went ahead", err)
			}
			os.RemoveAll(file)
			WriteAtomic(file, []byte(queue))
		}
		if err := d.InCopies(out); err != nil {
			t.Fatal(err)
		}
		if raw := read(file); strings.Contains(raw, "Evening") == private || !strings.Contains(raw, "Three") {
			t.Errorf("private %v: %s", private, raw)
		}
	}
}

func TestCopies(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	copies := func() string {
		var out []string
		all, _ := filepath.Glob(filepath.Join(d.State, "before-*"))
		for _, c := range all {
			out = append(out, filepath.Base(c)+"="+read(filepath.Join(c, "library.json")))
		}
		return strings.Join(out, " ")
	}
	write := func(text string) { os.WriteFile(d.LibraryFile(), []byte(text), 0o600) }
	for _, c := range []struct{ by, holds, want string }{
		{"", "a", ""},                // from source: nothing at all
		{"1.0", "a", ""},             // the first that says who it is
		{"1.0", "b", ""},             //
		{"1.1", "c", "before-1.0=b"}, // what 1.0 wrote last
		{"1.1", "d", "before-1.0=b"},
		{"1.0", "e", "before-1.0=b"}, // gone back: the copy stays
		{"1.3", "f", "before-1.0=e"}, // several at once
		{"1.10", "g", "before-1.3=f"},
	} {
		enter(t, d, c.by)
		if got := copies(); got != c.want {
			t.Errorf("%s enters: %q, want %q", c.by, got, c.want)
		}
		write(c.holds)
	}
}

// Without room for a copy it goes on, and no later start takes for the older
// version's what the newer one wrote.
func TestNoRoomForACopy(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	enter(t, d, "1.0")
	saved(t, d)
	os.WriteFile(filepath.Join(d.State, "before-1.0.part"), nil, 0o600)
	os.Remove(d.QueueFile())
	os.Mkdir(d.QueueFile(), 0o700) // can't be read as a file
	if err := d.Enter("1.1"); err == nil {
		t.Error("it says that there is a copy")
	}
	os.Remove(d.QueueFile())
	os.WriteFile(d.LibraryFile(), []byte("of 1.1"), 0o600)
	enter(t, d, "1.1")
	if left, _ := filepath.Glob(filepath.Join(d.State, "before-*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}

// With no copy a newer version's file is still set aside whole.
func TestNewerWithoutACopy(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	const text = `{"version":2,"private":[]}`
	os.WriteFile(d.LibraryFile(), []byte(text), 0o600)
	_, err := d.LoadLibrary()
	var b *Broken
	if !errors.As(err, &b) || b.Err != ErrNewer || !b.Back.IsZero() || read(b.Moved) != text {
		t.Errorf("%v", err)
	}
}
