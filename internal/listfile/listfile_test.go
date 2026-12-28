package listfile

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

func file(t *testing.T, name string, b []byte) string {
	t.Helper()
	at := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(at, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return at
}

func zipped(files ...string) []byte { // name, text, name, text
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for i := 0; i < len(files); i += 2 {
		f, _ := w.Create(files[i])
		f.Write([]byte(files[i+1]))
	}
	w.Close()
	return b.Bytes()
}

// short is what was read, a line for each list.
func short(lists []List) string {
	var out []string
	for _, l := range lists {
		s := l.Title
		if l.Liked {
			s += "*"
		}
		s += ":"
		for _, o := range l.Songs {
			s += " [" + o.Title + "|" + o.Artist + "|" + o.Length.String()
			if o.Local {
				s += "|local"
			}
			s += "]"
		}
		out = append(out, s)
	}
	return strings.Join(out, "\n")
}

func TestTables(t *testing.T) {
	was := rowLimit
	rowLimit = 200
	defer func() { rowLimit = was }()
	for _, c := range []struct{ name, file, text, want string }{
		{"exportify, older", "quiet_evenings.csv", "Track URI,Track Name,Artist URI(s),Artist Name(s),Album URI,Album Name,Disc Number,Track Number,Track Duration (ms),Added By,Added At\n" +
			"spotify:track:1,\"Blue Door, Part 2\",x,\"Ana Lind, Ben Ode\",y,An Album,1,2,225000,me,2024\nspotify:local:a:b:c:12,\"Say \"\"Hello\"\"\",,Someone,,,,,1500,,\n",
			`quiet evenings: [Blue Door, Part 2|Ana Lind, Ben Ode|3m45s] [Say "Hello"|Someone|1.5s|local]`},
		{"exportify, newer", "Road (2).csv", "\ufeff\"Track URI\",\"Track Name\",\"Album Name\",\"Artist Name(s)\",\"Release Date\",\"Duration (ms)\",\"Popularity\"\r\n\"spotify:track:1\",\"two\nlines\",\"A\",\"Ana;Ben\",\"2020\",\"200500\",\"3\"\r\n",
			"Road: [two\nlines|Ana, Ben|3m20.5s]"},
		{"tunemymusic", "My Spotify Library.csv", "Track name,Artist name,Album,Playlist name,Type,ISRC,Spotify - id\nOne,A,,Morning,Playlist,,1\nTwo,B,,Evening,Playlist,,2\nThree,C,,Morning,Playlist,,3\nFour,D,,,Favorite,,4\nAn Album,E,An Album,,Album,,\n",
			"Morning: [One|A|0s] [Three|C|0s]\nEvening: [Two|B|0s]\nLiked songs*: [Four|D|0s]"},
		{"semicolons", "x.csv", "title;artist;album;isrc\nOne, two;Ä;z;1\n;nobody;;\n", "x: [One, two|Ä|0s]"},
		{"minutes", "x.tsv", "Playlist\tPosition\tTitle\tArtists\tLength\nP\t1\tOne\tA\t3:05\nP\t2\tTwo\tB\t245\nP\t3\tThree\tC\t245000\nP\t4\tFour\tD\t-1\n", "P: [One|A|3m5s] [Two|B|4m5s] [Three|C|4m5s] [Four|D|0s]"},
		{"other scripts", "歌.csv", "Track Name,Artist Name(s)\n夜に,誰か\nليل,أنا\n", "歌: [夜に|誰か|0s] [ليل|أنا|0s]"},
		{"quotation marks as they are", "x.csv", "Track Name,Artist Name(s),Album\n\"Heroes\" (Live),Ana,\"One, two\"\nTwo,Ben,\"Say \"\"x\"\", or\nnot\"\n\"Three\",\"C\",\n\"Four\" x \"y,D,\r\nFive,E,\"\"\n", `x: ["Heroes" (Live)|Ana|0s] [Two|Ben|0s] [Three|C|0s] ["Four" x "y|D|0s] [Five|E|0s]`},
		{"tabs, and numbers without a name", "x.tsv", "\ttrack\tartist\n0\tBlue Door\tAna\n1\tTwo\tBen\n", "x: [Blue Door|Ana|0s] [Two|Ben|0s]"},
		{"a quotation mark that never ends", "x.csv", "track,artist\nOne,Ana\n\"Two,Ben\n" + strings.Repeat("Three,Cy\n", 3) + "\"Four, 4\",D\n", `x: [One|Ana|0s] ["Two|Ben|0s] [Three|Cy|0s] [Three|Cy|0s] [Three|Cy|0s] [Four, 4|D|0s]`},
		{"a line without end", "x.csv", "track,artist\nOne,Ana\n" + strings.Repeat("x,", 300) + "\nTwo,Ben\n", "x: [One|Ana|0s] [Two|Ben|0s]"},
		{"Excel says how they are parted", "x.csv", "sep=;\r\nTrack;Artist\r\nOne;Ana\r\n", "x: [One|Ana|0s]"},
		{"a song called so", "x.csv", "Track,Artist\nsep=;,Ana\n", "x: [sep=;|Ana|0s]"},
		{"a row cut short", "x.csv", "Track Name,Album,Artist Name(s)\nOne\nTwo,B,C\n", "x: [One||0s] [Two|C|0s]"},
	} {
		lists, left, err := Read(file(t, c.file, []byte(c.text)))
		if got := short(lists); got != c.want || err != nil || left != 0 {
			t.Errorf("%s: %v, %d\n%s\nwant\n%s", c.name, err, left, got, c.want)
		}
	}
	wide := "Track Name,Artist Name(s)\nÜber,Ana\n"
	u := utf16.Encode([]rune(wide))
	var little, big []byte
	for _, c := range append([]uint16{0xfeff}, u...) {
		little, big = append(little, byte(c), byte(c>>8)), append(big, byte(c>>8), byte(c))
	}
	latin := []byte("Track Name,Artist Name(s)\n\xdcber,Ana\n")
	for name, b := range map[string][]byte{"UTF-16": little, "UTF-16, the other way": big, "Latin-1": latin} {
		if lists, _, err := Read(file(t, "x.csv", b)); short(lists) != "x: [Über|Ana|0s]" {
			t.Errorf("%s: %q, %v", name, short(lists), err)
		}
	}
}

const (
	playlists = `{"playlists":[{"name":"Morning","lastModifiedDate":"2024-01-01","items":[
{"track":{"trackName":"One","artistName":"Ana","albumName":"x","trackUri":"spotify:track:1"},"episode":null,"localTrack":null,"addedDate":"2024-01-01"},
{"track":null,"episode":{"episodeName":"Talk","showName":"Someone"},"localTrack":null},
{"track":null,"episode":null,"localTrack":{"uri":"spotify:local:x","trackName":"Mine","artistName":"Me"}},
{"track":{"trackName":"","artistName":"Nobody"}}],"numberOfFollowers":0},{"name":"Empty","items":[]}]}`
	library = `{"tracks":[{"artist":"Ben","album":"y","track":"Two","uri":"spotify:track:2"}],"albums":[{"artist":"Ben","album":"y"}],"shows":[],"episodes":[],"bannedTracks":[{"artist":"No","track":"Never"}],"other":["x"]}`
)

func TestSpotifysOwnData(t *testing.T) {
	const want = "Morning: [One|Ana|0s] [Mine|Me|0s|local]\nLater: [Three|C|0s]\nLiked on Spotify*: [Two|Ben|0s]"
	later := strings.NewReplacer("Morning", "Later", `"One","artistName":"Ana"`, `"Three","artistName":"C"`, `"localTrack":{"uri"`, `"was":{"uri"`).Replace(playlists)
	lists, left, err := Read(file(t, "my_spotify_data.zip", zipped(
		"Spotify Account Data/Userdata.json", `{"playlists":[{"name":"not to be read","items":[{"track":{"trackName":"x"}}]}]}`,
		"Spotify Account Data/YourLibrary.json", library,
		"Spotify Account Data/Playlist10.json", later,
		"Spotify Account Data/Playlist2.json", playlists,
		"__MACOSX/Spotify Account Data/._Playlist2.json", "\x00\x05",
		"../../Playlist3.json", `{"playlists":[]}`,
	)))
	if got := short(lists); got != want || err != nil || left != 0 {
		t.Errorf("%v, %d\n%s\nwant\n%s", err, left, got, want)
	}
	lists, _, err = Read(file(t, "YourLibrary.json", []byte(library)))
	if short(lists) != "Liked on Spotify*: [Two|Ben|0s]" || err != nil {
		t.Errorf("%v, %s", err, short(lists))
	}
}

func TestNotPlaylists(t *testing.T) {
	bomb := zipped("Playlist1.json", strings.Repeat(" ", 3<<20))
	was, room := fileLimit, openLimit
	fileLimit, openLimit = 1<<20, 1<<20
	defer func() { fileLimit, openLimit = was, room }()
	for name, c := range map[string]struct {
		b    []byte
		want error
	}{
		"empty.csv":     {nil, ErrNone},
		"text.csv":      {[]byte("just some words\nand more"), ErrNone},
		"noise.csv":     {bytes.Repeat([]byte{0, 1, 2, 0xff}, 1000), ErrNone},
		"head.csv":      {[]byte("Track Name,Artist Name(s)\n"), ErrNone},
		"broken.json":   {[]byte(`{"playlists":[{"name":"x"`), ErrBroken},
		"other.json":    {[]byte(`{"a":1}`), ErrNone},
		"wrong.json":    {[]byte(`{"playlists":"none","tracks":7}`), ErrNone},
		"list.json":     {[]byte(`[1,2]`), ErrNone},
		"broken.zip":    {[]byte("PK\x03\x04 and no more"), ErrBroken},
		"pictures.zip":  {zipped("a.png", "x"), ErrNone},
		"half.zip":      {zipped("Playlist1.json", `{"playlists"`), ErrBroken},
		"bomb.zip":      {bomb, ErrLarge},
		"large.csv":     {bytes.Repeat([]byte("Track Name,Artist\n"), 1<<17), ErrLarge},
		"onlyquote.csv": {[]byte("Track Name,Artist Name(s)\n\""), ErrNone},
	} {
		if lists, _, err := Read(file(t, name, c.b)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, %s", name, err, short(lists))
		}
	}
	if _, _, err := Read(t.TempDir()); !errors.Is(err, ErrNone) {
		t.Errorf("a folder: %v", err)
	}
	if _, _, err := Read("/nothing/here.csv"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("nothing: %v", err)
	}
}

func TestLimits(t *testing.T) {
	was := SongLimit
	SongLimit = 5
	defer func() { SongLimit = was }()
	var b strings.Builder
	b.WriteString("Track Name,Artist,Playlist Name\n")
	for i := range 9 {
		fmt.Fprintf(&b, "T%d,A,%s\n", i, []string{"P", "Q", "R"}[i/3])
	}
	lists, left, err := Read(file(t, "x.csv", []byte(b.String())))
	if err != nil || left != 4 || len(lists) != 2 || len(lists[1].Songs) != 2 {
		t.Errorf("%v, %d left, %s", err, left, short(lists))
	}
}

func TestLength(t *testing.T) {
	for s, want := range map[string]time.Duration{"": 0, "x": 0, "NaN": 0, "Inf": 0, "1e300": 0, "-5": 0, "215": 215 * time.Second, "215000": 215 * time.Second, "3:35": 215 * time.Second, "1:02:03": 3723 * time.Second, "3:35.5": 215500 * time.Millisecond, "::": 0, "999999:1": 0} {
		if got := length(s, 0); got != want {
			t.Errorf("%q: %v, want %v", s, got, want)
		}
	}
	if !slices.Equal([]string{Name("a (1).csv"), Name("(1).csv"), Name(".csv"), Name("My_List.v2.csv")}, []string{"a", "Playlist", "Playlist", "My List.v2"}) {
		t.Error(Name("a (1).csv"), Name("(1).csv"), Name(".csv"), Name("My_List.v2.csv"))
	}
}

func FuzzRead(f *testing.F) {
	f.Add([]byte(playlists))
	f.Add([]byte(library))
	f.Add([]byte("Track Name,Artist Name(s),Duration\na,b,3:4\n"))
	f.Add(zipped("Playlist1.json", playlists))
	f.Fuzz(func(t *testing.T, b []byte) {
		var one, all taken
		one.one("x", b)
		if bytes.HasPrefix(b, []byte("PK")) {
			all.zip(b)
		}
		for _, l := range append(one.lists, all.lists...) {
			if len(l.Songs) == 0 {
				t.Error("a list without songs")
			}
		}
	})
}

// However much a file unpacks to, no more is held than is taken.
func TestLittleIsHeld(t *testing.T) {
	const n = 1 << 20
	defer debug.SetGCPercent(debug.SetGCPercent(20)) // what isn't held any more hardly counts
	for name, made := range map[string]func() string{
		"Playlist1.json": func() string {
			return `{"playlists":[{"items":[` + strings.Repeat(`{"track":{"trackName":"a"}},`, n) + `{}]}]}`
		},
		"Playlist2.json": func() string { return `{"playlists":[` + strings.Repeat(`{"name":"b","items":[{}]},`, n) + `{}]}` },
		"Playlist3.json": func() string {
			return `{"other":` + strings.Repeat(`[`, 900) + strings.Repeat(`{},`, 4*n) + `{}` + strings.Repeat(`]`, 900) + `}`
		},
		"YourLibrary1.json": func() string { return `{"tracks":[` + strings.Repeat(`{"track":"a"},`, n) + `{}]}` },
		"a.csv":             func() string { return "track,artist,playlist\n" + strings.Repeat("a,b,c\n", n) },
		"b.csv":             func() string { return "track,artist\n" + strings.Repeat("a\n", 4*n) },
		"head.csv":          func() string { return "title,artist" + strings.Repeat(",", 16*n) + "\na,b\n" },
		"heads.csv":         func() string { return strings.Repeat("title,artist"+strings.Repeat(",", n/2)+"\n", 16) },
		"row.csv":           func() string { return "title,artist\na,b" + strings.Repeat(";,", 8*n) },
		"quoted.csv":        func() string { return "title,artist\n" + strings.Repeat(`"a",`, 4*n) },
		"loose.csv":         func() string { return "title,artist\n\"a\" b" + strings.Repeat(`,"`, 8*n) },
		"open.csv":          func() string { return "title,artist\n\"" + strings.Repeat("a,b\n", 4*n) },
		"opens.csv":         func() string { return "title,artist\n" + strings.Repeat("\"a,b\n", 3*n) },
		"tail.csv":          func() string { return "title,artist\n\"" + strings.Repeat("\n", 8*n) + `"` + strings.Repeat(",", 8*n) },
	} {
		text := made()
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		most := uint64(0)
		stop, over := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(over)
			for {
				select {
				case <-stop:
					return
				case <-time.After(2 * time.Millisecond):
					var now runtime.MemStats
					runtime.ReadMemStats(&now)
					most = max(most, now.HeapInuse)
				}
			}
		}()
		var a taken
		a.zip(zipped(name, text))
		close(stop)
		<-over
		if used := most - min(most, before.HeapInuse); used > 64<<20+12*uint64(len(text)) {
			t.Errorf("%s: %d MB for %d", name, used>>20, len(text)>>20)
		}
		text = ""
		runtime.GC()
		runtime.ReadMemStats(&after)
		if held := after.HeapInuse - min(after.HeapInuse, before.HeapInuse); a.songs > SongLimit || held > 8<<20 {
			t.Errorf("%s: %d songs, %d MB are held", name, a.songs, held>>20)
		}
		runtime.KeepAlive(a)
	}
}

