package engine

// Helper processes of the backend (backend.go): the decoder and, when
// the own lookup does not understand an answer, yt-dlp. Each runs in a
// process group of its own, owned by a context, recorded through
// Commands.Started before the program runs, and reaped by one goroutine.
// yt-dlp's format choice is cliamp's (ytdl.go, MIT, © Bjarne Øverli; see
// NOTICE).

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"afloat/internal/childproc"

	"golang.org/x/net/publicsuffix"
)

var (
	ownCommands atomic.Pointer[Commands]
	ownRunning  atomic.Int64 // helpers started and not yet reaped
	ownFetching atomic.Int64 // fetches feeding a decoder, not yet ended
)

type commandsKey struct{}

// commands is what SetCommands set, or the Commands a backend of a test was
// given (backend.cmds), which its contexts carry.
func commands(ctx context.Context) Commands {
	if c, ok := ctx.Value(commandsKey{}).(*Commands); ok {
		return *c
	}
	if c := ownCommands.Load(); c != nil {
		return *c
	}
	return Commands{}
}

// waitOwn waits up to d for every helper the own backend started to be
// reaped, and every fetch to end, and returns how many still run.
func waitOwn(d time.Duration) int {
	left := func() int64 { return ownRunning.Load() + ownFetching.Load() }
	for deadline := time.Now().Add(d); left() > 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	return int(left())
}

// Missing is that a track needs a program that isn't on this computer.
type Missing struct{ Program string }

func (m Missing) Error() string { return m.Program + " is required to play this track" }

// program is the executable for name and the arguments to put first.
func program(ctx context.Context, name string) (string, []string, error) {
	if c := commands(ctx); c.Program != nil {
		return c.Program(name)
	}
	p, err := exec.LookPath(name)
	return p, nil, err
}

// ytdl is it for yt-dlp.
func ytdl(ctx context.Context) (path string, pre []string, by string, err error) {
	if c := commands(ctx); c.YTDL != nil {
		return c.YTDL(ctx)
	}
	path, pre, err = program(ctx, "yt-dlp")
	return path, pre, "", err
}

// askedKey is for an *atomic.Pointer[string] to the name of the yt-dlp, or of
// what Found.By names, that was asked under a context, nil where none was.
type askedKey struct{}

func wasAsked(ctx context.Context, by *string) {
	if asked, ok := ctx.Value(askedKey{}).(*atomic.Pointer[string]); ok {
		asked.Store(by)
	}
}

// helper is one started program and its process group.
type helper struct {
	group  *childproc.Group
	stderr *tailBuffer

	stopCtx func() bool
	done    chan struct{} // closed once reaped
	err     error         // Wait's result, set before done closes
}

// startHelper starts path (with leading arguments pre) with args, owned by
// ctx: when ctx ends, its group is killed. stdin and stdout are given to it
// as they are (nil: /dev/null). input, when not "", is written to a private
// file (0600, in a fresh folder under the helper's TMPDIR) whose path
// replaces args[len(args)-1]; it is removed when the helper is reaped.
func startHelper(ctx context.Context, path string, pre, args []string, stdin io.Reader, stdout io.Writer, input string) (*helper, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	cfg := commands(ctx)
	var env []string
	var release func()
	if cfg.Env != nil {
		var err error
		if env, release, err = cfg.Env(); err != nil {
			return nil, errors.New("helper: its environment could not be made")
		}
	}
	forget := func() {}
	started := false
	defer func() {
		if !started {
			forget()
			if release != nil {
				release()
			}
		}
	}()
	args = append(append([]string(nil), pre...), args...)
	if input != "" {
		root := os.TempDir()
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, "TMPDIR="); ok {
				root = v
			}
		}
		dir, err := os.MkdirTemp(root, "afloat-input-")
		if err != nil {
			return nil, errors.New("helper: its private input could not be written")
		}
		forget = func() { os.RemoveAll(dir) }
		file, _ := filepath.Abs(filepath.Join(dir, "input"))
		if err := os.WriteFile(file, []byte(input), 0o600); err != nil {
			return nil, errors.New("helper: its private input could not be written")
		}
		args[len(args)-1] = file
	}
	group := childproc.Of(exec.Command(path, args...))
	if cfg.Started != nil {
		var err error
		if group, err = childproc.Held(path, args); err != nil {
			return nil, errors.New("helper: it could not be started")
		}
	}
	group.First = input == "" // the decoder
	cmd := group.Cmd
	cmd.Env, cmd.Dir, cmd.Stdin, cmd.Stdout = env, cfg.Dir, stdin, stdout
	h := &helper{group: group, stderr: &tailBuffer{}, done: make(chan struct{})}
	cmd.Stderr = h.stderr
	cmd.WaitDelay = 2 * time.Second
	if err := group.Start(true); err != nil {
		return nil, errors.New("helper: it could not be started")
	}
	started = true
	ownRunning.Add(1)
	var done func()
	var recordErr error
	if cfg.Started != nil {
		done, recordErr = cfg.Started(cmd.Process.Pid)
	}
	h.stopCtx = context.AfterFunc(ctx, h.kill)
	go h.reap(forget, done, release)
	if recordErr != nil {
		h.kill()
		<-h.done
		return nil, errors.New("helper: recording its process group failed")
	}
	if cfg.Started != nil {
		if err := group.Release(); err != nil {
			h.kill()
			<-h.done
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, errors.New("helper: it could not be started")
		}
	}
	return h, nil
}

