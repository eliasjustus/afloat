// Package library is one home for songs from every source: what is known of
// them, which places hold the same song, the likes, lists and history, and
// the queue. It reads no files and asks nobody; it is not safe for use from
// several goroutines.
package library

import (
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"afloat/internal/paths"
)

// Source is a kind of place.
type Source string

const (
	SoundCloud Source = "soundcloud"
	YouTube    Source = "youtube"
	File       Source = "file"
	Server     Source = "server" // the listener's own, at home
	Name       Source = "name"   // no source: a song that is known by name only, from a file with lists
)

// silent says that s can't tell whether a song is public, as what is on this
// computer can't. Its names are told to nobody, and it bars no other place of
// the song from telling its own.
func (s Source) silent() bool { return s == File || s == Server }

// Key names a place for good: its source and the source's own number for it,
// or a file's address (file:///…). Likes, lists, history and queue hold keys.
type Key string

// KeyOf is the key of a source's own number, or of a file's path. A path can
// be any bytes: what isn't text is written as in an address.
func KeyOf(s Source, id string) Key {
	if s == File {
		return Key("file://" + (&url.URL{Path: paths.ToAddress(id)}).EscapedPath())
	}
	return Key(string(s) + ":" + id)
}

// Source is where the place is.
func (k Key) Source() Source {
	s, _, _ := strings.Cut(string(k), ":")
	return Source(s)
}

// ID is the source's own number, or the file's path.
func (k Key) ID() string {
	_, id, _ := strings.Cut(string(k), ":")
	if k.Source() == File {
		path, err := url.PathUnescape(strings.TrimPrefix(id, "//"))
		if err != nil {
			return ""
		}
		return paths.FromAddress(path)
	}
	return id
}

// Place is where a song can be played, with what is said of it there.
type Place struct {
	Key      Key           `json:"key"`
	Address  string        `json:"address"` // its page, with the secret of a private one; a file's is its key
	Title    string        `json:"title"`
	Artist   string        `json:"artist,omitempty"`   // often only whose upload it is
	Recorded string        `json:"recorded,omitempty"` // who is named with the recording, where that is somebody else
	Length   time.Duration `json:"length,omitempty"`   // 0 when unknown
	Cover    string        `json:"cover,omitempty"`
	Waveform string        `json:"waveform,omitempty"`

	// Public says that the source itself calls the place public. The name of
	// any other stays on this computer.
	Public bool `json:"public,omitempty"`
	// Unsure is a place that was called public in what is read of an account so
	// far. It isn't Public yet: the rest may say otherwise.
	Unsure  bool `json:"unsure,omitempty"`
	Blocked bool `json:"blocked,omitempty"` // the source refuses it here
	Preview bool `json:"preview,omitempty"` // only an excerpt plays
	// Locked is when the place was last found to be offered only encrypted.
	Locked time.Time `json:"locked,omitzero"`
	// Unread is a file that was found but is still to be read. A new one goes
	// by its file's name until then, without a length.
	Unread bool `json:"unread,omitempty"`
	// Stamp changes with a file: it is how the file was when it was read.
	Stamp string `json:"stamp,omitempty"`
	// Sought is when a song that is known by name only was last looked for
	// everywhere, in vain.
	Sought time.Time `json:"sought,omitzero"`
}

// Whole reports whether the whole song is expected to play here.
func (p Place) Whole() bool { return !p.Blocked && !p.Preview && p.Locked.IsZero() }

// checked is p as it is kept, or false for one that can't be used. Everything
// a source says passes here, and so does everything read from disk.
func (p Place) checked() (Place, bool) {
	id := p.Key.ID()
	switch p.Key.Source() {
	case SoundCloud:
		if strings.Trim(id, "0123456789") != "" || id == "" || !page(p.Address) {
			return Place{}, false
		}
	case YouTube:
		if !videoID.MatchString(id) || !page(p.Address) {
			return Place{}, false
		}
	case File:
		if !filepath.IsAbs(id) || KeyOf(File, id) != p.Key || p.Address != string(p.Key) {
			return Place{}, false
		}
		p.Public = false // a file's tags can name anyone's private song
	case Name:
		// How the ID comes from the name may change, and the name stays the same.
		if !nameID.MatchString(id) || p.Address != nowhere+id || !p.Blocked {
			return Place{}, false
		}
		p = Place{Key: p.Key, Address: p.Address, Title: p.Title, Artist: p.Artist, Length: p.Length, Public: p.Public, Blocked: true, Sought: p.Sought}
	default:
		if !Outside(p.Key.Source()) || !outsideID(id) || !page(p.Address) {
			return Place{}, false
		}
	}
	if p.Key.Source() != File {
		p.Unread, p.Stamp = false, ""
	}
	p.Public = p.Public && !p.Key.Source().silent()
	p.Unsure = p.Unsure && !p.Public && !p.Key.Source().silent()
	p.Stamp = Short(p.Stamp)
	p.Title, p.Artist, p.Recorded = Short(p.Title), Short(p.Artist), Short(p.Recorded)
	if p.Length < 0 || p.Length > 1000*time.Hour {
		p.Length = 0
	}
	p.Locked, p.Sought = date(p.Locked), date(p.Sought)
	if !page(p.Cover) {
		p.Cover = ""
	}
	if !page(p.Waveform) {
		p.Waveform = ""
	}
	return p, true
}

// Outside reports whether s can name a source that Afloat doesn't bring
// along. Its songs are kept, whether or not the source is here now.
func Outside(s Source) bool {
	switch s {
	case SoundCloud, YouTube, File, Name, "list", "person", "downloads", "afloat", "own", "from-file": // these mean something else here
		return false
	}
	return sourceName.MatchString(string(s))
}

var sourceName = regexp.MustCompile(`^[a-z][a-z0-9-]{1,30}$`)

func outsideID(id string) bool {
	return id != "" && len(id) <= 300 && utf8.ValidString(id) && !strings.ContainsFunc(id, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) })
}

var videoID = regexp.MustCompile(`^[0-9A-Za-z_-]+$`)

// date is t as it can be saved, the zero time for one that can't.
func date(t time.Time) time.Time {
	if t = t.UTC(); t.Year() < 1 || t.Year() > 9999 {
		return time.Time{}
	}
	return t
}

// after is p, read after before was, with the address before had if that goes
// on where p's ends: then it holds the secret of a private place.
func (p Place) after(before Place) Place {
	if !p.Public && strings.HasPrefix(before.Address, strings.TrimSuffix(p.Address, "/")+"/") {
		p.Address = before.Address
	}
	return p
}

func page(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil
}

// Short is a title or a name as it is kept: spaces around it go, and one that
// holds a whole text, or is broken, is cut before it is laid out, sorted and
// searched.
func Short(name string) string {
	const most = 300
	if !utf8.ValidString(name) {
		name = strings.ToValidUTF8(name, "�")
	}
	name = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return ' ' // it is one line
		}
		return r
	}, name))
	n := 0
	for i := range name {
		if n++; n > most {
			return strings.TrimSpace(name[:i]) + "…"
		}
	}
	return name
}
