package homeserver

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"afloat/source"
)

// raw asks for a song's sound or a cover as it is. The answer is no refusal
// put in its place.
func (c *Client) raw(ctx context.Context, where, span string) (*http.Response, error) {
	n, what, id, ok := takes(where)
	if !ok {
		return nil, errNone
	}
	r, direct, its, end, err := c.server(ctx)
	if err != nil {
		return nil, err
	}
	if r.Number != n {
		end()
		return nil, errNone
	}
	endpoint, with := "stream", url.Values{"id": {id}, "format": {"raw"}}
	if what == "cover" {
		endpoint, with = "getCoverArt", url.Values{"id": {id}, "size": {"1000"}}
	}
	var resp *http.Response
	if err = c.still(its, direct, r); err == nil {
		resp, err = request(its, direct, r, endpoint, with, span)
	}
	if err == nil {
		resp.Body = &ending{resp.Body, end}
		kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusResetContent ||
			resp.ContentLength == 0 || !mediaType(kind) {
			said, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
			err = refusal(said)
		}
	}
	if err != nil {
		end()
		if ctx.Err() == nil && errors.Is(err, context.Canceled) {
			return nil, errNone
		}
		if errors.Is(err, errRange) {
			return nil, err
		}
		return nil, c.learned(r, endpoint, err)
	}
	return resp, nil
}

// A server can label a raw file by its container or just send bytes.
func mediaType(kind string) bool {
	switch kind {
	case "", "application/octet-stream", "binary/octet-stream", "application/ogg", "application/mp4", "application/x-flac", "application/flac", "application/x-matroska", "application/x-mpegurl", "application/vnd.apple.mpegurl":
		return true
	}
	return strings.HasPrefix(kind, "audio/") || strings.HasPrefix(kind, "video/") || strings.HasPrefix(kind, "image/")
}

type ending struct {
	io.ReadCloser
	end context.CancelFunc
}

// stall is how long the server may send nothing in the middle of a song.
var stall = 15 * time.Second

// Read ends the answer if nothing comes for that long. How long whoever reads
// takes between two reads doesn't matter.
func (e *ending) Read(b []byte) (int, error) {
	late := time.AfterFunc(stall, e.end)
	n, err := e.ReadCloser.Read(b)
	if !late.Stop() && err != nil && err != io.EOF {
		err = errAway
	}
	return n, err
}

func (e *ending) Close() error { defer e.end(); return e.ReadCloser.Close() }

