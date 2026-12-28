// Package listfile reads playlists from a file that another service gave its
// listener: a table (CSV), what Spotify hands out as one's own data, or a zip
// with these. It knows songs by name only, and asks nobody.
package listfile

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"afloat/internal/writing"
)

// List is a playlist, in the order of its file.
type List struct {
	Title string
	Liked bool // the songs that were liked there
	Songs []Song
	Cut   bool // the file has more of it, beyond the limits
}

// Song is what the file says of one.
type Song struct {
	Title, Artist string
	Length        time.Duration // 0 when the file doesn't say
	Local         bool          // it was a file on somebody's computer there
}

// Limits of what is taken in. Tests lower them.
var (
	fileLimit = int64(50 << 20)
	openLimit = int64(200 << 20) // of all that is opened in a zip
	listLimit = 200
	SongLimit = 10000   // in all lists together
	rowLimit  = 1 << 20 // of a table, in letters
	partLimit = 1000    // files in a zip that may hold lists
)

var (
	ErrNone   = errors.New("no playlists in it")
	ErrLarge  = errors.New("it is too large")
	ErrBroken = errors.New("it can't be read")
	ErrPart   = errors.New("a part of it can't be read") // and the rest is there
)

// Patterns are what the names of such files are like, for a dialog.
var Patterns = []string{"*.[cC][sS][vV]", "*.[tT][sS][vV]", "*.[jJ][sS][oO][nN]", "*.[zZ][iI][pP]"}

// Is says by its name whether a file may hold playlists.
func Is(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".csv", ".tsv", ".json", ".zip":
		return true
	}
	return false
}

// Read reads the lists in a file. left counts the songs beyond the limits. With
// ErrPart the lists are those that could be read.
func Read(name string) (lists []List, left int, err error) {
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0) // a pipe would wait for whoever writes to it
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	switch {
	case err != nil:
		return nil, 0, err
	case !info.Mode().IsRegular():
		return nil, 0, ErrNone
	case info.Size() > fileLimit:
		return nil, 0, ErrLarge
	}
	b, err := io.ReadAll(io.LimitReader(f, fileLimit+1))
	if err != nil {
		return nil, 0, err
	}
	if int64(len(b)) > fileLimit { // it grew
		return nil, 0, ErrLarge
	}
	var t taken
	if bytes.HasPrefix(b, []byte("PK\x03\x04")) {
		err = t.zip(b)
	} else {
		err = t.one(filepath.Base(name), b)
	}
	if err != nil {
		return nil, 0, err
	}
	if len(t.lists) == 0 {
		return nil, 0, ErrNone
	}
	if t.broken {
		err = ErrPart
	}
	return t.lists, t.left, err
}

// taken is what is kept of what is read. Whatever a file holds, that is never
// more than the limits: what is beyond them is only counted.
type taken struct {
	lists []List
	songs int
	left  int

	broken bool // a part of the file couldn't be read
}

// into adds a song to the list numbered at, or to a new one if that is -1, and
// returns its number. A list without a song is none, and one that finds no
// room has none.
func (t *taken) into(at int, l List, s Song) int {
	if s.Title, s.Artist = strings.TrimSpace(s.Title), strings.TrimSpace(s.Artist); s.Title == "" {
		return at
	}
	if t.songs >= SongLimit || at < 0 && len(t.lists) >= listLimit {
		if t.left++; at >= 0 {
			t.lists[at].Cut = true
		}
		return at
	}
	if at < 0 {
		at = len(t.lists)
		t.lists = append(t.lists, List{Title: cut(l.Title), Liked: l.Liked})
	}
	t.songs++
	s.Title, s.Artist = cut(s.Title), cut(s.Artist)
	t.lists[at].Songs = append(t.lists[at].Songs, s)
	return at
}

// cut is a name, no longer than any is, and without the file that it was in.
func cut(name string) string {
	const most = 4000
	if len(name) > most {
		name = strings.ToValidUTF8(name[:most], "")
	}
	return strings.Clone(name)
}

