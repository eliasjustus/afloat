package library

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"afloat/internal/testpath"
)

var day = time.Date(2030, 5, 1, 12, 0, 0, 0, time.UTC)

// at makes a place: a public one, unless it is a file.
func at(k Key, title, artist string, seconds float64) Place {
	p := Place{Key: k, Title: title, Artist: artist, Length: time.Duration(seconds * float64(time.Second)), Public: true}
	switch k.Source() {
	case SoundCloud:
		p.Address = "https://soundcloud.com/someone/" + k.ID()
	case YouTube:
		p.Address = "https://www.youtube.com/watch?v=" + k.ID()
	case File:
		p.Address, p.Public = string(k), false
	}
	return p
}

const (
	sc1 Key = "soundcloud:1"
	sc2 Key = "soundcloud:2"
	yt1 Key = "youtube:one"
	yt2 Key = "youtube:two"
)

var file = KeyOf(File, testpath.Of("/music/blue.flac"))

func TestSameRecording(t *testing.T) {
	for _, c := range []struct {
		title, artist   string
		seconds         float64
		title2, artist2 string
		seconds2        float64
		want            bool
	}{
		{"Blue Hour (feat. Ann O'Dell)", "bluelady", 242.4, "Blue Hour (feat. Ann O’Dell)", "Blue Lady", 242, true},
		{"Снег", "Someone", 149.1, "Снег", "Someone & Other", 150, true},
		{"Blue (Slowed & Reverbed)", "A Scene", 164.6, "Blue (slowed + reverb)", "A Scene, Other & More", 165, true},
		{"A Scene - Blue (Official Video)", "Some Label", 164.6, "Blue", "A Scene", 165, true},
		{"Bjorn", "Zoë", 100, "Björn", "Zoe", 100, true},
		{"Blue - Remastered 2009", "A Scene", 165, "Blue", "A Scene", 165, true},
		{"Blue - 2009 Remaster", "A Scene", 165, "Blue (Remastered 2021)", "A Scene", 165, true},
		{"Blue [2009 Digital Remaster]", "A Scene", 165, "A Scene - Blue (Official Video)", "Some Label", 165, true},
		{"1999 - Remaster", "A Scene", 165, "1999", "A Scene", 165, true},
		{"1999 (Remastered)", "A Scene", 165, "1984 (Remastered)", "A Scene", 165, false},
		{"Blue (2009 Remaster)", "A Scene", 165, "Blue 2009", "A Scene", 165, false},     // the year is its name
		{"Blue - Live / Remastered 2009", "A Scene", 165, "Blue", "A Scene", 165, false}, // another version
		{"Blue (Remastered Remix)", "A Scene", 165, "Blue", "A Scene", 165, false},       // another version
		{"Nocturne No. 2", "Anna Maria Quill, B Player", 165, "A.M. Quill: Nocturne No. 2", "B Player & Anna Maria Quill", 165, true},
		{"Nocturne No. 2", "Bea Quill II", 165, "B. Quill II: Nocturne No. 2", "Bea Quill II", 165, true},
		{"Nocturne No. 2", "Anna Maria Quill", 165, "C. Quill: Nocturne No. 2", "Anna Maria Quill", 165, false}, // another Quill
		{"Nocturne", "Bea Quill", 165, "Nocturne B", "Bea Quill", 165, false},                                   // a letter of its own
		{"Blue", "A Scene", 165, "Blue", "A Scene", 169, false},                                                 // another cut
		{"Blue", "A Scene", 165, "Blue (Live)", "A Scene", 165, false},                                          // another version
		{"Blue", "A Scene", 165, "Blue (sped up)", "A Scene", 165, false},                                       // another version
		{"Blue (Hardtekk)", "A Scene", 165, "Blue", "A Scene", 165, false},                                      // the plain one
		{"Blue", "A Scene", 165, "Blue", "Another", 165, false},                                                 // another's song
		{"Blue", "A Scene", 165, "Blue Skies", "A Scene", 165, false},                                           // another song
		{"Blue", "A Scene", 165, "Blue", "", 165, false},                                                        // nobody's
		{"Official Video", "A Scene", 165, "Music Video", "A Scene", 165, false},                                // says nothing
		{"Blue", "A Scene", 0, "Blue", "A Scene", 0, false},                                                     // no lengths to tell by
	} {
		a, b := at(sc1, c.title, c.artist, c.seconds), at(yt1, c.title2, c.artist2, c.seconds2)
		if SameRecording(a, b) != c.want || SameRecording(b, a) != c.want {
			t.Errorf("%q by %q against %q by %q: want %v both ways", c.title, c.artist, c.title2, c.artist2, c.want)
		}
		for _, two := range [][]Place{{a, b}, {b, a}} {
			l := New()
			if l.Put(two...); l.Same(sc1, yt1) != c.want {
				t.Errorf("%q by %q, then %q by %q: one row is %v", two[0].Title, two[0].Artist, two[1].Title, two[1].Artist, !c.want)
			}
		}
	}
}

