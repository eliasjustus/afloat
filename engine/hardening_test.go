package engine

// The review of 055ed77: a test for each finding, which failed on it.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"afloat/internal/patient"
	"afloat/internal/testpath"
)

// decoderSays makes ffmpeg, for r, a script that prints say and runs body.
func decoderSays(r *rig, c *Commands, say, body string) {
	spy := filepath.Join(filepath.Dir(r.tmp), "ffmpeg")
	os.WriteFile(spy, []byte("#!/bin/sh\necho '"+say+"' >&2\n"+body+"\n"), 0o700)
	c.Program = func(string) (string, []string, error) { return viaShell(spy) }
}

// 1: no error carries a secret, in any form: neither Go's text about a
// redirect nor a helper's messages.
func TestOwnErrorsCarryNoSecret(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, location, say string }{
		{"relative redirect", "/gone/x?sig=CANARY-REL", ""},
		{"malformed redirect", "%zz?sig=CANARY-MAL", ""},
		{"decoder's messages", "", "token CANARY-TOKEN cookie=CANARY-COOKIE at /x?sig=CANARY-ADDR"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, func(r *rig, cmds *Commands) {
				if c.say != "" {
					decoderSays(r, cmds, c.say, "exit 1")
				}
			})
			if c.location != "" {
				r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
					if req.URL.Path != "/src.wav" {
						return false
					}
					w.Header().Set("Location", c.location)
					w.WriteHeader(http.StatusFound)
					return true
				})
			}
			r.load("src.wav", 0, false)
			if e := r.want(t, Failed); strings.Contains(e.Err.Error(), "CANARY") {
				t.Fatalf("error %q", e.Err)
			}
		})
	}
}

// 2: yt-dlp's headers go only to the host of its address, never to another
// named by the playlist; a cookie for a domain like ".com" goes nowhere.
func TestOwnCredentialsStayInScope(t *testing.T) {
	u, _ := url.Parse("https://cdn.example.com/a/b.mp3")
	got := scopedCookies("a=1; Domain=.com; Path=/; b=2; Domain=com; Path=/; c=3; Domain=.example.com; Path=/", u, time.Now())
	if fmt.Sprint(got) != "[{c 3 .example.com / 0}]" {
		t.Fatalf("cookies %v", got)
	}
	other := newStand(t, fixtures(t))
	r := newRig(t, func(r *rig, c *Commands) {
		script := filepath.Join(filepath.Dir(r.tmp), "yt-dlp")
		os.WriteFile(script, []byte(ytdlScript(filepath.Join(filepath.Dir(r.tmp), "ytdl.log"), r.s.URL+"/cross.m3u8")), 0o700)
		c.Program = func(name string) (string, []string, error) {
			if name == "yt-dlp" {
				return viaShell(script)
			}
			return testpath.FFmpeg, nil, nil
		}
		c.Lookup = lookedUp(func(context.Context, string) (string, bool, time.Duration, error) {
			return "", false, 0, fmt.Errorf("odd: %w", ErrLookupNotUnderstood)
		})
	})
	text, _ := os.ReadFile(filepath.Join(fix.dir, "fm.m3u8"))
	cross := strings.ReplaceAll(strings.ReplaceAll(string(text), "\nfm", "\n"+other.URL+"/fm"), `URI="`, `URI="`+other.URL+"/")
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path == "/cross.m3u8" {
			w.Write([]byte(cross))
			return true
		}
		return false
	})
	r.load("yt", 0, false)
	r.want(t, Started)
	r.sound(t, 0, sampleRate)
	if len(other.requests()) == 0 {
		t.Fatal("no piece was asked of the other host")
	}
	for _, req := range other.requests() {
		if req.Header.Get("X-Canary") != "" {
			t.Fatalf("the other host got yt-dlp's header for %s", req.URL.Path)
		}
	}
	for _, req := range r.s.requests() {
		if req.Header.Get("X-Canary") != "CANARY-HEADER" {
			t.Fatalf("yt-dlp's host got %v", req.Header)
		}
	}
}