// reap waits for the program to exit, kills what is left of its group while
// the unreaped program still holds the group's number, and reaps it.
func (h *helper) reap(after ...func()) {
	h.group.Ended()
	h.group.Over()
	h.err = h.group.Cmd.Wait()
	for _, f := range after {
		if f != nil {
			f()
		}
	}
	h.stopCtx()
	ownRunning.Add(-1)
	close(h.done)
}

// kill stops the helper's group without waiting.
func (h *helper) kill() { h.group.Kill() }

// wait reaps the helper and returns Wait's result.
func (h *helper) wait() error { <-h.done; return h.err }

// tailBuffer keeps the first 64 KiB a helper writes to its stderr.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.buf = append(b.buf, p[:min(len(p), 64<<10-len(b.buf))]...)
	b.mu.Unlock()
	return len(p), nil
}

func (b *tailBuffer) String() string { b.mu.Lock(); defer b.mu.Unlock(); return string(b.buf) }

// failure is a helper's end as a fixed diagnostic: how it ended and which
// of marks (and which HTTP status) its messages hold, never their text,
// which may quote an address, a header, a cookie or a token.
func failure(name string, h *helper, marks []string) error {
	why := "it failed"
	var exit *exec.ExitError
	if errors.As(h.err, &exit) {
		if status, _ := exit.Sys().(syscall.WaitStatus); status.Signaled() {
			why = fmt.Sprintf("killed by signal %d", int(status.Signal()))
		} else {
			why = fmt.Sprintf("exit status %d", exit.ExitCode())
		}
	}
	said := strings.ToLower(h.stderr.String())
	status := ""
	if m := httpStatus.FindStringSubmatch(said); m != nil {
		status = m[1]
		why += ": HTTP error " + status
	}
	for _, m := range marks {
		if strings.Contains(said, strings.ToLower(m)) && !strings.Contains(strings.ToLower(why), strings.ToLower(m)) {
			why += ": " + m
		}
	}
	return Fail(whySaid(said, status), name+": "+why)
}

var httpStatus = regexp.MustCompile(`http error (\d{3})`)

// whyMarks are the words of helper programs that tell why one failed,
// each spelling of them.
var whyMarks = []struct {
	why   Why
	words []string
}{
	{Refused, []string{"requested format is not available"}},
	{Locked, []string{"drm protected", "drm-protected"}},
	{Unclear, []string{"encrypted-only", "only encrypted"}},
	{Passing, []string{"urlopen error", "timed out", "timeout", "name resolution",
		"name or service not known", "network is unreachable", "connection refused", "connection reset",
		"connection aborted", "remote end closed connection", "remotedisconnected", "incompleteread",
		"eof occurred in violation of protocol", "no route to host", "temporary failure"}},
}

// sortedMarks are the words of whyMarks: every failure keeps them.
var sortedMarks = func() (all []string) {
	for _, m := range whyMarks {
		all = append(all, m.words...)
	}
	return all
}()

// ytdlMarks are what yt-dlp says that an error keeps.
var ytdlMarks = slices.Concat(sortedMarks, []string{"unsupported url"})

