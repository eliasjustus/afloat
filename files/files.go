// Package files reads the songs in files on this computer.
package files

import (
	"bytes"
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
		if paths, _, err = within(ctx, path, Most); err != nil {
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
func within(ctx context.Context, folder string, most int) (out, away []string, err error) { // away: what couldn't be looked into
	var been []fs.FileInfo
	var walk func(folder string) error
	walk = func(folder string) error {
		info, err := os.Stat(folder)
		if err != nil {
			away = append(away, folder)
			return nil
		}
		if slices.ContainsFunc(been, func(o fs.FileInfo) bool { return os.SameFile(o, info) }) {
			return nil
		}
		been = append(been, info)
		entries, err := os.ReadDir(folder)
		if err != nil {
			away = append(away, folder)
		}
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
			case err != nil: // a link to a drive that isn't there, say
				away = append(away, path)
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
	err = walk(folder)
	slices.SortFunc(out, inOrder)
	return out, away, err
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

// mostTold is the most that is taken of what ffprobe says of a song.
const mostTold = 1 << 20

// some takes no more than that, which ends ffprobe.
type some struct {
	is   bytes.Buffer // not embedded: it would be filled past Write
	more bool
}

func (s *some) Write(b []byte) (int, error) {
	if s.more = s.more || s.is.Len()+len(b) > mostTold; s.more {
		return 0, io.ErrShortWrite
	}
	return s.is.Write(b)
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
	if s, ok := own(ctx, path); ok {
		return with(p, s)
	}
	return asked(ctx, probe, path, p)
}

// asked is what ffprobe says of the file at path.
func asked(ctx context.Context, probe, path string, p library.Place) library.Place {
	unread := p
	unread.Unread = true
	// A file that names others leads nowhere: only files are opened, and none
	// that lists pieces elsewhere.
	cmd := exec.CommandContext(ctx, probe, "-v", "error", "-protocol_whitelist", "file", "-max_pixels", "16777216", "-select_streams", "a:0",
		"-show_entries", "stream=codec_type:format=duration:format_tags=title,artist:stream_tags=title,artist", "-of", "json", "file:"+path)
	childproc.Dies(cmd)
	cmd.WaitDelay = time.Second
	var answer some
	cmd.Stdout = &answer
	err := cmd.Run()
	if answer.more { // a title as long as a book: what it is called will do
		return p
	}
	raw := answer.is.Bytes()
	var f struct {
		Streams []struct {
			Tags map[string]string `json:"tags"`
		} `json:"streams"`
		Format struct {
			Duration string            `json:"duration"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
	}
	if err != nil && (ctx.Err() != nil || cmd.ProcessState == nil || childproc.Cut(cmd.ProcessState) || len(raw) == 0 || !opens(path)) { // one that ran says at least "{}"; else it is broken itself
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
	it := said{title: tag("title"), artist: tag("artist")}
	if s, err := strconv.ParseFloat(f.Format.Duration, 64); err == nil && s > 0 && s < 1e7 {
		it.length = time.Duration(s * float64(time.Second))
	}
	return with(p, it)
}

// with is the place with what its file says.
func with(p library.Place, s said) library.Place {
	if t := library.Short(s.title); t != "" {
		p.Title, p.Artist = t, library.Short(s.artist)
	} else {
		p.Artist = cmp.Or(library.Short(s.artist), p.Artist)
	}
	p.Length = s.length
	return p
}
