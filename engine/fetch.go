package engine

// Fetching a stream for the own backend: Afloat requests the playlist, the
// header piece and the pieces (HLS), or a progressive file by ranges, over
// kept connections, and writes the bytes in order to the decoder's input.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"afloat/internal/alive"
)

const (
	netTimeout = 15 * time.Second // the longest one network wait may take
	rangeBlock = 256 << 10        // a progressive file's ranges; also the decoder's input pipe
	smallLimit = 16 << 20         // the most a playlist, key or encrypted piece may hold
	drainLimit = 1 << 20          // the most of a stopped request read to keep its connection
	maxPieces  = 20000            // the most pieces a playlist may list
	readWait   = netTimeout       // the longest one network read of a body may wait
)

var (
	// retryWait is the pause before a failed request is asked again (not
	// a refused one, which is looked up afresh). Tests shorten it.
	retryWait = time.Second
	// lingerWait is the longest a stopped request is read for. Tests
	// shorten it.
	lingerWait = 2 * time.Second
)

// piece is one HLS piece: address, byte range (n < 0: all), where it starts
// in the track, its AES-128 key (nil: none) and the header piece in force
// for it (nil: none), which pieces under the same EXT-X-MAP share.
type piece struct {
	address string
	off, n  int64
	start   time.Duration
	key     *hlsKey
	init    *piece
}

type hlsKey struct {
	address string
	iv      [16]byte
}

// statusError is a server's refusal of a request; refusals are looked up
// afresh.
type statusError int

func (e statusError) Error() string {
	return fmt.Sprintf("stream: HTTP error %d %s", int(e), http.StatusText(int(e)))
}

// reason: an address that ran out (403, 404, 410) is no refusal of the song.
func (e statusError) reason() Why {
	switch {
	case e == http.StatusTooManyRequests:
		return Limited
	case e == http.StatusForbidden, e == http.StatusNotFound, e == http.StatusGone, e == http.StatusRequestTimeout, e/100 == 5:
		return Passing
	}
	return Unclear
}

func isRefusal(err error) bool { var s statusError; return errors.As(err, &s) }

var (
	errDecoderGone = errors.New("the decoder stopped reading")
	errRedirect    = errors.New("stream: redirected to an address not allowed")
	errChanged     = errors.New("stream playlist: changed on a fresh lookup")
	// errAtEnd: a feed entered by bytes ran to the end of the data; a run
	// that then gives no sound opened at or past the end.
	errAtEnd = errors.New("stream: at the end of the data")
)

// netError is err as a fixed diagnostic: nothing of Go's text, which may quote
// an address, reaches it.
func netError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, errRedirect) {
		return errRedirect
	}
	var dns *net.DNSError
	var ne net.Error
	for _, c := range []struct {
		is   bool
		text string
	}{
		{errors.As(err, &dns), "stream: name resolution failed"},
		{errors.Is(err, os.ErrDeadlineExceeded) || errors.As(err, &ne) && ne.Timeout(), "stream: the network timed out"},
		{errors.Is(err, errRefused), "stream: connection refused"},
		{errors.Is(err, errReset), "stream: connection reset"},
		{errors.Is(err, errNetAway), "stream: network is unreachable"},
		{errors.Is(err, errHostAway), "stream: no route to host"},
		{errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF), "stream: the connection was cut (remote end closed connection)"},
	} {
		if c.is {
			return Fail(Passing, c.text)
		}
	}
	return Fail(Passing, "stream: the request failed")
}

type srcKey struct{}

// newClient keeps connections, takes a proxy from the environment, and
// follows a redirect only to an allowed address, with the credentials that
// belong there.
func newClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ForceAttemptHTTP2: true, HTTP2: alive.HTTP2,
			MaxIdleConnsPerHost: 2, IdleConnTimeout: 90 * time.Second, ResponseHeaderTimeout: netTimeout,
			TLSHandshakeTimeout: netTimeout, DialContext: (&net.Dialer{Timeout: netTimeout}).DialContext},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			src, _ := req.Context().Value(srcKey{}).(*source)
			if len(via) >= 10 || src == nil || !allowed(src, req.URL) {
				return errRedirect
			}
			credentials(src, req)
			return nil
		},
	}
}