// One song in three places is one row everywhere, whatever order they come in.
func TestSongFromEverySourceIsOne(t *testing.T) {
	three := []Place{at(sc1, "Blue", "A Scene", 165), at(yt1, "A Scene - Blue (Official Video)", "Some Label", 166), at(file, "Blue", "A Scene", 165.4)}
	for turn := range three {
		l := New()
		order := append(slices.Clone(three[turn:]), three[:turn]...)
		if got := l.Put(order...); len(got) != 3 {
			t.Fatalf("took %v", got)
		}
		if got := l.Places(yt1); len(got) != 3 || got[0] != yt1 {
			t.Fatalf("turn %d: places %v", turn, got)
		}
		l.Mirror(SoundCloud, 7, []Part{{Name: "likes", Likes: []Like{{sc1, day}}}}, three[:1])
		l.SetLiked(yt1, true, day.Add(time.Hour))
		l.Played(file, day)
		if got := l.Likes(); len(got) != 1 || got[0].Key != yt1 {
			t.Fatalf("likes %v", got)
		}
		if got := l.Find("blue scen"); !slices.Equal(got, []Key{yt1}) {
			t.Fatalf("found %v", got)
		}
	}
}

// By itself a song gets one place per source, and the nearest one.
func TestTwoUploadsStayTwo(t *testing.T) {
	l := New()
	l.Put(at(sc1, "Blue", "A Scene", 163), at(sc2, "Blue", "A Scene", 165), at(yt1, "Blue", "A Scene", 165))
	if l.Same(sc1, sc2) || l.Same(sc1, yt1) || !l.Same(sc2, yt1) {
		t.Fatalf("%v and %v", l.Places(sc1), l.Places(sc2))
	}
	if !l.Join(sc1, yt1) || len(l.Places(sc2)) != 3 {
		t.Fatalf("by hand: %v", l.Places(sc1))
	}
	if l.Join(sc1, yt2) {
		t.Fatal("joined a place that isn't known")
	}
}

func TestSplitStaysSplitAndChangesNoLike(t *testing.T) {
	l := New()
	here, there := at(sc1, "Blue", "A Scene", 165), at(yt1, "Blue", "A Scene", 165)
	l.Put(here, there, at(file, "Blue", "A Scene", 165))
	l.Mirror(SoundCloud, 7, []Part{{Name: "likes", Likes: []Like{{sc1, day}}}}, []Place{here})
	l.KeepList(List{ID: "youtube:list", Songs: []Key{yt1}})
	l.Split(yt1)
	check := func(l *Library, when string) {
		t.Helper()
		if l.Same(sc1, yt1) || !l.Same(sc1, file) || len(l.Places(yt1)) != 1 {
			t.Fatalf("%s: %v and %v", when, l.Places(sc1), l.Places(yt1))
		}
		if liked, at := l.Liked(yt1); liked || at != nil {
			t.Fatalf("%s: the split off place took a like along", when)
		}
		if li, _ := l.List("youtube:list"); !slices.Equal(li.Songs, []Key{yt1}) {
			t.Fatalf("%s: list %v", when, li.Songs)
		}
	}
	check(l, "after the split")
	longer := here
	longer.Title = "Blue (Official Audio)" // read again, with another title
	l.Mirror(SoundCloud, 7, []Part{{Name: "likes", Likes: []Like{{sc1, day}}}}, []Place{longer})
	check(l, "after a sync")
	check(again(t, l, nil), "after a restart")
	if !l.Join(sc1, yt1) || !l.Same(file, yt1) {
		t.Fatal("not joined again by hand")
	}
	if l = again(t, l, nil); !l.Same(sc1, yt1) {
		t.Fatal("the join was forgotten")
	}
}

func TestPlayAtTakesTheChosenPlaceFirst(t *testing.T) {
	l := New()
	l.Put(at(sc1, "Blue", "A Scene", 165), at(yt1, "Blue", "A Scene", 165))
	if l.PlayAt(sc1) != sc1 || l.PlayAt(yt1) != yt1 {
		t.Fatal("went elsewhere without need")
	}
	l.SetLocked(sc1, day)
	if l.PlayAt(sc1) != yt1 {
		t.Fatal("stayed with a place that is locked")
	}
	l.Put(at(sc1, "Blue", "A Scene", 165)) // a search says nothing of that
	if l = again(t, l, []Key{sc1}); l.PlayAt(sc1) != yt1 {
		t.Fatal("forgot that the place is locked, or the other one")
	}
	l.SetLocked(sc1, time.Time{})
	if l.PlayAt(sc1) != sc1 {
		t.Fatal("still avoids the place")
	}
	l.SetLocked(sc1, day)
	l.SetLocked(yt1, day)
	if l.PlayAt(sc1) != sc1 {
		t.Fatal("where no place plays, the chosen one is tried")
	}
}

// What isn't public stays here: names for lookups come from public places only.
func TestOnlyPublicNamesLeave(t *testing.T) {
	l := New()
	secret := at(sc1, "Unreleased", "A Scene", 165)
	secret.Public, secret.Address = false, secret.Address+"/s-abc"
	lie := at(file, "Unreleased", "A Scene", 165)
	lie.Public = true
	l.Put(secret, lie)
	if p, ok := l.Name(sc1); ok || p.Title != "" {
		t.Fatalf("would tell %q", p.Title)
	}
	l.Put(at(sc1, "Unreleased", "A Scene", 165)) // a search that calls it public
	if _, ok := l.Name(sc1); ok || l.Place(sc1).Address != secret.Address {
		t.Fatalf("a search made it public: %+v", l.Place(sc1))
	}
	// One reading of the account names it twice, once as public.
	open := at(sc1, "Unreleased", "A Scene", 165)
	for _, both := range [][]Place{{secret, open}, {open, secret}} {
		l.Mirror(SoundCloud, 7, []Part{{Name: "likes", Likes: []Like{{sc1, day}}}}, both)
		if _, ok := l.Name(sc1); ok || l.Place(sc1).Address != secret.Address {
			t.Fatalf("called public although one spot says it isn't: %+v", l.Place(sc1))
		}
	}
	l.ReadingBegins()
	l.Mirror(SoundCloud, 7, nil, []Place{open}) // released
	if p, ok := l.Name(file); !ok || p.Key != sc1 {
		t.Fatalf("the public place of the song isn't used: %+v %v", p, ok)
	}
	l.Mirror(SoundCloud, 7, nil, []Place{secret}) // and taken back
	if _, ok := l.Name(file); ok {
		t.Fatal("still told after it became private")
	}
	short := at(yt1, "Blue", "A Scene", 30)
	short.Preview = true
	l.Put(short)
	if _, ok := l.Name(yt1); ok {
		t.Fatal("told the length of an excerpt")
	}
	short.Length = 200 * time.Second // of the whole song
	l.Put(short)
	if p, ok := l.Name(yt1); !ok || p.Length != short.Length {
		t.Fatal("a song of which only an excerpt plays isn't looked for elsewhere")
	}
}