// Whatever stands in the cells of a table that is written by the rules comes
// back as it was.
func TestProperTables(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	bits := []string{`"`, `""`, ",", ";", "\t", "\n", "\n\n", " ", "a", "Blue", "é", "'", `" - Live`, `",`, "x,y"}
	cell := func() string {
		var b strings.Builder
		for range r.IntN(6) {
			b.WriteString(bits[r.IntN(len(bits))])
		}
		return b.String()
	}
	for i := range 20000 {
		comma := []rune{',', ';', '\t'}[r.IntN(3)]
		var b bytes.Buffer
		w := csv.NewWriter(&b)
		w.Comma, w.UseCRLF = comma, r.IntN(4) == 0
		w.Write([]string{"", "Album", "Track Name", "Artist Name(s)", "Added By"})
		want := ""
		for range 1 + r.IntN(5) {
			title, artist := "T"+cell()+"e", "A"+strings.NewReplacer(";", "", "|", "").Replace(cell())+"e"
			w.Write([]string{cell(), cell(), title, artist, cell()})
			want += " [" + title + "|" + artist + "|0s]"
		}
		w.Flush()
		var got taken
		if err := got.one("x", b.Bytes()); err != nil || strings.TrimPrefix(short(got.lists), "x:") != want {
			t.Fatalf("%d: %v\n%q\ngave %q\nwant %q", i, err, b.String(), short(got.lists), want)
		}
	}
}