// whySaid is why a helper failed, from what the helper said, in lower case,
// and the HTTP status in it ("": none).
func whySaid(said, status string) Why {
	has := func(why Why) bool {
		for _, m := range whyMarks {
			if m.why == why && slices.ContainsFunc(m.words, func(w string) bool { return strings.Contains(said, w) }) {
				return true
			}
		}
		return false
	}
	switch {
	case has(Locked):
		return Locked
	case status == "429":
		return Limited
	case status == "404", status == "410":
		return Gone
	case status == "403", has(Refused):
		return Refused
	case strings.HasPrefix(status, "5"), has(Passing):
		return Passing
	}
	return Unclear
}

// source is a looked-up stream: its address and what fetching it takes. It
// stays in memory, in the stream; nothing of it reaches an error.
type source struct {
	file    string                                                                     // on this computer: nothing else is set
	relay   func(ctx context.Context) (address string, failed func() error, err error) // likewise, but the length
	address string
	own     bool    // https only, whatever a redirect or a list names
	by      *string // what found it (Found.By, or the yt-dlp of Commands.YTDL)
	hls     bool
	length  time.Duration // as looked up (0: unknown)
	header  http.Header   // to send with it, validated
	cookies []cookie      // scoped to the address

	// HLS: the pieces, in order, each with its header piece.
	pieces []piece
	// A progressive file: its size (0: not known yet), and the length of its
	// ID3 tag and whether it is MP3, once probed.
	size, tag   atomic.Int64
	mp3, probed atomic.Bool
}

// A source never prints its address, headers or cookies.
func (s *source) String() string   { return "stream" }
func (s *source) GoString() string { return "stream" }

// cookie is one of yt-dlp's cookies, its domain canonical (canonHost), with
// its expiry (Unix seconds; 0: the session's).
type cookie struct {
	name, value, domain, path string
	expires                   int64
}

// lookup finds page's stream: by Commands.Lookup, and by one yt-dlp run only
// when that did not understand the answer. yt-dlp's transient refusal is tried
// again, three runs in all.
func lookup(ctx context.Context, page string) (*source, error) {
	if filepath.IsAbs(page) {
		return &source{file: page}, nil
	}
	if cmds := commands(ctx); cmds.Lookup != nil {
		cutOff, _ := ctx.Value(cutOffKey{}).(bool)
		found, err := cmds.Lookup(ctx, Want{Page: page, CutOff: cutOff})
		if found.By != "" {
			wasAsked(ctx, &found.By)
		}
		if err == nil {
			return found.source(time.Now())
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !errors.Is(err, ErrLookupNotUnderstood) {
			return nil, err
		}
	}
	return lookupYTDL(ctx, page)
}

// source checks what was found: an address to fetch, with only those headers
// and cookies that are safe to send.
func (f Found) source(now time.Time) (*source, error) {
	if f.Relay != nil {
		return &source{relay: f.Relay, length: usable(f.Length)}, nil
	}
	u, err := url.Parse(f.URL)
	if err != nil || (u.Scheme != "https" && !(f.Plain && u.Scheme == "http")) || u.Host == "" || u.User != nil || hasControl(f.URL) {
		if !f.Plain {
			return nil, errors.New("lookup: not an https address")
		}
		return nil, errors.New("lookup: not an http(s) address")
	}
	src := &source{address: f.URL, own: !f.Plain, hls: f.HLS, length: usable(f.Length), header: validHeaders(f.Headers), cookies: scopedCookies(f.Cookies, u, now)}
	if f.By != "" {
		src.by = &f.By
	}
	return src, nil
}

func usable(length time.Duration) time.Duration {
	if length > 0 && length < 1e6*time.Second {
		return length
	}
	return 0
}

func lookupYTDL(ctx context.Context, page string) (*source, error) {
	ways := []way{{}}
	if onYouTube(page) {
		ways = []way{youTubeFile, youTubePieces, {}}
		if cutOff, _ := ctx.Value(cutOffKey{}).(bool); cutOff {
			ways = []way{youTubePieces, youTubeFile, {}}
		}
	}
	for try := 1; ; try++ {
		src, err := runYTDL(ctx, page, ways[0])
		if err == nil || ctx.Err() != nil || errors.As(err, &Missing{}) {
			return src, err
		}
		if len(ways) > 1 {
			ways = ways[1:]
		} else if try >= 3 || !strings.Contains(err.Error(), "HTTP error 403") {
			return nil, err
		}
	}
}

// cutOffKey marks a lookup for a song whose fresh address was refused, too.
type cutOffKey struct{}

func hasControl(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f }) >= 0
}

