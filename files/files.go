// Package files reads the songs in files on this computer.
package files

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"afloat/internal/childproc"
	"afloat/internal/programs"
	"afloat/library"
)

// Most is the most songs read of one folder.
const Most = 10000

// patience is how long a folder may keep the listener waiting.
var patience = time.Second

var kinds = map[string]bool{".mp3": true, ".m4a": true, ".aac": true, ".flac": true, ".ogg": true, ".oga": true, ".opus": true,
	".wav": true, ".aif": true, ".aiff": true, ".wma": true, ".wv": true, ".ape": true, ".mka": true}

var (
	ErrNone    = errors.New("There is no song there.")
	ErrAway    = errors.New("The folder isn't there, or can't be opened.")
	ErrTooMany = errors.New("There are more than 10000 songs in that folder. Choose one inside it.")
)

// Song says that a file's name is one of a song.
func Song(path string) bool { return kinds[strings.ToLower(filepath.Ext(path))] }

// Read reads a song's file, or every song in a folder and those inside it, by
// their paths. Files that hold no sound are left out. What couldn't be read
// soon is there by its file's name, as unread, and so is what still has the
// stamp that is known of its path.
func Read(ctx context.Context, path string, known map[string]string) ([]library.Place, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, ErrNone
	}
	paths, wait := []string{path}, 10*time.Second
	if info.IsDir() {
		wait = patience
		if paths, err = within(ctx, path, Most); err != nil {
			return nil, err
		}
	} else if !info.Mode().IsRegular() {
		return nil, ErrNone
	}
	return all(ctx, paths, wait, known)
}

// all reads the songs at paths, for so long.
func all(ctx context.Context, paths []string, wait time.Duration, known map[string]string) ([]library.Place, error) {
	probe, err := programs.Find("ffprobe")
	if err != nil {
		return nil, errors.New("ffprobe, which reads songs' files, isn't installed.")
	}
	soon, stop := context.WithTimeout(ctx, wait)
	defer stop()
	found := make([]library.Place, len(paths))
	next := make(chan int)
	var readers sync.WaitGroup
	for range min(4, len(paths)) {
		readers.Go(func() {
			for i := range next {
				found[i] = read(soon, probe, paths[i], known[paths[i]])
			}
		})
	}
	for i := range paths {
		next <- i
	}
	close(next)
	readers.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	found = slices.DeleteFunc(found, func(p library.Place) bool { return p.Key == "" })
	if len(found) == 0 {
		return nil, ErrNone
	}
	return found, nil
}

// within are the songs in a folder and those inside it. Links are followed,
// each folder once.
func within(ctx context.Context, folder string, most int) ([]string, error) {
	var out []string
	var been []fs.FileInfo
	var walk func(folder string) error
	walk = func(folder string) error {
		info, err := os.Stat(folder)
		if err != nil || slices.ContainsFunc(been, func(o fs.FileInfo) bool { return os.SameFile(o, info) }) {
			return nil // what can't be opened is left out
		}
		been = append(been, info)
		entries, _ := os.ReadDir(folder)
		for _, e := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			path := filepath.Join(folder, e.Name())
			if strings.HasPrefix(e.Name(), ".") || !e.IsDir() && e.Type()&fs.ModeSymlink == 0 && !Song(path) {
				continue
			}
			info, err := os.Stat(path)
			switch {
			case err != nil:
			case info.IsDir():
				if err := walk(path); err != nil {
					return err
				}
			case info.Mode().IsRegular() && Song(path):
				if out = append(out, path); len(out) > most {
					return ErrTooMany
				}
			}
		}
		return nil
	}
	err := walk(folder)
	slices.SortFunc(out, inOrder)
	return out, err
}

// inOrder puts "2 …" before "10 …".
func inOrder(a, b string) int {
	for a != "" && b != "" {
		x, y := number(a), number(b)
		if x != "" && y != "" {
			p, q := strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
			if c := cmp.Or(cmp.Compare(len(p), len(q)), strings.Compare(p, q)); c != 0 {
				return c
			}
			a, b = a[len(x):], b[len(y):]
			continue
		}
		if a[0] != b[0] {
			break
		}
		a, b = a[1:], b[1:]
	}
	return strings.Compare(a, b)
}

func number(s string) string {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return s[:n]
}

// opens says that a file can be read at all.
func opens(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	_, err = f.Read(make([]byte, 1))
	return err == nil || err == io.EOF
}

// read is the song in a file, or nothing if it holds none. One that couldn't
// be looked at, not before ctx ended, or that is as it was known, is unread.
func read(ctx context.Context, probe, path, known string) library.Place {
	key := library.KeyOf(library.File, path)
	title, artist := named(path)
	p := library.Place{Key: key, Address: string(key), Title: title, Artist: artist}
	p.Stamp = stamp(path) // from before it is read: a change meanwhile shows
	unread := p
	unread.Unread = true
	if ctx.Err() != nil || known != "" && known == p.Stamp {
		return unread
	}
	// A file that names others leads nowhere: only files are opened, and none
	// that lists pieces elsewhere.
	cmd := exec.CommandContext(ctx, probe, "-v", "error", "-protocol_whitelist", "file", "-max_pixels", "16777216", "-select_streams", "a:0",
		"-show_entries", "stream=codec_type:format=duration:format_tags=title,artist:stream_tags=title,artist", "-of", "json", "file:"+path)
	childproc.Dies(cmd)
	cmd.WaitDelay = time.Second
	raw, err := cmd.Output()
	var f struct {
		Streams []struct {
			Tags map[string]string `json:"tags"`
		} `json:"streams"`
		Format struct {
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
	}
	if err != nil && (ctx.Err() != nil || cmd.ProcessState == nil || childproc.Cut(cmd.ProcessState) || !opens(path)) {
		return unread
	}
	if err != nil || json.Unmarshal(raw, &f) != nil || len(f.Streams) == 0 {
		return library.Place{}
	}
	tag := func(name string) string {
		for _, tags := range []map[string]string{f.Format.Tags, f.Streams[0].Tags} {
			for k, v := range tags {
				if strings.EqualFold(k, name) && strings.TrimSpace(v) != "" {
					return v
				}
			}
		}
		return ""
	}
	if t := library.Short(tag("title")); t != "" {
		p.Title, p.Artist = t, library.Short(tag("artist"))
	} else {
		p.Artist = cmp.Or(library.Short(tag("artist")), p.Artist)
	}
	if s, err := strconv.ParseFloat(f.Format.Duration, 64); err == nil && s > 0 && s < 1e7 {
		p.Length = time.Duration(s * float64(time.Second))
	}
	return p
}