func TestNamesAreCut(t *testing.T) {
	long := strings.Repeat("é", 1<<20)
	lists, _, err := Read(file(t, "Playlist1.json", []byte(`{"playlists":[{"items":[{"track":{"trackName":"`+long+`","artistName":"`+long+`"}}],"name":"`+long+`"}]}`)))
	if err != nil || len(lists) != 1 {
		t.Fatal(err)
	}
	for _, s := range []string{lists[0].Title, lists[0].Songs[0].Title, lists[0].Songs[0].Artist} {
		if len(s) < 1000 || len(s) > 5000 || !utf8.ValidString(s) {
			t.Errorf("%d letters are held", len(s))
		}
	}
}

func TestUnnamedFavorites(t *testing.T) {
	for _, c := range []struct{ rows, want string }{
		{"A,A,,Song\nB,B,,Favorite\n", "Mix: [A|A|0s]\nLiked songs*: [B|B|0s]"},
		{"B,B,,Favorite\nA,A,,Song\n", "Liked songs*: [B|B|0s]\nMix: [A|A|0s]"},
	} {
		table := "Title,Artist,Playlist,Type\n" + c.rows + "C,C,Liked songs,Playlist\n"
		lists, left, err := Read(file(t, "Mix.csv", []byte(table)))
		if got := short(lists); got != c.want+"\nLiked songs: [C|C|0s]" || err != nil || left != 0 {
			t.Errorf("%v, %d\n%s", err, left, got)
		}
	}
}