// way is how yt-dlp is to ask for a song; the zero one leaves that to it.
type way struct{ format, args string }

// YouTube is asked in one way instead of in all that yt-dlp knows: about two
// seconds instead of five. Of some addresses it gives only the first megabyte
// and refuses the rest (HTTP error 403). A fresh one is mostly whole, and what
// it gives in pieces was never cut off. yt-dlp's own choice comes last: what
// it named was refused from the first byte (all seen in December 2026).
var (
	youTubeFile   = way{ytdlFormat, "youtube:player_client=visionos;skip=hls,dash,translated_subs"}
	youTubePieces = way{"bestaudio[protocol^=m3u8]", "youtube:player_client=visionos;skip=dash,translated_subs"}
)

func onYouTube(page string) bool { return strings.HasPrefix(page, "https://www.youtube.com/watch?") }

// ytdlFormat prefers direct HTTP(S) audio over HLS.
const ytdlFormat = "bestaudio[protocol=https]/bestaudio[protocol=http]/bestaudio[protocol!=m3u8_native][protocol!=m3u8]/bestaudio/best"

// runYTDL is one yt-dlp run: the page from a private batch file, nothing
// downloaded.
func runYTDL(ctx context.Context, page string, by way) (*source, error) {
	path, pre, which, err := ytdl(ctx)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, Missing{"yt-dlp"}
	}
	wasAsked(ctx, &which)
	if strings.ContainsAny(page, "\r\n\x00") {
		return nil, errors.New("yt-dlp: invalid page address")
	}
	args := []string{"-f", cmp.Or(by.format, ytdlFormat), "--no-playlist", "--no-warnings", "--socket-timeout", "15",
		"--print", "%(.{url,protocol,format_id,http_headers,cookies,duration})j"}
	if by.args != "" {
		args = append(args, "--extractor-args", by.args)
	}
	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out := &tailBuffer{}
	h, err := startHelper(rctx, path, pre, append(args, "--batch-file", ""), nil, out, page+"\n")
	if err != nil {
		return nil, err
	}
	werr := h.wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if rctx.Err() != nil {
		return nil, Fail(Passing, "yt-dlp: timed out looking up the stream")
	}
	if werr != nil {
		return nil, failure("yt-dlp", h, ytdlMarks)
	}
	src, err := parseResolved(out.String(), time.Now())
	if err != nil {
		return nil, err
	}
	src.by = &which
	return src, nil
}

// parseResolved checks yt-dlp's answer: exactly one stream, an http(s)
// address, a protocol Afloat fetches, and headers and cookies that are safe
// to send.
func parseResolved(text string, now time.Time) (*source, error) {
	text = strings.TrimSpace(text)
	if text == "" || strings.Contains(text, "\n") || len(text) >= 64<<10 {
		return nil, errors.New("yt-dlp: looking up the stream: not one stream")
	}
	var v struct {
		URL         string            `json:"url"`
		Protocol    string            `json:"protocol"`
		HTTPHeaders map[string]string `json:"http_headers"`
		Cookies     string            `json:"cookies"`
		Duration    float64           `json:"duration"`
	}
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return nil, errors.New("yt-dlp: looking up the stream: unreadable answer")
	}
	u, err := url.Parse(v.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || hasControl(v.URL) {
		return nil, errors.New("yt-dlp: looking up the stream: not an http(s) address")
	}
	src := &source{address: v.URL, header: validHeaders(v.HTTPHeaders), cookies: scopedCookies(v.Cookies, u, now)}
	switch v.Protocol {
	case "http", "https":
	case "m3u8", "m3u8_native":
		src.hls = true
	default:
		return nil, errors.New("yt-dlp: looking up the stream: a protocol not played")
	}
	if v.Duration > 0 && v.Duration < 1e6 {
		src.length = time.Duration(v.Duration * float64(time.Second))
	}
	return src, nil
}

// validHeaders is h without the headers never sent to the stream's server
// (credentials go to SoundCloud's API only; cookies are sent scoped; the
// range is the feeder's) and
// without any whose name is not an HTTP token or whose value holds a control
// character.
func validHeaders(h map[string]string) http.Header {
	out := http.Header{}
	for name, value := range h {
		switch strings.ToLower(name) {
		case "cookie", "authorization", "proxy-authorization", "host", "range", "if-range": // the feeder's
			continue
		}
		if !httpToken(name) || strings.IndexFunc(value, func(r rune) bool { return (r < ' ' && r != '\t') || r == 0x7f }) >= 0 {
			continue
		}
		out.Set(name, value)
	}
	return out
}

