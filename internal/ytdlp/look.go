package ytdlp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"afloat/internal/childproc"
	"afloat/source"
)

// Looker finds with yt-dlp where the sound of a page is.
type Looker struct {
	*Keeper
	Groups, Temp string // folders: of the records of what runs, and of its temporary files
}

// way is how yt-dlp is to ask for a song; the zero one leaves that to it.
type way struct{ format, args string }

// format prefers direct HTTP(S) audio over HLS.
const format = "bestaudio[protocol=https]/bestaudio[protocol=http]/bestaudio[protocol!=m3u8_native][protocol!=m3u8]/bestaudio/best"

// YouTube is asked in one way instead of in all that yt-dlp knows: about two
// seconds instead of five. Of some addresses it gives only the first megabyte
// and refuses the rest (HTTP error 403). A fresh one is mostly whole, and what
// it gives in pieces was never cut off. yt-dlp's own choice comes last: what
// it named was refused from the first byte (all seen in December 2026).
var (
	whole  = way{format, "youtube:player_client=visionos;skip=hls,dash,translated_subs"}
	pieces = way{"bestaudio[protocol^=m3u8]", "youtube:player_client=visionos;skip=dash,translated_subs"}
)

// before is the start of a way (source.Want) that has the yt-dlp before the
// one of that version asked.
const before = "before "

func under(ctx context.Context, way string) context.Context {
	if version, ok := strings.CutPrefix(way, before); ok {
		return context.WithValue(ctx, beforeKey{}, version)
	}
	return ctx
}

// Again is told by which yt-dlp a page was looked up that didn't play, in
// which way, and why it didn't. If another may do better, it gives the way.
func (l *Looker) Again(ctx context.Context, by, way string, failed error) (string, error) {
	next, ok := l.Keeper.Again(under(ctx, way), by, failed)
	if !ok {
		return "", source.ErrNoUse
	}
	if version, _ := next.Value(beforeKey{}).(string); version != "" {
		return before + version, nil
	}
	return "", nil
}

// Played is told that a page plays.
func (l *Looker) Played(ctx context.Context, by, way string) error {
	l.Keeper.Played(under(ctx, way), by)
	return nil
}

// Stream looks a page up. A refusal that may pass is tried again, three runs
// of yt-dlp in all.
func (l *Looker) Stream(ctx context.Context, w source.Want) (source.Stream, error) {
	ctx = under(ctx, w.Way)
	ways := []way{whole, pieces, {}}
	if w.CutOff {
		ways = []way{pieces, whole, {}}
	}
	if !strings.HasPrefix(w.Address, "https://www.youtube.com/watch?") {
		ways = ways[2:]
	}
	for try := 1; ; try++ {
		s, err := l.run(ctx, w.Address, ways[0])
		if errors.Is(err, ErrNone) {
			return s, source.Lacks{Program: "yt-dlp"}
		}
		if err == nil || ctx.Err() != nil {
			return s, err
		}
		if len(ways) > 1 {
			ways = ways[1:]
		} else if try >= 3 || !strings.Contains(err.Error(), "HTTP error 403") {
			return s, err
		}
	}
}

// run is one yt-dlp: the page in a private file, nothing downloaded.
func (l *Looker) run(ctx context.Context, page string, in way) (s source.Stream, err error) {
	path, args, by, err := l.Command(ctx)
	if err != nil {
		return s, cmp.Or(ctx.Err(), ErrNone)
	}
	s.By = by
	if strings.ContainsAny(page, "\r\n\x00") {
		return s, errors.New("yt-dlp: invalid page address")
	}
	env, clean, err := childproc.Env(l.Temp)
	if err != nil {
		return s, errors.New("yt-dlp: it could not be started")
	}
	defer clean()
	file := filepath.Join(strings.TrimPrefix(env[0], "TMPDIR="), "page")
	if err := os.WriteFile(file, []byte(page+"\n"), 0o600); err != nil {
		return s, errors.New("yt-dlp: it could not be started")
	}
	args = append(args, "-f", cmp.Or(in.format, format), "--no-playlist", "--no-warnings", "--socket-timeout", "15",
		"--print", "%(.{url,protocol,format_id,http_headers,cookies,duration})j", "--batch-file", file)
	if in.args != "" {
		args = append(args, "--extractor-args", in.args)
	}
	its, stop := context.WithTimeout(ctx, 30*time.Second)
	defer stop()
	out, said, err := l.program(its, append(env, "PYTHONDONTWRITEBYTECODE=1", "XDG_CACHE_HOME="+l.cache), path, args)
	switch {
	case ctx.Err() != nil:
		return s, ctx.Err()
	case its.Err() != nil:
		return s, errors.New("yt-dlp: timed out looking up the stream")
	case err != nil:
		return s, failure(err, said)
	}
	found, err := read(out)
	found.By = by
	return found, err
}

