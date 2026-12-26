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

// Newest are the songs in a folder and those inside it, the one that came last
// first and at most Most, as Read gives them.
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
	paths, err := within(ctx, folder, mostSeen)
	if err != nil {
		return nil, err
	}
	came := map[string]time.Time{}
	for _, p := range paths {
		if i, err := os.Stat(p); err == nil {
			came[p] = i.ModTime()
		}
	}
	slices.SortStableFunc(paths, func(a, b string) int { return came[b].Compare(came[a]) })
	return all(ctx, paths[:min(Most, len(paths))], patience, known)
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