func httpToken(s string) bool {
	for _, r := range s {
		if r > '~' || r <= ' ' || strings.ContainsRune("\"(),/:;<=>?@[\\]{}", r) {
			return false
		}
	}
	return s != ""
}

// scopedCookies parses yt-dlp's cookies field ("name=value; Domain=d;
// Path=p; Secure; Expires=n; …" for each cookie) and keeps those that belong
// to u: domain and path match, not expired, not Secure (a redirect to plain
// http would carry it), never the OAuth token. A cookie's domain is u's host
// for a host cookie, or its parent domain with a leading dot; a public
// suffix (".com", ".co.uk"), or a part of an IP address, is no cookie's
// domain. Hosts and domains are compared in canonical form only; with a
// host that has none, no cookie is kept.
func scopedCookies(raw string, u *url.URL, now time.Time) []cookie {
	type parsed struct {
		cookie
		secure bool
	}
	var all []parsed
	for _, part := range strings.Split(raw, "; ") {
		k, v, eq := strings.Cut(part, "=")
		n := len(all) - 1
		switch {
		case n >= 0 && eq && k == "Domain":
			all[n].domain = v
		case n >= 0 && eq && k == "Path":
			all[n].path = v
		case n >= 0 && !eq && k == "Secure":
			all[n].secure = true
		case n >= 0 && eq && k == "Expires":
			all[n].expires, _ = strconv.ParseInt(v, 10, 64)
		case n >= 0 && eq && k == "Version":
		case eq && k != "":
			all = append(all, parsed{cookie: cookie{name: k, value: v}})
		}
	}
	host, ok := canonHost(u.Hostname())
	if !ok {
		return nil
	}
	var out []cookie
	for _, c := range all {
		domain, ok := canonHost(strings.TrimPrefix(c.domain, "."))
		if c.domain == "" {
			domain, ok = host, true
		}
		if !ok {
			continue
		} else if suffix, _ := publicsuffix.PublicSuffix(domain); domain != host && (suffix == domain || net.ParseIP(host) != nil) {
			continue // a parent domain that is a public suffix, or of an IP address
		}
		if c.path == "" {
			c.path = "/"
		}
		if strings.EqualFold(c.name, "oauth_token") || !domainMatch(host, domain) || !pathMatch(u, c.path) ||
			c.secure || (c.expires > 0 && c.expires < now.Unix()) || !httpToken(c.name) ||
			strings.IndexFunc(c.value+domain+c.path, func(r rune) bool { return r <= ' ' || r == ';' || r == 0x7f }) >= 0 {
			continue
		}
		c.domain = host
		if host != domain {
			c.domain = "." + domain
		}
		out = append(out, c.cookie)
	}
	return out
}

// canonHost is host as the scope checks compare it: ASCII lower case,
// without a trailing dot. A host that is not plain ASCII (the transport
// would ask for its IDNA form, which Unicode case folding does not give)
// has none: it gets no credentials.
func canonHost(host string) (string, bool) {
	host = strings.TrimSuffix(host, ".")
	for i := 0; i < len(host); i++ {
		if host[i] >= 0x80 {
			return "", false
		}
	}
	return strings.ToLower(host), host != ""
}

func domainMatch(host, domain string) bool {
	domain = strings.TrimPrefix(domain, ".")
	return host == domain || strings.HasSuffix(host, "."+domain)
}

func pathMatch(u *url.URL, cpath string) bool {
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	return path == cpath || strings.HasPrefix(path, cpath) && (strings.HasSuffix(cpath, "/") || path[len(cpath)] == '/')
}

// cookieLine is the Cookie header for a request to u, made now: the
// cookies whose domain and path match it and that have not expired; a host
// cookie only for its own host.
func cookieLine(cs []cookie, u *url.URL) string {
	host, ok := canonHost(u.Hostname())
	if !ok {
		return ""
	}
	now := time.Now().Unix()
	var parts []string
	for _, c := range cs {
		if (c.domain == host || strings.HasPrefix(c.domain, ".") && domainMatch(host, c.domain)) && pathMatch(u, c.path) &&
			(c.expires <= 0 || c.expires >= now) {
			parts = append(parts, c.name+"="+c.value)
		}
	}
	return strings.Join(parts, "; ")
}