// program runs until it ends or ctx does, in a group of its own, which is gone
// afterwards, also if this process dies.
func (l *Looker) program(ctx context.Context, env []string, path string, args []string) (out, said string, err error) {
	group, err := childproc.Held(path, args)
	if err != nil {
		return "", "", err
	}
	cmd := group.Cmd
	var o, e head
	cmd.Env, cmd.Dir, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = env, l.cache, &o, &e, 2*time.Second
	if err := group.Start(true); err != nil {
		return "", "", err
	}
	forget, err := childproc.RecordGroup(l.Groups, cmd.Process.Pid)
	if err == nil {
		defer forget()
		err = group.Release()
	}
	if err != nil {
		group.Kill()
	}
	stop := context.AfterFunc(ctx, group.Kill)
	group.Ended()
	group.Over()
	stop()
	if ended := cmd.Wait(); err == nil {
		err = ended
	}
	return o.String(), e.String(), err
}

// head keeps the first 64 KiB of what is written to it.
type head struct{ b []byte }

func (h *head) Write(p []byte) (int, error) {
	h.b = append(h.b, p[:min(len(p), 64<<10-len(h.b))]...)
	return len(p), nil
}
func (h *head) String() string { return string(h.b) }

// words are those of yt-dlp's messages that say what kind of failure it was,
// in every spelling. An HTTP status is kept, too.
var words = []string{"requested format is not available", "drm protected", "drm-protected", "encrypted-only", "only encrypted", "urlopen error", "timed out", "timeout",
	"name resolution", "name or service not known", "network is unreachable", "connection refused", "connection reset", "connection aborted", "remote end closed connection",
	"remotedisconnected", "incompleteread", "eof occurred in violation of protocol", "no route to host", "temporary failure", "unsupported url"}

var status = regexp.MustCompile(`http error (\d{3})`)

// failure is how it ended and which of words it said, never its text, which
// may quote an address, a header or a cookie.
func failure(err error, said string) error {
	why := "it failed"
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		why = fmt.Sprintf("exit status %d", exit.ExitCode())
		if s, _ := exit.Sys().(syscall.WaitStatus); s.Signaled() {
			why = fmt.Sprintf("killed by signal %d", int(s.Signal()))
		}
	}
	said = strings.ToLower(said)
	if m := status.FindStringSubmatch(said); m != nil {
		why += ": HTTP error " + m[1]
	}
	for _, w := range words {
		if strings.Contains(said, w) && !strings.Contains(why, w) {
			why += ": " + w
		}
	}
	return errors.New("yt-dlp: " + why)
}

// read is yt-dlp's answer: exactly one stream, in a protocol that Afloat
// fetches. Afloat checks its address, headers and cookies before it uses them.
func read(text string) (source.Stream, error) {
	text = strings.TrimSpace(text)
	if text == "" || strings.Contains(text, "\n") || len(text) >= 64<<10 {
		return source.Stream{}, errors.New("yt-dlp: looking up the stream: not one stream")
	}
	var v struct {
		URL      string            `json:"url"`
		Protocol string            `json:"protocol"`
		Headers  map[string]string `json:"http_headers"`
		Cookies  string            `json:"cookies"`
		Duration float64           `json:"duration"`
	}
	if json.Unmarshal([]byte(text), &v) != nil {
		return source.Stream{}, errors.New("yt-dlp: looking up the stream: unreadable answer")
	}
	s := source.Stream{URL: v.URL, Plain: true, Headers: v.Headers, Cookies: v.Cookies}
	switch v.Protocol {
	case "http", "https":
	case "m3u8", "m3u8_native":
		s.HLS = true
	default:
		return source.Stream{}, errors.New("yt-dlp: looking up the stream: a protocol not played")
	}
	if v.Duration > 0 && v.Duration < 1e6 {
		s.Length = time.Duration(v.Duration * float64(time.Second))
	}
	return s, nil
}