// ours are the only names that are opened in somebody's data: playlists and
// the library, nothing else that a service knows of them.
var ours = regexp.MustCompile(`(?i)^(playlist\d*\.json|yourlibrary\d*\.json|.*\.[ct]sv)$`)

func (t *taken) zip(b []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return ErrBroken
	}
	room := openLimit
	files := slices.DeleteFunc(slices.Clone(zr.File), func(f *zip.File) bool {
		name := inside(f)
		return !ours.MatchString(name) || strings.HasPrefix(name, "._") || !f.Mode().IsRegular()
	})
	if len(files) > partLimit {
		return ErrLarge
	}
	slices.SortStableFunc(files, func(a, b *zip.File) int { return natural(inside(a), inside(b)) })
	for _, f := range files {
		r, err := f.Open()
		if err != nil {
			t.broken = true
			continue
		}
		most := min(room, fileLimit)
		text, err := io.ReadAll(io.LimitReader(r, most+1))
		r.Close()
		if int64(len(text)) > most {
			return ErrLarge
		}
		room -= int64(len(text))
		if err != nil || errors.Is(t.one(inside(f), text), ErrBroken) {
			t.broken = true
		}
	}
	if len(t.lists) == 0 && t.broken {
		return ErrBroken
	}
	return nil
}