// 3: Close leaves no network work behind: a body that stalls is dropped
// within lingerWait, and WaitCommands waits for its fetch.
func TestOwnCloseLeavesNoNetworkWork(t *testing.T) {
	r := serialRig(t, nil)
	stalled, ended := make(chan struct{}), make(chan time.Time, 1)
	var once atomic.Bool
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		from := rangeFrom(req)
		if from < 1<<20 || !once.CompareAndSwap(false, true) { // past what the decoder needs to start

			return false
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/*", from, from+rangeBlock-1))
		w.Header().Set("Content-Length", strconv.Itoa(rangeBlock))
		w.WriteHeader(http.StatusPartialContent)
		w.Write(make([]byte, 1000))
		w.(http.Flusher).Flush()
		close(stalled)
		<-req.Context().Done()
		ended <- time.Now()
		return true
	})
	r.load("src.wav", 0, false)
	r.want(t, Started)
	select {
	case <-stalled:
	case <-patient.Context(t, 10*time.Second).Done():
		t.Fatal("no request stalled")
	}
	closed := time.Now()
	r.p.Close()
	if n := WaitCommands(5 * time.Second); n != 0 {
		t.Fatalf("%d helpers or fetches after Close", n)
	}
	select {
	case at := <-ended:
		if d := at.Sub(closed); d > lingerWait+500*time.Millisecond {
			t.Fatalf("the stalled request ended %v after Close", d)
		}
	case <-time.After(lingerWait + time.Second):
		t.Fatal("the stalled request still runs after Close")
	}
}

// 4: a seek does not wait for the recovery it replaces: it sounds within 1.5 s,
// on a busy computer in one of five tries.
func TestOwnSeekDuringStalledRecovery(t *testing.T) {
	t.Parallel()
	for try := 1; ; try++ {
		d := seekDuringStalledRecovery(t)
		if d <= 1500*time.Millisecond {
			return
		}
		if try == 5 {
			t.Fatalf("the seek sounded %v after it was asked for, and not within 1.5 s in %d tries", d, try)
		}
	}
}

func seekDuringStalledRecovery(t *testing.T) time.Duration {
	r := makeRig(t, false, nil)
	var stall atomic.Bool
	probing := make(chan struct{}, 1)
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		if !stall.Load() {
			return false
		}
		if req.Header.Get("Range") == "bytes=0-9" {
			select {
			case probing <- struct{}{}:
			default:
			}
		}
		<-req.Context().Done()
		return true
	})
	gen := r.load("src.wav", 0, false)
	r.want(t, Started)
	r.sound(t, 0, sampleRate/2)
	stall.Store(true)
	r.mu.Lock()
	pid := r.pids[len(r.pids)-1]
	r.mu.Unlock()
	if p, err := os.FindProcess(pid); err == nil {
		p.Kill()
	}
	select { // the recovery waits on the network
	case <-probing:
	case <-patient.Context(t, 10*time.Second).Done():
		t.Fatal("no recovery")
	}
	stall.Store(false)
	n0, asked := r.f.count(), time.Now()
	r.seek(t, gen, 5*time.Second)
	r.f.awaitFind(t, "the seek to sound", n0, fix.ref, framesAt(5*time.Second), 1024)
	d := time.Since(asked)
	r.p.Close()
	return d
}

// 5: a fresh lookup after a refused piece that gives a shorter list
// without a header piece neither crashes nor splices: the track ends with
// what was heard being the stream.
func TestOwnRefreshWithAnotherList(t *testing.T) {
	r := newRig(t, nil)
	var refused atomic.Bool
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		switch {
		case req.URL.Path == "/fm2.m4s" && refused.CompareAndSwap(false, true):
			http.Error(w, "no", http.StatusForbidden)
		case req.URL.Path == "/fm.m3u8" && refused.Load():
			w.Write([]byte("#EXTM3U\n#EXTINF:3.993832,\nfm0.m4s\n#EXTINF:3.993832,\nfm1.m4s\n#EXT-X-ENDLIST\n"))
		default:
			return false
		}
		return true
	})
	r.load("fm.m3u8", 0, false)
	r.want(t, Started)
	r.want(t, Ended)
	continuous(t, r.f.heard(), 0, refOf(t, "fm.m3u8"), 0, 2*sampleRate)
}

// 6: a partial answer is taken only for the range asked, never with more
// than it; byte ranges that overflow are refused.
func TestOwnPartialAnswersAreChecked(t *testing.T) {
	t.Parallel()
	base := &url.URL{Scheme: "https", Host: "a", Path: "/"}
	playlist := func(n, off int64) error {
		text := fmt.Sprintf("#EXTM3U\n#EXT-X-BYTERANGE:%d@%d\n#EXTINF:1,\na.ts\n#EXT-X-ENDLIST\n", n, off)
		_, err := parsePlaylist(&source{}, text, base)
		return err
	}
	if err := playlist(1, math.MaxInt64-1); err != nil {
		t.Fatalf("valid range rejected: %v", err)
	}
	if playlist(1, math.MaxInt64) == nil || playlist(math.MaxInt64, math.MaxInt64) == nil {
		t.Fatal("an overflowing range was accepted")
	}
	body := func(name string, from int64) []byte {
		data, _ := os.ReadFile(filepath.Join(fix.dir, name))
		return data[from:]
	}
	t.Run("another range", func(t *testing.T) {
		r := newRig(t, nil)
		r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
			if rangeFrom(req) < 256<<10 {
				return false
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/*", rangeBlock-1))
			w.WriteHeader(http.StatusPartialContent)
			w.Write(body("src.wav", 0)[:rangeBlock])
			return true
		})
		r.load("src.wav", 0, false)
		r.want(t, Started)
		if e := r.want(t, Ended); e.Err == nil {
			t.Fatal("a wrong range ended the track as if it were whole")
		}
		continuous(t, r.f.heard(), 0, fix.ref, 0, sampleRate/2)
	})
	t.Run("more than asked", func(t *testing.T) {
		r := newRig(t, nil)
		r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
			if req.URL.Path != "/bytes.m4s" {
				return false
			}
			rest := body("bytes.m4s", rangeFrom(req))
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", rangeFrom(req), rangeFrom(req)+int64(len(rest))-1, rangeFrom(req)+int64(len(rest))))
			w.WriteHeader(http.StatusPartialContent)
			w.Write(rest)
			return true
		})
		r.load("bytes.m3u8", 7300*time.Millisecond, false)
		r.want(t, Failed)
	})
}

// 7: the probe of a file whose server ignores ranges reads only what it
// needs, also of a file above 16 MiB.
func TestOwnProbeReadsOnlyWhatItNeeds(t *testing.T) {
	r := newRig(t, nil)
	data, _ := os.ReadFile(filepath.Join(fixtures(t), "src.mp3"))
	big := append(data, make([]byte, 17<<20)...)
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != "/big/src.mp3" {
			return false
		}
		w.Write(big)
		return true
	})
	r.load("big/src.mp3", 7300*time.Millisecond, false)
	r.want(t, Started)
	r.lands(t, 0, refOf(t, "src.mp3"), framesAt(7300*time.Millisecond), 0, 0)
}

// 8: AES-128 takes exactly 16 key bytes and whole PKCS#7 padding; an
// encrypted header piece needs its IV (enc.m3u8 in TestOwnFormsPlay plays
// one).
func TestOwnAESKeysAndPadding(t *testing.T) {
	t.Parallel()
	b := newBackend()
	seal := func(key, plain []byte) []byte {
		block, _ := aes.NewCipher(key)
		out := bytes.Clone(plain)
		cipher.NewCBCEncrypter(block, make([]byte, 16)).CryptBlocks(out, out)
		return out
	}
	for name, c := range map[string]struct{ key, plain []byte }{
		"a 32-byte key":  {bytes.Repeat([]byte("k"), 32), append(bytes.Repeat([]byte("x"), 15), 1)},
		"broken padding": {bytes.Repeat([]byte("k"), 16), append(bytes.Repeat([]byte("x"), 14), 1, 2)},
	} {
		keys := map[string][]byte{"key": c.key}
		if _, err := b.decrypt(context.Background(), &source{}, &hlsKey{address: "key"}, seal(c.key, c.plain), keys); err == nil {
			t.Errorf("%s: decrypted", name)
		}
	}
	playlist := func(iv string) error {
		text := "#EXTM3U\n#EXT-X-KEY:METHOD=AES-128,URI=\"k\"" + iv + "\n#EXT-X-MAP:URI=\"i.mp4\"\n#EXTINF:1,\na.m4s\n#EXT-X-ENDLIST\n"
		_, err := parsePlaylist(&source{}, text, &url.URL{Scheme: "https", Host: "a", Path: "/"})
		return err
	}
	if err := playlist(",IV=0x00000000000000000000000000000001"); err != nil {
		t.Fatalf("header piece with IV rejected: %v", err)
	}
	if playlist("") == nil {
		t.Error("an encrypted header piece without its IV was accepted")
	}
}

// 9: a playlist is bounded: entries, and the bytes of its addresses.
func TestOwnPlaylistIsBounded(t *testing.T) {
	t.Parallel()
	for name, path := range map[string]string{"entries": "/", "addresses": "/" + strings.Repeat("p", 2000) + "/"} {
		base := &url.URL{Scheme: "https", Host: "a", Path: path}
		limit := maxPieces
		if name == "addresses" {
			limit = smallLimit / len(base.String()+"a")
		}
		playlist := func(n int) error {
			text := "#EXTM3U\n" + strings.Repeat("#EXTINF:1,\na\n", n) + "#EXT-X-ENDLIST\n"
			_, err := parsePlaylist(&source{}, text, base)
			return err
		}
		if err := playlist(limit); err != nil {
			t.Errorf("%s: %d pieces rejected: %v", name, limit, err)
		}
		if playlist(limit+1) == nil {
			t.Errorf("%s: %d pieces accepted", name, limit+1)
		}
	}
}

// 10: an opening that times out reports the timeout, not the end of the
// decoder it stopped.
func TestOwnOpeningTimeoutIsTheCause(t *testing.T) {
	r := newRig(t, func(r *rig, c *Commands) {
		c.audioWait = 3 * time.Second
		decoderSays(r, c, "", "cat >/dev/null; sleep 30 # its output stays open, empty")
	})
	r.load("src.wav", 0, false)
	if e := r.want(t, Failed); !strings.Contains(e.Err.Error(), "timed out") || WhyOf(e.Err) != Passing {
		t.Fatalf("error %q (%d), want the timeout", e.Err, WhyOf(e.Err))
	}
}

// The re-review of 3bb13a4: a test for each finding, which failed on it.

// R1: a pause holds the feeder in a write to the full decoder pipe for
// longer than a network read may wait; the resume plays on, on the same
// request, with no recovery.
func TestOwnPauseIsNoNetworkStall(t *testing.T) {
	const readWait = 2 * time.Second
	r := newRig(t, func(_ *rig, c *Commands) { c.readWait = readWait })
	r.load("norange/src.wav", 0, false) // one whole answer: any other request is a recovery
	r.want(t, Started)
	r.sound(t, 0, sampleRate/2)
	r.p.SetPaused(true)
	time.Sleep(readWait + time.Second)
	n0 := r.f.count()
	r.p.SetPaused(false)
	r.sound(t, n0, 2*sampleRate)
	if reqs := r.s.requests(); len(reqs) != 1 || r.lookupCount() != 1 {
		t.Fatalf("%d requests, %d lookups after the pause, want 1 and 1", len(reqs), r.lookupCount())
	}
	select {
	case e := <-r.ev:
		t.Fatalf("event %+v", e)
	default:
	}
}

// R2: a cookie for a public suffix goes nowhere, nor one for a part of an
// IP address; yt-dlp's headers go only to its address's scheme, host and
// port.
func TestOwnCredentialsKeepTheirOrigin(t *testing.T) {
	t.Parallel()
	u, _ := url.Parse("https://cdn.example.co.uk/a/b.mp3")
	got := scopedCookies("a=1; Domain=.co.uk; Path=/; b=2; Domain=co.uk; Path=/; c=3; Domain=.example.co.uk; Path=/; "+
		"d=4; Domain=.uk; Path=/", u, time.Now())
	if fmt.Sprint(got) != "[{c 3 .example.co.uk / 0}]" {
		t.Fatalf("cookies %v", got)
	}
	ip, _ := url.Parse("https://127.0.0.1:8443/a")
	if got := scopedCookies("a=1; Domain=0.0.1; Path=/; b=2; Domain=127.0.0.1; Path=/", ip, time.Now()); fmt.Sprint(got) != "[{b 2 127.0.0.1 / 0}]" {
		t.Fatalf("cookies for an IP address %v", got)
	}
	src := &source{address: "https://cdn.example.com/a.m3u8", header: http.Header{"X-Canary": {"1"}}}
	for address, want := range map[string]bool{
		"https://cdn.example.com/b.ts":      true,
		"https://CDN.example.com:443/b.ts":  true,
		"http://cdn.example.com/b.ts":       false,
		"http://cdn.example.com:443/b.ts":   false,
		"https://cdn.example.com:8443/b.ts": false,
		"https://other.example.com/b.ts":    false,
	} {
		req, _ := http.NewRequest(http.MethodGet, address, nil)
		credentials(src, req)
		if (req.Header.Get("X-Canary") != "") != want {
			t.Errorf("%s: header sent %v, want %v", address, !want, want)
		}
	}
}

// R3: the range is the feeder's: one yt-dlp gives is dropped, and the
// feeder's is kept across a redirect.
func TestOwnRangeIsTheFeeders(t *testing.T) {
	r := newRig(t, func(r *rig, c *Commands) {
		script := filepath.Join(filepath.Dir(r.tmp), "yt-dlp")
		os.WriteFile(script, []byte("#!/bin/sh\ncat >/dev/null\necho '"+`{"url": "`+r.s.URL+`/r/src.wav", "protocol": "https", `+
			`"duration": 24, "http_headers": {"Range": "bytes=0-1", "X-Canary": "1"}}`+"'\n"), 0o700)
		c.Program = func(name string) (string, []string, error) {
			if name == "yt-dlp" {
				return viaShell(script)
			}
			return testpath.FFmpeg, nil, nil
		}
		c.Lookup = lookedUp(func(context.Context, string) (string, bool, time.Duration, error) {
			return "", false, 0, fmt.Errorf("odd: %w", ErrLookupNotUnderstood)
		})
	})
	r.load("yt", 0, false)
	r.want(t, Started)
	r.sound(t, 0, 2*sampleRate)
	continuous(t, r.f.heard(), 0, fix.ref, 0, 2*sampleRate)
	for _, req := range r.s.requests() {
		if from := rangeFrom(req); req.Header.Get("Range") != fmt.Sprintf("bytes=%d-%d", from, from+rangeBlock-1) {
			t.Fatalf("%s asked with Range %q", req.URL.Path, req.Header.Get("Range"))
		}
	}
}

// R4: a partial answer shorter than the range asked, by its Content-Range
// or by its body, is no whole piece: the rest is asked for, or the piece
// fails; the stream never goes on with a hole.
func TestOwnShortPartialAnswers(t *testing.T) {
	t.Parallel()
	data, _ := os.ReadFile(filepath.Join(fixtures(t), "bytes.m4s"))
	for _, c := range []struct {
		name  string
		write func(w http.ResponseWriter, from, to int64)
	}{
		{"a shorter range", func(w http.ResponseWriter, from, to int64) {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, from+999, len(data)))
			w.WriteHeader(http.StatusPartialContent)
			w.Write(data[from : from+1000])
		}},
		{"a body cut short", func(w http.ResponseWriter, from, to int64) {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
			w.WriteHeader(http.StatusPartialContent) // no length: the body ends when it ends
			w.Write(data[from : from+(to-from)/2])
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, nil)
			var once atomic.Bool
			r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
				first, last, _ := strings.Cut(strings.TrimPrefix(req.Header.Get("Range"), "bytes="), "-")
				from, _ := strconv.ParseInt(first, 10, 64)
				to, err := strconv.ParseInt(last, 10, 64)
				if req.URL.Path != "/bytes.m4s" || err != nil || to-from < 4000 || !once.CompareAndSwap(false, true) {
					return false
				}
				c.write(w, from, to)
				return true
			})
			r.load("bytes.m3u8", 7300*time.Millisecond, false)
			r.want(t, Started)
			r.lands(t, 0, refOf(t, "fm.m3u8"), framesAt(7300*time.Millisecond), 0, 0)
		})
	}
}

// R5: a fresh lookup during the opening that changes the source's form
// opens it again at the place asked, on the new source, which plays.
func TestOwnFormChangeWhileOpening(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, first, refused, then, ref string
	}{
		{"HLS to progressive", "fm.m3u8", "/fm-init.mp4", "src.wav", "src.wav"},
		{"another list", "fm.m3u8", "/fm-init.mp4", "ts.m3u8", "ts.m3u8"},
		{"progressive to HLS", "src.wav", "/src.wav", "fm.m3u8", "fm.m3u8"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, nil)
			var once atomic.Bool
			r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
				if req.URL.Path != c.refused || !once.CompareAndSwap(false, true) {
					return false
				}
				r.mu.Lock()
				r.pages[pagePrefix+c.first] = c.then
				r.mu.Unlock()
				http.Error(w, "no", http.StatusForbidden)
				return true
			})
			r.load(c.first, 7300*time.Millisecond, false)
			r.want(t, Started)
			r.lands(t, 0, refOf(t, c.ref), framesAt(7300*time.Millisecond), 0, 0)
			if n := r.lookupCount(); n != 2 {
				t.Fatalf("%d lookups, want 2", n)
			}
		})
	}
}

// R6: each piece has the header piece in force where it is listed: it is
// sent first, at a seek's entry the entry's own, and again wherever
// another is in force.
func TestOwnHeaderPieceChanges(t *testing.T) {
	t.Parallel()
	text, _ := os.ReadFile(filepath.Join(fixtures(t), "fm.m3u8"))
	init, _ := os.ReadFile(filepath.Join(fix.dir, "fm-init.mp4"))
	maps := strings.Replace(string(text), "fm3.m4s", "#EXT-X-MAP:URI=\"fm-init-b.mp4\"\nfm3.m4s", 1)
	for _, c := range []struct {
		at   time.Duration
		want string
	}{
		{0, "/fm-init.mp4 /fm0.m4s /fm1.m4s /fm2.m4s /fm-init-b.mp4 /fm3.m4s"},
		{7300 * time.Millisecond, "/fm-init.mp4 /fm1.m4s /fm2.m4s /fm-init-b.mp4 /fm3.m4s"},
		{15200 * time.Millisecond, "/fm-init-b.mp4 /fm3.m4s /fm4.m4s"},
	} {
		t.Run(fmt.Sprint(c.at), func(t *testing.T) {
			r := newRig(t, nil)
			r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
				switch req.URL.Path {
				case "/maps.m3u8":
					w.Write([]byte(maps))
				case "/fm-init-b.mp4":
					w.Write(init)
				default:
					return false
				}
				return true
			})
			r.load("maps.m3u8", c.at, false)
			r.want(t, Started)
			asked := func() string {
				var paths []string
				for _, req := range r.s.requests() {
					if req.URL.Path != "/maps.m3u8" {
						paths = append(paths, req.URL.Path)
					}
				}
				return strings.Join(paths, " ")
			}
			await(t, "the pieces", func() bool { return len(asked()) >= len(c.want) })
			if got := asked(); !strings.HasPrefix(got, c.want) {
				t.Fatalf("asked %s, want %s …", got, c.want)
			}
			ref := refOf(t, "fm.m3u8")
			if c.at > 0 {
				r.lands(t, 0, ref, framesAt(c.at), 0, 0)
				return
			}
			r.sound(t, 0, 14*sampleRate) // across the change
			continuous(t, r.f.heard(), 0, ref, 0, 13*sampleRate)
		})
	}
}

// R7: a helper's words give its failure a reason, the weightiest when there are
// several, in every spelling; its error keeps them and none of the rest.
func TestFailureGivesItsReason(t *testing.T) {
	t.Parallel()
	exit := exec.Command("/bin/sh", "-c", "exit 1").Run()
	for said, want := range map[string]Why{
		"":                                    Unclear,
		"Unsupported URL":                     Unclear,
		"only encrypted formats":              Unclear,
		"HTTP Error 401: Unauthorized":        Unclear,
		"HTTP Error 503: Service Unavailable": Passing,
		"<urlopen error [Errno 101] Network is unreachable>": Passing,
		"Read timed out":                                                        Passing,
		"Connection reset by peer":                                              Passing,
		"Temporary failure in name resolution":                                  Passing,
		"HTTP Error 429: Too Many Requests":                                     Limited,
		"HTTP Error 403: Forbidden":                                             Refused,
		"HTTP Error 403: Forbidden; Connection reset by peer":                   Refused,
		"Requested format is not available":                                     Refused,
		"HTTP Error 404: Not Found":                                             Gone,
		"HTTP Error 410: Gone; Read timed out":                                  Gone,
		"Video unavailable. This video has been removed by the uploader":        Gone,
		"Video unavailable. This content isn't available, try again later.":     Refused,
		"Video unavailable. Try again later. The session has been rate-limited": Limited,
		"Sign in to confirm you’re not a bot. Use --cookies":                    Limited,
		"Sign in to confirm your age. This video may be inappropriate":          Refused,
		"This video is DRM protected":                                           Locked,
		"HTTP Error 404: Not Found; the song is DRM-protected":                  Locked,
		"HTTP Error 429: Too Many Requests; Requested format is not available":  Limited,
	} {
		h := &helper{err: exit, stderr: &tailBuffer{}}
		fmt.Fprintf(h.stderr, "ERROR: [soundcloud] https://x.example/a?sig=CANARY: %s (CANARY-TOKEN)\n", said)
		for _, err := range []error{failure("yt-dlp", h, ytdlMarks), decoderFailure(h)} {
			if got := WhyOf(fmt.Errorf("opening: %w", err)); got != want || strings.Contains(err.Error(), "CANARY") {
				t.Errorf("%q: %q is %d, want %d and no secret", said, err, got, want)
			}
		}
	}
	for _, m := range whyMarks {
		for _, w := range m.words {
			h := &helper{err: exit, stderr: &tailBuffer{buf: []byte("ERROR: " + strings.ToUpper(w))}}
			for _, err := range []error{failure("yt-dlp", h, ytdlMarks), decoderFailure(h)} {
				if WhyOf(err) != m.why || !strings.Contains(err.Error(), w) {
					t.Errorf("%q: %q is %d, want %d and the word", w, err, WhyOf(err), m.why)
				}
			}
		}
	}
	for status, want := range map[statusError]Why{403: Passing, 404: Passing, 410: Passing, 408: Passing, 500: Passing, 503: Passing, 429: Limited, 401: Unclear, 416: Unclear, 600: Unclear} {
		if got := WhyOf(status); got != want {
			t.Errorf("%v is %d, want %d", status, got, want)
		}
	}
	for err, want := range map[error]Why{errRedirect: Unclear, io.EOF: Passing, errRefused: Passing, os.ErrDeadlineExceeded: Passing, errors.New("odd https://x.example/a?sig=CANARY"): Passing} {
		if got := netError(t.Context(), fmt.Errorf("Get: %w", err)); WhyOf(got) != want || strings.Contains(got.Error(), "CANARY") {
			t.Errorf("%v: %q is %d, want %d", err, got, WhyOf(got), want)
		}
	}
}

// R8: the adapter's seek is relative (Backend.Seek: "relative"): it reads
// the position, then asks for the difference. A device read between the
// two moves the place the backend seeks from: the landing is then within
// that one read of the target, never before it.
func TestOwnSeekWithAReadBetween(t *testing.T) {
	var moved time.Duration
	var r *rig
	r = newRig(t, func(r *rig, _ *Commands) {
		r.wrap = func(b *backend) Backend {
			return readBetween{b, func() {
				before, _ := b.PositionAndDuration()
				readOnce(b.out)
				after, _ := b.PositionAndDuration()
				moved = after - before
			}}
		}
	})
	gen := r.load("src.wav", 0, false)
	r.want(t, Started)
	r.sound(t, 0, sampleRate/2)
	n0 := r.f.count()
	r.seek(t, gen, 10*time.Second) // reads held: only readOnce reads
	if n := int(math.Round(moved.Seconds() * sampleRate)); n <= 0 || n > passFrames {
		t.Fatalf("the read between moved the position by %d frames, want 1..%d", n, passFrames)
	}
	r.lands(t, n0, fix.ref, framesAt(10*time.Second), 0, int(math.Round(moved.Seconds()*sampleRate)))
}

// readBetween calls between before each seek reaches the backend.
type readBetween struct {
	*backend
	between func()
}

func (b readBetween) Seek(ctx context.Context, d time.Duration) error {
	b.between()
	return b.backend.Seek(ctx, d)
}

// The security look at ec4352b: a test for each gap, which failed on it.

// S1: a cookie's expiry is checked at every request, not only at the
// lookup: one that expires between a look-ahead lookup and playback is not
// sent.
func TestOwnCookieExpiresAfterTheLookup(t *testing.T) {
	t.Parallel()
	u, _ := url.Parse("https://cdn.example.com/a.m3u8")
	lookedUp := time.Now().Add(-time.Hour)
	cs := scopedCookies(fmt.Sprintf("a=1; Domain=.example.com; Path=/; Expires=%d; b=2; Domain=.example.com; Path=/",
		lookedUp.Add(time.Minute).Unix()), u, lookedUp)
	if len(cs) != 2 {
		t.Fatalf("cookies at the lookup %v", cs)
	}
	if line := cookieLine(cs, u); line != "b=2" {
		t.Fatalf("Cookie %q after a's expiry, want b=2", line)
	}
}

// S2: hosts and domains are compared in one canonical form (ASCII lower
// case, no trailing dot), also for the public-suffix check.
func TestOwnHostsAreCanonical(t *testing.T) {
	t.Parallel()
	from, _ := url.Parse("https://media.example.co.uk./list.m3u8")
	to, _ := url.Parse("https://media.other.co.uk./part.ts")
	cs := scopedCookies("a=1; Domain=.co.uk.; Path=/; b=2; Domain=.CO.UK; Path=/; c=3; Domain=.Example.CO.uk.; Path=/", from, time.Now())
	if line := cookieLine(cs, to); line != "" {
		t.Fatalf("Cookie %q sent to another site under .co.uk", line)
	}
	same, _ := url.Parse("https://MEDIA.example.co.uk/part.ts")
	if line := cookieLine(cs, same); line != "c=3" {
		t.Fatalf("Cookie %q to the cookie's own domain, want c=3", line)
	}
	src := &source{address: "https://cdn.example.com./a.m3u8", header: http.Header{"X-Canary": {"1"}}}
	req, _ := http.NewRequest(http.MethodGet, "https://CDN.example.com/b.ts", nil)
	if credentials(src, req); req.Header.Get("X-Canary") == "" {
		t.Fatal("yt-dlp's header withheld from its own host in another spelling")
	}
}

// S3: a host that is not plain ASCII gets no credentials: Unicode case
// folding, which makes σ and ς one letter, is never the comparison.
func TestOwnNonASCIIHostsGetNoCredentials(t *testing.T) {
	t.Parallel()
	src := &source{address: "https://σ.example/a.m3u8", header: http.Header{"X-Canary": {"1"}}}
	for _, address := range []string{"https://ς.example/b.ts", "https://σ.example/b.ts", "https://Σ.example/b.ts"} {
		req, _ := http.NewRequest(http.MethodGet, address, nil)
		if credentials(src, req); req.Header.Get("X-Canary") != "" {
			t.Errorf("yt-dlp's header sent to %s", address)
		}
	}
	u, _ := url.Parse("https://σ.example/a.m3u8")
	if cs := scopedCookies("a=1; Path=/; b=2; Domain=σ.example; Path=/", u, time.Now()); len(cs) != 0 {
		t.Fatalf("cookies for a host that is not ASCII: %v", cs)
	}
	ascii, _ := url.Parse("https://cdn.example/a.m3u8")
	cs := scopedCookies("a=1; Domain=.example; Path=/", ascii, time.Now())
	other, _ := url.Parse("https://ſ.example/b.ts") // ſ folds to s
	if line := cookieLine(cs, other); line != "" {
		t.Fatalf("Cookie %q sent to a host that is not ASCII", line)
	}
}

// The live checks at dba1c01, and the rules of the tests that went with
// the borrowed engine.

// L1 (M14): an opening at or past the end of the data reports io.EOF, never
// what a decoder says of no input: an entry by bytes past a known size, a
// range answer 416, a place past the last piece.
func TestOwnOpeningAtTheEndIsTheEnd(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, page string
		at         time.Duration
		refuse     bool
	}{
		{"by bytes past the size", "src.mp3", 25 * time.Second, false},
		{"a range answer 416", "src.mp3", 7300 * time.Millisecond, true},
		{"past the last piece", "fm.m3u8", 30 * time.Second, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newRig(t, nil)
			r.length = 24 * time.Second
			if c.refuse {
				r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
					if rangeFrom(req) == 0 {
						return false
					}
					http.Error(w, "past the end", http.StatusRequestedRangeNotSatisfiable)
					return true
				})
			}
			r.p.Load(r.source(c.page, time.Minute), c.at, false)
			if e := r.want(t, Failed); !errors.Is(e.Err, io.EOF) {
				t.Fatalf("error %v, want io.EOF", e.Err)
			}
		})
	}
}

// Near the end of the data, after its feed has ended, a decoder that can't run
// here or lacks a part didn't come to the end of the song. One that merely has
// nothing to give did.
func TestDecoderFailingAtTheEndIsNotTheEnd(t *testing.T) {
	for name, c := range map[string]struct {
		make func(path string) error
		end  bool
	}{
		"built for another processor": {make: func(path string) error { return testpath.Crashes(path, "ILL", 0xC000001D) }},
		"lacks a part": {make: func(path string) error {
			return testpath.Script(path, "#!/bin/sh\ncat >/dev/null\necho '[aac] Decoder not found' >&2\nexit 1\n")
		}},
		"lacks a library": {make: func(path string) error { return testpath.Script(path, "#!/bin/sh\ncat >/dev/null\nexit 127\n") }},
		"nothing to give": {make: func(path string) error { return testpath.Script(path, "#!/bin/sh\ncat >/dev/null\nexit 1\n") }, end: true},
	} {
		t.Run(name, func(t *testing.T) {
			bad := filepath.Join(t.TempDir(), "ffmpeg")
			if err := c.make(bad); err != nil {
				t.Fatal(err)
			}
			r := newRig(t, func(r *rig, c *Commands) {
				c.Program = func(string) (string, []string, error) { return bad, nil, nil }
			})
			r.length = 24 * time.Second
			r.load("src.mp3", 23*time.Second, false) // entered by bytes: the rest is fed at once
			if e := r.want(t, Failed); errors.Is(e.Err, io.EOF) != c.end || !c.end && !strings.Contains(e.Err.Error(), "ffmpeg: ") {
				t.Fatalf("%v; the end: %v", e.Err, c.end)
			}
		})
	}
}

// yt-dlp's refusal, which may be over at once, is tried again: three runs in all.
func TestRefusedLookupIsTriedThreeTimes(t *testing.T) {
	var runs string
	r := newRig(t, func(r *rig, c *Commands) {
		runs = filepath.ToSlash(filepath.Join(t.TempDir(), "runs"))
		script := filepath.Join(filepath.Dir(r.tmp), "yt-dlp")
		os.WriteFile(script, []byte("#!/bin/sh\necho run >>'"+runs+"'\necho 'ERROR: HTTP Error 403: Forbidden' >&2\nexit 1\n"), 0o700)
		c.Program = func(string) (string, []string, error) { return viaShell(script) }
		c.Lookup = nil
	})
	r.load("src.wav", 0, false)
	if e := r.want(t, Failed); WhyOf(e.Err) != Refused {
		t.Fatalf("%v is %d", e.Err, WhyOf(e.Err))
	}
	if b, _ := os.ReadFile(runs); strings.Count(string(b), "run") != 3 {
		t.Fatalf("yt-dlp ran %d times", strings.Count(string(b), "run"))
	}
}

// lookups is a rig whose lookups are recorded, in order, each giving the
// page's address with ?sig=n, n counting the lookups.
func lookupsRig(t *testing.T) (*rig, func() []string) {
	var mu sync.Mutex
	var asked []string
	r := newRig(t, func(r *rig, c *Commands) {
		inner := inParts(c.Lookup)
		c.Lookup = lookedUp(func(ctx context.Context, page string) (string, bool, time.Duration, error) {
			address, hls, length, err := inner(ctx, page)
			mu.Lock()
			defer mu.Unlock()
			asked = append(asked, strings.TrimPrefix(page, pagePrefix))
			return fmt.Sprintf("%s?sig=%d", address, len(asked)), hls, length, err
		})
	})
	return r, func() []string { mu.Lock(); defer mu.Unlock(); return slices.Clone(asked) }
}

// sigs are the signatures the stand was asked for name with, in order.
func (r *rig) sigs(name string) []string {
	var out []string
	for _, req := range r.s.requests() {
		if req.URL.Path == "/"+name {
			out = append(out, req.URL.Query().Get("sig"))
		}
	}
	return out
}

// L3 (from own_lookup_test.go): the own lookup serves every opening, a
// resume at its place, the next, the previous, a jump and the prepared
// next track, and yt-dlp never runs; a seek that opens looks nothing up,
// one whose request is refused looks up afresh and opens the fresh address
// at its target; an open refused at its first request does the same. A page
// opened again within lookAheadLifetime of its lookup is not looked up again,
// but on the address found then; one looked up longer ago is, afresh.
func TestOwnLookupServesEveryOpening(t *testing.T) {
	t.Parallel()
	check := func(t *testing.T, r *rig, asked func() []string, want ...string) {
		t.Helper()
		r.mu.Lock()
		defer r.mu.Unlock()
		if got := asked(); !slices.Equal(got, want) || slices.Contains(r.programs, "yt-dlp") {
			t.Fatalf("own lookup asked for %v, want %v; programs %v", got, want, r.programs)
		}
	}
	for _, c := range []struct {
		name  string
		age   time.Duration // of what was looked up, whenever a page is opened again
		again bool          // that is too old
	}{
		{"queue openings", lookAheadLifetime + time.Second, true},
		{"queue openings, remembered", lookAheadLifetime - time.Minute, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, asked := lookupsRig(t)
			r.f.speed = 2 // unhurried
			first, second, last := "src.wav", "fm.m3u8", "short.wav"
			var want []string
			opens := func(page string, afresh bool) { // on its latest address
				t.Helper()
				if afresh {
					want = append(want, page)
				}
				check(t, r, asked, want...)
				sig := ""
				for i, p := range want {
					if p == page {
						sig = fmt.Sprint(i + 1)
					}
				}
				if sigs := r.sigs(page); len(sigs) == 0 || sigs[len(sigs)-1] != sig {
					t.Fatalf("%s asked with %v, want %s last", page, sigs, sig)
				}
			}
			ages := func() {
				r.b.recentMu.Lock()
				defer r.b.recentMu.Unlock()
				for _, s := range r.b.recent {
					s.at = time.Now().Add(-c.age)
				}
			}
			r.load(first, 20*time.Second, false)
			r.want(t, Started)
			r.lands(t, 0, fix.ref, framesAt(20*time.Second), 0, 1) // the chirp is silent at 20 s, a frame lands takes for leading silence
			opens(first, true)
			r.load(second, 0, false)
			r.want(t, Started)
			opens(second, true)
			ages()
			r.load(first, 0, false)
			r.want(t, Started)
			opens(first, c.again)
			r.f.standsAt(r.f.count() + sampleRate)
			gen := r.p.Load(r.source(last, 3*time.Second), 0, false)
			r.want(t, Started)
			opens(last, true)
			ages()
			r.prepares(t, gen, 1, r.source(first, 24*time.Second))
			r.want(t, Advanced)
			opens(first, c.again)
		})
	}
	t.Run("seek", func(t *testing.T) {
		r, asked := lookupsRig(t)
		gen := r.load("src.wav", 0, false)
		r.want(t, Started)
		r.sound(t, 0, sampleRate/2)
		n0 := r.f.count()
		r.seek(t, gen, 10*time.Second)
		r.f.awaitFind(t, "the seek", n0, fix.ref, framesAt(10*time.Second), 2048)
		check(t, r, asked, "src.wav")
		var refused atomic.Bool // the first address has expired: an opening on it (a WAV opens from its start) is refused
		r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
			if req.URL.Query().Get("sig") != "1" || rangeFrom(req) != 0 {
				return false
			}
			refused.Store(true)
			http.Error(w, "expired", http.StatusForbidden)
			return true
		})
		n0 = r.f.count()
		r.seek(t, gen, 15*time.Second)
		r.f.awaitFind(t, "the seek on the fresh address", n0, fix.ref, framesAt(15*time.Second), 2048)
		check(t, r, asked, "src.wav", "src.wav")
		if sigs := r.sigs("src.wav"); !refused.Load() || sigs[len(sigs)-1] != "2" {
			t.Fatalf("refused %v; asked with %v, want the fresh address last", refused.Load(), sigs)
		}
	})
	t.Run("re-lookup after a 403", func(t *testing.T) {
		r, asked := lookupsRig(t)
		var refused atomic.Bool
		r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
			if !refused.CompareAndSwap(false, true) {
				return false
			}
			http.Error(w, "expired", http.StatusForbidden)
			return true
		})
		r.load("src.wav", 0, false)
		r.want(t, Started)
		r.sound(t, 0, sampleRate/2)
		check(t, r, asked, "src.wav", "src.wav")
		if sigs := r.sigs("src.wav"); sigs[0] != "1" || sigs[len(sigs)-1] != "2" {
			t.Fatalf("asked with %v, want the refused address, then the fresh one", sigs)
		}
	})
}

// L4 (from short_test.go, E4b, E4d): a stream that ends cleanly before its
// looked-up length is looked up afresh and opened again at the place it
// ended, on the fresh address: one that ends there again has ended
// naturally and the next track follows; one that plays on is heard on from
// that place, nothing skipped or played twice.
func TestOwnEarlyCleanEndReopensAtTheSamePlace(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, then string }{{"same end", "short.wav"}, {"plays on", "src.wav"}} {
		t.Run(c.name, func(t *testing.T) {
			r, asked := lookupsRig(t)
			r.length = 24 * time.Second // short.wav holds 3 s
			r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
				if req.URL.Query().Get("sig") == "2" && req.URL.Path == "/short.wav" && c.then != "short.wav" {
					http.Redirect(w, req, "/"+c.then+"?sig=2", http.StatusFound)
					return true
				}
				return false
			})
			r.p.Load(r.source("short.wav", 24*time.Second), 0, false)
			r.want(t, Started)
			if c.then == "short.wav" { // the end confirmed is the caller's cue for the next track
				if e := r.want(t, Ended); e.Err != nil || e.Final < 2900*time.Millisecond || e.Final > 3100*time.Millisecond {
					t.Fatalf("end %+v (%v), want the natural end at 3 s", e, e.Err)
				}
			} else {
				r.sound(t, 0, 6*sampleRate)
				continuous(t, r.f.heard(), 0, fix.ref, 0, 6*sampleRate)
				select {
				case e := <-r.ev:
					t.Fatalf("event %+v (%v)", e, e.Err)
				default:
				}
			}
			if got := asked(); !slices.Equal(got, []string{"short.wav", "short.wav"}) {
				t.Fatalf("lookups %v, want the track looked up once again", got)
			}
			if sigs := r.sigs(c.then); sigs[len(sigs)-1] != "2" {
				t.Fatalf("asked %s with %v, want the fresh address", c.then, sigs)
			}
		})
	}
}

// L5 (from short_test.go): a stream that ends cleanly at its looked-up
// length has ended naturally: one lookup.
func TestOwnNaturalEndLooksUpOnce(t *testing.T) {
	r, asked := lookupsRig(t)
	r.length = 3 * time.Second
	r.p.Load(r.source("short.wav", 3*time.Second), 0, false)
	r.want(t, Started)
	if e := r.want(t, Ended); e.Err != nil {
		t.Fatalf("end %+v (%v), want the natural end", e, e.Err)
	}
	if got := asked(); len(got) != 1 {
		t.Fatalf("lookups %v, want one", got)
	}
}

// L6 (from ytdl_lookahead_test.go): a look-ahead starts only its lookup,
// yt-dlp here, and no decoder.
func TestOwnLookAheadStartsOnlyTheLookup(t *testing.T) {
	r := newRig(t, func(r *rig, c *Commands) {
		script := filepath.Join(filepath.Dir(r.tmp), "yt-dlp")
		os.WriteFile(script, []byte(ytdlScript(filepath.Join(filepath.Dir(r.tmp), "ytdl.log"), r.s.URL+"/fm.m3u8")), 0o700)
		program := c.Program
		c.Program = func(n string) (string, []string, error) {
			if n == "yt-dlp" {
				return viaShell(script)
			}
			return program(n)
		}
		inner := inParts(c.Lookup)
		c.Lookup = lookedUp(func(ctx context.Context, page string) (string, bool, time.Duration, error) {
			if strings.HasSuffix(page, "/yt") {
				return "", false, 0, fmt.Errorf("odd: %w", ErrLookupNotUnderstood)
			}
			return inner(ctx, page)
		})
	})
	gen := r.load("src.wav", 0, false)
	r.want(t, Started)
	r.mu.Lock()
	before := len(r.pids)
	r.mu.Unlock()
	if !r.p.LookAhead(gen, r.source("yt", 24*time.Second).Location) {
		t.Fatal("look-ahead not taken")
	}
	await(t, "the look-ahead", func() bool {
		r.b.lookMu.Lock()
		defer r.b.lookMu.Unlock()
		if r.b.look == nil {
			return false
		}
		select {
		case <-r.b.look.done:
			return true
		default:
			return false
		}
	})
	time.Sleep(50 * time.Millisecond)
	r.mu.Lock()
	defer r.mu.Unlock()
	log, _ := os.ReadFile(filepath.Join(filepath.Dir(r.tmp), "ytdl.log"))
	if n := len(r.pids) - before; n != 1 || strings.Count(string(log), "batch ") != 1 || r.b.look.src == nil {
		t.Fatalf("look-ahead started %d processes, yt-dlp ran %d times (looked up: %v), want just the lookup",
			n, strings.Count(string(log), "batch "), r.b.look.src != nil)
	}
}

// versionsRig is a rig whose every lookup gives the page under /vN/, N
// counting the lookups, so that each lookup's requests are told apart;
// refuse says which are refused (403).
func versionsRig(t *testing.T, refuse func(v int, name string) bool) *rig {
	r := newRig(t, func(r *rig, c *Commands) {
		inner := inParts(c.Lookup)
		c.Lookup = lookedUp(func(ctx context.Context, page string) (string, bool, time.Duration, error) {
			address, hls, length, err := inner(ctx, page)
			return strings.Replace(address, r.s.URL+"/", fmt.Sprintf("%s/v%d/", r.s.URL, r.lookupCount()), 1), hls, length, err
		})
	})
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		var v int
		if n, _ := fmt.Sscanf(req.URL.Path, "/v%d/", &v); n != 1 {
			return false
		}
		_, name, _ := strings.Cut(strings.TrimPrefix(req.URL.Path, "/"), "/")
		if refuse(v, name) {
			http.Error(w, "refused", http.StatusForbidden)
			return true
		}
		req.URL.Path = "/" + name
		return false
	})
	return r
}

// asked counts the requests for name under lookup v's address.
func (r *rig) asked(v int, name string) int {
	n := 0
	for _, req := range r.s.requests() {
		if req.URL.Path == fmt.Sprintf("/v%d/%s", v, name) {
			n++
		}
	}
	return n
}

// L7 (M6, M6b): a refused master list, stream list, header piece or AES-128
// key is looked up afresh and the track plays on at its place on the fresh
// address, as a refused piece does: before the first sound and when opened
// after an end.
func TestOwnRefusedListIsLookedUpAfresh(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, page, refused string }{
		{"stream list", "fm.m3u8", "fm.m3u8"},
		{"master list", "master.m3u8", "master.m3u8"},
		{"stream list of a master", "master.m3u8", "fm.m3u8"},
		{"header piece", "fm.m3u8", "fm-init.mp4"},
		{"key", "enc.m3u8", "key.bin"},
		{"after an end", "fm.m3u8", "fm.m3u8"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := versionsRig(t, func(v int, name string) bool { return v == 1 && name == c.refused })
			ref := refOf(t, "fm.m3u8")
			if c.name == "after an end" {
				r.p.LoadAfterEnd(r.source(c.page, 24*time.Second), false)
				r.want(t, Started)
				r.sound(t, 0, 2*sampleRate)
				continuous(t, r.f.heard(), 0, ref, 0, 2*sampleRate)
			} else {
				r.p.Load(r.source(c.page, 24*time.Second), 7300*time.Millisecond, false)
				r.want(t, Started)
				r.lands(t, 0, ref, framesAt(7300*time.Millisecond), 0, 0)
			}
			if n := r.lookupCount(); n != 2 || r.asked(1, c.refused) != 1 || r.asked(2, c.refused) == 0 {
				t.Fatalf("%d lookups; %s asked %d times of the first address, %d of the fresh one",
					n, c.refused, r.asked(1, c.refused), r.asked(2, c.refused))
			}
		})
	}
}

// L8 (M6): an address that expires at a seek or while playing is looked up
// afresh; a stream list refused on that lookup is looked up once more, and
// the track plays on at the seek's target, or where it was.
func TestOwnRefusedListOnAFreshLookup(t *testing.T) {
	t.Parallel()
	for _, seek := range []bool{true, false} {
		t.Run(map[bool]string{true: "at a seek", false: "while playing"}[seek], func(t *testing.T) {
			var expired atomic.Bool
			r := versionsRig(t, func(v int, name string) bool {
				return v == 1 && expired.Load() || v == 2 && name == "fm.m3u8"
			})
			ref := refOf(t, "fm.m3u8")
			gen := r.load("fm.m3u8", 0, false)
			r.want(t, Started)
			if !seek {
				expired.Store(true)
				r.sound(t, 0, 20*sampleRate)
				continuous(t, r.f.heard(), 0, ref, 0, 20*sampleRate)
			} else {
				r.sound(t, 0, sampleRate/2)
				n0 := r.f.count()
				r.b.out.pass.Lock()
				time.Sleep(100 * time.Millisecond) // the feed waits on the decoder: nothing more is asked of the first address
				expired.Store(true)
				r.p.SeekTo(gen, 17*time.Second)
				await(t, "the seek to run", func() bool { r.p.mu.Lock(); defer r.p.mu.Unlock(); return !r.p.seekRun })
				r.b.out.pass.Unlock()
				r.lands(t, n0, ref, framesAt(17*time.Second), 0, 0)
			}
			if n := r.lookupCount(); n != 3 || r.asked(2, "fm.m3u8") != 1 || r.asked(3, "fm.m3u8") != 1 {
				t.Fatalf("%d lookups; lists asked %d, %d times of the second and third", n, r.asked(2, "fm.m3u8"), r.asked(3, "fm.m3u8"))
			}
			select {
			case e := <-r.ev:
				t.Fatalf("event %+v (%v)", e, e.Err)
			default:
			}
		})
	}
}

// L9 (M6, M14): a stream list refused again on the fresh lookups fails the
// load in the refused words once the budget is spent (while playing: it
// ends with them); a successor prepared meanwhile never plays.
func TestOwnListRefusedAgainFails(t *testing.T) {
	t.Parallel()
	t.Run("before the first sound", func(t *testing.T) {
		r := versionsRig(t, func(v int, name string) bool { return name == "fm.m3u8" })
		r.load("fm.m3u8", 0, false)
		e := r.want(t, Failed)
		if !strings.Contains(strings.ToLower(e.Err.Error()), "http error 403") {
			t.Fatalf("error %q, want the refusal's words", e.Err)
		}
		if n := r.lookupCount(); n < 2 || n > 4 || audible(r.f.heard()) != 0 {
			t.Fatalf("%d lookups, %d frames heard; want a fresh lookup, within the budget, and nothing heard", n, audible(r.f.heard()))
		}
	})
	t.Run("while playing, a successor prepared", func(t *testing.T) {
		var expired atomic.Bool
		r := versionsRig(t, func(v int, name string) bool { return v == 1 && expired.Load() || v > 1 && name == "fm.m3u8" })
		r.f.standsAt(sampleRate)
		gen := r.p.Load(r.source("fm.m3u8", 6*time.Second), 0, false)
		r.want(t, Started)
		r.p.Prepare(&Plan{Gen: gen, Entry: 2, Src: r.source("short.wav", 3*time.Second)})
		await(t, "the preparation", func() bool { r.b.mu.Lock(); defer r.b.mu.Unlock(); return r.b.next != nil })
		expired.Store(true)
		r.f.goesOn()
		e := r.want(t, Ended) // a load that breaks off while playing ends with its cause, never advances
		if e.Err == nil || !strings.Contains(strings.ToLower(e.Err.Error()), "http error 403") {
			t.Fatalf("end %+v (%v), want the refusal's words", e, e.Err)
		}
		// Ended reports the decoder boundary. The mixer can still have
		// samples in flight. Check both sides of the event, including the
		// entire tail, against an independent decode up to that boundary.
		time.Sleep(200 * time.Millisecond)
		heard := r.f.heard() // complete observation, including device silence
		ref := refOf(t, "fm.m3u8")
		end := framesAt(e.Final)
		if end <= 0 || end > len(ref) {
			t.Fatalf("unexpected end at frame %d", end)
		}
		// Ignore the device's silence, but account for every other sample,
		// exactly once.
		i := 0
		for k, frame := range ref[:end] {
			if frame == [2]float64{} {
				continue
			}
			for i < len(heard) && heard[i] == [2]float64{} {
				i++
			}
			if i == len(heard) || heard[i] != frame {
				t.Fatalf("device frame %d does not match refused track frame %d of %d", i, k, end)
			}
			i++
		}
		if n := audible(heard[i:]); n != 0 {
			t.Fatalf("%d extra frames after the refused track", n)
		}
		select {
		case more := <-r.ev:
			t.Fatalf("unexpected event after refusal: %+v", more)
		default:
		}
	})
}
