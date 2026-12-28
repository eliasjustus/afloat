package homeserver

import (
	"bytes"
	"cmp"
	"context"
	"crypto/md5"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"afloat/internal/testpath"
	"afloat/library"
	"afloat/source"
)

const user, password = "ana k", "geheim&ü #1"

type track struct {
	id, title, artist string
	seconds           int
	starred           string
}

// fake is a server like Navidrome, with songs that are made up.
type fake struct {
	mu       sync.Mutex
	songs    []track
	lists    map[string][]string
	asked    []string // endpoints, with a "!" where no sign-in came along
	answer   func(w http.ResponseWriter, r *http.Request) bool
	sound    []byte
	cutAfter int // bytes of a body, once
	noSong   int // the code for a song that isn't there, if it isn't 70
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := r.URL.Query()
	end := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	if q.Get("t") == "" && q.Get("p") == "" && q.Get("u") == "" {
		f.asked = append(f.asked, end+"!")
	} else {
		f.asked = append(f.asked, end)
	}
	if f.answer != nil && f.answer(w, r) {
		return
	}
	say := func(status, more string) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"subsonic-response":{"status":%q,"version":"1.16.1","type":"made up","openSubsonic":true%s}}`, status, more)
	}
	sum := md5.Sum([]byte(password + q.Get("s")))
	if q.Get("u") != user || q.Get("t") != hex.EncodeToString(sum[:]) || len(q.Get("s")) < 6 {
		say("failed", `,"error":{"code":40,"message":"wrong, said `+q.Get("t")+`"}`)
		return
	}
	child := func(t track) string {
		return fmt.Sprintf(`{"id":%q,"isDir":false,"title":%q,"artist":%q,"duration":%d,"coverArt":"al-1","starred":%q,"path":"/secret/x.flac"}`, t.id, t.title, t.artist, t.seconds, t.starred)
	}
	some := func(is func(track) bool) string {
		var all []string
		for _, t := range f.songs {
			if is(t) {
				all = append(all, child(t))
			}
		}
		return strings.Join(all, ",")
	}
	switch end {
	case "ping":
		say("ok", "")
	case "search3":
		say("ok", `,"searchResult3":{"song":[`+some(func(t track) bool { return strings.Contains(strings.ToLower(t.title), strings.ToLower(q.Get("query"))) })+`]}`)
	case "getSong":
		if one := some(func(t track) bool { return t.id == q.Get("id") }); one != "" {
			say("ok", `,"song":`+one)
		} else {
			say("failed", fmt.Sprintf(`,"error":{"code":%d,"message":"no"}`, cmp.Or(f.noSong, 70)))
		}
	case "getStarred2":
		say("ok", `,"starred2":{"song":[`+some(func(t track) bool { return t.starred != "" })+`]}`)
	case "getPlaylists":
		var all []string
		for id := range f.lists {
			all = append(all, fmt.Sprintf(`{"id":%q,"name":"x"}`, id))
		}
		say("ok", `,"playlists":{"playlist":[`+strings.Join(all, ",")+`]}`)
	case "getPlaylist":
		var all []string
		for _, id := range f.lists[q.Get("id")] {
			all = append(all, some(func(t track) bool { return t.id == id }))
		}
		say("ok", `,"playlist":{"id":"1","name":"Evening","entry":[`+strings.Join(all, ",")+`]}`)
	case "stream":
		if q.Get("format") != "raw" {
			http.Error(w, "not the original", 500)
			return
		}
		w.Header().Set("Content-Type", "audio/flac")
		if n := f.cutAfter; n > 0 {
			f.cutAfter = 0
			from, _, _ := span(r.Header.Get("Range"))
			w.Header().Set("Content-Length", strconv.Itoa(len(f.sound)-int(from)))
			w.Header().Set("Accept-Ranges", "bytes")
			if from > 0 {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(f.sound)-1, len(f.sound)))
				w.WriteHeader(206)
			}
			w.Write(f.sound[from : int(from)+n])
			panic(http.ErrAbortHandler)
		}
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.sound))
	case "getCoverArt":
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("a picture of " + q.Get("id")))
	default:
		say("failed", `,"error":{"code":0,"message":"no"}`)
	}
}

func (f *fake) told() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	all := f.asked
	f.asked = nil
	return all
}

func made() *fake {
	return &fake{songs: []track{{"1a", "Harbour", "Oda Vester", 200, "2026-05-01T10:00:00Z"}, {"2 b/ü", "Harbour at night", "Oda Vester", 100, ""}, {"3", "Fern", "Someone", 61, "2026-06-01T10:00:00Z"}},
		lists: map[string][]string{"p1": {"3", "1a"}}, sound: bytes.Repeat([]byte("0123456789abcdef"), 40000)}
}

type at struct {
	*Client
	said bytes.Buffer
	t    *testing.T
}

func client(t *testing.T, servers ...*httptest.Server) *at {
	t.Helper()
	a := &at{t: t}
	c, err := Open(filepath.Join(t.TempDir(), "state", "server.json"), slog.New(slog.NewTextHandler(&a.said, nil)))
	if err != nil {
		t.Fatal(err)
	}
	c.roots = x509.NewCertPool()
	for _, s := range servers {
		if s.Certificate() != nil {
			c.roots.AddCert(s.Certificate())
		}
	}
	a.Client = c
	return a
}

func (a *at) connect(address string, plain bool, known ...library.Place) error {
	return a.Connect(context.Background(), address, user, password, plain, known)
}

func serve(t *testing.T, h http.Handler, secure bool) *httptest.Server {
	s := httptest.NewUnstartedServer(h)
	s.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, 0)
	if secure {
		s.StartTLS()
	} else {
		s.Start()
	}
	t.Cleanup(s.Close)
	return s
}

func TestAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"nas.local:4533": "//nas.local:4533", " https://Music.Example.org/ ": "https://music.example.org", "http://10.0.0.2:4533/music/rest/": "http://10.0.0.2:4533/music",
		"https://a.example/app/#/album/1?x=y": "https://a.example", "[fd00::1]:4533": "//[fd00::1]:4533",
	} {
		if u, err := parse(in); err != nil || u.String() != want {
			t.Errorf("%q: %v, %v", in, u, err)
		}
	}
	for _, in := range []string{"", " ", "https://", "ftp://nas", "file:///etc", "https://ana:x@nas", "ana@nas", "nas:0", "nas:99999", "nas:", "my nas", "nas\n.local", "10.0.0.2;4533", "nas,local", strings.Repeat("a", 600)} {
		if u, err := parse(in); err == nil {
			t.Errorf("%q is taken as %v", in, u)
		}
	}
	for in, want := range map[string]bool{"192.168.1.5": true, "10.1.1.1": true, "172.16.0.1": true, "172.32.0.1": false, "127.0.0.1": true, "169.254.1.1": true, "100.100.1.1": true, "100.128.0.1": false, "8.8.8.8": false,
		"fd00::1": true, "fe80::1": true, "2001:4860::1": false, "::ffff:8.8.8.8": false, "::ffff:192.168.1.1": true} {
		if atHome(netip.MustParseAddr(in)) != want {
			t.Errorf("%s at home: %v", in, !want)
		}
	}
}

func TestConnects(t *testing.T) {
	f := made()
	s := serve(t, f, true)
	c := client(t, s)
	changed := 0
	c.Changed = func() { changed++ }
	host := strings.TrimPrefix(s.URL, "https://")
	if err := c.connect(host, false); err != nil { // https by itself
		t.Fatal(err)
	}
	if a, u, r := c.State(); a != s.URL || u != user || r != "" || changed != 1 {
		t.Errorf("%q %q %v, changed %d", a, u, r, changed)
	}
	raw, _ := os.ReadFile(c.file)
	if i, err := os.Stat(c.file); err != nil || !testpath.Has(i, 0o600) || strings.Contains(string(raw), "geheim") {
		t.Errorf("%v %v %s", i.Mode(), err, raw)
	}
	// It is there after a restart, and gone with all that is left of it.
	again, err := Open(c.file, c.log)
	if a, _, _ := again.State(); a != s.URL || err != nil {
		t.Errorf("after a restart %q, %v", a, err)
	}
	os.WriteFile(filepath.Join(filepath.Dir(c.file), ".server.json.12.tmp"), raw, 0o600)
	if err := again.Leave(); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Dir(c.file)); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
	if _, err := again.Search(context.Background(), "x"); source.KindOf(err) != source.Missing {
		t.Errorf("a search without a server: %v", err)
	}
}

func TestDoesntConnect(t *testing.T) {
	secure, plain := made(), made()
	s, p := serve(t, secure, true), serve(t, plain, false)
	web := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "<html>a router") }), true)
	elsewhere := serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, s.URL+r.URL.String(), 302) }), true)
	code := func(n int) *httptest.Server {
		return serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(w, `{"subsonic-response":{"status":"failed","error":{"code":%d,"message":"t=%s"}}}`, n, r.URL.Query().Get("t"))
		}), true)
	}
	old, way := code(30), code(41)
	c := client(t, s, web, elsewhere, old, way)
	if err := c.connect(s.URL, false); err != nil {
		t.Fatal(err)
	}
	was, _ := os.ReadFile(c.file)
	dead := httptest.NewServer(nil)
	dead.Close()
	for _, o := range []struct {
		what, address string
		plain         bool
		want          error
	}{
		{"nobody there", "https://" + strings.TrimPrefix(dead.URL, "http://"), false, errAway}, {"nobody there either way", strings.TrimPrefix(dead.URL, "http://"), true, errAway},
		{"a web page", web.URL, false, errNoServer}, {"too old", old.URL, false, errOld}, {"no tokens", way.URL, false, errWay},
		{"sent elsewhere", elsewhere.URL, false, errRedirect}, {"no address", "my nas", false, errAddress},
		{"no encryption", p.URL, false, ErrPlain}, {"no encryption, no scheme", strings.TrimPrefix(p.URL, "http://"), false, ErrPlain},
	} {
		if err := c.connect(o.address, o.plain); !errors.Is(err, o.want) {
			t.Errorf("%s: %v", o.what, err)
		}
	}
	for _, a := range plain.told() {
		if !strings.HasSuffix(a, "!") {
			t.Errorf("without consent a sign-in went out unencrypted: %s", a)
		}
	}
	secure.told()
	if err := c.Connect(context.Background(), s.URL, user, "wrong", false, nil); err != errSignIn || len(secure.told()) != 1 {
		t.Errorf("a wrong password: %v", err)
	}
	stranger := client(t) // a certificate that this computer doesn't know, also without a scheme: http isn't tried
	for _, a := range []string{s.URL, strings.TrimPrefix(s.URL, "https://")} {
		if err := stranger.connect(a, true); err != errCertificate {
			t.Errorf("a strange certificate: %v", err)
		}
	}
	if n := secure.told(); len(n) != 0 {
		t.Errorf("a server that isn't trusted was asked %v", n)
	}
	if now, _ := os.ReadFile(c.file); !bytes.Equal(was, now) {
		t.Error("a try that failed changed the connection")
	}
	if got, err := c.Search(context.Background(), "harbour"); err != nil || len(got) != 2 {
		t.Errorf("the connection from before: %v, %v", got, err)
	}
	if err := c.connect(p.URL, true); err != nil { // agreed to
		t.Error(err)
	}
	c.home = func(netip.Addr) bool { return false }
	plain.told()
	for _, agreed := range []bool{true, false} {
		if err := c.connect(p.URL, agreed); err != errNotHome {
			t.Errorf("out on the internet without encryption: %v", err)
		}
	}
	if n := plain.told(); len(n) != 0 {
		t.Errorf("it was asked %v", n)
	}
	c.secret()
	if strings.Contains(c.said.String(), "t=") {
		t.Error("request token parameter in log")
	}
}

// secret fails where the log or a text holds what opens the server.
func (a *at) secret(more ...string) {
	a.t.Helper()
	a.mu.Lock()
	r := a.now
	a.mu.Unlock()
	for _, s := range append([]string{a.said.String()}, more...) {
		for _, no := range []string{"geheim", "127.0.0.1"} {
			if strings.Contains(s, no) {
				a.t.Errorf("%q is in %q", no, s)
			}
		}
		if r != nil && (strings.Contains(s, r.Token) || strings.Contains(s, r.Salt)) {
			a.t.Errorf("the sign-in is in %q", s)
		}
	}
}

func TestSongs(t *testing.T) {
	f := made()
	s := serve(t, f, true)
	c := client(t, s)
	if err := c.connect(s.URL+"/", false); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	got, err := c.Search(ctx, "harbour")
	if err != nil || len(got) != 2 || got[0].Title != "Harbour" || got[0].Artist != "Oda Vester" || got[0].Length != 200*time.Second || got[0].Public || got[1].Public {
		t.Fatalf("%+v, %v", got, err)
	}
	for _, p := range got {
		c.secret(fmt.Sprintf("%+v", p))
	}
	lib := library.New()
	if keys := lib.Put(got...); len(keys) != 2 || lib.Place(keys[1]).Cover == "" {
		t.Errorf("the library takes %v", keys)
	}
	if again, err := c.Ask(ctx, got[1]); err != nil || again[0] != got[1] {
		t.Errorf("asked again: %+v, %v", again, err)
	}
	if like, err := c.After(ctx, got[0]); err != nil || len(like) != 0 { // it doesn't know that
		t.Errorf("%v, %v", like, err)
	}
	parts, in, err := c.Library(ctx)
	if err != nil || len(parts) != 2 || len(in) != 4 {
		t.Fatalf("%+v, %d songs, %v", parts, len(in), err)
	}
	lib.Mirror(ID, c.Account(), parts, in)
	likes, lists := lib.Likes(), lib.Lists()
	if len(likes) != 2 || lib.Place(likes[0].Key).Title != "Fern" || len(lists) != 1 || lists[0].Title != "Evening" || len(lists[0].Songs) != 2 || lib.Place(lists[0].Songs[0]).Title != "Fern" {
		t.Errorf("%+v %+v", likes, lists)
	}
	if n := f.told(); strings.Contains(strings.Join(n, " "), "scrobble") || strings.Contains(strings.Join(n, " "), "star ") {
		t.Errorf("something is written: %v", n)
	}
	r, err := c.Cover(ctx, got[0].Cover)
	if err != nil {
		t.Fatal(err)
	}
	if pic, _ := io.ReadAll(r); string(pic) != "a picture of al-1" {
		t.Errorf("%s", pic)
	}
	r.Close()

	// A password that was changed: it is said, and not tried again and again.
	f.mu.Lock()
	f.answer = func(w http.ResponseWriter, _ *http.Request) bool {
		io.WriteString(w, `{"subsonic-response":{"status":"failed","error":{"code":40}}}`)
		return true
	}
	f.mu.Unlock()
	f.told()
	for range 5 {
		if _, err := c.Search(ctx, "x"); source.KindOf(err) != source.SignIn {
			t.Errorf("%v", err)
		}
	}
	if n := f.told(); len(n) != 1 {
		t.Errorf("asked %d times", len(n))
	}
	again, _ := Open(c.file, c.log)
	if _, _, why := again.State(); !strings.Contains(why, "name and password") {
		t.Error("it is tried anew after a restart")
	}
	c.secret()
}

// The songs of a server stay its own when it moves, and never become those of
// another one.
func TestSameServer(t *testing.T) {
	f := made()
	s, moved := serve(t, f, true), serve(t, f, true)
	other := made()
	for i := range other.songs {
		other.songs[i].title += " (another)"
		other.songs[i].seconds += 30
	}
	o := serve(t, other, true)
	c := client(t, s, moved, o)
	if err := c.connect(s.URL, false); err != nil {
		t.Fatal(err)
	}
	was := c.now.Number
	known, _ := c.Search(context.Background(), "")
	if len(known) != 3 {
		t.Fatal(known)
	}
	if err := c.connect(moved.URL, false, known...); err != nil || c.now.Number != was {
		t.Errorf("at another address: %v, %q for %q", err, c.now.Number, was)
	}
	if err := c.connect(o.URL, false, known...); err != nil || c.now.Number == was {
		t.Errorf("another server gets the songs: %v", err)
	}
	if got, err := c.Ask(context.Background(), known[0]); err == nil {
		t.Errorf("another server is asked for a song of the first: %v", got)
	}
	if _, err := c.raw(context.Background(), known[0].Address, ""); err != errNone {
		t.Errorf("%v", err)
	}
	theirs, _ := c.Search(context.Background(), "")
	if err := c.connect(s.URL, false, append(theirs, known...)...); err != nil || c.now.Number != was { // back
		t.Errorf("back at the first: %v, %q", err, c.now.Number)
	}
}

// What the listener liked at a server goes on being that server's when some of
// its songs have changed or are gone since.
func TestSameServerChanged(t *testing.T) {
	many := func(n int) (all []track) {
		for i := range n {
			all = append(all, track{fmt.Sprintf("id%04d", i), fmt.Sprintf("Song %d", i), "Someone", 100 + 7*i%400, "2026-05-01T10:00:00Z"})
		}
		return all
	}
	for name, c := range map[string]struct {
		songs int
		now   func([]track) []track
		same  bool
	}{
		"the first is gone":         {40, func(s []track) []track { return s[1:] }, true},
		"the first is named anew":   {3, func(s []track) []track { s[0].title = "Another name"; return s }, true},
		"the first is another file": {40, func(s []track) []track { s[0].title, s[0].seconds = "Another", 999; return s }, true},
		"one of three is gone":      {3, func(s []track) []track { return s[:2] }, true},
		"half are gone":             {40, func(s []track) []track { return s[20:] }, true},
		"all are named anew": {40, func(s []track) []track {
			for i := range s {
				s[i].title += " (remastered)"
			}
			return s
		}, true},
		"the only one is named anew": {1, func(s []track) []track { s[0].title = "Another name"; return s }, true},
		"another one with the same numbers": {40, func(s []track) []track {
			for i := range s {
				s[i].title, s[i].seconds = "Else "+s[i].title, s[i].seconds+50
			}
			s[0].seconds -= 50 // by chance
			return s
		}, false},
		"another one with other numbers": {40, func(s []track) []track {
			for i := range s {
				s[i].id = "x" + s[i].id
			}
			return s
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := made()
			f.songs, f.lists = many(c.songs), nil
			s := serve(t, f, true)
			a := client(t, s)
			if err := a.connect(s.URL, false); err != nil {
				t.Fatal(err)
			}
			was := a.now.Number
			_, known, err := a.Library(context.Background())
			if len(known) != c.songs {
				t.Fatal(len(known), err)
			}
			slices.SortFunc(known, func(x, y library.Place) int { return cmp.Compare(x.Key, y.Key) })
			f.mu.Lock()
			f.songs = c.now(f.songs)
			f.mu.Unlock()
			if a.Known = func() []library.Place { return known }; c.same { // it isn't taken for another one meanwhile
				a.sure = nil
				if _, err := a.Search(context.Background(), "x"); err != nil {
					t.Error(err)
				}
			}
			f.told()
			if err := a.connect(s.URL, false, known...); err != nil || (a.now.Number == was) != c.same {
				t.Errorf("%v, the same number: %v", err, a.now.Number == was)
			}
			if n := len(f.told()); n > 1+looks {
				t.Errorf("%d questions", n)
			}
		})
	}
}

// Another server that answers at the address of the first after a restart, or
// once it was away, with other songs under the same numbers, gives none of
// them out as the first one's.
func TestAnotherServerThere(t *testing.T) {
	first := made()
	known := func(all []library.Place) func() []library.Place { return func() []library.Place { return all } }
	for name, c := range map[string]struct {
		now   func(*fake)
		other bool
		asked int // about songs, at most
	}{
		"the same":                     {func(*fake) {}, false, 1},
		"one is gone":                  {func(f *fake) { f.songs = f.songs[1:] }, false, 2},
		"one is gone, by another code": {func(f *fake) { f.songs, f.noSong = f.songs[1:], 10 }, false, 2},
		"named anew":                   {func(f *fake) { f.songs[0].title, f.songs[1].title, f.songs[2].title = "a", "b", "c" }, false, 1},
		"the same numbers": {func(f *fake) {
			f.songs[0], f.songs[1], f.songs[2] = track{"1a", "x", "y", 9, "2026-01-01T00:00:00Z"}, track{"2 b/ü", "z", "y", 8, ""}, track{"3", "w", "y", 7, ""}
		}, true, 3},
		"set up anew":        {func(f *fake) { f.songs[0].id, f.songs[1].id, f.songs[2].id = "n1", "n2", "n3" }, true, 3},
		"nothing in it, yet": {func(f *fake) { f.songs = nil }, true, 3},
	} {
		t.Run(name, func(t *testing.T) {
			f := made()
			s := serve(t, f, true)
			a := client(t, s)
			if err := a.connect(s.URL, false); err != nil {
				t.Fatal(err)
			}
			all, _ := a.Search(context.Background(), "")
			if len(all) != len(first.songs) {
				t.Fatal(all)
			}
			again, err := Open(a.file, a.log)
			if err != nil {
				t.Fatal(err)
			}
			again.roots, again.Known = a.roots, known(all)
			again.set(again.now) // with the roots
			f.told()
			c.now(f)
			changed := 0
			again.Changed = func() { changed++ }
			got, err := again.Search(context.Background(), "")
			if c.other != errors.Is(err, errChanged) || c.other && len(got) > 0 || !c.other && err != nil {
				t.Errorf("%v, %v", got, err)
			}
			n := 0
			for _, q := range f.told() {
				if strings.Contains(q, "getSong") {
					n++
				}
			}
			if n == 0 || n > c.asked {
				t.Errorf("asked about %d songs", n)
			}
			parts, _, _ := again.Library(context.Background())
			sound, e := again.raw(context.Background(), all[0].Address, "")
			if e == nil {
				sound.Body.Close() // else the server waits for whoever reads it
			}
			_, _, why := again.State()
			if c.other != (len(parts) == 0) || c.other != errors.Is(e, errChanged) || c.other != strings.HasPrefix(why, "Another server") || c.other != (changed == 1) {
				t.Errorf("lists %v, a song's sound %v, %q, changed %d", parts, e, why, changed)
			}
			if !c.other {
				return
			}
			if n := len(f.told()); n != 0 {
				t.Errorf("it is still asked, %d times", n)
			}
			if later, _ := Open(a.file, a.log); later.now == nil || !later.now.Other {
				t.Error("after a restart it is asked again")
			}
			if err := again.Connect(context.Background(), s.URL, user, password, false, all); err != nil || again.now.Number == a.now.Number {
				t.Errorf("connected again: %v, the old number %v", err, again.now.Number == a.now.Number)
			}
			if _, err := again.Search(context.Background(), ""); err != nil {
				t.Error(err)
			}
		})
	}
}

func fetch(t *testing.T, address, span string) (int, []byte, error) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, address, nil)
	if span != "" {
		req.Header.Set("Range", span)
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, b, err
}

// A server that refuses every song without saying why isn't another one for it.
func TestServerRefusesWithoutAReason(t *testing.T) {
	f := made()
	s := serve(t, f, true)
	a := client(t, s)
	if err := a.connect(s.URL, false); err != nil {
		t.Fatal(err)
	}
	all, _ := a.Search(context.Background(), "")
	again, err := Open(a.file, a.log)
	if err != nil {
		t.Fatal(err)
	}
	again.roots, again.Known = a.roots, func() []library.Place { return all }
	again.set(again.now)
	songs := f.songs
	f.songs, f.noSong = nil, 10
	if _, err := again.Search(context.Background(), ""); errors.Is(err, errChanged) || source.KindOf(err) != source.Odd {
		t.Errorf("%v", err)
	}
	f.songs = songs
	if got, err := again.Search(context.Background(), ""); err != nil || len(got) != len(all) {
		t.Errorf("once it is well again: %v, %v", got, err)
	}
}

func TestRelay(t *testing.T) {
	again = time.Millisecond
	f := made()
	s := serve(t, f, true)
	c := client(t, s)
	if err := c.connect(s.URL, false); err != nil {
		t.Fatal(err)
	}
	got, _ := c.Search(context.Background(), "night")
	r, err := c.Relay()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	a, failed, err := r.Lend(ctx, got[0].Address)
	if err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	if strings.Contains(a, c.now.Token) || strings.Contains(a, c.now.Number) {
		t.Errorf("%s says something", a)
	}
	c.mu.Unlock()
	if code, b, err := fetch(t, a, ""); code != 200 || !bytes.Equal(b, f.sound) || err != nil {
		t.Errorf("%d, %d bytes, %v", code, len(b), err)
	}
	if code, b, err := fetch(t, a, "bytes=500000-"); code != 206 || !bytes.Equal(b, f.sound[500000:]) || err != nil {
		t.Errorf("%d, %d bytes, %v", code, len(b), err)
	}
	if code, b, err := fetch(t, a, "bytes=10-19"); code != 206 || !bytes.Equal(b, f.sound[10:20]) || err != nil {
		t.Errorf("%d, %s, %v", code, b, err)
	}
	if code, _, _ := fetch(t, a, "bytes=9999999-"); code != 416 {
		t.Errorf("behind the end: %d", code)
	}
	for _, span := range []string{"", "bytes=100-"} { // the connection breaks off once
		f.mu.Lock()
		f.cutAfter = 70001
		f.mu.Unlock()
		from, to := map[string]int{"bytes=100-": 100}[span], len(f.sound)
		if _, b, err := fetch(t, a, span); !bytes.Equal(b, f.sound[from:to]) || err != nil {
			t.Errorf("%q broken off: %d of %d bytes, %v", span, len(b), to-from, err)
		}
	}
	for _, wrong := range []string{a + "x", a[:len(a)-1], strings.TrimSuffix(a, a[strings.LastIndex(a, "/"):]) + "/"} {
		if code, _, _ := fetch(t, wrong, ""); code != 404 {
			t.Errorf("a wrong address: %d", code)
		}
	}

	// A refusal isn't sound, in whatever form it comes.
	for _, said := range []string{`<?xml version="1.0"?><subsonic-response status="failed"><error code="70" message="t"/></subsonic-response>`, `{"subsonic-response":{"status":"failed","error":{"code":70}}}`} {
		f.mu.Lock()
		f.answer = func(w http.ResponseWriter, _ *http.Request) bool {
			w.Header().Set("Content-Type", map[bool]string{true: "text/xml", false: "application/json"}[said[0] == '<'])
			io.WriteString(w, said)
			return true
		}
		f.mu.Unlock()
		if code, b, _ := fetch(t, a, ""); code != 502 || len(b) != 0 || failed() != errMissing {
			t.Errorf("%d %q, %v", code, b, failed())
		}
	}
	f.mu.Lock()
	f.answer = nil
	f.mu.Unlock()

	// It ends with its song, and with the server.
	slow := make(chan struct{})
	f.mu.Lock()
	f.answer = func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, "/stream") {
			f.mu.Unlock()
			defer f.mu.Lock()
			w.Write([]byte("begins"))
			w.(http.Flusher).Flush()
			close(slow)
			<-r.Context().Done()
			return true
		}
		return false
	}
	f.mu.Unlock()
	over := make(chan error)
	go func() {
		code, _, err := fetch(t, a, "")
		if err == nil && code != 200 {
			err = errors.New("refused")
		}
		over <- err
	}()
	<-slow
	if err := c.Leave(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-over:
		if err == nil {
			t.Error("a song that was cut off looks whole")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it goes on without a server")
	}
	stop()
	for i := 0; ; i++ {
		if code, _, _ := fetch(t, a, ""); code == 404 {
			break
		} else if i > 100 {
			t.Fatalf("the address stays: %d", code)
		}
		time.Sleep(10 * time.Millisecond)
	}
	c.secret()
}

// A server that stops in the middle of a song is asked for the rest, and given
// up if that doesn't help. A decoder that takes its time is none of that.
func TestRelayStalls(t *testing.T) {
	again, stall = time.Millisecond, 150*time.Millisecond
	defer func() { stall = 15 * time.Second }()
	f := made()
	f.sound = bytes.Repeat(f.sound, 20) // more than fits in between
	s := serve(t, f, true)
	c := client(t, s)
	if err := c.connect(s.URL, false); err != nil {
		t.Fatal(err)
	}
	got, _ := c.Search(context.Background(), "night")
	r, err := c.Relay()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	a, failed, err := r.Lend(t.Context(), got[0].Address)
	if err != nil {
		t.Fatal(err)
	}
	stops := func(times int) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked = nil
		f.answer = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, "/stream") || times == 0 {
				return false
			}
			times--
			f.mu.Unlock()
			defer f.mu.Lock()
			from, _, _ := span(r.Header.Get("Range"))
			w.Header().Set("Content-Type", "audio/flac")
			w.Header().Set("Content-Length", strconv.Itoa(len(f.sound)-int(from)))
			if from > 0 {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, len(f.sound)-1, len(f.sound)))
				w.WriteHeader(206)
			}
			if from < 5000 {
				w.Write(f.sound[from:5000])
			}
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return true
		}
	}
	stops(1)
	if code, b, err := fetch(t, a, ""); code != 200 || !bytes.Equal(b, f.sound) || err != nil {
		t.Errorf("it stopped once: %d, %d bytes, %v", code, len(b), err)
	}
	stops(100)
	began := time.Now()
	if _, b, err := fetch(t, a, ""); err == nil || !bytes.HasPrefix(f.sound[:5000], b) || !source.Soon(failed()) {
		t.Errorf("it stops each time: %d bytes, %v, %v", len(b), err, failed())
	}
	if n := len(f.told()); n != 2 || time.Since(began) > 5*time.Second {
		t.Errorf("asked %d times in %v", n, time.Since(began))
	}
	stops(0)
	resp, err := http.Get(a)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	time.Sleep(4 * stall) // it is paused
	if b, err := io.ReadAll(resp.Body); !bytes.Equal(b, f.sound) || err != nil {
		t.Errorf("read slowly: %d bytes, %v", len(b), err)
	}
	if n := len(f.told()); n != 1 {
		t.Errorf("read slowly, it is asked %d times", n)
	}
}

// An answer that never ends, is far too large or is rubbish.
func TestStrangeAnswers(t *testing.T) {
	f := made()
	s := serve(t, f, true)
	c := client(t, s)
	if err := c.connect(s.URL, false); err != nil {
		t.Fatal(err)
	}
	for name, said := range map[string]string{
		"nothing": "", "no object": "[1]", "null": `{"subsonic-response":null}`, "no status": `{"subsonic-response":{}}`, "numbers": `{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":7,"title":8,"duration":"12.5"}]}}}`,
		"wrong kinds": `{"subsonic-response":{"status":"ok","searchResult3":{"song":[{"id":{},"title":[]},{"id":"","title":"x"},{"id":"1","title":" "},{"id":"2","title":"d","isDir":true},{"id":"` + strings.Repeat("9", 400) + `","title":"long"}]}}}`,
		"another":     `{"subsonic-response":{"status":"ok","searchResult3":"no"}}`,
	} {
		f.mu.Lock()
		f.answer = func(w http.ResponseWriter, _ *http.Request) bool { io.WriteString(w, said); return true }
		f.mu.Unlock()
		got, err := c.Search(context.Background(), "x")
		switch name {
		case "numbers":
			if err != nil || len(got) != 1 || got[0].Title != "8" || got[0].Length != 12500*time.Millisecond {
				t.Errorf("%s: %+v, %v", name, got, err)
			}
		case "wrong kinds":
			if err != nil || len(got) != 0 {
				t.Errorf("%s: %+v, %v", name, got, err)
			}
		default:
			if err == nil || len(got) != 0 {
				t.Errorf("%s: %+v, %v", name, got, err)
			}
		}
	}
	f.mu.Lock()
	f.answer = func(w http.ResponseWriter, _ *http.Request) bool {
		for range answerLimit>>20 + 2 {
			if _, err := w.Write(bytes.Repeat([]byte("["), 1<<20)); err != nil {
				break
			}
		}
		return true
	}
	f.mu.Unlock()
	if _, err := c.Search(context.Background(), "x"); err != errNoServer {
		t.Errorf("%v", err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stop()
	f.mu.Lock()
	f.answer = func(w http.ResponseWriter, r *http.Request) bool { <-r.Context().Done(); return true }
	f.mu.Unlock()
	if _, err := c.Search(ctx, "x"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v", err)
	}
}

// What stands before the server (a proxy, a guard against too many tries, or a
// device that has the server's address in another network) answers once with a
// page of its own. The server itself never refused the sign-in, and is asked
// again.
func TestOnePageFromSomebodyElse(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusUnauthorized, http.StatusBadGateway} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			f := made()
			s := serve(t, f, true)
			c := client(t, s)
			if err := c.connect(s.URL, false); err != nil {
				t.Fatal(err)
			}
			f.mu.Lock()
			f.answer = func(w http.ResponseWriter, _ *http.Request) bool {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(status)
				io.WriteString(w, "<html><title>"+http.StatusText(status)+"</title></html>")
				return true
			}
			f.mu.Unlock()
			_, err := c.Search(context.Background(), "harbour")
			t.Logf("then: %v", err)
			f.mu.Lock()
			f.answer = nil // it was a moment
			f.mu.Unlock()
			f.told()
			got, err := c.Search(context.Background(), "harbour")
			if err != nil || len(got) != 2 {
				t.Errorf("the server is there again and takes the sign-in, but: %v (asked %d times)", err, len(f.told()))
			}
			again, _ := Open(c.file, c.log)
			if _, _, why := again.State(); why != "" {
				t.Errorf("after a restart: %q", why)
			}
		})
	}
}