func TestMirrorLeavesOwnThingsAlone(t *testing.T) {
	l := New()
	l.Put(at(yt1, "Mine", "Me", 100))
	l.SetLiked(yt1, true, day)
	l.KeepList(List{ID: "youtube:list", Title: "kept", Songs: []Key{yt1, "youtube:gone"}})
	songs := []Place{at(sc1, "First", "A", 100), at(sc2, "Second", "B", 200)}
	l.Mirror(SoundCloud, 7, []Part{
		{Name: "likes", Likes: []Like{{sc2, day.Add(time.Hour)}, {sc1, day.Add(-time.Hour)}}},
		{Name: "playlists", Lists: []List{{ID: "soundcloud:9", Songs: []Key{sc1, sc2, sc1}}}},
	}, songs)
	keys := func() (out []Key) {
		for _, k := range l.Likes() {
			out = append(out, k.Key)
		}
		return out
	}
	if got := keys(); !slices.Equal(got, []Key{sc2, yt1, sc1}) {
		t.Fatalf("likes by date: %v", got)
	}
	if li, _ := l.List("soundcloud:9"); len(li.Songs) != 3 {
		t.Fatalf("a list may name a song twice: %v", li.Songs)
	}
	if li, _ := l.List("youtube:list"); !slices.Equal(li.Songs, []Key{yt1}) {
		t.Fatalf("kept list %v", li.Songs)
	}
	l.Mirror(SoundCloud, 7, []Part{{Name: "likes", Likes: []Like{{sc1, day}}}}, songs) // one unliked; lists not read
	if got := keys(); len(got) != 2 || len(l.Lists()) != 2 {
		t.Fatalf("likes %v, %d lists", got, len(l.Lists()))
	}
	if here, there := l.Liked(sc1); here || !slices.Equal(there, []Source{SoundCloud}) {
		t.Fatalf("liked here %v, at %v", here, there)
	}
	l.SetLiked(sc1, false, day)
	if _, there := l.Liked(sc1); len(there) != 1 {
		t.Fatal("took back a like that is the account's")
	}
	l.Mirror(SoundCloud, 8, []Part{{Name: "likes", Likes: []Like{{sc2, day}}}}, songs) // another account
	if got := keys(); !slices.Equal(got, []Key{yt1, sc2}) && !slices.Equal(got, []Key{sc2, yt1}) || len(l.Lists()) != 1 {
		t.Fatalf("another account's: likes %v, lists %v", got, l.Lists())
	}
	l.Leave(SoundCloud, func(Part) bool { return true })
	if got := keys(); !slices.Equal(got, []Key{yt1}) {
		t.Fatalf("after leaving: %v", got)
	}
}

func TestOutsideDataIsChecked(t *testing.T) {
	good := at(sc1, strings.Repeat("a ", 1e5), "\xff\xfe", 100)
	good.Cover, good.Length = "file:///etc/passwd", -5
	bad := []Place{{}, at("elsewhere:1", "x", "y", 1), at("soundcloud:", "x", "y", 1), at("youtube:a/b", "x", "y", 1), at("file:relative", "x", "y", 1)}
	for _, address := range []string{"http://soundcloud.com/a/b", "https://", "javascript:1", "https://me:secret@soundcloud.com/a", "/etc/passwd"} {
		p := at(sc2, "x", "y", 1)
		p.Address = address
		bad = append(bad, p)
	}
	l := New()
	if got := l.Put(append(bad, good)...); !slices.Equal(got, []Key{sc1}) {
		t.Fatalf("took %v", got)
	}
	if p := l.Place(sc1); len(p.Title) > 310 || p.Cover != "" || p.Length != 0 || strings.Contains(p.Artist, "\xff") {
		t.Fatalf("kept as it came: %d letters, %+v", len(p.Title), p.Cover)
	}
	l.Mirror(SoundCloud, 7, []Part{{Name: "likes", Likes: []Like{{sc2, day}, {yt1, day}}}}, append(bad, at(yt1, "x", "y", 1)))
	if len(l.Likes()) != 0 || l.Has(yt1) {
		t.Fatal("an account's answer brought in what isn't its source's, or nothing at all")
	}
}

