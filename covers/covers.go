// Package covers keeps songs' pictures on this computer, for a window to show.
// What comes from outside is taken apart here: a window only ever opens
// pictures this package drew itself.
package covers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"afloat/internal/childproc"
	"afloat/internal/programs"
	"afloat/library"
)

const (
	largest   = 1000       // pixels of a side, as kept
	mostBytes = 10 << 20   // of a picture from outside
	mostArea  = "36000000" // pixels that are taken apart
	Room      = 300 << 20  // bytes of all that is kept
	atOnce    = 4
	wait      = 20 * time.Second
	noneFor   = 30 * time.Minute // a song without a picture isn't asked again
	awayFor   = time.Minute      // nor a source that can't be reached
)

// ErrNone says that a song has no picture that can be shown.
var ErrNone = errors.New("no cover")

// drawFor is how long a picture may take to be drawn. A small one can be made
// to take hours.
var drawFor = 10 * time.Second

// from are the only places pictures are fetched from: SoundCloud's and
// YouTube's own.
var from = []string{"sndcdn.com", "ytimg.com", "googleusercontent.com"}

// Shelf is a folder of pictures. Its methods may be called at once.
type Shelf struct {
	// May says whether something may be fetched from a site; nil: it may.
	May func(site string) bool
	// Own brings a picture that a source of the listener's own has; ours is
	// false for one that isn't such.
	Own func(ctx context.Context, address string) (picture io.ReadCloser, ours bool, err error)

	folder string
	room   int64
	log    *slog.Logger
	client *http.Client
	slots  chan struct{}

	mu     sync.Mutex
	coming map[string]chan struct{} // being fetched
	until  map[string]time.Time     // not to be asked for before

	keep sync.Mutex // while something is put into the folder
	size int64      // of all that is there, at most
}