func TestSuccessfulJSONIsNotMedia(t *testing.T) {
	f := made()
	s := serve(t, f, true)
	c := client(t, s)
	if err := c.connect(s.URL, false); err != nil {
		t.Fatal(err)
	}
	for _, media := range []string{"application/json", "application/problem+json", "text/csv", "application/problem+xml", "application/pdf", "application/javascript", "empty"} {
		f.mu.Lock()
		f.answer = func(w http.ResponseWriter, _ *http.Request) bool {
			if media == "empty" {
				w.WriteHeader(http.StatusNoContent)
				return true
			}
			w.Header().Set("Content-Type", media)
			io.WriteString(w, `{"subsonic-response":{"status":"ok"}}`)
			return true
		}
		f.mu.Unlock()
		for _, kind := range []string{"song", "cover"} {
			resp, err := c.raw(t.Context(), address(c.now.Number, kind, "1a"), "")
			if resp != nil || err != errOdd {
				t.Errorf("%s %s: got response %v, error %v", kind, media, resp != nil, err)
			}
		}
	}
}

// A reply can be the last one received before a different server connects.
// Its playlist identifiers must never go to that second server.
type onPlaylists func()

func (f onPlaylists) Write(b []byte) (int, error) {
	if bytes.Contains(b, []byte("asked=getPlaylists ")) {
		f()
	}
	return len(b), nil
}

