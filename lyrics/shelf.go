package lyrics

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf8"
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

// ErrNotTimed is a file that holds no words with times.
var ErrNotTimed = errors.New("lyrics: no lines with times")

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
	if len(raw) > mostText || !utf8.Valid(raw) || len(Lines(string(raw))) == 0 {
		return Found{}, ErrNotTimed
	}
	return Found{Timed, string(raw), true}, s.Write(file(s.Own, song, ".lrc"), raw)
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
