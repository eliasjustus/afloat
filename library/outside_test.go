package library

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"afloat/internal/testpath"
)

// other is a place at a source that Afloat doesn't bring along.
func other(id, title, artist string, seconds float64) Place {
	p := at(Key("standin:"+id), title, artist, seconds)
	p.Address = "https://standin.example/" + id
	return p
}

// What is saved of the three stays byte for byte: testdata/saved.json was
// written before there was any other source.
func TestSavedAsBefore(t *testing.T) {
	was, err := os.ReadFile("testdata/saved.json")
	was = bytes.ReplaceAll(was, []byte("file:///music"), []byte(KeyOf(File, testpath.Of("/music"))))
	if err != nil {
		t.Fatal(err)
	}
	l, err := Decode(was)
	if err != nil {
		t.Fatal(err)
	}
	if is, err := l.Encode(nil); err != nil || !bytes.Equal(is, bytes.TrimSpace(was)) {
		t.Fatalf("%v\n%s\nwant\n%s", err, is, was)
	}
}

// The songs of a source are kept whether or not it is here: the library
// doesn't know which are.
func TestSongsOfAnySourceAreKept(t *testing.T) {
	l := New()
	one, two := other("a-1_B.c", "Blue", "A Scene", 200), other("only", "Red", "A Scene", 100)
	l.Put(one, two, at(sc1, "Blue", "A Scene", 200))
	if !l.Same(one.Key, sc1) {
		t.Fatal("the same recording isn't one song")
	}
	l.Mirror("standin", 7, []Part{{Name: "likes", Likes: []Like{{two.Key, day}}}}, []Place{two})
	l.Leave(SoundCloud, func(Part) bool { return true })
	first, err := l.Encode([]Key{one.Key})
	if err != nil {
		t.Fatal(err)
	}
	raw := first
	for range 3 {
		read, err := Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		if raw, err = read.Encode([]Key{one.Key}); err != nil || !bytes.Equal(raw, first) {
			t.Fatalf("%v\n%s\nwant\n%s", err, raw, first)
		}
		if !read.Same(one.Key, sc1) || len(read.Likes()) != 1 || read.Place(two.Key).Title != "Red" {
			t.Fatal("something is gone")
		}
	}
}

func TestOutsideKeysAreChecked(t *testing.T) {
	l := New()
	for _, k := range []Key{"list:a", "person:a", "downloads:a", "afloat:a", "s:a", "Standin:a", "stand in:a", ":a", "standin:", "standin:a b", "standin:a\n",
		"standin:\xff", Key("standin:" + strings.Repeat("a", 301))} {
		p := other("a", "x", "y", 1)
		p.Key = k
		if l.Put(p); l.Has(k) {
			t.Errorf("took %q", k)
		}
	}
	for _, address := range []string{"", "http://standin.example/a", "file:///etc/passwd"} {
		p := other("a", "x", "y", 1)
		p.Address = address
		if l.Put(p); l.Has(p.Key) {
			t.Errorf("took the address %q", address)
		}
	}
}

// What any source doesn't call public stays here, wherever else it stands,
// and also once that place itself is gone.
func TestPrivateAtAnySource(t *testing.T) {
	for _, from := range []Place{other("a", "Unreleased", "A Scene", 165), at(yt2, "Unreleased", "A Scene", 165), at(sc1, "Unreleased", "A Scene", 165)} {
		elsewhere := at(sc2, "Unreleased", "A Scene", 165)
		if from.Key.Source() == SoundCloud {
			elsewhere = at(yt1, "Unreleased", "A Scene", 165)
		}
		from.Public = false // nothing was said of it
		l := New()
		l.Put(elsewhere, from)
		if !l.Same(from.Key, elsewhere.Key) {
			t.Fatal("not one song")
		}
		for _, k := range []Key{from.Key, elsewhere.Key} {
			if p, ok := l.Name(k); ok {
				t.Errorf("%s: would tell %q from %s", from.Key, p.Title, k)
			}
		}
		raw, err := l.Encode(nil) // nothing holds it
		if err != nil {
			t.Fatal(err)
		}
		if l, err = Decode(raw); err != nil || l.Has(from.Key) {
			t.Fatal(err, "still there")
		}
		from.Public = true
		l.Put(from)
		if _, ok := l.Name(from.Key); ok {
			t.Errorf("%s: a search made it public", from.Key)
		}
	}
}

// One that may be public yet is asked about at its own source, at any.
func TestUnsureAtAnySource(t *testing.T) {
	p := other("a", "Blue", "A Scene", 200)
	l := New()
	l.MirrorSoFar("standin", 7, []Part{{Name: "likes", Likes: []Like{{p.Key, day}}}}, []Place{p})
	if _, ok := l.Name(p.Key); ok {
		t.Fatal("told before the reading was whole")
	}
	if at, ok := l.Unsure(p.Key); !ok || at.Key != p.Key {
		t.Fatal("nobody would be asked")
	}
	l.Answered(p.Key, []Place{p})
	if _, ok := l.Name(p.Key); !ok {
		t.Fatal("not told although it is public")
	}
}

func TestAFileDoesNotHideASong(t *testing.T) {
	l := New()
	l.Put(at(file, "Blue", "A Scene", 200), at(yt1, "Blue", "A Scene", 200))
	if p, ok := l.Name(file); !ok || p.Key != yt1 {
		t.Fatal(p, ok)
	}
	if !slices.Contains(l.Places(file), yt1) {
		t.Fatal("not one song")
	}
}