func TestPick(t *testing.T) {
	l := New()
	blocked := at("soundcloud:4", "blocked", "Zed", 100)
	blocked.Blocked = true
	saved := at("soundcloud:6", "Blue", "A Scene", 165)
	saved.Preview = true
	keys := l.Put(at(sc1, "seed", "Zed", 100), at(yt1, "seed", "Zed", 100), at(sc2, "queued", "Zed", 100), at("soundcloud:3", "a", "Zed", 100),
		at("soundcloud:3", "a", "Zed", 100), blocked, saved, at("soundcloud:5", "b", "Zed", 100))
	l.Put(at(yt2, "Blue", "A Scene", 165)) // plays the whole of number 6
	got := l.Pick(keys, sc1, func(k Key) bool { return k == sc2 })
	if !slices.Equal(got, []Key{"soundcloud:3", "soundcloud:6", "soundcloud:5"}) {
		t.Fatalf("picked %v", got)
	}
	var many []Place
	for i := range 70 {
		many = append(many, at(KeyOf(SoundCloud, fmt.Sprint(100+i)), fmt.Sprint("x", i), "Zed", 0))
	}
	if n := len(l.Pick(l.Put(many...), sc1, nil)); n != Nearby {
		t.Fatalf("picked %d", n)
	}
}

func TestHistoryNewestFirstAndLimited(t *testing.T) {
	l := New()
	l.Put(at(sc1, "a", "b", 1), at(sc2, "c", "d", 1))
	l.Played("soundcloud:unknown", day)
	if len(l.History()) != 0 {
		t.Fatal("unknown song recorded")
	}
	for i := range HistoryLimit + 5 {
		l.Played(sc1, day.Add(time.Duration(i)*time.Minute))
	}
	l.Played(sc2, day)
	if h := l.History(); len(h) != HistoryLimit || h[0].Key != sc2 || h[1].Key != sc1 {
		t.Fatalf("%d plays, first %v", len(h), h[0])
	}
}

func TestListenedThresholds(t *testing.T) {
	for _, c := range []struct {
		listened, length time.Duration
		want             bool
	}{
		{59 * time.Second, 2 * time.Minute, false}, {time.Minute, 2 * time.Minute, true},
		{4*time.Minute - 1, time.Hour, false}, {4 * time.Minute, time.Hour, true},
		{4*time.Minute - 1, 0, false}, {4 * time.Minute, 0, true},
	} {
		if Listened(c.listened, c.length) != c.want {
			t.Errorf("%v of %v: want %v", c.listened, c.length, c.want)
		}
	}
}

func again(t *testing.T, l *Library, queued []Key) *Library {
	t.Helper()
	raw, err := l.Encode(queued)
	if err != nil {
		t.Fatal(err)
	}
	n, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if raw2, _ := n.Encode(queued); string(raw2) != string(raw) {
		t.Fatalf("changed by saving:\n%s\n%s", raw, raw2)
	}
	return n
}

// What nothing points at isn't saved; the other places of a kept song are.
func TestOnlyWhatIsUsedIsSaved(t *testing.T) {
	l := New()
	l.Put(at(sc1, "Blue", "A Scene", 165), at(yt1, "Blue", "A Scene", 165), at(sc2, "Station song", "x", 100), at(yt2, "Queued", "y", 100))
	l.Played(sc1, day)
	n := again(t, l, []Key{yt2})
	if !n.Has(sc1) || !n.Same(sc1, yt1) || n.Has(sc2) || !n.Has(yt2) {
		t.Fatalf("kept %v", n.places)
	}
}