func TestOwnFileURIs(t *testing.T) {
	var got taken
	if err := got.spotify(`{"tracks":[{"track":"One","artist":"Ana","uri":" SPOTIFY:LOCAL:1 "},{"track":"Two","artist":"Ben","uri":"spotify:track:2"}],"playlists":[{"name":"Three","items":[{"track":{"trackName":"Private","artistName":"Me","trackUri":" File:///Music/x.flac"}}]}]}`); err != nil {
		t.Fatal(err)
	}
	if len(got.lists) != 2 || len(got.lists[0].Songs) != 2 || len(got.lists[1].Songs) != 1 || !got.lists[0].Songs[0].Local || got.lists[0].Songs[1].Local || !got.lists[1].Songs[0].Local {
		t.Errorf("%s", short(got.lists))
	}
}

func TestLocalMarkerInAnyColumn(t *testing.T) {
	var got taken
	if err := got.table("mix.csv", "Track Name,Artist Name,Track URI,URI,URI\nMine,Me,,file:///m.mp3,\nOther,You,spotify:track:1,,SPOTIFY:LOCAL:1\nPublic,Ana,spotify:track:2,,\n"); err != nil {
		t.Fatal(err)
	}
	if len(got.lists) != 1 || len(got.lists[0].Songs) != 3 {
		t.Fatal(short(got.lists))
	}
	songs := got.lists[0].Songs
	if !songs[0].Local || !songs[1].Local || songs[2].Local {
		t.Errorf("%s", short(got.lists))
	}
}