// New is the shelf at folder, which is made when it is needed.
func New(folder string, log *slog.Logger) *Shelf {
	return &Shelf{folder: folder, room: Room, log: log, slots: make(chan struct{}, atOnce), coming: map[string]chan struct{}{}, until: map[string]time.Time{}, size: Room,
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Path is the file of the picture of a song that lies at places, the wanted
// one first. It is fetched when it isn't there. It is a square JPEG picture.
func (s *Shelf) Path(ctx context.Context, places []library.Place) (string, error) {
	err := ErrNone
	for _, p := range places {
		source, version := pictureOf(p)
		if source == "" {
			continue
		}
		path, e := s.one(ctx, source, version)
		if e == nil {
			return path, nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if !errors.Is(e, ErrNone) {
			err = e
		}
	}
	return "", err
}

// Here is what Path answers, where nothing has to be fetched or waited for to
// know it; ok is false where something has.
func (s *Shelf) Here(places []library.Place) (path string, ok bool) {
	for _, p := range places {
		source, version := pictureOf(p)
		if source == "" {
			continue
		}
		name, path := s.named(source, version)
		if held(path) {
			return path, true
		}
		if !s.may(source) {
			continue
		}
		s.mu.Lock()
		until := s.until[name]
		s.mu.Unlock()
		if !time.Now().Before(until) {
			return "", false // a later place's picture would be another one
		}
	}
	return "", true
}

// pictureOf is where the picture of a song at p comes from, "" for nowhere, and
// for a file what tells one state of it and of the pictures beside it from another.
func pictureOf(p library.Place) (source, version string) {
	if p.Key.Source() != library.File {
		return p.Cover, ""
	}
	for _, path := range append([]string{p.Key.ID()}, beside(p.Key.ID())...) {
		if i, err := os.Stat(path); err == nil {
			version += fmt.Sprintln(i.ModTime().UnixNano(), i.Size(), path)
		}
	}
	return "file:" + p.Key.ID(), version
}

// named is what a picture is called, and the file it is kept in.
func (s *Shelf) named(source, version string) (name, path string) {
	sum := sha256.Sum256([]byte(source + "\n" + version))
	name = hex.EncodeToString(sum[:16])
	return name, filepath.Join(s.folder, name+".jpg")
}

// held says whether a picture is kept at path, and that it was looked at.
func held(path string) bool {
	i, err := os.Lstat(path)
	if err != nil || !i.Mode().IsRegular() || i.Size() == 0 {
		return false
	}
	now := time.Now()
	os.Chtimes(path, now, now) // the longest unused go first
	return true
}

func (s *Shelf) may(source string) bool {
	u, err := url.Parse(source)
	return s.May == nil || err != nil || u.Host == "" || s.May(u.Hostname())
}

func (s *Shelf) one(ctx context.Context, source, version string) (string, error) {
	name, path := s.named(source, version)
	for {
		if held(path) {
			return path, nil
		}
		if !s.may(source) {
			return "", ErrNone // what is here already is shown
		}
		s.mu.Lock()
		if until, ok := s.until[name]; ok {
			if time.Now().Before(until) {
				s.mu.Unlock()
				return "", ErrNone
			}
			delete(s.until, name)
		}
		other, busy := s.coming[name]
		if !busy {
			s.coming[name] = make(chan struct{})
		}
		s.mu.Unlock()
		if !busy {
			break
		}
		select {
		case <-other:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	err := s.bring(ctx, source, path)
	s.mu.Lock()
	defer s.mu.Unlock()
	close(s.coming[name])
	delete(s.coming, name)
	switch {
	case err == nil:
		return path, nil
	case ctx.Err() != nil:
		return "", ctx.Err()
	case errors.Is(err, ErrNone):
		s.until[name] = time.Now().Add(noneFor)
	default:
		s.until[name] = time.Now().Add(awayFor)
		s.log.Info("a cover could not be read", "err", err)
	}
	return "", err
}

// bring fetches a picture, draws it anew and puts it at path.
func (s *Shelf) bring(ctx context.Context, source, path string) error {
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	case <-ctx.Done():
		return ctx.Err()
	}
	ctx, stop := context.WithTimeout(ctx, wait)
	defer stop()
	drawn, err := s.picture(ctx, source)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.folder, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.folder, "*.part")
	if err != nil {
		return err
	}
	_, err = tmp.Write(drawn)
	if err = errors.Join(err, tmp.Close()); err == nil {
		s.keep.Lock()
		defer s.keep.Unlock()
		if s.size += int64(len(drawn)); s.size > s.room {
			s.size = s.tidy(s.room*9/10-int64(len(drawn))) + int64(len(drawn))
		}
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// picture is the picture at source, drawn anew.
func (s *Shelf) picture(ctx context.Context, source string) ([]byte, error) {
	if song, ok := strings.CutPrefix(source, "file:"); ok {
		for _, path := range append([]string{song}, beside(song)...) {
			i, err := os.Stat(path)
			if err != nil || !i.Mode().IsRegular() || path != song && i.Size() > mostBytes {
				continue
			}
			var raw []byte
			if path != song {
				if raw, err = os.ReadFile(path); err != nil || len(raw) == 0 {
					continue
				}
				path = ""
			}
			if drawn, err := draw(ctx, path, raw, 1); !errors.Is(err, ErrNone) {
				return drawn, err
			}
		}
		return nil, ErrNone
	}
	raw, err := s.bringOwn(ctx, source)
	if raw == nil && err == nil {
		raw, err = s.fetch(ctx, source)
	}
	if err == nil {
		return draw(ctx, "", raw, 1)
	}
	// An old video has only a smaller still, with bars above and below.
	if small, ok := strings.CutSuffix(source, "/hq720.jpg"); ok && errors.Is(err, ErrNone) {
		if raw, err = s.fetch(ctx, small+"/hqdefault.jpg"); err == nil {
			return draw(ctx, "", raw, .75)
		}
	}
	return nil, err
}

// bringOwn is a picture that Own has, or nothing at all.
func (s *Shelf) bringOwn(ctx context.Context, address string) ([]byte, error) {
	if s.Own == nil {
		return nil, nil
	}
	body, ours, err := s.Own(ctx, address)
	if !ours || err != nil {
		return nil, err
	}
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, mostBytes+1))
	if err == nil && (len(raw) == 0 || len(raw) > mostBytes) {
		err = ErrNone
	}
	return raw, err
}

func (s *Shelf) fetch(ctx context.Context, address string) ([]byte, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !slices.ContainsFunc(from, func(h string) bool { return strings.HasSuffix("."+u.Hostname(), "."+h) }) {
		return nil, ErrNone
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, ErrNone
	}
	resp, err := s.client.Do(r)
	if err != nil {
		if e := (*url.Error)(nil); errors.As(err, &e) { // the address isn't for the log
			err = e.Err
		}
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
		return nil, errors.New(resp.Status)
	case resp.StatusCode != http.StatusOK:
		return nil, ErrNone
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, mostBytes+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > mostBytes {
		return nil, ErrNone
	}
	return raw, nil
}

// beside are the names a picture next to a song has, the likeliest first.
func beside(song string) (paths []string) {
	for _, name := range []string{"cover", "folder", "front", "album"} {
		for _, name := range []string{name, strings.ToUpper(name[:1]) + name[1:], strings.ToUpper(name)} {
			for _, ext := range []string{".jpg", ".jpeg", ".png", ".JPG", ".JPEG", ".PNG"} {
				paths = append(paths, filepath.Join(filepath.Dir(song), name+ext))
			}
		}
	}
	return paths
}

// draw takes a picture apart, one in a file or raw, and draws its middle anew:
// a square no larger than it is shown, of its height only a part, black where
// one sees through. ffmpeg takes it apart, a process that can be ended:
// nobody knows how long a stranger's picture takes.
func draw(ctx context.Context, file string, raw []byte, part float64) ([]byte, error) {
	in := []string{"-i", "file:" + file}
	if file == "" {
		switch {
		case bytes.HasPrefix(raw, []byte("\xff\xd8\xff")):
			in = []string{"-f", "jpeg_pipe", "-i", "pipe:0"}
		case bytes.HasPrefix(raw, []byte("\x89PNG\r\n")):
			in = []string{"-f", "png_pipe", "-i", "pipe:0"}
		case len(raw) > 12 && string(raw[:4]) == "RIFF" && string(raw[8:12]) == "WEBP": // of some home servers
			in = []string{"-f", "webp_pipe", "-i", "pipe:0"}
		default:
			return nil, ErrNone
		}
	}
	own, stop := context.WithTimeout(ctx, drawFor)
	defer stop()
	args := append([]string{"-nostdin", "-v", "error", "-err_detect", "explode", "-threads", "1", "-max_pixels", mostArea, "-protocol_whitelist", "file,pipe"}, in...)
	side := fmt.Sprintf("min(iw,trunc(ih*%g))", part)
	args = append(args, "-map", "0:v:0", "-frames:v", "1", "-vf", fmt.Sprintf("crop='%s':'%s':exact=1,scale='min(iw,%d)':'min(ih,%d)':flags=area,format=gbrap,premultiply=inplace=1,format=rgb24", side, side, largest, largest),
		"-f", "rawvideo", "pipe:1")
	program, err := programs.Find("ffmpeg")
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(own, program, args...)
	childproc.Dies(cmd)
	cmd.WaitDelay = time.Second
	if file == "" {
		cmd.Stdin = bytes.NewReader(raw)
	}
	drawn, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if errors.Is(err, exec.ErrNotFound) {
		return nil, err
	}
	n := int(math.Sqrt(float64(len(drawn) / 3)))
	if err != nil || n == 0 || n > largest || n*n*3 != len(drawn) {
		return nil, ErrNone
	}
	square := image.NewRGBA(image.Rect(0, 0, n, n))
	for i := range n * n {
		copy(square.Pix[4*i:], drawn[3*i:3*i+3])
		square.Pix[4*i+3] = 255
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, square, &jpeg.Options{Quality: 92}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// What is the shelf's own by its name: a picture, and one being written.
var (
	ownName = regexp.MustCompile(`^[0-9a-f]{32}\.jpg$`)
	ownPart = regexp.MustCompile(`^[0-9]+\.part$`)
)

// tidy makes room, so that no more than most is left, and says how much is.
// What wasn't looked at for longest goes, and what an earlier run left
// unfinished.
func (s *Shelf) tidy(most int64) (size int64) {
	entries, err := os.ReadDir(s.folder)
	if err != nil {
		return 0
	}
	var kept []fs.FileInfo
	for _, e := range entries {
		i, err := e.Info()
		if err != nil || !i.Mode().IsRegular() {
			continue
		}
		switch {
		case ownPart.MatchString(e.Name()):
			if time.Since(i.ModTime()) > time.Hour {
				os.Remove(filepath.Join(s.folder, e.Name()))
			}
		case ownName.MatchString(e.Name()):
			kept = append(kept, i)
			size += i.Size()
		}
	}
	slices.SortFunc(kept, func(a, b fs.FileInfo) int { return a.ModTime().Compare(b.ModTime()) })
	for _, i := range kept {
		if size <= most {
			break
		}
		if os.Remove(filepath.Join(s.folder, i.Name())) == nil {
			size -= i.Size()
		}
	}
	return size
}