// allowed: http(s) only, https only for an own lookup's stream.
func allowed(src *source, u *url.URL) bool {
	return u.Host != "" && u.User == nil && (u.Scheme == "https" || u.Scheme == "http" && !src.own)
}

// credentials is the one rule for every request, the first, a playlist's
// references and each redirect: yt-dlp's headers go only to the scheme,
// host and port of the address yt-dlp gave, its cookies only where their
// domain and path match; no Referer. The Range is the feeder's own and
// stays.
func credentials(src *source, req *http.Request) {
	for name := range src.header {
		req.Header.Del(name)
	}
	req.Header.Del("Cookie")
	req.Header.Del("Referer")
	if u, err := url.Parse(src.address); err == nil && sameOrigin(u, req.URL) {
		for name, values := range src.header {
			req.Header[name] = values
		}
	}
	if line := cookieLine(src.cookies, req.URL); line != "" {
		req.Header.Set("Cookie", line)
	}
}

// sameOrigin: a and b have the same scheme, host (canonHost; never for a
// host without a canonical form) and port.
func sameOrigin(a, b *url.URL) bool {
	port := func(u *url.URL) string {
		if p := u.Port(); p != "" {
			return p
		}
		return map[string]string{"http": "80", "https": "443"}[strings.ToLower(u.Scheme)]
	}
	ha, oka := canonHost(a.Hostname())
	hb, okb := canonHost(b.Hostname())
	return oka && okb && ha == hb && strings.EqualFold(a.Scheme, b.Scheme) && port(a) == port(b)
}

// get requests address, bytes from..to (to < 0: to the end). A partial
// answer is taken only for the range asked, and gives exactly the bytes its
// Content-Range names, a body cut short failing as a cut connection; a
// whole one (200) is the file from its start, for the caller to skip.
func (b *backend) get(ctx context.Context, src *source, address string, from, to int64) (*http.Response, error) {
	u, err := url.Parse(address)
	if err != nil || !allowed(src, u) {
		return nil, errors.New("stream: an address not allowed")
	}
	req, _ := http.NewRequestWithContext(context.WithValue(ctx, srcKey{}, src), http.MethodGet, u.String(), nil)
	credentials(src, req)
	ranged := to >= 0 || from > 0
	if to >= 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", from, to))
	} else if from > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", from))
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, netError(ctx, err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
		return resp, nil
	case http.StatusPartialContent:
		if n, ok := partial(resp, from, to); ranged && ok {
			resp.Body = struct {
				io.Reader
				io.Closer
			}{&exactly{resp.Body, n}, resp.Body}
			return resp, nil
		}
		resp.Body.Close()
		return nil, errors.New("stream: a partial answer not asked for")
	}
	resp.Body.Close()
	b.heed(statusError(resp.StatusCode))
	return nil, statusError(resp.StatusCode)
}

// partial checks a partial answer's Content-Range against the range asked
// and gives its length: it starts at from; it ends at to, or where the file
// ends when the size is given (a range to the end: at the end), or, the
// size not given, before to.
func partial(resp *http.Response, from, to int64) (int64, bool) {
	r, ok := strings.CutPrefix(resp.Header.Get("Content-Range"), "bytes ")
	span, size, _ := strings.Cut(r, "/")
	first, last, _ := strings.Cut(span, "-")
	x, err1 := strconv.ParseInt(first, 10, 64)
	y, err2 := strconv.ParseInt(last, 10, 64)
	if !ok || err1 != nil || err2 != nil || x != from || y < x || to >= 0 && y > to {
		return 0, false
	}
	if size != "*" {
		total, err := strconv.ParseInt(size, 10, 64)
		if end := total - 1; err != nil || y > end || to < 0 && y != end || to >= 0 && y != min(to, end) {
			return 0, false
		}
	}
	return y - x + 1, true
}

// exactly reads n bytes of r: an end before them is a cut.
type exactly struct {
	r io.Reader
	n int64
}