func TestDamagedLibraryIsRefused(t *testing.T) {
	place := `{"key":"soundcloud:1","address":"https://soundcloud.com/a/b","title":"x"}`
	other := `{"key":"youtube:2","address":"https://www.youtube.com/watch?v=2","title":"x"}`
	if _, err := Decode([]byte(`{"version":1,"places":[` + place + `,` + other + `],"songs":[["soundcloud:1","youtube:2"]],"own":{"likes":[{"key":"soundcloud:1","at":"2030-01-01T00:00:00Z"}]}}`)); err != nil {
		t.Fatal(err)
	}
	for name, raw := range map[string]string{
		"nothing": ``, "not JSON": `{`, "two": `{"version":1} {}`, "newer": `{"version":2}`, "no version": `{}`,
		"a bad place":     `{"version":1,"places":[{"key":"soundcloud:1","address":"ftp://x"}]}`,
		"a place twice":   `{"version":1,"places":[` + place + `,` + place + `]}`,
		"a like of none":  `{"version":1,"places":[` + place + `],"own":{"likes":[{"key":"youtube:2"}]}}`,
		"a play of none":  `{"version":1,"history":[{"key":"youtube:2"}]}`,
		"a song of one":   `{"version":1,"places":[` + place + `],"songs":[["soundcloud:1"]]}`,
		"twice in a song": `{"version":1,"places":[` + place + `],"songs":[["soundcloud:1","soundcloud:1"]]}`,
		"a song of none":  `{"version":1,"places":[` + place + `],"songs":[["soundcloud:1","youtube:2"]]}`,
		"a split of none": `{"version":1,"places":[` + place + `],"apart":[["soundcloud:1","youtube:2"]]}`,
	} {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

func TestJoinWithItselfChangesNothing(t *testing.T) {
	l := New()
	l.Put(at(yt1, "Blue", "A Scene", 165), at(sc1, "Other", "B", 100))
	l.SetLiked(yt1, true, day)
	if !l.Join(yt1, yt1) || !l.Join(sc1, yt1) || !l.Join(yt1, sc1) {
		t.Fatal("refused")
	}
	l.Split(sc1)
	l.Join(yt1, yt1)
	again(t, l, nil)
}

// A file's name can be any bytes. Two that differ stay two, and each is found again.
func TestFileNamesOfAnyBytes(t *testing.T) {
	l := New()
	paths := []string{"/m/caf\xe8.mp3", "/m/caf\xe9.mp3", "/m/100% ?#é .mp3", "/m/a//b/../c:d.mp3"}
	if runtime.GOOS == "windows" { // there they are text, without some signs
		paths = []string{`C:\m\café.mp3`, `C:\m\cafe.mp3`, `C:\m\100% #é .mp3`, `\\nas\m\é.mp3`}
	}
	for _, path := range paths {
		k := KeyOf(File, path)
		if k.ID() != path || k.Source() != File {
			t.Fatalf("%q became %q", path, k.ID())
		}
		if got := l.Put(Place{Key: k, Address: string(k), Title: "x"}); len(got) != 1 {
			t.Fatalf("%q isn't taken", path)
		}
		l.SetLiked(k, true, day)
	}
	l = again(t, l, nil)
	for i, k := range l.Likes() {
		if want := paths[len(paths)-1-i]; k.Key.ID() != want {
			t.Fatalf("%q, want %q", k.Key.ID(), want)
		}
	}
}

// The split off place is kept too where nothing else points at it: found once
// more, it stays split.
func TestSplitOutlivesARestart(t *testing.T) {
	l := New()
	l.Put(at(sc1, "Blue", "A Scene", 165), at(yt1, "Blue", "A Scene", 165))
	l.SetLiked(sc1, true, day)
	l.Split(yt1)
	l = again(t, l, nil)
	l.Put(at(yt1, "Blue (Official Video)", "A Scene", 165))
	if l.Same(sc1, yt1) {
		t.Fatal("one song again")
	}
}

func TestSecretAddressIsKept(t *testing.T) {
	bare := at(sc1, "Unreleased", "A Scene", 165)
	bare.Public = false
	secret := bare
	secret.Address += "/s-abc"
	l := New()
	l.Put(secret, bare)
	if got := l.Place(sc1).Address; got != secret.Address {
		t.Fatalf("a search took it: %s", got)
	}
	l.Mirror(SoundCloud, 7, nil, []Place{bare})
	l.Mirror(SoundCloud, 7, nil, []Place{secret, bare})
	if got := l.Place(sc1).Address; got != secret.Address {
		t.Fatalf("a reading of the account took it: %s", got)
	}
	l = New()
	l.Mirror(SoundCloud, 7, nil, []Place{secret, bare})
	if got := l.Place(sc1).Address; got != secret.Address {
		t.Fatalf("lost within one reading: %s", got)
	}
	other := bare
	other.Address += "/s-new"
	if l.Put(other); l.Place(sc1).Address != other.Address {
		t.Fatal("a new secret isn't taken")
	}
}

// Where SoundCloud calls a song private, its name stays here also when the
// same names are public somewhere else.
func TestPrivateSongIsNotNamedByAnotherPlace(t *testing.T) {
	secret := at(sc1, "Unreleased", "A Scene", 165)
	secret.Public = false
	l := New()
	l.Put(secret, at(yt1, "Unreleased", "A Scene", 165))
	if !l.Same(sc1, yt1) {
		t.Fatal("not one song")
	}
	for _, k := range []Key{sc1, yt1} {
		if p, ok := l.Name(k); ok {
			t.Fatalf("would tell %q from %s", p.Title, p.Key)
		}
	}
	l.Split(yt1)
	if _, ok := l.Name(yt1); !ok {
		t.Fatal("a public song of its own isn't named")
	}
}

func TestNothingFromOutsideStopsSaving(t *testing.T) {
	l := New()
	odd := []time.Time{time.Date(-5, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(12000, 1, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2030, 1, 1, 0, 0, 0, 0, time.FixedZone("", 100*3600+7))}
	var likes []Like
	var places []Place
	for i, when := range odd {
		k := KeyOf(SoundCloud, fmt.Sprint(i+1))
		likes, places = append(likes, Like{k, when}), append(places, at(k, "x", "y", 1))
	}
	bad := List{ID: "soundcloud:\xff", Title: "\xff", Kind: "\xff", Address: "javascript:alert(1)", Songs: []Key{sc1}, Fetched: odd[1]}
	l.Mirror(SoundCloud, 7, []Part{{Name: "likes", Likes: likes, Fetched: odd[0], Lists: []List{bad}}}, places)
	l.KeepList(bad)
	for _, li := range l.Lists() {
		if li.Address != "" {
			t.Errorf("kept the address %q", li.Address)
		}
	}
	again(t, l, nil)
	for _, k := range []Key{"soundcloud:abc", "soundcloud:-1", "soundcloud:1 2", "youtube:ä", "youtube:a.b"} {
		if len(l.Put(Place{Key: k, Address: "https://soundcloud.com/a/b"})) != 0 {
			t.Errorf("took %s", k)
		}
	}
}

// Whatever is done in whatever order, what is saved can be read again and
// nothing the listener keeps here is lost.
func TestAnyOrderCanBeSaved(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	var all []Place
	for i := range 12 {
		title, artist := fmt.Sprint("Song ", i%4), "Someone"
		all = append(all, at(KeyOf(SoundCloud, fmt.Sprint(i)), title, artist, float64(100+i%3)),
			at(KeyOf(YouTube, fmt.Sprint("v", i)), title, artist, float64(100+i%3)), at(KeyOf(File, testpath.Of(fmt.Sprintf("/m/\xff%d", i))), title, artist, 100))
	}
	one := func() Place {
		p := all[r.IntN(len(all))]
		p.Public = p.Public && r.IntN(4) > 0
		return p
	}
	for range 300 {
		l, liked := New(), map[Key]bool{}
		for range 40 {
			p, q := one(), one()
			switch r.IntN(9) {
			case 0, 1:
				l.Put(p, q)
			case 2:
				l.Join(p.Key, q.Key)
			case 3:
				l.Split(p.Key)
			case 4:
				l.Put(p)
				if here, _ := l.Liked(p.Key); !here {
					l.SetLiked(p.Key, true, day)
					liked[p.Key] = true
				}
			case 5:
				l.KeepList(List{ID: "here", Songs: []Key{p.Key, q.Key}})
			case 6:
				l.Mirror(SoundCloud, int64(r.IntN(2)), []Part{{Name: "likes", Likes: []Like{{p.Key, day}, {q.Key, day}}}}, []Place{p, q})
			case 7:
				l.Played(p.Key, day)
			case 8:
				l = again(t, l, []Key{p.Key})
			}
			for k := range liked {
				if here, _ := l.Liked(k); !here {
					t.Fatalf("lost the like of %s", k)
				}
			}
		}
	}
}

// A file that is to be read keeps what is known of it until then.
func TestUnreadFiles(t *testing.T) {
	l := New()
	k := KeyOf(File, testpath.Of("/m/1 a.mp3"))
	name := Place{Key: k, Address: string(k), Title: "1 a", Unread: true}
	l.Put(name)
	if len(l.Unread()) != 0 {
		t.Error("nothing needs it")
	}
	l.SetLiked(k, true, time.Now())
	raw, err := l.Encode(nil)
	if err != nil {
		t.Fatal(err)
	}
	if l, err = Decode(raw); err != nil || !slices.Equal(l.Unread(), []Key{k}) {
		t.Fatalf("%v, %v", l, err)
	}
	song := Place{Key: k, Address: string(k), Title: "A", Artist: "B", Length: time.Minute}
	l.Put(song)
	if got := l.Place(k); got != song || len(l.Unread()) != 0 {
		t.Errorf("%+v", got)
	}
	l.Put(name)
	song.Unread = true
	if got := l.Place(k); got != song || len(l.Unread()) != 1 {
		t.Errorf("%+v", got)
	}
	// One that says it is as it was needs no reading, unless it was never read.
	name.Stamp, song.Stamp, song.Unread = "1", "1", false
	for _, step := range []struct {
		put    Place
		unread bool
	}{{name, true}, {song, false}, {name, false}, {Place{Key: k, Address: string(k), Unread: true, Stamp: "2"}, true}, {name, true}, {song, false}} {
		l.Put(step.put)
		if got := l.Place(k); got.Unread != step.unread || got.Title != "A" || got.Stamp != "1" && !got.Unread {
			t.Errorf("after %+v: %+v", step.put, got)
		}
	}
}

// What a reading says so far makes nothing public, takes that from nothing,
// and doesn't stand against what a search says. What it calls private does.
func TestMirrorSoFar(t *testing.T) {
	public := func(k Key, yes bool) Place { p := at(k, "One", "A", 100); p.Public = yes; return p }
	is := func(l *Library, k Key, want bool, when string) {
		t.Helper()
		if _, ok := l.Name(k); ok != want {
			t.Errorf("%s: named %v", when, ok)
		}
	}
	l := New()
	l.Put(public(sc1, true))
	l.MirrorSoFar(SoundCloud, 7, nil, []Place{public(sc1, true), public(sc2, true)})
	is(l, sc1, true, "public before")
	is(l, sc2, false, "new")
	raw, err := l.Encode([]Key{sc1, sc2})
	if err != nil {
		t.Fatal(err)
	}
	if l, err = Decode(raw); err != nil {
		t.Fatal(err)
	}
	is(l, sc2, false, "new, after a start")
	l.Put(public(sc2, true))
	is(l, sc2, true, "found by a search")
	if !l.Hide([]Key{sc2}) || l.Hide([]Key{sc2}) {
		t.Error("hidden twice, or not at all")
	}
	l.Put(public(sc2, true))
	is(l, sc2, false, "private, and found by a search")
	l.MirrorSoFar(SoundCloud, 7, nil, []Place{public(sc2, true)})
	l.Put(public(sc2, true))
	is(l, sc2, false, "private, and called public in a part of a reading")
	l.Mirror(SoundCloud, 7, nil, []Place{public(sc2, true)})
	is(l, sc2, false, "called private after the whole reading began")
	l.ReadingBegins()
	l.Mirror(SoundCloud, 7, nil, []Place{public(sc2, true)})
	is(l, sc2, true, "public in a whole reading")
	l.MirrorSoFar(SoundCloud, 7, nil, []Place{public(sc2, false)})
	is(l, sc2, false, "private in a part of a reading")
}

// SoundCloud called a song private in a reading, before anything else was known
// of it. A search that calls it public doesn't change that, also after a start;
// a whole reading does.
func TestPrivateBeforeItIsKnown(t *testing.T) {
	p := at(sc1, "One", "A", 100)
	l := New()
	if !l.Hide([]Key{sc1}) || l.Hide([]Key{sc1}) {
		t.Error("news twice, or not at all")
	}
	again := func() {
		t.Helper()
		raw, err := l.Encode([]Key{sc1})
		if err != nil {
			t.Fatal(err)
		}
		if l, err = Decode(raw); err != nil {
			t.Fatal(err)
		}
	}
	never := func(when string) {
		t.Helper()
		if _, ok := l.Name(sc1); ok || l.Place(sc1).Unsure {
			t.Errorf("%s: %+v", when, l.Place(sc1))
		}
	}
	again()
	for when, take := range map[string]func(){
		"found by a search":      func() { l.Put(p) },
		"in a reading so far":    func() { l.MirrorSoFar(SoundCloud, 7, nil, []Place{p}) },
		"saved beside the queue": func() { l.Adopt([]Place{p}, nil) },
	} {
		raw, _ := l.Encode(nil)
		before, _ := Decode(raw)
		take()
		never(when)
		again()
		l.Put(p)
		never(when + ", and after a start")
		l = before
	}
	l.Mirror(SoundCloud, 7, nil, []Place{p})
	again()
	if _, ok := l.Name(sc1); !ok {
		t.Error("released, and still not named")
	}
}

// What a page says while an older reading runs holds when that ends.
func TestPrivatePageDuringAReading(t *testing.T) {
	p := at(sc1, "One", "A", 100)
	hidden := p
	hidden.Public = false
	l := New()
	l.ReadingBegins()
	l.MirrorSoFar(SoundCloud, 7, nil, []Place{p})
	l.Put(hidden)
	l.Mirror(SoundCloud, 7, nil, []Place{p})
	if _, ok := l.Name(sc1); ok {
		t.Error("named by the older reading")
	}
	l.ReadingBegins()
	l.Mirror(SoundCloud, 7, nil, []Place{p})
	if _, ok := l.Name(sc1); !ok {
		t.Error("a newer reading calls it public")
	}
}

// Signed out, what isn't public is gone from an account's likes and lists, and
// what the listener keeps here stays.
func TestSignedOut(t *testing.T) {
	fill := func() *Library {
		l := New()
		open, closed := at("soundcloud:1", "Open", "Someone", 100), at("soundcloud:2", "Closed", "Someone", 200)
		closed.Public = false
		k := []Key{open.Key, closed.Key}
		l.Mirror(SoundCloud, 7, []Part{{Name: "likes", SignedIn: true, Fetched: time.Now(), Likes: []Like{{Key: k[0]}, {Key: k[1]}}},
			{Name: "playlists", SignedIn: true, Fetched: time.Now(), Lists: []List{{ID: "a", Songs: k}, {ID: "b", Private: true, Songs: k}}},
			{Name: "together", SignedIn: true, Fetched: time.Now(), Lists: []List{{ID: "c", Songs: k}}}}, []Place{open, closed})
		l.KeepList(List{ID: "mine", Songs: k})
		l.SetLiked(k[1], true, time.Now())
		return l
	}
	l := fill()
	before := l.Parts()
	l.SignedOut(SoundCloud, true)
	parts := l.Parts()
	if len(parts) != 2 || len(parts[0].Likes) != 1 || len(parts[1].Lists) != 1 || len(parts[1].Lists[0].Songs) != 1 || parts[0].SignedIn || !parts[1].Fetched.IsZero() {
		t.Errorf("%+v", parts)
	}
	if len(before) != 3 || len(before[0].Likes) != 2 || len(before[1].Lists[0].Songs) != 2 {
		t.Errorf("a copy given away changed: %+v", before)
	}
	if li, _ := l.List("mine"); len(li.Songs) != 2 || len(l.Likes()) != 2 {
		t.Errorf("the listener's own: %+v, %+v", li, l.Likes())
	}
	l = fill()
	if l.SignedOut(SoundCloud, false); len(l.Parts()) != 0 {
		t.Errorf("%+v", l.Parts())
	}
}

func TestRecordedStays(t *testing.T) {
	l := New()
	k := KeyOf(SoundCloud, "1")
	p := Place{Key: k, Address: "https://soundcloud.com/a/b", Title: "Low Tide", Artist: "Someone", Recorded: "The Harbour", Length: time.Minute, Public: true}
	l.Put(p)
	p.Recorded = "" // an answer that doesn't say
	l.Put(p)
	if got := l.Place(k).Recorded; got != "The Harbour" {
		t.Errorf("%q", got)
	}
	p.Title = "Another"
	l.Put(p)
	if got := l.Place(k).Recorded; got != "" {
		t.Errorf("of another title: %q", got)
	}
}

// A file joined to a liked song is replaced by another song (or its wrong tags
// are put right): it isn't that song any more.
func TestReplacedFileLeavesItsOldSong(t *testing.T) {
	l := New()
	l.Put(at(sc1, "Blue", "A Scene", 165))
	l.Mirror(SoundCloud, 7, []Part{{Name: "likes", Likes: []Like{{sc1, day}}}}, []Place{at(sc1, "Blue", "A Scene", 165)})
	f := at(file, "Blue", "A Scene", 165)
	f.Stamp = "1"
	l.Put(f)
	if !l.Same(sc1, file) {
		t.Fatal("setup: not joined")
	}
	g := at(file, "Harbour", "Other Band", 240)
	g.Stamp = "2"
	l.Put(g)
	l = again(t, l, nil)
	if _, liked := l.Liked(file); l.Same(sc1, file) || liked != nil {
		t.Errorf("%q still counts as %q, liked at %v", l.Place(file).Title, l.Place(sc1).Title, liked)
	}
}

// A large folder meets as many likes: a song isn't compared at length with every
// other of its length, or the player stands still for seconds.
func TestManySongsOfOneLength(t *testing.T) {
	l := New()
	const many = 1000
	for i := range many {
		l.Put(at(KeyOf(SoundCloud, strconv.Itoa(1000+i)), "Night number "+strconv.Itoa(i), "Ana Quill", 165))
	}
	i := 0
	if made := testing.AllocsPerRun(20, func() {
		l.Put(at(KeyOf(File, testpath.Of("/music/"+strconv.Itoa(i))), "Night number "+strconv.Itoa(5000+i), "Ana Quill", 165))
		i++
	}); made > many {
		t.Errorf("a new song took %v pieces of memory among %d others", made, many)
	}
}

// Signs above, below or beside a letter are letters of their own in many writings.
func TestOtherWritings(t *testing.T) {
	for _, two := range [][2]string{{"ハート", "バード"}, {"तेरा", "तेरी"}, {"กิน", "กัน"}, {"मेरा दिल", "मेरी दौलत"}} {
		n := New().Names()
		a, _ := n.Put(NameOnly(two[0], "Ana", 0, true))
		b, _ := n.Put(NameOnly(two[1], "Ana", 0, true))
		if a == b {
			t.Errorf("%s and %s are one song in the list", two[0], two[1])
		}
	}
	a, b := at(sc1, "ハート", "Ana", 200), at(file, "バード", "Ana", 201)
	if SameRecording(a, b) {
		t.Error("ハート at SoundCloud and バード in a file are one recording")
	}
}

// A file at another path is the same song: joined, split, liked, listed and
// heard as before, also after it was saved.
func TestMove(t *testing.T) {
	l := New()
	other, to := KeyOf(File, testpath.Of("/music/other.mp3")), KeyOf(File, testpath.Of("/new/a #1.mp3"))
	l.Put(at(sc1, "Blue", "A Scene", 165), at(sc2, "Blue (Live)", "A Scene", 190), at(file, "Blue", "A Scene", 165), at(other, "Red", "A Scene", 100))
	l.Join(file, sc2)
	l.Split(sc2)
	l.Join(file, sc1)
	l.SetLiked(file, true, day)
	l.KeepList(List{ID: "mine", Songs: []Key{other, file, sc1, file}})
	l.Played(file, day)
	if !l.Same(file, sc1) || l.Same(file, sc2) {
		t.Fatal("not joined as it should be")
	}
	if l.Move(file, other) || l.Move(sc1, to) || l.Move(to, file) {
		t.Error("moved what can't be")
	}
	before, _ := l.List("mine")
	if !l.Move(file, to) {
		t.Fatal("not moved")
	}
	if before.Songs[1] != file {
		t.Error("somebody else's list was changed")
	}
	for _, l := range []*Library{l, again(t, l, nil)} {
		mine, _ := l.List("mine")
		here, _ := l.Liked(to)
		if l.Has(file) || !l.Same(to, sc1) || l.Same(to, sc2) || !here || !slices.Equal(mine.Songs, []Key{other, to, sc1, to}) || !slices.Equal(l.Recent(9), []Key{to}) || len(l.Likes()) != 1 {
			t.Errorf("%+v %v %v, liked %v, %v", l.Place(to), l.Places(to), mine.Songs, here, l.Recent(9))
		}
		if l.Meet(to, sc2) {
			t.Error("what the listener split is joined again")
		}
	}
	if got := l.Find("red"); !slices.Equal(got, []Key{other}) {
		t.Errorf("found %q", got)
	}
	if got := l.Find("blue"); !slices.Equal(got, []Key{to}) {
		t.Errorf("found %q", got)
	}
}

// While one writes, a syllable that isn't whole yet finds the word, as it is
// with letters: 사라 becomes 사랑.
func TestFindsKoreanWhileItIsWritten(t *testing.T) {
	l := New()
	l.Put(at(sc1, "사랑 노래", "Someone", 165))
	l.SetLiked(sc1, true, day)
	for _, words := range []string{"사", "사라", "사랑", "사랑 놀", "사랑 노래"} {
		if got := l.Find(words); words != "사랑 놀" && len(got) != 1 || words == "사랑 놀" && len(got) != 0 {
			t.Errorf("%q finds %q", words, got)
		}
	}
	if l.Find("가") != nil {
		t.Error("another syllable finds it, too")
	}
}

// All hearts at once are the hearts one by one, whatever was done before.
func TestHeartsAsOneByOne(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 3))
	var keys []Key
	for _, s := range []Source{SoundCloud, YouTube, File, Server} {
		for i := range 6 {
			keys = append(keys, KeyOf(s, fmt.Sprint("/", i)))
		}
	}
	any := func() Key { return keys[r.IntN(len(keys))] }
	l, several := New(), 0
	for step := range 5000 {
		k := any()
		switch r.IntN(9) {
		case 0, 1:
			l.Put(at(k, "Song "+string(rune('A'+r.IntN(4))), "A Scene", float64(160+r.IntN(3))))
		case 2:
			l.SetLiked(k, r.IntN(2) > 0, day)
		case 3:
			l.Join(k, any())
		case 4:
			l.Split(k)
		case 5:
			l.Move(k, any())
		case 6:
			l.Mirror(k.Source(), int64(r.IntN(2)), []Part{{Name: "likes", SignedIn: r.IntN(2) > 0, Likes: []Like{{any(), day}, {any(), day}}}}, nil)
		case 7:
			l.SignedOut(k.Source(), r.IntN(2) > 0)
		case 8:
			raw, err := l.Encode(keys)
			if err != nil {
				t.Fatal(err)
			}
			if l, err = Decode(raw); err != nil {
				t.Fatal(err)
			}
		}
		all := l.Hearts()
		for _, k := range keys {
			here, there := l.Liked(k)
			if all[k] != (here || len(there) > 0) {
				t.Fatalf("step %d: %s: %v, one by one %v %v", step, k, all[k], here, there)
			}
			if all[k] && len(l.Places(k)) > 1 {
				several++
			}
		}
	}
	if several < 1000 {
		t.Fatalf("only %d hearts of songs with several places were looked at", several)
	}
}