func TestSwitchDuringPlaylistRead(t *testing.T) {
	a, b := made(), made()
	first, second := serve(t, a, true), serve(t, b, true)
	c := client(t, first, second)
	if err := c.connect(first.URL, false); err != nil {
		t.Fatal(err)
	}
	old := c.now
	c.log = slog.New(slog.NewTextHandler(onPlaylists(func() {
		if err := c.connect(second.URL, false); err != nil {
			t.Fatal(err)
		}
	}), nil))
	parts, _, _ := c.Library(t.Context())
	if c.now == old {
		t.Fatal("did not switch during read")
	}
	if got := b.told(); !slices.Equal(got, []string{"ping"}) || len(parts) > 0 {
		t.Errorf("other server was asked %q, returned %d old parts", got, len(parts))
	}
	c.learned(old, "stream", errSignIn)
	if err := c.Leave(); err != nil {
		t.Fatal(err)
	}
	c.learned(old, "stream", errSignIn)
	if again, err := Open(c.file, c.log); err != nil || c.Connected() || again.Connected() {
		t.Errorf("disconnect did not stick: %v", err)
	}
}

func TestFailedLeaveKeepsConnection(t *testing.T) {
	s := serve(t, made(), true)
	c := client(t, s)
	if err := c.connect(s.URL, false); err != nil {
		t.Fatal(err)
	}
	left := filepath.Join(filepath.Dir(c.file), ".server.json.interrupted.tmp")
	if err := os.Mkdir(left, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(left, "still here"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := c.Leave(); err == nil {
		t.Fatal("did not report an incomplete deletion")
	}
	if again, err := Open(c.file, c.log); err != nil || !c.Connected() || !again.Connected() {
		t.Errorf("failure lost the saved connection: %v", err)
	}
}

// A directory sync can fail after the file has already been replaced.
func TestConnectionPublishedAfterRename(t *testing.T) {
	a, b := serve(t, made(), true), serve(t, made(), true)
	c := client(t, a, b)
	if err := c.connect(a.URL, false); err != nil {
		t.Fatal(err)
	}
	c.write = func(file string, raw []byte) error {
		if err := os.WriteFile(file, raw, 0600); err != nil {
			t.Fatal(err)
		}
		return errors.New("directory sync failed")
	}
	err := c.connect(b.URL, false)
	again, openErr := Open(c.file, c.log)
	live, _, _ := c.State()
	saved, _, _ := again.State()
	if openErr != nil || live != saved || live != b.URL || err != nil {
		t.Errorf("live %q saved %q connect %v open %v", live, saved, err, openErr)
	}
}

func TestRefusalWhenWriteFails(t *testing.T) {
	f := made()
	s := serve(t, f, true)
	c := client(t, s)
	if err := c.connect(s.URL, false); err != nil {
		t.Fatal(err)
	}
	c.write = func(string, []byte) error { return errors.New("no space") }
	f.mu.Lock()
	f.answer = func(w http.ResponseWriter, _ *http.Request) bool {
		io.WriteString(w, `{"subsonic-response":{"status":"failed","error":{"code":40}}}`)
		return true
	}
	f.mu.Unlock()
	if _, err := c.Search(t.Context(), "x"); !errors.Is(err, errSignIn) {
		t.Fatal(err)
	}
	again, err := Open(c.file, c.log)
	if _, _, why := again.State(); err != nil || (why == "" && again.Connected()) {
		t.Fatalf("restart would try refused sign-in again: %v", err)
	}
}

func TestRefusalInReadOnlyFolder(t *testing.T) {
	for _, fileWritable := range []bool{true, false} {
		s := serve(t, made(), true)
		c := client(t, s)
		if err := c.connect(s.URL, false); err != nil {
			t.Fatal(err)
		}
		dir := filepath.Dir(c.file)
		defer os.Chmod(dir, 0700)
		if !fileWritable {
			if err := os.Chmod(c.file, 0400); err != nil {
				t.Fatal(err)
			}
			defer os.Chmod(c.file, 0600)
		}
		if err := os.Chmod(dir, 0500); err != nil {
			t.Fatal(err)
		}
		if f, err := os.CreateTemp(dir, "writable"); err == nil {
			f.Close()
			os.Remove(f.Name())
			t.Skip("folder permissions not enforced")
		}
		c.learned(c.now, "search3", errSignIn)
		_, _, trouble := c.State()
		if fileWritable {
			again, err := Open(c.file, c.log)
			if _, _, why := again.State(); err != nil || why == "" {
				t.Errorf("refusal lost: %v", err)
			}
		} else if !strings.Contains(trouble, "retry after restart") {
			t.Errorf("no warning about the unsaved refusal: %q", trouble)
		}
	}
}

// A connection that broke off and goes on: the song came whole, so nothing is
// wrong at its end.
func TestMendedConnectionIsNoFailure(t *testing.T) {
	again = time.Millisecond
	f := made()
	s := serve(t, f, true)
	c := client(t, s)
	if err := c.connect(s.URL, false); err != nil {
		t.Fatal(err)
	}
	got, _ := c.Search(context.Background(), "night")
	r, err := c.Relay()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	a, failed, err := r.Lend(t.Context(), got[0].Address)
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.cutAfter = 70001
	f.mu.Unlock()
	if _, b, err := fetch(t, a, ""); err != nil || !bytes.Equal(b, f.sound) || failed() != nil {
		t.Errorf("%d of %d bytes, %v, and it says: %v", len(b), len(f.sound), err, failed())
	}
}

// One playlist that is larger than is read doesn't hide the others, and says
// so itself.
func TestOnePlaylistTooLong(t *testing.T) {
	f := made()
	f.lists["long"] = []string{"3"}
	s := serve(t, f, true)
	c := client(t, s)
	if err := c.connect(s.URL, false); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.answer = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.Contains(r.URL.Path, "getPlaylist") || r.URL.Query().Get("id") != "long" {
			return false
		}
		io.WriteString(w, `{"subsonic-response":{"status":"ok","version":"1.16.1","playlist":{"id":"long","name":"Everything","entry":[{"id":"s"}`)
		one := `,{"id":"s","title":"` + strings.Repeat("x", 1<<20) + `"}`
		for range answerLimit>>20 + 1 {
			io.WriteString(w, one)
		}
		io.WriteString(w, `]}}}`)
		return true
	}
	f.mu.Unlock()
	parts, _, err := c.Library(context.Background())
	said := map[string]int{}
	for _, p := range parts {
		for _, l := range p.Lists {
			said[l.Title] = len(l.Songs)
		}
	}
	if n, there := said["x (too long for Afloat)"]; err != nil || len(said) != 2 || said["Evening"] != 2 || !there || n != 0 {
		t.Errorf("%v, %v", said, err)
	}
}