func inside(f *zip.File) string { return path.Base(strings.ReplaceAll(f.Name, `\`, "/")) }

// natural orders names with numbers in them: Playlist2 before Playlist10.
func natural(a, b string) int {
	if a, b = strings.ToLower(a), strings.ToLower(b); digits.ReplaceAllString(a, "0") == digits.ReplaceAllString(b, "0") {
		for i, x := range digits.FindAllString(a, -1) {
			n, _ := strconv.Atoi(x)
			m, _ := strconv.Atoi(digits.FindAllString(b, -1)[i])
			if n != m {
				return n - m
			}
		}
	}
	return strings.Compare(a, b)
}

var digits = regexp.MustCompile(`\d+`)

func (t *taken) one(name string, b []byte) error {
	text := writing.Text(b)
	if first := strings.TrimSpace(text[:min(len(text), 1000)]); !strings.HasPrefix(first, "{") && !strings.HasPrefix(first, "[") {
		return t.table(name, text)
	}
	was := *t
	was.lists = slices.Clone(t.lists)
	err := t.spotify(text)
	if err != nil { // half of it is none
		*t = was
	}
	return err
}

// --- Spotify's own data ---

func (t *taken) spotify(text string) error {
	dec := json.NewDecoder(strings.NewReader(text))
	liked := -1
	err := object(dec, func(key string) error {
		switch key {
		case "playlists":
			return array(dec, func() error { return t.playlist(dec) })
		case "tracks":
			return array(dec, func() error {
				var song Song
				err := spotifySong(dec, &song, "track", "artist")
				liked = t.into(liked, List{Title: "Liked on Spotify", Liked: true}, song)
				return err
			})
		}
		return skip(dec)
	})
	if err != nil {
		return ErrBroken
	}
	if _, err = dec.Token(); err != io.EOF { // more than one
		return ErrBroken
	}
	return nil
}

func (t *taken) playlist(dec *json.Decoder) error {
	at, title := -1, ""
	err := object(dec, func(key string) error {
		switch key {
		case "name":
			return read(dec, &title)
		case "items":
			return array(dec, func() error {
				var song, own Song
				err := object(dec, func(key string) error {
					switch key {
					case "track":
						return spotifySong(dec, &song, "trackname", "artistname")
					case "localtrack":
						return readLocalTrack(dec, &own)
					case "uri", "trackuri":
						return readURI(dec, &song)
					}
					return skip(dec)
				})
				if song.Title == "" {
					song = own
				}
				song.Local = song.Local || own.Local
				at = t.into(at, List{Title: title}, song)
				return err
			})
		}
		return skip(dec)
	})
	if at >= 0 {
		t.lists[at].Title = cut(title) // it may stand behind the songs
	}
	return err
}

// A normal entry has localTrack: null. Even an empty object, or a
// second localTrack field beside a streaming track, marks a local file.
func readLocalTrack(dec *json.Decoder, own *Song) error {
	track := new(struct{ TrackName, ArtistName string })
	if err := read(dec, &track); err != nil {
		return err
	}
	if track != nil {
		own.Local = true
		if track.TrackName != "" {
			own.Title, own.Artist = track.TrackName, track.ArtistName
		}
	}
	return nil
}

func spotifySong(dec *json.Decoder, song *Song, title, artist string) error {
	return object(dec, func(key string) error {
		switch key {
		case title:
			return read(dec, &song.Title)
		case artist:
			return read(dec, &song.Artist)
		case "localtrack":
			var own Song
			err := readLocalTrack(dec, &own)
			song.Local = song.Local || own.Local
			return err
		case "uri", "trackuri":
			return readURI(dec, song)
		}
		return skip(dec)
	})
}

// Repeated keys and case variants count too. A later streaming address
// must not erase the indication that this is a file.
func readURI(dec *json.Decoder, song *Song) error {
	var uri string
	err := read(dec, &uri)
	song.Local = song.Local || local(uri)
	return err
}

// object calls each for every key of the object that comes next, in small
// letters; each reads its value. Anything else is passed over.
func object(dec *json.Decoder, each func(key string) error) error {
	return open(dec, '{', func() error {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		return each(strings.ToLower(key.(string)))
	})
}

func array(dec *json.Decoder, each func() error) error { return open(dec, '[', each) }

func open(dec *json.Decoder, bracket json.Delim, each func() error) error {
	if first, err := dec.Token(); err != nil || first != bracket {
		return cmp.Or(err, rest(dec, first))
	}
	for dec.More() {
		if err := each(); err != nil {
			return err
		}
	}
	_, err := dec.Token()
	return err
}

// skip passes over the next value, without holding it.
func skip(dec *json.Decoder) error {
	first, err := dec.Token()
	return cmp.Or(err, rest(dec, first))
}

// rest passes over what is left of the value that began with first.
func rest(dec *json.Decoder, first json.Token) error {
	if d, ok := first.(json.Delim); !ok || d == '}' || d == ']' {
		return nil
	}
	for depth := 1; depth > 0; {
		t, err := dec.Token()
		if err != nil {
			return err
		}
		switch t {
		case json.Delim('{'), json.Delim('['):
			if depth++; depth > 1000 {
				return ErrBroken
			}
		case json.Delim('}'), json.Delim(']'):
			depth--
		}
	}
	return nil
}

// read reads the next value into v, as far as it is of its kind.
func read(dec *json.Decoder, v any) error {
	err := dec.Decode(v)
	if wrong := (*json.UnmarshalTypeError)(nil); errors.As(err, &wrong) {
		return nil
	}
	return err
}

func local(uri string) bool {
	uri = strings.ToLower(strings.TrimSpace(uri))
	return strings.HasPrefix(uri, "spotify:local") || strings.HasPrefix(uri, "file:")
}

// --- tables ---

// columns are the names that services give them, without what isn't a letter,
// the likeliest first.
var columns = map[string][]string{
	"title":  {"trackname", "tracktitle", "songname", "songtitle", "title", "track", "song", "name"},
	"artist": {"artistnames", "artistname", "artists", "artist", "trackartist", "creator", "albumartist"},
	"length": {"trackdurationms", "durationms", "lengthms", "duration", "trackduration", "length", "time", "durationsec", "durationseconds"},
	"list":   {"playlistname", "playlist", "playlisttitle", "listname"},
	"uri":    {"trackuri", "spotifyuri", "uri", "spotifyid"},
	"kind":   {"type", "kind"},
}

var letters = regexp.MustCompile(`[^a-z]+`)

// parted is the line in which Excel says how the cells are.
var parted = regexp.MustCompile(`(?i)^\s*"?sep=.?"?[;,\t]*\r?\n`)

func (t *taken) table(name, text string) error {
	if i := parted.FindStringIndex(text); i != nil {
		text = text[i[1]:]
	}
	var head []string
	var rows *lines
	at := map[string]int{}
	for _, comma := range []rune{',', ';', '\t'} {
		r := &lines{text: text, comma: comma}
		first, err := r.read()
		if err != nil {
			continue
		}
		found := map[string]int{}
		plain := make([]string, len(first))
		for i, f := range first {
			plain[i] = letters.ReplaceAllString(strings.ToLower(f), "")
		}
		for what, names := range columns {
			for _, n := range names {
				if i := slices.Index(plain, n); i >= 0 {
					found[what] = i
					break
				}
			}
		}
		_, title := found["title"]
		if _, artist := found["artist"]; title && artist && len(found) > len(at) {
			at, rows, head = found, r, plain
		}
	}
	if rows == nil {
		return ErrNone
	}
	// A secondary URI column can mark a file even if the primary is blank.
	var uris []int
	for i, h := range head {
		if slices.Contains(columns["uri"], h) {
			uris = append(uris, i)
		}
	}
	unit := time.Millisecond
	if i, ok := at["length"]; ok {
		if h := head[i]; !strings.HasSuffix(h, "ms") {
			unit = 0 // each says itself
		}
	}
	type group struct {
		name  string
		liked bool
	}
	where, any := map[group]int{}, false
	for {
		row, err := rows.read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			if !any {
				return ErrBroken
			}
			return nil
		}
		any = true
		cell := func(what string) string {
			if i, ok := at[what]; ok && i < len(row) {
				return strings.TrimSpace(row[i])
			}
			return ""
		}
		kind := strings.ToLower(cell("kind"))
		if strings.Contains(kind, "episode") || strings.Contains(kind, "podcast") || kind == "album" || kind == "artist" {
			continue
		}
		list := cell("list")
		l := List{Title: cmp.Or(list, Name(name))}
		if list == "" && (strings.Contains(kind, "favo") || strings.Contains(kind, "like")) {
			l = List{Title: "Liked songs", Liked: true}
		}
		i, ok := where[group{list, l.Liked}]
		if !ok {
			i = -1
		}
		own := slices.ContainsFunc(uris, func(i int) bool { return i < len(row) && local(row[i]) })
		if i = t.into(i, l, Song{cell("title"), artists(cell("artist")), length(cell("length"), unit), own}); !ok && i >= 0 {
			where[group{strings.Clone(list), l.Liked}] = i
		}
	}
}

// lines reads the rows of a table. Some programs write a title that begins
// with a quotation mark as it is ("Heroes" - Live): read by the rules, that
// swallows the rows behind it. Such a row is one line. A row that is longer
// than any of a table with songs is passed over, before it is taken apart.
type lines struct {
	text  string
	comma rune
	at    int         // where the next row begins
	csv   *csv.Reader // of the text from a place on
	from  int         // which is that one
	seen  int         // how far it has read
	loose bool        // a quotation mark never ended: every line is a row
}

var errWide = errors.New("a row without end")

// Read gives csv the text, no further than a row may be long.
func (l *lines) Read(b []byte) (int, error) {
	if l.seen >= len(l.text) {
		return 0, io.EOF
	}
	// It reads a piece ahead.
	n := copy(b, l.text[l.seen:max(l.seen, min(len(l.text), l.at+rowLimit+1<<16))])
	if l.seen += n; n == 0 {
		return 0, errWide
	}
	return n, nil
}

func (l *lines) read() ([]string, error) {
	for {
		for l.at < len(l.text) && (l.text[l.at] == '\n' || l.text[l.at] == '\r') {
			l.at++
		}
		if l.at >= len(l.text) {
			return nil, io.EOF
		}
		line, _, _ := strings.Cut(l.text[l.at:], "\n")
		if len(line) > rowLimit {
			l.at, l.csv = l.at+len(line), nil
			continue
		}
		if row, loose := split(strings.TrimRight(line, "\r"), string(l.comma), l.loose); loose || l.loose {
			l.at, l.csv = l.at+len(line), nil
			return row, nil
		}
		if l.csv == nil {
			l.from, l.seen = l.at, l.at
			l.csv = csv.NewReader(l)
			l.csv.Comma, l.csv.LazyQuotes, l.csv.FieldsPerRecord, l.csv.ReuseRecord = l.comma, true, -1, true
		}
		row, err := l.csv.Read()
		end := l.from + int(l.csv.InputOffset())
		if errors.Is(err, errWide) || end-l.at > rowLimit || err == nil && end >= len(l.text) && ends(l.text[l.at:end]) {
			l.loose, l.csv = true, nil
			continue
		}
		l.at = end
		return row, err
	}
}

// ends says that the last row of a text goes over several lines only because
// a quotation mark in it never ends.
func ends(row string) bool {
	return strings.Contains(strings.TrimRight(row, "\r\n"), "\n") && strings.Count(row, `"`)%2 == 1
}

// split parts a line, and says whether a cell in it begins with a quotation
// mark that doesn't embrace it. A cell that goes on in the next line ends the
// attempt, unless every line is a row.
func split(line, comma string, all bool) (row []string, loose bool) {
	if !all && !strings.Contains(line, `"`) {
		return nil, false
	}
	open := false // a mark that doesn't end in this line was seen: none behind it does, either
	for more := true; more; {
		cell, rest, ok := strings.Cut(line, comma)
		if strings.HasPrefix(line, `"`) && !open {
			in, end := line[1:], 0
			for end < len(in) {
				if in[end] != '"' {
					end++
				} else if strings.HasPrefix(in[end+1:], `"`) {
					end += 2
				} else {
					break
				}
			}
			switch after := in[min(end+1, len(in)):]; {
			case end >= len(in):
				if open = true; !all {
					return nil, loose
				}
			case after == "" || strings.HasPrefix(after, comma):
				cell, rest, ok = strings.ReplaceAll(in[:end], `""`, `"`), strings.TrimPrefix(after, comma), after != ""
			default:
				loose = true
			}
		}
		row, line, more = append(row, cell), rest, ok
	}
	return row, loose
}

// artists are named with commas everywhere: some tables part them otherwise.
func artists(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '|' }), ", ")
}