func (e *exactly) Read(p []byte) (int, error) {
	if e.n <= 0 {
		return 0, io.EOF
	}
	m, err := e.r.Read(p[:min(int64(len(p)), e.n)])
	if e.n -= int64(m); err == io.EOF && e.n > 0 {
		err = io.ErrUnexpectedEOF
	}
	return m, err
}

// fetch is get for a small body: what was asked of it, at most smallLimit
// bytes, read and closed; of a whole answer to a range only the range is
// read, and a range is all there or fails.
func (b *backend) fetch(ctx context.Context, src *source, address string, from, to int64) ([]byte, *http.Response, error) {
	rctx, cancel := context.WithTimeout(ctx, 4*netTimeout)
	defer cancel()
	resp, err := b.get(rctx, src, address, from, to)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	limit := int64(smallLimit + 1)
	if to >= 0 {
		limit = min(limit, to-from+1)
	}
	if resp.StatusCode == http.StatusOK && from > 0 {
		if _, err := io.CopyN(io.Discard, resp.Body, from); err != nil {
			return nil, nil, netError(rctx, err)
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, nil, netError(rctx, err)
	}
	if len(body) > smallLimit {
		return nil, nil, errors.New("stream: a piece too large")
	}
	if to >= 0 && int64(len(body)) != to-from+1 {
		return nil, nil, errors.New("stream: a piece cut short")
	}
	return body, resp, nil
}

// lingering is ctx for a request whose body is copied: it ends lingerWait
// after ctx, so that a request under way may finish and keep its
// connection, but not for longer.
func lingering(ctx context.Context) (context.Context, context.CancelFunc) {
	l, cancel := context.WithCancel(context.WithoutCancel(ctx))
	stop := context.AfterFunc(ctx, func() { time.AfterFunc(lingerWait, cancel) })
	return l, func() { stop(); cancel() }
}

// copyBody writes resp's body from byte skip on to w and closes it. Only
// bytes sent to the decoder count in *n, even if a read fails during skip.
// A read may wait readWait, a write as long as the decoder takes. The
// timer runs only while a read waits. Once ctx ends or the decoder stops
// reading, the rest is read and dropped, at most drainLimit bytes for at
// most lingerWait in all, to keep the connection.
func copyBody(ctx context.Context, w io.Writer, resp *http.Response, skip int64, n *int64) error {
	defer resp.Body.Close()
	var mu sync.Mutex
	draining, timedOut := false, false
	wait := cmp.Or(commands(ctx).readWait, readWait)
	stall := time.AfterFunc(wait, func() {
		mu.Lock()
		timedOut = !draining
		mu.Unlock()
		resp.Body.Close()
	})
	defer stall.Stop()
	drain := func() {
		mu.Lock()
		if !draining {
			draining = true
			stall.Reset(lingerWait)
		}
		mu.Unlock()
	}
	defer context.AfterFunc(ctx, drain)()
	var gone error
	buf := make([]byte, 32<<10)
	for dropped := int64(0); dropped < drainLimit; {
		mu.Lock()
		if !draining {
			stall.Reset(wait)
		}
		mu.Unlock()
		m, err := resp.Body.Read(buf)
		mu.Lock()
		d := draining
		if !d {
			stall.Stop() // a write may wait for the decoder as long as it takes
		}
		mu.Unlock()
		if d {
			dropped += int64(m)
		} else {
			k := min(skip, int64(m))
			skip -= k
			written, werr := w.Write(buf[k:m])
			*n += int64(written)
			if werr != nil {
				gone = errDecoderGone
				drain()
			}
		}
		if err == nil {
			continue
		}
		mu.Lock()
		late := timedOut
		mu.Unlock()
		switch {
		case gone != nil:
			return gone
		case ctx.Err() != nil:
			return ctx.Err()
		case err == io.EOF && skip == 0:
			return nil
		case late:
			return Fail(Passing, "stream: the network timed out")
		}
		return netError(ctx, err)
	}
	if gone != nil {
		return gone
	}
	return ctx.Err()
}

// playlist reads src's HLS playlist; a master playlist's first audio
// variant is read in its place.
func (b *backend) playlist(ctx context.Context, src *source) error {
	address := src.address
	for depth := 0; address != ""; depth++ {
		body, resp, err := b.fetch(ctx, src, address, 0, -1)
		if err != nil {
			return err
		}
		if address, err = parsePlaylist(src, string(body), resp.Request.URL); err != nil {
			return err
		}
		if depth > 0 && address != "" {
			return errors.New("stream playlist: a form not understood")
		}
	}
	if len(src.pieces) == 0 {
		return errors.New("stream playlist: no pieces")
	}
	return nil
}

// parsePlaylist reads a media playlist into src (its pieces, their places,
// byte ranges and keys, the header piece, the length when none is known),
// or gives a master playlist's first audio variant: an audio rendition,
// else the first variant stream. Addresses are resolved against base, the
// playlist's address after redirects.
func parsePlaylist(src *source, text string, base *url.URL) (variant string, err error) {
	if !strings.HasPrefix(strings.TrimPrefix(text, "\xef\xbb\xbf"), "#EXTM3U") {
		return "", errors.New("stream playlist: not a playlist")
	}
	bad := errors.New("stream playlist: a form not understood")
	tooLong := errors.New("stream playlist: too long")
	total := 0 // bytes of resolved addresses
	resolve := func(ref string) string {
		u, uerr := base.Parse(ref)
		if uerr != nil || ref == "" || !allowed(src, u) {
			err = errors.New("stream playlist: an address not allowed")
			return ""
		}
		if total += len(u.String()); total > smallLimit {
			err = tooLong
		}
		return u.String()
	}
	// fits: a range's end within int64.
	fits := func(p piece) bool { return p.n < 0 || p.off <= math.MaxInt64-p.n }
	var at, next time.Duration
	var seq, rangeN, rangeOff int64 = 0, -1, 0
	var key *hlsKey
	var iv *[16]byte
	var init *piece
	ends := map[string]int64{}
	stream, whole := false, false
	src.pieces = nil
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		tag, value, _ := strings.Cut(line, ":")
		a := parseAttrs(value)
		switch {
		case tag == "#EXT-X-MEDIA" && a["TYPE"] == "AUDIO" && a["URI"] != "" && variant == "":
			variant = resolve(a["URI"])
		case tag == "#EXT-X-STREAM-INF":
			stream = true
		case tag == "#EXT-X-ENDLIST", tag == "#EXT-X-PLAYLIST-TYPE" && value == "VOD":
			whole = true
		case tag == "#EXT-X-MEDIA-SEQUENCE":
			seq, _ = strconv.ParseInt(value, 10, 64)
		case tag == "#EXTINF":
			v, _, _ := strings.Cut(value, ",")
			f, perr := strconv.ParseFloat(v, 64)
			if perr != nil || f < 0 || f > 3600 {
				return "", bad
			}
			next = time.Duration(f * float64(time.Second))
		case tag == "#EXT-X-BYTERANGE":
			rangeN, rangeOff, err = parseRange(value, -1)
		case tag == "#EXT-X-MAP":
			p := piece{address: resolve(a["URI"]), n: -1}
			if r, ok := a["BYTERANGE"]; ok && err == nil {
				p.n, p.off, err = parseRange(r, 0)
			}
			if !fits(p) {
				return "", bad
			}
			if key != nil { // encrypted with the key in force, and its IV
				if iv == nil {
					return "", errors.New("stream playlist: an encrypted header piece without its IV")
				}
				k := *key
				k.iv = *iv
				p.key = &k
			}
			// The header in force named again is the same header: the feed
			// neither sends it twice nor starts a decoder afresh on it.
			sameKey := p.key == nil && (init == nil || init.key == nil) || p.key != nil && init != nil && init.key != nil && *p.key == *init.key
			if init == nil || p.address != init.address || p.off != init.off || p.n != init.n || !sameKey {
				init = &p
			}
		case tag == "#EXT-X-KEY" && a["METHOD"] == "NONE":
			key = nil
		case tag == "#EXT-X-KEY" && a["METHOD"] == "AES-128":
			key, iv = &hlsKey{address: resolve(a["URI"])}, nil
			if v := a["IV"]; v != "" {
				raw, herr := hex.DecodeString(v[min(2, len(v)):])
				if herr != nil || len(raw) != 16 {
					return "", bad
				}
				iv = (*[16]byte)(raw)
			}
		case tag == "#EXT-X-KEY":
			return "", Fail(Locked, "stream playlist: encrypted-only pieces are not played")
		case line != "" && !strings.HasPrefix(line, "#") && stream:
			if stream = false; variant == "" {
				variant = resolve(line)
			}
		case line != "" && !strings.HasPrefix(line, "#"):
			p := piece{address: resolve(line), n: rangeN, off: rangeOff, start: at, init: init}
			if rangeOff < 0 { // continues the last range of the same file
				p.off = ends[p.address]
			}
			if !fits(p) {
				return "", bad
			}
			if len(src.pieces) >= maxPieces {
				return "", tooLong
			}
			ends[p.address] = p.off + max(p.n, 0)
			if key != nil {
				k := *key
				if iv != nil {
					k.iv = *iv
				} else {
					binary.BigEndian.PutUint64(k.iv[8:], uint64(seq))
				}
				p.key = &k
			}
			src.pieces = append(src.pieces, p)
			at, seq, rangeN, rangeOff = at+next, seq+1, -1, 0
		}
		if err != nil {
			return "", err
		}
	}
	if variant == "" && src.length <= 0 {
		if !whole { // it names a few pieces at a time, and nobody knows its length
			return "", Fail(Refused, "a live stream, which Afloat doesn't play")
		}
		src.length = at
	}
	return variant, nil
}

