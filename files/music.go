package files

import (
	"cmp"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"afloat/library"
)

const mostSeen = 200_000 // files looked at to find the newest

// Some says of the songs that Newest gives that they aren't all.
type Some struct {
	Of   int      // so many there are, where that is more than are taken
	Away []string // what lies in the folder and can't be looked into now, such as a link to a drive that isn't there
}

func (s *Some) Error() string { return "not all of the folder's songs" }

// Newest are the songs in a folder and those inside it, the one that came last
// first and at most Most, as Read gives them. Where those aren't all it gives
// a *Some with them.
func Newest(ctx context.Context, folder string, known map[string]string) ([]library.Place, error) {
	d, err := os.Open(folder)
	if err == nil {
		_, err = d.Readdirnames(1)
		d.Close()
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, errors.Join(ErrAway, os.ErrNotExist)
	}
	if err != nil && err != io.EOF {
		return nil, ErrAway
	}
	paths, away, err := within(ctx, folder, mostSeen)
	if err != nil {
		return nil, err
	}
	some := &Some{Away: away}
	if len(paths) > Most {
		some.Of = len(paths)
	}
	came := map[string]time.Time{}
	for _, p := range paths {
		if i, err := os.Stat(p); err == nil {
			came[p] = i.ModTime()
		}
	}
	slices.SortStableFunc(paths, func(a, b string) int { return came[b].Compare(came[a]) })
	songs, err := all(ctx, paths[:min(Most, len(paths))], patience, known)
	if (err == nil || errors.Is(err, ErrNone)) && (some.Of > 0 || len(away) > 0) {
		return songs, some
	}
	return songs, err
}

var numbered = regexp.MustCompile(`\s*\[(\d{6,15})\]$`)

// Number is the number of the song at the source that a file was
// downloaded from, as its name says; "" if it says none.
func Number(path string) string {
	if n := numbered.FindStringSubmatch(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))); n != nil {
		return strings.TrimLeft(n[1], "0")
	}
	return ""
}

// named is what a file's name says of its song.
func named(path string) (title, artist string) {
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	name = cmp.Or(numbered.ReplaceAllString(name, ""), name)
	if artist, title, ok := strings.Cut(name, " - "); ok && strings.TrimSpace(artist) != "" && strings.TrimSpace(title) != "" && strings.Trim(artist, "0123456789. ") != "" {
		return library.Short(title), library.Short(artist)
	}
	return library.Short(name), ""
}