func TestSpotifyKeepsEveryLocalMarker(t *testing.T) {
	var got taken
	if err := got.spotify(`{"tracks":[{"track":"One","artist":"Ana","uri":"spotify:local:1","URI":"spotify:track:1"},
 {"track":"Mine","artist":"Me","uri":"spotify:track:1","localTrack":{"uri":"file:///mine","trackName":"Mine"}}],
 "playlists":[{"name":"Two","items":[
 {"track":{"trackName":"Two","artistName":"Ana","trackUri":"file:///x.flac","trackURI":"spotify:track:2"}},
 {"track":{"trackName":"Three","artistName":"Ana"},"localTrack":{"trackName":"Three","artistName":"Ana"}},
 {"track":{"trackName":"Four","artistName":"Ana","uri":"file:///four"}},
 {"track":{"trackName":"Five","artistName":"Ana"},"localTrack":{"artistName":"Ana"}},
 {"track":{"trackName":"Six","artistName":"Ana"},"trackUri":"spotify:local:6"},
 {"track":{"trackName":"Seven"},"localTrack":{},"localtrack":null}
 ]}]}`); err != nil {
		t.Fatal(err)
	}
	if len(got.lists) != 2 || len(got.lists[0].Songs) != 2 || len(got.lists[1].Songs) != 6 {
		t.Fatal(got.lists)
	}
	for _, list := range got.lists {
		for _, song := range list.Songs {
			if !song.Local {
				t.Errorf("local marker lost: %v", song)
			}
		}
	}
}