// parseRange reads "n[@o]"; without o the offset is dflt.
func parseRange(v string, dflt int64) (n, off int64, err error) {
	ns, os, at := strings.Cut(strings.Trim(v, `"`), "@")
	n, err = strconv.ParseInt(ns, 10, 64)
	if off = dflt; err == nil && at {
		off, err = strconv.ParseInt(os, 10, 64)
	}
	if err != nil || n < 0 || at && off < 0 {
		return 0, 0, errors.New("stream playlist: a byte range not understood")
	}
	return n, off, nil
}

// parseAttrs reads an attribute list: NAME=value,NAME="quoted, value".
func parseAttrs(s string) map[string]string {
	out := map[string]string{}
	for s != "" {
		name, rest, ok := strings.Cut(s, "=")
		if !ok {
			break
		}
		var value string
		if end := strings.IndexByte(rest[min(1, len(rest)):], '"'); strings.HasPrefix(rest, `"`) && end >= 0 {
			value = rest[1 : 1+end]
			_, s, _ = strings.Cut(rest[2+end:], ",")
		} else {
			value, s, _ = strings.Cut(rest, ",")
		}
		out[strings.TrimSpace(name)] = value
	}
	return out
}

// coldStart is how far into a piece a start still begins a piece earlier:
// more than a decoder's first frame (AAC 1024, MP3 1152 samples).
const coldStart = 100 * time.Millisecond

