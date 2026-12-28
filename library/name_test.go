package library

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"afloat/internal/testpath"
)

func tube(id, title, artist string, length time.Duration) Place {
	return Place{Key: KeyOf(YouTube, id), Address: "https://www.youtube.com/watch?v=" + id, Title: title, Artist: artist, Length: length, Public: true}
}

func cloud(id, title, artist string, length time.Duration, public bool) Place {
	return Place{Key: KeyOf(SoundCloud, id), Address: "https://soundcloud.com/x/" + id, Title: title, Artist: artist, Length: length, Public: public}
}

func TestFitting(t *testing.T) {
	const m = 225 * time.Second
	name := func(title, artist string, length time.Duration) Place { return NameOnly(title, artist, length, true) }
	for _, c := range []struct {
		name  string
		p     Place
		found []Place
		want  string // the ids that fit, in order
	}{
		{"the usual", name("Blue Door", "Ana Lind", m), []Place{tube("a", "Blue Door", "Ana Lind", m)}, "a"},
		{"its uploader", name("Blue Door", "Ana Lind", 0), []Place{tube("a", "Blue Door", "Ana Lind - Topic", m), tube("b", "Ana Lind - Blue Door (Official Video)", "AnaLindVEVO", m+time.Second)}, "a b"},
		{"additions", name("Blue Door (feat. Ben Ode) - Radio Edit", "Ana Lind, Ben Ode", m), []Place{tube("a", "Blue Door", "Ana Lind", m)}, "a"},
		{"additions there", name("Blue Door", "Ana Lind", m), []Place{tube("a", "Blue Door [2019 Remaster]", "Ana Lind", m), tube("b", "Blue Door (ft. Ben Ode)", "Ana Lind", m)}, "a b"},
		{"from a film", name(`Blue Door - From "The Long Way"`, "Ana Lind", 0), []Place{tube("a", "Blue Door", "Ana Lind", m)}, "a"},
		{"mono", name("Blue Door - Mono", "Ana Lind", 0), []Place{tube("a", "Blue Door", "Ana Lind", m)}, "a"},
		{"the artist first", name("Blue Door", "Ana Lind", m), []Place{tube("a", "Ana Lind - Blue Door", "Good Songs", m), tube("b", "Blue Door", "Ana Lind", m+2*time.Second)}, "b a"},
		{"somebody else's, without a length", name("Blue Door", "Ana Lind", 0), []Place{tube("a", "Ana Lind - Blue Door", "Piano Dreams", m), tube("b", "Blue Door (feat. Ana Lind)", "Cid Roe", m)}, ""},
		{"by another", name("Blue Door", "Ana Lind", m), []Place{tube("a", "Blue Door", "Cid Roe", m)}, ""},
		{"other versions", name("Blue Door", "Ana Lind", 0), []Place{tube("a", "Blue Door (Live)", "Ana Lind", m), tube("b", "Blue Door sped up", "Ana Lind", m), tube("c", "Blue Door (Karaoke)", "Ana Lind", m), tube("d", "Blue Door Remix", "Ana Lind", m)}, ""},
		{"that version", name("Blue Door - Live", "Ana Lind", 0), []Place{tube("a", "Blue Door", "Ana Lind", m), tube("b", "Blue Door (Live)", "Ana Lind", m)}, "b"},
		{"what most agree on", name("Blue Door", "Ana Lind", 0), []Place{tube("a", "Blue Door", "Ana Lind", 400*time.Second), tube("b", "Blue Door", "Ana Lind", m), tube("c", "Blue Door", "Ana Lind", m+time.Second)}, "b c a"},
		{"too short, too long", name("Blue Door", "Ana Lind", 0), []Place{tube("a", "Blue Door", "Ana Lind", 20*time.Second), tube("b", "Blue Door", "Ana Lind", time.Hour)}, ""},
		{"a little off", name("Blue Door", "Ana Lind", m), []Place{tube("a", "Blue Door", "Ana Lind", m+6*time.Second), tube("b", "Ana Lind - Blue Door", "Good Songs", m+6*time.Second), tube("c", "Blue Door", "Ana Lind", m+time.Minute)}, "a"},
		{"another song", name("Blue Door", "Ana Lind", 0), []Place{tube("a", "Blue Window", "Ana Lind", m), tube("b", "Blue Door Part 2", "Ana Lind", m)}, ""},
		{"other scripts", name("夜に駆ける", "誰か", 0), []Place{tube("a", "夜に駆ける", "誰か", m)}, "a"},
		{"no artist", name("Blue Door", "", m), []Place{tube("a", "Blue Door", "Ana Lind", m)}, ""},
		{"twice", name("Blue Door", "Ana Lind", m), []Place{tube("a", "Blue Door", "Ana Lind", m), tube("a", "Blue Door", "Ana Lind", m)}, "a"},
		{"can't be played", name("Blue Door", "Ana Lind", m), []Place{{Key: "youtube:a", Title: "Blue Door", Artist: "Ana Lind", Length: m, Blocked: true}}, ""},
	} {
		var got []string
		for _, f := range Fitting(c.p, c.found) {
			got = append(got, f.Key.ID())
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestNameIsKept(t *testing.T) {
	const m = 225 * time.Second
	l := New()
	n := l.Names()
	a, _ := n.Put(NameOnly("Blue Door", "Ana Lind", m, true))
	b, _ := n.Put(NameOnly("Blue Door", "Ana Lind", 0, true))               // from Spotify's own file
	c, _ := n.Put(NameOnly("Blue Door", "Ana Lind", 260*time.Second, true)) // another recording
	d, _ := n.Put(NameOnly("Mine", "Me", 0, false))
	if a != b || a == c || d == "" {
		t.Fatal(a, b, c, d)
	}
	if _, ok := n.Put(NameOnly("", "Ana", 0, true)); ok {
		t.Error("without a title")
	}
	l.KeepList(List{ID: "x", Title: "X", Songs: []Key{a, c, d, a}})
	if _, ok := l.Name(d); ok {
		t.Error("a name that may not be told is")
	}
	found := l.Put(tube("a", "Blue Door", "Ana Lind", m+time.Second))
	if k, ok := l.MeetFound(a, found); !ok || k != "youtube:a" || !l.FoundFor(k) || l.PlayAt(a) != k {
		t.Error(k, ok, l.Places(a))
	}
	l.SoughtAt(c, time.Unix(1000, 0))
	raw, err := l.Encode(nil)
	if err != nil {
		t.Fatal(err)
	}
	l, err = Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !l.FoundFor("youtube:a") || !l.Same(a, "youtube:a") || !l.Place(c).Sought.Equal(time.Unix(1000, 0)) || l.Place(a).Title != "Blue Door" {
		t.Error("something is lost", string(raw))
	}
	again, err := l.Encode(nil)
	if err != nil || string(again) != string(raw) {
		t.Errorf("%v\n%s\n%s", err, raw, again)
	}
	// It is gone, or another song: it isn't found again, the next is.
	if !l.Lose("youtube:a") || l.Same(a, "youtube:a") {
		t.Error("it stays")
	}
	if k, ok := l.MeetFound(a, l.Put(tube("a", "Blue Door", "Ana Lind", m), tube("b", "Blue Door", "Ana Lind", m+2*time.Second))); !ok || k != "youtube:b" {
		t.Error(k, ok)
	}
	// What the listener has of their own isn't taken away.
	l.SetLiked("youtube:a", true, time.Now())
	l.Join(c, "youtube:a")
	if l.Lose("youtube:a") {
		t.Error("a liked one is taken from its song")
	}
	l.DropList("x")
	l.SetLiked("youtube:a", false, time.Now())
	if raw, _ = l.Encode(nil); strings.Contains(string(raw), "name:") {
		t.Errorf("names stay without their list: %s", raw)
	}
}

func TestNameMeetsWhatIsThere(t *testing.T) {
	const m = 225 * time.Second
	song := KeyOf(File, testpath.Of("/m/a.mp3"))
	mine := Place{Key: song, Address: string(song), Title: "Blue Door", Artist: "Ana Lind", Length: m}
	for _, length := range []time.Duration{0, m, m + 2*time.Second} {
		l := New()
		l.Put(cloud("1", "Blue Door", "Ana Lind", m, true), cloud("2", "Ana Lind - Blue Door (demo)", "Ana Lind", m, false))
		if k, _ := l.Names().Put(NameOnly("Blue Door", "Ana Lind", length, true)); l.PlayAt(k) != "soundcloud:1" {
			t.Errorf("%v: %v", length, l.Places(k))
		}
		l = New()
		l.Put(cloud("1", "Blue Door", "Ana Lind", m, true), cloud("2", "Blue Door", "Ana Lind", m+2*time.Second, false), mine)
		k, _ := l.Names().Put(NameOnly("Blue Door", "Ana Lind", length, true))
		if _, told := l.Name(k); told || !l.Same(k, "soundcloud:2") {
			t.Errorf("%v: the name of a private one is told: %v", length, l.Places(k))
		}
		l = New()
		l.Put(mine)
		if k, _ := l.Names().Put(NameOnly("Blue Door", "Ana Lind", length, false)); l.PlayAt(k) != song {
			t.Errorf("%v: not its file: %v", length, l.Places(k))
		}
	}
}

// Single and album: two lengths, one video.
func TestNamesShareAPlace(t *testing.T) {
	const m = 225 * time.Second
	l := New()
	n := l.Names()
	a, _ := n.Put(NameOnly("Blue Door", "Ana Lind", m, true))
	b, _ := n.Put(NameOnly("Blue Door - Single Version", "Ana Lind", m+5*time.Second, true))
	keys := l.Put(tube("a", "Blue Door", "Ana Lind", m))
	l.MeetFound(a, keys)
	if k, ok := l.MeetFound(b, keys); !ok || k != "youtube:a" || !l.Same(a, b) {
		t.Error(k, ok, l.Places(b))
	}
	if len(l.Likes()) != 0 || !l.Lose("youtube:a") || l.Same(a, "youtube:a") || l.Same(b, "youtube:a") {
		t.Error(l.Places(a), l.Places(b))
	}
}

func TestBare(t *testing.T) {
	for title, want := range map[string]string{
		"Blue (feat. A) - Radio Edit": "Blue", "Feat. of Strength": "Feat. of Strength", "(feat. A)": "(feat. A)", "Mono": "Mono", "Stereo Lamp": "Stereo Lamp",
		"Radio - Live": "Radio - Live", "Blue - 2011 Remaster": "Blue", "Blue - 1999 Stereo Mix": "Blue", "With or Without Rain": "With or Without Rain", "Letters from the Sea": "Letters from the Sea",
		"Blue - Bonus Track": "Blue", "Blue (Album Version)": "Blue", "Blue (from the musical Red)": "Blue", "Blue (Remix)": "Blue (Remix)", "Blue - Extended Mix": "Blue - Extended Mix",
	} {
		if got := bare(title); got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
}

// A file with thousands of songs is taken in by pieces, each of them soon.
func TestManyNames(t *testing.T) {
	l := New()
	for i := range 1500 {
		l.Put(cloud(fmt.Sprint(i+1), fmt.Sprintf("Song %d of the house", i), "Artist "+fmt.Sprint(i%90), time.Duration(150+i%200)*time.Second, true))
	}
	n := l.Names()
	begin, worst := time.Now(), time.Duration(0)
	var keys []Key
	for i := range 10000 {
		one := time.Now()
		k, ok := n.Put(NameOnly(fmt.Sprintf("Tune %d of the sea", i), "Artist "+fmt.Sprint(i%90), time.Duration(150+i%200)*time.Second*time.Duration(i%2), true))
		if !ok {
			t.Fatal(i)
		}
		keys, worst = append(keys, k), max(worst, time.Since(one))
	}
	slices.Sort(keys)
	if len(slices.Compact(keys)) != 10000 {
		t.Error("some became one")
	}
	t.Logf("%v in all, %v at most for one", time.Since(begin), worst)
}

// Names without a length came first, the listener's files later, also after a
// restart: each is its file at once.
func TestFilesComeAfterNames(t *testing.T) {
	const m = 225 * time.Second
	l := New()
	n := l.Names()
	a, _ := n.Put(NameOnly("Blue Door (feat. Bo)", "Ana Lind", 0, true))
	b, _ := n.Put(NameOnly("Mine", "Me", 0, false))
	c, _ := n.Put(NameOnly("Red Door", "Ana Lind", 0, true))
	l.KeepList(List{ID: "x", Title: "X", Songs: []Key{a, b, c}})
	raw, err := l.Encode(nil)
	if err != nil {
		t.Fatal(err)
	}
	if l, err = Decode(raw); err != nil {
		t.Fatal(err)
	}
	file := func(name, title, artist string) Key {
		k := KeyOf(File, testpath.Of("/m/"+name))
		l.Put(Place{Key: k, Address: string(k), Title: title, Artist: artist, Length: m})
		return k
	}
	live, other := file("0.flac", "Blue Door (live)", "Ana Lind"), file("1.flac", "Red Door", "Somebody Else")
	if l.PlayAt(a) != a || l.PlayAt(c) != c {
		t.Errorf("another version %v or somebody else's %v is taken for it", l.Same(a, live), l.Same(c, other))
	}
	one, two, three := file("2.flac", "Ana Lind - Blue Door", ""), file("3.flac", "Mine", "Me"), file("4.flac", "Red Door", "Ana Lind")
	if l.PlayAt(a) != one || l.PlayAt(b) != two || l.PlayAt(c) != three {
		t.Error(l.Places(a), l.Places(b), l.Places(c))
	}
	if again := file("5.flac", "Mine", "Me"); l.Same(b, again) {
		t.Error("two files are one song")
	}
	// What a search finds isn't taken for one unasked.
	d, _ := l.Names().Put(NameOnly("Green Door", "Ana Lind", 0, true))
	if l.Put(tube("g", "Green Door", "Ana Lind", m)); l.Same(d, "youtube:g") {
		t.Error("the first video of that name is taken")
	}
}

// "Not this song" holds for the song however its next list names it.
func TestWrongStaysWrong(t *testing.T) {
	const m = 200 * time.Second
	l := New()
	a, _ := l.Names().Put(NameOnly("Blue Door", "Ana Lind", 0, true))
	l.KeepList(List{ID: "x", Title: "X", Songs: []Key{a}})
	l.MeetFound(a, l.Put(tube("a", "Blue Door", "Ana Lind", m)))
	l.Lose("youtube:a")
	n := l.Names()
	for _, p := range []Place{NameOnly("Blue Door", "Ana Lind, Ben Ode", m, true), NameOnly("Blue Door (feat. Ben Ode)", "Ana Lind", m, true)} {
		if b, _ := n.Put(p); b == a || l.Same(b, "youtube:a") || !l.Without(b)["youtube:a"] {
			t.Errorf("%s by %s: %v", p.Title, p.Artist, l.Places(b))
		}
	}
	for _, p := range []Place{NameOnly("Blue Door", "Somebody Else", m, true), NameOnly("Blue Door - Live", "Ana Lind", m, true)} {
		if b, _ := n.Put(p); l.Without(b)["youtube:a"] {
			t.Errorf("%s by %s isn't that song", p.Title, p.Artist)
		}
	}
}

// A place that was found and can't play whole makes room for the next.
func TestFoundButLocked(t *testing.T) {
	const m = 200 * time.Second
	l := New()
	a, _ := l.Names().Put(NameOnly("Blue Door", "Ana Lind", m, true))
	both := l.Put(cloud("1", "Blue Door", "Ana Lind", m, true), cloud("2", "Blue Door", "Ana Lind", m, true))
	l.MeetFound(a, both)
	l.SetLocked("soundcloud:1", time.Now())
	if k, ok := l.MeetFound(a, both[:1]); ok {
		t.Errorf("%s counts as found", k)
	}
	if !l.Same(a, "soundcloud:1") {
		t.Error("it is lost though there is no other")
	}
	if k, _ := l.MeetFound(a, both); k != "soundcloud:2" || l.PlayAt(a) != k {
		t.Error(k, l.Places(a))
	}
}

// Titles of words that say nothing elsewhere.
func TestTitlesThatSayLittle(t *testing.T) {
	const m = 200 * time.Second
	for _, title := range []string{"Now", "Free", "The The", "Audio", "!!!", "…"} {
		p := NameOnly(title, "Ana Lind", m, true)
		if len(Fitting(p, []Place{tube("a", title, "Ana Lind - Topic", m)})) != 1 || len(Fitting(p, []Place{tube("a", "Ana Lind - "+title, "Ana Lind", m)})) != 1 || len(Fitting(p, []Place{tube("a", "Ana Lind - "+title+" (Official Video) [HD]", "Ana Lind", m)})) != 1 {
			t.Errorf("%s isn't found", title)
		}
		if got := Fitting(p, []Place{tube("a", "Blue Door", "Ana Lind", m), tube("b", "And", "Ana Lind", m), tube("c", "?", "Ana Lind", m)}); len(got) != 0 {
			t.Errorf("%s: %v", title, got)
		}
		l := New()
		k := KeyOf(File, testpath.Of("/m/a.flac"))
		l.Put(Place{Key: k, Address: string(k), Title: title, Artist: "Ana Lind", Length: m})
		if a, _ := l.Names().Put(p); title != "!!!" && title != "…" && l.PlayAt(a) != k {
			t.Errorf("%s isn't its file", title)
		}
	}
}

// So do some artists' names.
func TestArtistOfSigns(t *testing.T) {
	const m = 200 * time.Second
	p := NameOnly("Blue Door", "!!!", m, true)
	if got := Fitting(p, []Place{tube("a", "Blue Door", "Ana Lind", m), tube("b", "Blue Door", "???", m), tube("c", "Blue Door", "", m), tube("d", "Blue Door", "!!! - Topic", m)}); len(got) != 1 || got[0].Key != "youtube:d" {
		t.Error(got)
	}
}

// A later Afloat may write names down otherwise: that is no reason to refuse
// what the listener has.
func TestNameOfAnotherHand(t *testing.T) {
	raw := []byte(`{"version":1,"places":[{"key":"name:0123456789abcdef01234567","address":"https://name.invalid/0123456789abcdef01234567","title":"Blue","artist":"Ana","length":200000000000,"public":true,"blocked":true}],"own":{"lists":[{"id":"x","title":"X","songs":["name:0123456789abcdef01234567"]}]}}`)
	l, err := Decode(raw)
	if err != nil || l.Place("name:0123456789abcdef01234567").Title != "Blue" {
		t.Fatal(err)
	}
	for _, bad := range []string{`"blocked":true`, `name.invalid`} {
		if _, err := Decode([]byte(strings.Replace(string(raw), bad, map[bool]string{true: `"blocked":false`, false: "name.example"}[bad[0] == '"'], 1))); err == nil {
			t.Error("a name that would play is taken")
		}
	}
}

// "Not this song" holds for the same song in a list that is here already.
func TestWrongInAnotherList(t *testing.T) {
	const m = 200 * time.Second
	l := New()
	n := l.Names()
	a, _ := n.Put(NameOnly("Blue Door", "Ana Lind", 0, true))
	b, _ := n.Put(NameOnly("Blue Door", "Ana Lind, Ben Ode", 0, true))
	c, _ := n.Put(NameOnly("Blue Door", "Somebody Else", 0, true))
	x, _ := n.Put(NameOnly("!!!", "Ana Lind", 0, true))
	y, _ := n.Put(NameOnly("???", "Ana Lind", 0, true))
	l.MeetFound(a, l.Put(tube("a", "Blue Door", "Ana Lind", m)))
	l.MeetFound(x, l.Put(tube("x", "!!!", "Ana Lind", m)))
	l.Lose("youtube:a")
	l.Lose("youtube:x")
	if !l.Without(a)["youtube:a"] || !l.Without(b)["youtube:a"] || l.Without(c)["youtube:a"] || !l.Without(x)["youtube:x"] || l.Without(y)["youtube:x"] {
		t.Error(l.Without(a), l.Without(b), l.Without(c), l.Without(x), l.Without(y))
	}
	z, _ := l.Names().Put(NameOnly("???", "Ana Lind", m, true))
	if l.Without(z)["youtube:x"] {
		t.Error("two titles of signs are one")
	}
}

// A place that can't play stays with its song unless another takes its place.
func TestLockedStaysWithoutAnother(t *testing.T) {
	const m = 200 * time.Second
	l := New()
	a, _ := l.Names().Put(NameOnly("Blue Door", "Ana Lind", m, true))
	l.Put(cloud("1", "Blue Door", "Ana Lind", m, true), cloud("2", "Blue Door", "Ana Lind", m, true), tube("y", "Blue Door", "Ana Lind", m), tube("z", "Blue Door", "Ana Lind", m))
	l.MeetFound(a, []Key{"soundcloud:1"})
	l.MeetFound(a, []Key{"youtube:y"})
	l.Join("soundcloud:2", "youtube:z")
	l.SetLocked("soundcloud:1", time.Now())
	if k, ok := l.MeetFound(a, []Key{"soundcloud:2"}); ok || !l.Same(a, "soundcloud:1") {
		t.Error(k, ok, l.Places(a))
	}
}

func TestReplacedFileLeavesImportedName(t *testing.T) {
	for _, test := range []struct {
		artist string
		length time.Duration
	}{{"Ana Lind", 0}, {"", 0}, {"Ana Lind", 220 * time.Second}} {
		artist := test.artist
		l := New()
		name := NameOnly("Blue Door", "Ana Lind", test.length, true)
		var k Key
		if test.length == 0 {
			k, _ = l.Names().Put(name)
		}
		f := KeyOf(File, testpath.Of("/m/one.flac"))
		p := Place{Key: f, Address: string(f), Title: "Blue Door", Artist: artist, Length: 225 * time.Second, Stamp: "1"}
		if artist == "" {
			p.Title = "Ana Lind - Blue Door"
		}
		l.Put(p)
		if test.length != 0 {
			k, _ = l.Names().Put(name)
		}
		l.KeepList(List{ID: "mix", Title: "Mix", Songs: []Key{k}})
		raw, err := l.Encode(nil)
		if err != nil {
			t.Fatal(err)
		}
		if l, err = Decode(raw); err != nil {
			t.Fatal(err)
		}
		if l.PlayAt(k) != f {
			t.Fatal("not joined before replacement")
		}
		p.Length += time.Second
		l.Put(p)
		if !l.Same(k, f) {
			t.Fatal("a more precise duration split the song")
		}
		p.Unread, p.Stamp = true, "2"
		l.Put(p)
		p.Unread, p.Title, p.Artist = false, "Green Fields", "Another"
		l.Put(p)
		if l.Same(k, f) || l.PlayAt(k) != k {
			t.Errorf("new file still plays for %v: %v", k, l.Places(k))
		}
	}
}
