package addon

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"afloat/library"
	"afloat/soundcloud"
	"afloat/source"

	"afloat/internal/testpath"
)

func TestMain(m *testing.M) {
	if dir := os.Getenv("AFLOAT_KEPT"); dir != "" {
		f, _ := os.OpenFile(filepath.Join(dir, "asked"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err := run(func(c *http.Client) {
			c.Transport = recorded(func(what string) { fmt.Fprintln(f, what) })
			if at := os.Getenv("TEST_CLOUD"); at != "" {
				c.Transport = signedBy(at, c.Transport)
			}
		}); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const (
	public  = `,"sharing":"public"`
	private = `,"sharing":"private","secret_token":"s-Hidden"`
	likes   = 10_000
)

func track(id int, more string) string {
	return fmt.Sprintf(`{"kind":"track","id":%d,"title":"Söng \"%d\" <&> 歌","full_duration":%d,"permalink_url":"https://soundcloud.com/someone/t%d","waveform_url":"https://wave.sndcdn.com/%d.json",
 "artwork_url":"https://i1.sndcdn.com/a%d-large.jpg","user":{"username":"Someone","avatar_url":"https://i1.sndcdn.com/u-large.jpg"},"publisher_metadata":{"artist":"Else"}%s}`, id, id, 100123+id, id, id, id, more)
}

func list(id int, more string, songs ...string) string {
	return fmt.Sprintf(`{"kind":"playlist","id":%d,"title":"List %d","permalink_url":"https://soundcloud.com/someone/sets/l%d","track_count":%d,"user":{"username":"Someone"},"tracks":[%s]%s}`, id, id, id, len(songs), strings.Join(songs, ","), more)
}

// recorded is SoundCloud as far as the tests ask it, without a network.
func recorded(note func(string)) http.RoundTripper {
	var mu sync.Mutex
	offer := func(protocol, address string) string {
		return `,"media":{"transcodings":[{"url":"` + address + `","preset":"mp3","duration":100123,"quality":"sq","format":{"protocol":"` + protocol + `","mime_type":"audio/mpeg"}}]}`
	}
	return transport(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		q.Del("client_id")
		what := r.URL.Host + r.URL.Path + "?" + q.Encode()
		mu.Lock()
		note(what)
		mu.Unlock()
		status, text, header := 200, "", http.Header{}
		at, page := r.URL.Path, q.Get("url")
		switch {
		case r.Header.Get("Authorization") != "":
			status = 500
		case r.URL.Host == "soundcloud.com":
			text = `<script crossorigin src="https://a-v2.sndcdn.com/assets/0.js"></script>`
		case r.URL.Host == "a-v2.sndcdn.com":
			text = `x({client_id:"abcdefghijabcdefghijabcdefghij12"})`
		case r.URL.Host == "wave.sndcdn.com":
			text = `{"width":4,"height":140,"samples":[1,2.5,3,140]}`
		case strings.Contains(q.Get("q"), "limited"):
			status = 429
		case strings.Contains(q.Get("q"), "quiet"):
			status = 429
			header.Set("Retry-After", "2")
		case strings.Contains(q.Get("q"), "no network"):
			return nil, errors.New("no route to host")
		case strings.Contains(q.Get("q"), "rubbish"):
			text = "<html>"
		case at == "/search/tracks":
			text = `{"collection":[` + track(1, public) + "," + track(2, private) + "," + track(3, public+`,"policy":"SNIP"`) + "," + track(4, public+`,"policy":"BLOCK"`) + `]}`
		case at == "/search/playlists":
			text = `{"collection":[` + list(20, public, track(5, public), track(6, private)) + "," + list(21, private) + `]}`
		case at == "/search/users":
			text = `{"collection":[{"kind":"user","id":7,"username":"Some One","permalink_url":"https://soundcloud.com/someone","avatar_url":"https://i1.sndcdn.com/u.jpg","likes_count":3,"playlist_count":2}]}`
		case at == "/resolve" && strings.HasSuffix(page, "/someone"):
			text = `{"kind":"user","id":7,"username":"Some One","permalink_url":"https://soundcloud.com/someone"}`
		case at == "/resolve" && strings.Contains(page, "/sets/l20"):
			text = list(20, public, track(5, public), `{"id":6}`, track(8, public))
		case at == "/resolve" && strings.Contains(page, "/sets/l21/s-Hidden"):
			text = list(21, private, track(5, public), track(9, private))
		case at == "/resolve" && strings.Contains(page, "/t2/s-Hidden"):
			text = track(2, private+offer("progressive", "https://api-v2.soundcloud.com/media/2"))
		case at == "/resolve" && strings.HasSuffix(page, "/t1"):
			text = track(1, public+offer("progressive", "https://api-v2.soundcloud.com/media/1"))
		case at == "/resolve" && strings.HasSuffix(page, "/t3"):
			text = track(3, public+offer("hls", "https://api-v2.soundcloud.com/media/3"))
		case at == "/resolve" && strings.HasSuffix(page, "/t4"):
			text = track(4, public+`,"policy":"BLOCK"`)
		case at == "/resolve" && strings.HasSuffix(page, "/t5"):
			text = track(5, public+offer("ctr-encrypted-hls", "https://api-v2.soundcloud.com/media/5"))
		case at == "/resolve" && strings.HasSuffix(page, "/t6"):
			text = track(6, private)
		case at == "/resolve" && strings.HasSuffix(page, "/t9"):
			text = `{"kind":"something new"}`
		case strings.HasPrefix(at, "/media/"):
			text = `{"url":"https://media.sndcdn.com` + at + `?Policy=a&Signature=b~_-"}`
		case at == "/tracks":
			var all []string
			for _, n := range strings.Split(q.Get("ids"), ",") {
				id, _ := strconv.Atoi(n)
				more := public
				if id == 6 {
					more = private
				}
				all = append(all, track(id, more))
			}
			text = "[" + strings.Join(all, ",") + "]"
		case strings.HasPrefix(at, "/system-playlists/"):
			text = `{"kind":"system-playlist","tracks":[` + track(1, public) + "," + track(3, public) + `,{"id":6}]}`
		case at == "/users/7/tracks":
			text = `{"collection":[` + track(1, public) + "," + track(3, public) + `]}`
		case at == "/users/7/track_likes":
			from, _ := strconv.Atoi(q.Get("offset"))
			var all []string
			for i := from; i < from+1000; i++ {
				all = append(all, `{"created_at":"`+time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(-time.Duration(i)*time.Hour).Format(time.RFC3339)+`","track":`+track(1000+i, public)+`}`)
			}
			text = `{"collection":[` + strings.Join(all, ",") + `]`
			if from+1000 < likes {
				text += fmt.Sprintf(`,"next_href":"https://api-v2.soundcloud.com/users/7/track_likes?limit=200&offset=%d"`, from+1000)
			}
			text += "}"
		case at == "/users/7/playlists_without_albums":
			text = `{"collection":[{"id":20,"title":"a"},{"id":22,"title":"b"},{"id":23,"title":"c"}]}`
		case at == "/users/7/playlist_likes":
			text = `{"collection":[{"playlist":{"id":24,"title":"d"}}]}`
		case at == "/playlists/20":
			text = list(20, public, track(5, public), `{"id":6}`)
		case at == "/playlists/22": // one that is liked turns out to be private
			text = list(22, public, track(8, public), track(1003, private))
		case at == "/playlists/23": // it can't be read, the others can
			text = `{"kind":"playlist"}`
		case at == "/playlists/24":
			text = list(24, public, track(12, public), track(8, public))
		default:
			status = 404
		}
		return &http.Response{StatusCode: status, Header: header, Request: r, Body: io.NopCloser(strings.NewReader(text))}, nil
	})
}

// told is what the player is told of private songs.
type told struct {
	mu   sync.Mutex
	keys []library.Key
	slow time.Duration
}

func (o *told) private(k library.Key) {
	time.Sleep(o.slow)
	o.mu.Lock()
	defer o.mu.Unlock()
	o.keys = append(o.keys, k)
}

func (o *told) all() []library.Key {
	o.mu.Lock()
	defer o.mu.Unlock()
	was := o.keys
	o.keys = nil
	return was
}

type folders struct {
	cache, kept, bin string
	account, cloud   string // with a sign-in: its file, and who takes it
	set              func(*source.Program)
	lent             string // YouTube's cache
}

func (f folders) command() *exec.Cmd {
	c := exec.Command(os.Args[0])
	c.Env = []string{"AFLOAT_CACHE=" + f.cache, "AFLOAT_KEPT=" + f.kept, "AFLOAT_ACCOUNT=" + f.account, "AFLOAT_LENT=" + f.lent, "AFLOAT_SONGS=" + os.Getenv("AFLOAT_SONGS"), "TEST_CLOUD=" + f.cloud, "PATH=" + f.bin, "HOME=" + f.bin, "HTTPS_PROXY=http://127.0.0.1:1"}
	return c
}

func (f folders) starts(t *testing.T, hidden *told) (*source.Program, source.Source) {
	t.Helper()
	p := &source.Program{Wait: 10 * time.Second, Grace: 5 * time.Second,
		Known:   &source.Known{ID: library.SoundCloud, Takes: soundcloud.Link, Artist: soundcloud.Artist, ArtistList: soundcloud.ArtistList, Page: soundcloud.ProfilePage, Private: hidden.private},
		Command: f.command}
	if f.set != nil {
		f.set(p)
	}
	t.Cleanup(p.Close)
	s, err := p.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return p, s
}

func (f folders) asked() []string {
	raw, _ := os.ReadFile(filepath.Join(f.kept, "asked"))
	os.Truncate(filepath.Join(f.kept, "asked"), 0)
	return strings.Fields(string(raw))
}

func temporary(t *testing.T) folders {
	return folders{cache: t.TempDir(), kept: t.TempDir(), bin: t.TempDir()}
}

// both is SoundCloud over the line and without it, side by side.
type both struct {
	t                *testing.T
	over, here       source.Source
	overTold, inTold *told
	f                folders
	mu               sync.Mutex
	hereAsked        []string
}

func beside(t *testing.T) *both {
	b := &both{t: t, overTold: &told{}, inTold: &told{}, f: temporary(t)}
	_, b.over = b.f.starts(t, b.overTold)
	c := soundcloud.New(t.TempDir(), slog.New(slog.DiscardHandler))
	c.HTTP.Transport = recorded(func(what string) { b.mu.Lock(); b.hereAsked = append(b.hereAsked, what); b.mu.Unlock() })
	c.Private = b.inTold.private
	b.here = soundcloud.Source(c)
	return b
}

func kinds(err error) (all []source.Kind) {
	for k := source.Passing; k <= source.Unfit; k++ {
		if source.Has(err, k) {
			all = append(all, k)
		}
	}
	return append(all, source.KindOf(err))
}

// same compares what f gives both ways, what was called private, and what
// SoundCloud was asked.
func (b *both) same(what string, f func(o source.Source) (any, error)) {
	b.t.Helper()
	b.f.asked()
	b.hereAsked = nil
	x, xe := f(b.over)
	y, ye := f(b.here)
	if !reflect.DeepEqual(x, y) {
		b.t.Errorf("%s: %.600s\nwithout the line: %.600s", what, fmt.Sprintf("%+v", x), fmt.Sprintf("%+v", y))
	}
	if (xe == nil) != (ye == nil) || xe != nil && (library.Short(ye.Error()) != xe.Error() || !slices.Equal(kinds(xe), kinds(ye))) {
		b.t.Errorf("%s: %v %v, without the line: %v %v", what, xe, kinds(xe), ye, kinds(ye))
	}
	if x, y := b.overTold.all(), b.inTold.all(); !slices.Equal(x, y) {
		b.t.Errorf("%s: private %v, without the line %v", what, x, y)
	}
	if x := b.f.asked(); !slices.Equal(x, b.hereAsked) {
		b.t.Errorf("%s: asked %q, without the line %q", what, x, b.hereAsked)
	}
}

type opened struct {
	List   library.List
	Places []library.Place
}

// Whatever a guest asks SoundCloud, the answer, what turned out to be private
// and the requests are the same through the line and without it.
func TestSameThroughTheLine(t *testing.T) {
	b, ctx := beside(t), t.Context()
	for _, words := range []string{"blue song", "no network", "rubbish", "limited"} {
		b.same("search "+words, func(o source.Source) (any, error) { return o.Search(ctx, words) })
		b.same("lists "+words, func(o source.Source) (any, error) { return o.Lists(ctx, words) })
		b.same("people "+words, func(o source.Source) (any, error) { return o.Account.People(ctx, words) })
	}
	b.same("a person's page", func(o source.Source) (any, error) {
		return o.Account.People(ctx, "https://soundcloud.com/someone")
	})
	for _, page := range []string{"https://soundcloud.com/someone", "https://soundcloud.com/nobody"} {
		b.same("profile "+page, func(o source.Source) (any, error) {
			id, name, err := o.Account.Profile(ctx, page)
			return []any{id, name}, err
		})
	}
	for _, page := range []string{"https://soundcloud.com/someone/sets/l20", "https://soundcloud.com/someone/sets/l21/s-Hidden", "https://soundcloud.com/someone/t1", "https://soundcloud.com/someone/t2/s-Hidden", "https://soundcloud.com/someone", "https://soundcloud.com/someone/gone"} {
		b.same("open "+page, func(o source.Source) (any, error) {
			l, places, err := o.Open(ctx, page)
			if l.Fetched = (time.Time{}); err != nil {
				l = library.List{}
			}
			return opened{l, places}, err
		})
	}
	song := library.Place{Key: "soundcloud:1", Address: "https://soundcloud.com/someone/t1", Waveform: "https://wave.sndcdn.com/1.json"}
	b.same("after", func(o source.Source) (any, error) { return o.After(ctx, song) })
	b.same("ask", func(o source.Source) (any, error) { return o.Ask(ctx, song) })
	b.same("songs", func(o source.Source) (any, error) { return o.Songs(ctx, []string{"1", "6", "x", "30"}) })
	b.same("drawn", func(o source.Source) (any, error) { return o.Drawn(ctx, song) })
	b.same("drawn elsewhere", func(o source.Source) (any, error) {
		return o.Drawn(ctx, library.Place{Key: "soundcloud:1", Waveform: "https://example.org/x"})
	})
	for _, page := range []string{"t1", "t2/s-Hidden", "t3", "t4", "t5", "gone"} {
		b.same("stream "+page, func(o source.Source) (any, error) {
			return o.Stream(ctx, source.Want{Address: "https://soundcloud.com/someone/" + page})
		})
	}
	if b.over.Account.Page == nil || b.over.Artist == nil || b.over.ArtistList == nil || b.over.Again != nil {
		t.Error("it can't what it can, or can what it can't")
	}
	if b.over.Account.SignIn != nil {
		t.Error("one signs in where nothing keeps that")
	}
}

// A large profile comes whole, in pieces, and is shown as it is read.
func TestProfileThroughTheLine(t *testing.T) {
	b := beside(t)
	type read struct {
		Parts  []library.Part
		Places []library.Place
		First  []library.Part
		New    [][]library.Place
		Steps  []string
	}
	b.same("library", func(o source.Source) (any, error) {
		var r read
		var err error
		r.Parts, r.Places, err = o.Account.Library(t.Context(), 7, false, func(p library.Part, places []library.Place) {
			r.First, r.New = append(r.First, p), append(r.New, places)
		}, func(what string, at, of int) { r.Steps = append(r.Steps, fmt.Sprint(what, at, of)) })
		if len(r.Parts) != 1 || len(r.Parts[0].Likes) != likes-1 || err == nil {
			t.Errorf("%d parts, %v", len(r.Parts), err)
		}
		for _, all := range [][]library.Part{r.Parts, r.First} {
			for i := range all {
				if all[i].Fetched.After(time.Now().Add(-time.Minute)) {
					all[i].Fetched = time.Time{}
				}
				for j := range all[i].Lists {
					all[i].Lists[j].Fetched = time.Time{}
				}
			}
		}
		// A private one of before is still in what is shown again.
		if len(r.First) != 4 || len(r.First[0].Likes) != likes || len(r.First[3].Lists) != 3 || len(r.New[0]) != likes || len(r.Steps) == 0 {
			t.Errorf("shown %d times", len(r.First))
		}
		return r, err
	})
	// Called off, it reads no further.
	ctx, stop := context.WithCancel(t.Context())
	b.f.asked()
	_, _, err := b.over.Account.Library(ctx, 7, false, nil, func(string, int, int) { stop() })
	time.Sleep(200 * time.Millisecond)
	if asked := b.f.asked(); !errors.Is(err, context.Canceled) || len(asked) >= likes/1000 {
		t.Error(err, len(asked))
	}
}

// An Afloat is given no more songs at once than it takes: the first one, which
// doesn't say how many, refuses a list of more than 10,000.
func TestNoMoreSongsThanAfloatTakes(t *testing.T) {
	for said, want := range map[string]int{"": 10_000, "x": 10_000, "-1": 10_000, "50000": 50_000} {
		if got := takes(said); got != want {
			t.Errorf("%q: %d", said, got)
		}
	}
	t.Setenv("AFLOAT_SONGS", "1000")
	f := temporary(t)
	_, s := f.starts(t, &told{})
	parts, _, err := s.Account.Library(t.Context(), 7, false, nil, nil)
	if err == nil || len(parts) > 0 && len(parts[0].Likes) > 0 {
		t.Errorf("more than it takes: %v", err)
	}
}

// Whoever is told that a song is private has taken that in before the answer
// that said so is there.
func TestPrivateBeforeTheAnswer(t *testing.T) {
	hidden := &told{slow: 300 * time.Millisecond}
	_, s := temporary(t).starts(t, hidden)
	if _, err := s.Search(t.Context(), "blue"); err != nil {
		t.Fatal(err)
	}
	if got := hidden.all(); !slices.Equal(got, []library.Key{"soundcloud:2"}) {
		t.Error(got)
	}
}

// SoundCloud asks for quiet in a search while a song plays. Without a time it
// is that search's alone, with one it holds for all, also in the next run.
func TestQuietIsKept(t *testing.T) {
	f := temporary(t)
	p, s := f.starts(t, &told{})
	ctx, song := t.Context(), source.Want{Address: "https://soundcloud.com/someone/t1"}
	if _, err := s.Search(ctx, "limited"); source.KindOf(err) != source.Limited {
		t.Fatal(err)
	}
	if _, err := s.Stream(ctx, song); err != nil {
		t.Error("the music stops for a search:", err)
	}
	at := time.Now()
	if _, err := s.Search(ctx, "quiet"); source.KindOf(err) != source.Limited {
		t.Fatal(err)
	}
	p.Close()
	f.asked()
	if _, s = f.starts(t, &told{}); time.Since(at) > 1500*time.Millisecond {
		t.Skip("too slow a computer")
	}
	if _, err := s.Search(ctx, "blue"); source.KindOf(err) != source.Limited {
		t.Error("asked in its quiet:", err)
	}
	if asked := f.asked(); len(asked) != 0 {
		t.Errorf("%q", asked)
	}
	time.Sleep(time.Until(at.Add(2200 * time.Millisecond)))
	if _, err := s.Search(ctx, "blue"); err != nil {
		t.Error(err)
	}
}

// Only an answer that isn't understood is left to the computer's yt-dlp, and
// the page stands in none of its arguments.
// The one that YouTube has fetched does it too, unless the listener wants none but the computer's.
func TestLentYTDLPAsAWayOut(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil || runtime.GOOS == "windows" { // there a release is an archive: internal/ytdlp tries that
		t.Skip("no Python here")
	}
	f, ctx := temporary(t), t.Context()
	f.lent = t.TempDir()
	f.set = func(p *source.Program) { p.Let(true) }
	tool := []byte("#!/usr/bin/env python3\nprint('2027.01.05' if '--version' in __import__('sys').argv else '{\"url\":\"https://media.example/lent\",\"protocol\":\"https\",\"duration\":3}')\n")
	at := filepath.Join(f.lent, "yt-dlp-own", "2027.01.05")
	if err := errors.Join(os.Symlink(python, filepath.Join(f.bin, "python3")), os.MkdirAll(at, 0o700), os.WriteFile(filepath.Join(at, "yt-dlp"), tool, 0o600),
		os.WriteFile(filepath.Join(f.lent, "yt-dlp-own", "note.json"), fmt.Appendf(nil, `{"now":{"version":"2027.01.05","sum":"%x"}}`, sha256.Sum256(tool)), 0o600)); err != nil {
		t.Fatal(err)
	}
	p, s := f.starts(t, &told{})
	odd := source.Want{Address: "https://soundcloud.com/someone/t9"}
	if found, err := s.Stream(ctx, odd); err != nil || found.URL != "https://media.example/lent" {
		t.Error(found, err)
	}
	p.Let(false)
	if _, err := s.Stream(ctx, odd); err == nil || !strings.Contains(err.Error(), "not understood") {
		t.Error("the listener wants none but the computer's:", err)
	}
	p.Let(true)
	if err := os.WriteFile(filepath.Join(at, "yt-dlp"), append(tool, '#'), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Stream(ctx, odd); err == nil {
		t.Error("one that was changed runs")
	}
}

func TestYTDLPAsAWayOut(t *testing.T) {
	f, ctx := temporary(t), t.Context()
	_, s := f.starts(t, &told{})
	odd := source.Want{Address: "https://soundcloud.com/someone/t9"}
	if _, err := s.Stream(ctx, odd); err == nil || source.KindOf(err) == source.Odd || errors.As(err, &source.Lacks{}) || !strings.Contains(err.Error(), "not understood") {
		t.Error(err)
	}
	tool := "#!/bin/sh\ncase \"$*\" in *--version*) echo 2026.12.12; exit;; esac\necho \"$*\" >> '" + filepath.ToSlash(f.bin) + "/args'\necho '{\"url\":\"https://media.example/x\",\"protocol\":\"https\",\"duration\":3}'\n"
	if err := testpath.Script(filepath.Join(f.bin, "yt-dlp"), tool); err != nil {
		t.Fatal(err)
	}
	at, err := s.Stream(ctx, odd)
	if err != nil || at.URL != "https://media.example/x" || at.Length != 3*time.Second {
		t.Error(at, err)
	}
	if _, err := s.Stream(ctx, source.Want{Address: "https://soundcloud.com/someone/t5"}); source.KindOf(err) != source.Locked {
		t.Error(err)
	}
	args, _ := os.ReadFile(f.bin + "/args")
	if n := strings.Count(string(args), "\n"); n != 1 || strings.Contains(string(args), "someone") || strings.Contains(string(args), "youtube") {
		t.Errorf("%d runs: %s", n, args)
	}
}