// feed writes the stream from at on to w: for HLS the header piece and the
// pieces from the one holding at (the one before, within coldStart of its
// start), for a progressive file its ranges. skip gets how far into what it
// writes at lies, before the first byte. A cut request is asked again from
// where it broke off, a refused one after a fresh lookup: at the same
// place, within the track's budget.
func (t *track) feed(ctx context.Context, w io.Writer, at time.Duration, skip chan<- time.Duration) error {
	src := t.source()
	if !src.hls {
		return t.feedFile(ctx, w, at, skip)
	}
	i := 0
	for i+1 < len(src.pieces) && src.pieces[i+1].start <= at {
		i++
	}
	// A decoder started on a piece makes its first frame (AAC: 1024 samples)
	// without the one before: near a piece's start, start a piece earlier,
	// under the same header, and drop more.
	if i > 0 && at-src.pieces[i].start < coldStart && src.pieces[i-1].init == src.pieces[i].init {
		i--
	}
	skip <- at - src.pieces[i].start
	keys, first := map[string][]byte{}, src
	for j := i; j < len(src.pieces); j++ {
		for _, header := range []bool{true, false} {
			// A header piece goes first, and again wherever another is in force.
			if m := src.pieces[j].init; header && (m == nil || j > i && m == src.pieces[j-1].init) {
				continue
			}
			var done, size int64
			for {
				src = t.source()
				p := &src.pieces[j]
				if header {
					p = p.init
				}
				err := t.b.copyPiece(ctx, src, p, w, &done, &size, keys)
				if err == nil {
					break
				}
				if err == errDecoderGone || ctx.Err() != nil {
					return err
				}
				if err = t.again(ctx, err); err != nil {
					return err
				}
				if !sameShape(first, t.source()) { // the run ends; the track starts afresh where it is
					return errChanged
				}
			}
		}
	}
	return nil
}

