package lyrics

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"afloat/internal/writing"
)

// Shelf keeps songs' words: the listener's own files for good, and what was
// looked up so that it is asked for once.
type Shelf struct {
	Own   string // the folder of the listener's own
	Found string // of those looked up
	Write func(file string, data []byte) error
}

const (
	nothingLasts = 14 * 24 * time.Hour // until it is asked again for words that weren't there
	mostKept     = 4000                // of those looked up
	way          = 2                   // of looking: raised when it finds more, so that what wasn't there is asked for once more
)

type kept struct {
	Kind Kind      `json:"kind"`
	Text string    `json:"text,omitempty"`
	When time.Time `json:"when"`
	Way  int       `json:"way,omitempty"`
}

func file(folder, song, ending string) string {
	sum := sha256.Sum256([]byte(song))
	return filepath.Join(folder, hex.EncodeToString(sum[:16])+ending)
}

// Get is what is known of a song, which goes by all of these names: the
// listener's own words before any others.
func (s *Shelf) Get(songs ...string) (Found, bool) {
	if s == nil {
		return Found{}, false
	}
	for _, song := range songs {
		if raw, err := os.ReadFile(file(s.Own, song, ".lrc")); err == nil && len(Lines(string(raw))) > 0 {
			return Found{Timed, string(raw), true}, true
		}
	}
	for _, song := range songs {
		raw, err := os.ReadFile(file(s.Found, song, ".json"))
		var k kept
		if err != nil || json.Unmarshal(raw, &k) != nil || k.Kind < None || k.Kind > Timed || k.Kind == None && (k.Way < way || time.Since(k.When).Abs() > nothingLasts) {
			continue
		}
		if k.Kind == Timed && len(Lines(k.Text)) == 0 { // it was kept before that was looked at
			continue
		}
		return Found{Kind: k.Kind, Text: k.Text}, true
	}
	return Found{}, false
}

// Keep keeps what was looked up.
func (s *Shelf) Keep(song string, f Found) error {
	if s == nil {
		return nil
	}
	raw, err := json.Marshal(kept{f.Kind, f.Text, time.Now(), way})
	if err != nil {
		return err
	}
	return s.Write(file(s.Found, song, ".json"), raw)
}

var (
	// ErrNotTimed is a file that holds no words with times.
	ErrNotTimed = errors.New("lyrics: no lines with times")
	// ErrWriting is one whose letters are written in a way that isn't known.
	ErrWriting = errors.New("lyrics: not in UTF-8")
)

// Take makes the words in a file the song's own.
func (s *Shelf) Take(song, from string) (Found, error) {
	if s == nil {
		return Found{}, errors.ErrUnsupported
	}
	in, err := os.Stat(from)
	if err != nil {
		return Found{}, err
	}
	if !in.Mode().IsRegular() || in.Size() > mostText {
		return Found{}, ErrNotTimed
	}
	raw, err := os.ReadFile(from)
	if err != nil {
		return Found{}, err
	}
	text := writing.Text(raw)
	if len(raw) > mostText || strings.ContainsRune(text, 0) || len(Lines(text)) == 0 {
		return Found{}, ErrNotTimed
	}
	if !utf8.Valid(raw) && strange(text) {
		return Found{}, ErrWriting
	}
	return Found{Timed, text, true}, s.Write(file(s.Own, song, ".lrc"), []byte(text))
}

// Move has the listener's own words of a song that goes by another name now go
// along, unless there are some already.
func (s *Shelf) Move(from, to string) error {
	if s == nil {
		return nil
	}
	was, is := file(s.Own, from, ".lrc"), file(s.Own, to, ".lrc")
	if _, err := os.Lstat(is); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(was, is); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// strange says that a text was read as if it were in a western language and is
// in none: there most letters are plain ones.
func strange(text string) bool {
	plain, others := 0, 0
	for _, r := range text {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			plain++
		case r > 127:
			others++
		}
	}
	return others > plain/2
}

// Tidy removes the oldest of what was looked up, where there is much of it.
func (s *Shelf) Tidy() {
	all, _ := filepath.Glob(filepath.Join(s.Found, "*.json"))
	if len(all) <= mostKept {
		return
	}
	when := map[string]time.Time{}
	for _, f := range all {
		if i, err := os.Stat(f); err == nil {
			when[f] = i.ModTime()
		}
	}
	slices.SortFunc(all, func(a, b string) int { return when[a].Compare(when[b]) })
	for _, f := range all[:len(all)-mostKept*3/4] {
		os.Remove(f)
	}
}