// length reads 215000, 215, 3:35 or 1:02:03. unit 0: a number is
// milliseconds if it would be hours otherwise.
func length(s string, unit time.Duration) time.Duration {
	var d time.Duration
	if strings.Contains(s, ":") {
		for _, part := range strings.Split(s, ":") {
			n, err := strconv.ParseFloat(part, 64)
			if err != nil || n < 0 || n > 10000 {
				return 0
			}
			d = d*60 + time.Duration(n*float64(time.Second))
		}
	} else {
		n, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
		if err != nil || !(n > 0 && n < 1e10) {
			return 0
		}
		if unit == 0 {
			if unit = time.Second; n >= 10000 {
				unit = time.Millisecond
			}
		}
		d = time.Duration(n * float64(unit))
	}
	if d < time.Second || d > 24*time.Hour {
		return 0
	}
	return d.Round(time.Millisecond)
}

// Name is what a list is called after its file: without its ending, and
// without what a browser puts behind a second download.
func Name(file string) string {
	name := strings.TrimSuffix(file, filepath.Ext(file))
	name = strings.TrimSpace(second.ReplaceAllString(name, ""))
	if !strings.Contains(name, " ") {
		name = strings.TrimSpace(strings.ReplaceAll(name, "_", " "))
	}
	if name == "" {
		return "Playlist"
	}
	return name
}

var second = regexp.MustCompile(`\s*\(\d{1,3}\)$`)