// sameShape: b lists the same pieces as a, in the same form, so that the
// feed may go on from where it is with b's addresses.
func sameShape(a, b *source) bool {
	same := func(p, q *piece) bool {
		return p == nil && q == nil || p != nil && q != nil && p.off == q.off && p.n == q.n && p.start == q.start && (p.key == nil) == (q.key == nil)
	}
	if a.hls != b.hls || len(a.pieces) != len(b.pieces) {
		return false
	}
	for i := range a.pieces {
		p, q := &a.pieces[i], &b.pieces[i]
		if !same(p, q) || !same(p.init, q.init) || i > 0 && (p.init == a.pieces[i-1].init) != (q.init == b.pieces[i-1].init) {
			return false
		}
	}
	return true
}

// again recovers from a failed request within the budget: a refused one by
// a fresh lookup, else after a second.
func (t *track) again(ctx context.Context, cause error) error {
	for t.retry() {
		if !isRefusal(cause) {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(retryWait):
				return nil
			}
		}
		if cause = t.refresh(ctx); cause == nil || ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return cause
}

// copyPiece writes piece p from byte *done on, counting in *done; an
// encrypted piece is fetched whole and decrypted. For an unbounded
// piece *size keeps the length given by earlier attempts.
func (b *backend) copyPiece(ctx context.Context, src *source, p *piece, w io.Writer, done, size *int64, keys map[string][]byte) error {
	to := int64(-1)
	if p.n >= 0 {
		to = p.off + p.n - 1
	}
	if p.key != nil {
		body, _, err := b.fetch(ctx, src, p.address, p.off, to)
		if err == nil {
			body, err = b.decrypt(ctx, src, p.key, body, keys)
		}
		if err != nil {
			return err
		}
		if _, err := w.Write(body); err != nil {
			return errDecoderGone
		}
		return nil
	}
	lctx, release := lingering(ctx)
	defer release()
	for { // a shorter range than asked: the rest is asked for
		before := *done
		resp, err := b.get(lctx, src, p.address, p.off+*done, to)
		if err != nil {
			return err
		}
		skip := int64(0)
		if resp.StatusCode == http.StatusOK { // no ranges: the whole file
			skip = p.off + *done
			if p.n >= 0 {
				resp.Body = struct {
					io.Reader
					io.Closer
				}{io.LimitReader(resp.Body, p.off+p.n), resp.Body}
			}
		}
		if p.n < 0 {
			*size = max(*size, responseSize(resp))
		}
		if err := copyBody(ctx, w, resp, skip, done); err != nil {
			return err
		}
		if p.n < 0 {
			if *done < *size {
				return netError(ctx, io.ErrUnexpectedEOF)
			}
			return nil
		}
		if *done >= p.n {
			return nil
		}
		if *done == before {
			return errors.New("stream: a piece cut short")
		}
	}
}

func (b *backend) decrypt(ctx context.Context, src *source, k *hlsKey, body []byte, keys map[string][]byte) ([]byte, error) {
	data, ok := keys[k.address]
	if !ok {
		var err error
		if data, _, err = b.fetch(ctx, src, k.address, 0, -1); err != nil {
			return nil, err
		}
		keys[k.address] = data
	}
	bad := errors.New("stream: an encrypted piece not understood")
	if len(data) != 16 || len(body)%aes.BlockSize != 0 || len(body) == 0 {
		return nil, bad
	}
	block, _ := aes.NewCipher(data)
	cipher.NewCBCDecrypter(block, k.iv[:]).CryptBlocks(body, body)
	pad := int(body[len(body)-1])
	if pad == 0 || pad > aes.BlockSize || bytes.Count(body[len(body)-pad:], []byte{byte(pad)}) != pad {
		return nil, bad
	}
	return body[:len(body)-pad], nil
}