// Cover is a picture by its address.
func (c *Client) Cover(ctx context.Context, where string) (io.ReadCloser, error) {
	resp, err := c.raw(ctx, where, "")
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// Relay gives a decoder the songs of the server by an address on this
// computer, as it can ask for the parts of a file it needs, whatever its
// format. The address is good for one song and until it is let go, can't be
// guessed, and says nothing of the server.
type Relay struct {
	c    *Client
	door net.Listener
	srv  *http.Server

	mu   sync.Mutex
	open map[string]*lent
}

type lent struct {
	ctx   context.Context
	where string
	err   error // of the last answer that failed
}

// Relay opens it.
func (c *Client) Relay() (*Relay, error) {
	door, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, errors.New("no address of this computer's own is free")
	}
	r := &Relay{c: c, door: door, open: map[string]*lent{}}
	r.srv = &http.Server{Handler: r, ReadHeaderTimeout: 10 * time.Second, MaxHeaderBytes: 16 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	go r.srv.Serve(door)
	return r, nil
}

// Close ends it, with all that is under way.
func (r *Relay) Close() error { return r.srv.Close() }

// Lend gives an address for a song, till ctx ends. failed says why nothing
// came from it, if that is known.
func (r *Relay) Lend(ctx context.Context, where string) (address string, failed func() error, err error) {
	if _, what, _, ok := takes(where); !ok || what != "song" {
		return "", nil, errMissing
	}
	secret := make([]byte, 24)
	rand.Read(secret)
	name, l := hex.EncodeToString(secret), &lent{ctx: ctx, where: where}
	r.mu.Lock()
	r.open[name] = l
	r.mu.Unlock()
	context.AfterFunc(ctx, func() {
		r.mu.Lock()
		delete(r.open, name)
		r.mu.Unlock()
	})
	return "http://" + r.door.Addr().String() + "/" + name, func() error { r.mu.Lock(); defer r.mu.Unlock(); return l.err }, nil
}

// ServeHTTP answers a decoder: the bytes it wants of the song.
func (r *Relay) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	l := r.open[strings.TrimPrefix(req.URL.Path, "/")]
	r.mu.Unlock()
	if l == nil || req.Method != http.MethodGet && req.Method != http.MethodHead || req.Host != r.door.Addr().String() {
		http.NotFound(w, req)
		return
	}
	ctx, stop := context.WithCancel(req.Context())
	defer stop()
	defer context.AfterFunc(l.ctx, stop)()
	from, to, ok := span(req.Header.Get("Range"))
	if !ok {
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	r.give(ctx, w, l, from, to)
}

// give writes a song from byte from up to to (-1: to its end). A connection
// that breaks off is taken up again where it was.
func (r *Relay) give(ctx context.Context, w http.ResponseWriter, l *lent, from, to int64) {
	began, tries := false, 0
	var last error
	for {
		want := ""
		if from > 0 || to >= 0 {
			want = "bytes=" + strconv.FormatInt(from, 10) + "-"
			if to >= 0 {
				want += strconv.FormatInt(to, 10)
			}
		}
		resp, err := r.c.raw(ctx, l.where, want)
		if err == nil && from > 0 && (resp.StatusCode != http.StatusPartialContent || start(resp) != from) {
			resp.Body.Close()
			err = source.Fail(source.Odd, "The server can't play from the middle of this song.")
		}
		if err == nil {
			if last != nil { // it goes on: nothing is wrong any more
				r.mu.Lock()
				if l.err == last {
					l.err = nil
				}
				r.mu.Unlock()
			}
			if !began {
				began = true
				for _, h := range []string{"Content-Type", "Content-Length", "Content-Range"} {
					if v := resp.Header.Get(h); v != "" {
						w.Header().Set(h, v)
					}
				}
				if resp.StatusCode == http.StatusPartialContent || resp.Header.Get("Accept-Ranges") == "bytes" {
					w.Header().Set("Accept-Ranges", "bytes")
				}
				w.WriteHeader(resp.StatusCode)
			}
			var n int64
			var gone bool
			n, gone, err = pour(w, resp.Body)
			resp.Body.Close()
			if from += n; n > 0 {
				tries = 0
			}
			if err == nil || gone {
				return
			}
			if errors.Is(err, errAway) { // it was waited for long enough
				tries += 2
			}
			err = trouble(ctx, err)
		}
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errRange) {
			if !began {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			}
			return
		}
		r.mu.Lock()
		l.err, last = err, err
		r.mu.Unlock()
		if tries++; tries > 4 || !source.Soon(err) {
			break
		}
		select {
		case <-time.After(again << tries):
		case <-ctx.Done():
			return
		}
	}
	if !began {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	panic(http.ErrAbortHandler) // so that it isn't taken for the song's end
}

// again is the first pause before a server is asked anew, doubled each time.
var again = 250 * time.Millisecond

// pour copies a body. gone: the one who reads is.
func pour(w http.ResponseWriter, body io.Reader) (n int64, gone bool, err error) {
	buf := make([]byte, 64<<10)
	for {
		m, err := body.Read(buf)
		if m > 0 {
			if _, e := w.Write(buf[:m]); e != nil {
				return n, true, nil
			}
			n += int64(m)
		}
		if err == io.EOF {
			return n, false, nil
		}
		if err != nil {
			return n, false, err
		}
	}
}

// span is what a Range header asks for: one part, by where it begins.
func span(h string) (from, to int64, ok bool) {
	if h == "" {
		return 0, -1, true
	}
	h, is := strings.CutPrefix(h, "bytes=")
	a, b, dash := strings.Cut(h, "-")
	from, err := strconv.ParseInt(a, 10, 64)
	if !is || !dash || err != nil || from < 0 {
		return 0, 0, false
	}
	if to = -1; b != "" {
		if to, err = strconv.ParseInt(b, 10, 64); err != nil || to < from {
			return 0, 0, false
		}
	}
	return from, to, true
}

// start is where a partial answer begins, or -1.
func start(resp *http.Response) int64 {
	h, _ := strings.CutPrefix(resp.Header.Get("Content-Range"), "bytes ")
	a, _, _ := strings.Cut(h, "-")
	if n, err := strconv.ParseInt(a, 10, 64); err == nil {
		return n
	}
	return -1
}