// feedFile writes a progressive file from at on, by ranges. An MP3 file
// of known size and length is entered near at by its bytes, in proportion
// past its ID3v2 tag, as a decoder seeks one: SoundCloud's progressive
// files are constant bit rate, where that lands within a frame (a named
// limit: a variable bit rate file lands less near). Others play from their
// start, the samples before at dropped.
func (t *track) feedFile(ctx context.Context, w io.Writer, at time.Duration, skip chan<- time.Duration) error {
	src, off := t.source(), int64(0)
	for at > 0 && !src.probed.Load() {
		head, resp, err := t.b.fetch(ctx, src, src.address, 0, 9)
		if err == nil {
			if size := responseSize(resp); size > 0 && resp.StatusCode == http.StatusPartialContent {
				src.size.Store(size)
			}
			tag, mp3 := mp3Tag(head)
			src.tag.Store(tag)
			src.mp3.Store(mp3)
			src.probed.Store(true)
		} else if err = t.again(ctx, err); err != nil {
			skip <- 0
			return err
		}
		if src = t.source(); src.hls {
			skip <- 0
			return errChanged
		}
	}
	if size, tag := src.size.Load(), src.tag.Load(); at > 0 && src.mp3.Load() && size > tag && src.length > 0 {
		off = tag + int64(float64(size-tag)*min(1, at.Seconds()/src.length.Seconds()))
		at = 0
	}
	skip <- at
	var end error // a clean end, for an entry by bytes errAtEnd
	if off > 0 {
		end = errAtEnd
	}
	// A shorter whole response on retry can't revoke a length already
	// promised for this run, even if it ends cleanly at or past off.
	for size := int64(0); size == 0 || off < size; {
		if src = t.source(); src.hls {
			return errChanged
		}
		lctx, done := lingering(ctx)
		resp, err := t.b.get(lctx, src, src.address, off, off+rangeBlock-1)
		if s, ok := err.(statusError); ok && s == http.StatusRequestedRangeNotSatisfiable && off > 0 && size == 0 {
			done()
			return end
		}
		if err == nil {
			whole := resp.StatusCode == http.StatusOK
			var prefix, n int64
			size = max(size, responseSize(resp), src.size.Load())
			if whole {
				prefix = off
			} else if size > 0 {
				src.size.Store(size)
			}
			err = copyBody(ctx, w, resp, prefix, &n)
			off += n
			if err == nil && whole && off < size {
				err = netError(ctx, io.ErrUnexpectedEOF)
			}
			if err == nil && (whole || n < rangeBlock && size == 0) {
				done()
				return end
			}
		}
		done()
		if err == errDecoderGone || ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if err = t.again(ctx, err); err != nil {
				return err
			}
		}
	}
	return end
}

// responseSize returns the size of the whole resource, if known.
func responseSize(resp *http.Response) int64 {
	if resp.StatusCode == http.StatusOK {
		return resp.ContentLength
	}
	_, total, _ := strings.Cut(resp.Header.Get("Content-Range"), "/")
	n, _ := strconv.ParseInt(total, 10, 64) // validated by partial
	return n
}

// mp3Tag reads an MP3 file's first bytes: its ID3 tag's length, and whether
// it is MP3 (a tag, or a frame's sync).
func mp3Tag(h []byte) (int64, bool) {
	if len(h) >= 10 && string(h[:3]) == "ID3" {
		n := 10 + (int64(h[6]&0x7f)<<21 | int64(h[7]&0x7f)<<14 | int64(h[8]&0x7f)<<7 | int64(h[9]&0x7f))
		if h[5]&0x10 != 0 {
			n += 10
		}
		return n, true
	}
	return 0, len(h) >= 2 && h[0] == 0xff && h[1]&0xe0 == 0xe0
}
