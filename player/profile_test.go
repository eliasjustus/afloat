package player

// The profile's reading with the real soundcloud.Client over an invented
// SoundCloud, in invented time.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"afloat/library"
	"afloat/soundcloud"
	"afloat/source"
)

type list struct {
	id    int
	songs []int
}

type cloud struct {
	mu     sync.Mutex
	users  map[string]int // name -> id
	likes  map[int][]int  // of a user
	lists  map[int][]list
	secret func(song, inList int) bool // says private there
	refuse func(n int, path string) (status int, after string)
	down   bool
	each   time.Duration
	times  []time.Time
	paths  []string
}

func (f *cloud) RoundTrip(r *http.Request) (*http.Response, error) {
	select {
	case <-r.Context().Done():
		return nil, r.Context().Err()
	case <-time.After(f.each):
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.times, f.paths = append(f.times, time.Now()), append(f.paths, r.URL.Path)
	if f.down {
		return nil, errors.New("no network")
	}
	h := http.Header{}
	answer := func(code int, body string) (*http.Response, error) {
		return &http.Response{StatusCode: code, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	}
	if f.refuse != nil {
		if code, after := f.refuse(len(f.times), r.URL.Path); code != 0 {
			if after != "" {
				h.Set("Retry-After", after)
			}
			return answer(code, "")
		}
	}
	track := func(id, in int) string {
		more := `"sharing":"public"`
		if f.secret != nil && f.secret(id, in) {
			more = `"sharing":"private","secret_token":"s-Invented"`
		}
		return fmt.Sprintf(`{"id":%d,"title":"Song %d","duration":200000,"full_duration":200000,"permalink_url":"https://soundcloud.com/someone/t%d","user":{"username":"Someone"},%s}`, id, id, id, more)
	}
	p := r.URL.Path
	var id int
	switch {
	case p == "/resolve":
		u := r.URL.Query().Get("url")
		id = f.users[u[strings.LastIndex(u, "/")+1:]]
		return answer(200, fmt.Sprintf(`{"id":%d,"kind":"user","username":"user%d"}`, id, id))
	case strings.HasSuffix(p, "/track_likes"):
		fmt.Sscanf(p, "/users/%d/", &id)
		at, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		all := f.likes[id]
		var out []string
		for _, s := range all[at:min(len(all), at+200)] {
			out = append(out, `{"created_at":"2026-01-01T00:00:00Z","track":`+track(s, 0)+`}`)
		}
		next := "null"
		if at+200 < len(all) {
			next = fmt.Sprintf(`"https://api-v2.soundcloud.com%s?limit=200&offset=%d"`, p, at+200)
		}
		return answer(200, `{"collection":[`+strings.Join(out, ",")+`],"next_href":`+next+`}`)
	case strings.HasSuffix(p, "/playlists_without_albums"):
		fmt.Sscanf(p, "/users/%d/", &id)
		var out []string
		for _, l := range f.lists[id] {
			out = append(out, fmt.Sprintf(`{"id":%d}`, l.id))
		}
		return answer(200, `{"collection":[`+strings.Join(out, ",")+`]}`)
	case strings.HasSuffix(p, "/playlist_likes"):
		return answer(200, `{"collection":[]}`)
	case strings.HasPrefix(p, "/playlists/"):
		fmt.Sscanf(p, "/playlists/%d", &id)
		for _, ls := range f.lists {
			for _, l := range ls {
				if l.id == id {
					var out []string
					for _, s := range l.songs {
						out = append(out, track(s, l.id))
					}
					return answer(200, fmt.Sprintf(`{"id":%d,"kind":"playlist","title":"List %d","permalink_url":"https://soundcloud.com/someone/sets/l%d","sharing":"public","tracks":[%s]}`, id, id, id, strings.Join(out, ",")))
				}
			}
		}
	}
	return answer(404, "")
}

func (f *cloud) n() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.times) }

// real gives the desk the real client.
func real(d *desk, f *cloud) {
	dir := d.t.TempDir()
	os.WriteFile(filepath.Join(dir, "client-id"), []byte(strings.Repeat("a", 32)+"\n"), 0o600)
	c := soundcloud.New(dir, slog.New(slog.DiscardHandler))
	c.HTTP.Transport = f
	c.Private = d.Control.Private
	d.Control.from.All[0] = source.Switched(soundcloud.Source(c))
	if f.each == 0 {
		f.each = 200 * time.Millisecond
	}
	if f.users == nil {
		f.users = map[string]int{"anna": 7, "bert": 8}
	}
}

// reads has the profile read, as Keep does.
func reads(d *desk) func() {
	ctx, stop := context.WithCancel(d.t.Context())
	over := make(chan struct{})
	go func() { defer close(over); d.reader.keep(ctx) }()
	return func() { stop(); <-over }
}

func run(from, n int) (out []int) {
	for i := range n {
		out = append(out, from+i)
	}
	return
}

func many(n, songs int) (out []list) {
	for i := range n {
		out = append(out, list{100 + i, run(10000+i*songs, songs)})
	}
	return
}

type seen struct {
	likes int
	lists map[string]int
	zero  bool
}

func (d *desk) see() (s seen) {
	s.lists = map[string]int{}
	d.on(func() (string, error) {
		s.likes = len(d.Library.Likes())
		for _, l := range d.Library.Lists() {
			s.lists[l.Title] = len(l.Songs)
		}
		for _, p := range d.Library.Parts() {
			s.zero = s.zero || p.Fetched.IsZero()
		}
		return "", nil
	})
	return
}

func (d *desk) named(n int) (ok bool) {
	d.on(func() (string, error) { _, ok = d.Library.Name(sc(n)); return "", nil })
	return
}

func (d *desk) complete(lists int) bool {
	s := d.see()
	return !s.zero && len(s.lists) == lists
}

// until sleeps until ok, and gives how long that took.
func until(most time.Duration, ok func() bool) (time.Duration, bool) {
	start := time.Now()
	for time.Since(start) < most {
		if ok() {
			return time.Since(start), true
		}
		time.Sleep(time.Second)
	}
	return most, false
}

func start(d *desk, ctx context.Context, name string) chan string {
	got := make(chan string, 1)
	go func() {
		a, err := d.reader.profile(ctx, name)
		if err != nil {
			a = "no: " + err.Error()
		}
		got <- a
	}()
	return got
}

// A song that was public before is called private in the middle of a reading
// that takes minutes. From then on its name stays here, whatever becomes of the
// reading, and after a crash too.
func TestPrivateCountsAtOnce(t *testing.T) {
	for _, how := range []string{"first reading", "later reading", "switched off", "changed", "network gone"} {
		t.Run(how, func(t *testing.T) {
			at(t, func(d *desk) {
				f := &cloud{likes: map[int][]int{7: run(1, 10), 8: run(900, 3)}, lists: map[int][]list{7: many(100, 2)}}
				f.lists[7][30].songs = []int{777, 11000}
				real(d, f)
				d.has([]library.Place{place(sc(777), "Song 777")})
				d.on(func() (string, error) { d.Library.SetLiked(sc(777), true, time.Now()); d.Asked(); return "", nil })
				if how == "later reading" {
					<-start(d, d.t.Context(), "anna")
				}
				f.mu.Lock()
				from := len(f.paths)
				f.secret = func(s, _ int) bool { return s == 777 }
				f.mu.Unlock()
				if !d.named(777) {
					t.Fatal("not named to begin with")
				}
				got := start(d, d.t.Context(), "anna")
				until(time.Hour, func() bool {
					f.mu.Lock()
					defer f.mu.Unlock()
					return slices.Contains(f.paths[from:], "/playlists/130")
				})
				time.Sleep(time.Second)
				if d.named(777) {
					t.Error("still named after SoundCloud called it private")
				}
				d.on(func() (string, error) {
					saved, err := library.Decode([]byte(d.saved["library"]))
					if err != nil {
						t.Fatal(err)
					}
					if _, ok := saved.Name(sc(777)); ok {
						t.Error("saved as public")
					}
					return "", nil
				})
				switch how {
				case "switched off":
					d.want("gone from here", "profile off")
				case "changed":
					<-start(d, d.t.Context(), "bert")
				case "network gone":
					f.mu.Lock()
					f.down = true
					f.mu.Unlock()
				}
				<-got
				if d.named(777) {
					t.Error("named after the reading")
				}
			})
		})
	}
}

// While a profile is read for the first time, and after that broke off, its
// songs aren't named, but one that a search found public is.
func TestNamesInAnUnfinishedReading(t *testing.T) {
	at(t, func(d *desk) {
		f := &cloud{likes: map[int][]int{7: run(1, 10)}, lists: map[int][]list{7: many(100, 2)}}
		real(d, f)
		d.has([]library.Place{place(sc(3), "Song 3")})
		got := start(d, d.t.Context(), "anna")
		until(time.Hour, func() bool { return len(d.see().lists) >= 5 })
		if !d.named(3) || d.named(4) {
			t.Errorf("in the middle: %v %v", d.named(3), d.named(4))
		}
		f.mu.Lock()
		f.down = true
		f.mu.Unlock()
		<-got
		if !d.named(3) || d.named(4) {
			t.Errorf("broken off: %v %v", d.named(3), d.named(4))
		}
		d.want("gone from here", "profile off")
		d.has([]library.Place{place(sc(4), "Song 4")})
		if !d.named(3) || !d.named(4) {
			t.Errorf("found by a search after it: %v %v", d.named(3), d.named(4))
		}
	})
}

// What breaks a first reading off is mostly over soon. The rest comes soon
// after, a new list with its songs, and what was there never gets less.
func TestBrokenOffReadingIsMadeWhole(t *testing.T) {
	for how, refuse := range map[string]func(int, string) (int, string){
		"network": nil,
		"refused": func(int, string) (int, string) { return 429, "" },
		"error":   func(int, string) (int, string) { return 502, "" },
	} {
		t.Run(how, func(t *testing.T) {
			at(t, func(d *desk) {
				f := &cloud{likes: map[int][]int{7: run(1, 10)}, lists: map[int][]list{7: many(60, 5)}}
				real(d, f)
				defer reads(d)()
				time.Sleep(time.Hour) // it has been running without a profile
				got := start(d, d.t.Context(), "anna")
				until(time.Hour, func() bool { return len(d.see().lists) >= 40 })
				f.mu.Lock()
				f.down, f.refuse = refuse == nil, refuse
				f.mu.Unlock()
				<-got
				f.mu.Lock()
				f.down, f.refuse = false, nil
				f.lists[7] = append([]list{{99, run(500, 3)}}, f.lists[7]...)
				f.mu.Unlock()
				took, _ := until(12*time.Hour, func() bool {
					s := d.see()
					if n, ok := s.lists["List 99"]; ok && n != 3 || len(s.lists) < 40 || s.likes < 10 {
						t.Fatalf("%d of the new list's 3 songs, %d lists, %d likes", n, len(s.lists), s.likes)
					}
					return d.complete(61)
				})
				if took > 10*time.Minute {
					t.Errorf("whole only %v later", took)
				}
			})
		})
	}
}

// The wrong profile, and then the right one while the first is still read.
func TestOtherProfileMeanwhile(t *testing.T) {
	at(t, func(d *desk) {
		f := &cloud{likes: map[int][]int{7: run(1, 10), 8: run(900, 3)}, lists: map[int][]list{7: many(200, 2), 8: {{5000, []int{901}}}}}
		real(d, f)
		wrong := start(d, d.t.Context(), "anna")
		until(time.Hour, func() bool { return len(d.see().lists) >= 5 })
		right := start(d, d.t.Context(), "bert")
		time.Sleep(20 * time.Second)
		if s := d.see(); s.likes != 3 || !d.complete(1) {
			t.Errorf("%d likes, %d lists", s.likes, len(s.lists))
		}
		if a := <-wrong; !strings.Contains(a, "changed meanwhile") {
			t.Error(a)
		}
		if a := <-right; !strings.Contains(a, "3 likes and 1 playlists") {
			t.Error(a)
		}
	})
}

// SoundCloud refuses without end: the reading has one.
func TestRefusedWithoutEnd(t *testing.T) {
	for _, after := range []string{"", "60", "300", "590", "3600"} {
		for _, from := range []int{0, 10} {
			at(t, func(d *desk) {
				f := &cloud{likes: map[int][]int{7: run(1, 100)}, lists: map[int][]list{7: many(20, 3)}}
				real(d, f)
				d.set.Profile = Profile{7, "user7"}
				f.refuse = func(n int, _ string) (int, string) {
					if n >= from {
						return 429, after
					}
					return 0, ""
				}
				begin := time.Now()
				d.reader.sync(d.t.Context())
				if took := time.Since(begin); took > 20*time.Minute || f.n() > from+8 {
					t.Errorf("after %q from the %dth: %v, %d requests", after, from, took, f.n())
				}
			})
		}
	}
}

// One list can't be read for days. The profile isn't asked for every ten
// minutes all that time.
func TestFailingReadingComesLessOften(t *testing.T) {
	at(t, func(d *desk) {
		f := &cloud{likes: map[int][]int{7: run(1, 10)}, lists: map[int][]list{7: many(10, 2)}}
		f.refuse = func(_ int, path string) (int, string) {
			if path == "/playlists/105" {
				return 502, ""
			}
			return 0, ""
		}
		real(d, f)
		defer reads(d)()
		v := d.window(nil, nil)
		<-start(d, d.t.Context(), "anna")
		if n := len(d.see().lists); n != 9 {
			t.Errorf("%d of the other 9 lists are there", n)
		}
		d.rest(time.Second)
		told := len(v.reading)
		if told < 3 || v.reading[told-1] != (toldReading{}) {
			t.Errorf("how far it is: %+v", v.reading)
		}
		d.rest(48 * time.Hour)
		if n := len(v.reading); n != told {
			t.Errorf("nobody waits, and %d times it is told how far it is", n-told)
		}
		if n := f.n(); n < 40 || n > 200 {
			t.Errorf("%d requests in two days", n)
		}
		f.mu.Lock()
		f.refuse = nil
		f.mu.Unlock()
		if took, ok := until(7*time.Hour, func() bool { return d.complete(10) }); !ok {
			t.Errorf("not whole after %v", took)
		}
	})
}

// A list calls a song private that isn't known here. A search finds it later.
func TestPrivateBeforeASearch(t *testing.T) {
	at(t, func(d *desk) {
		f := &cloud{likes: map[int][]int{7: run(1, 10)}, lists: map[int][]list{7: many(5, 2)}, secret: func(s, _ int) bool { return s == 10002 }}
		real(d, f)
		<-start(d, d.t.Context(), "anna")
		d.has([]library.Place{place(sc(10002), "Song 10002")})
		if d.named(10002) || !d.named(10003) {
			t.Errorf("named: %v, the other %v", d.named(10002), d.named(10003))
		}
	})
}

// SoundCloud's own answer about a song is newer than a reading that began
// before it, and holds when that ends.
func TestAnswerOutlivesAnOlderReading(t *testing.T) {
	at(t, func(d *desk) {
		f := &cloud{likes: map[int][]int{7: run(1, 10)}, lists: map[int][]list{7: many(40, 2)}}
		real(d, f)
		got := start(d, d.t.Context(), "anna")
		until(time.Hour, func() bool { return len(d.see().lists) >= 5 })
		d.on(func() (string, error) { d.Library.Answered(sc(3), nil); return "", nil }) // gone, or private
		<-got
		if d.named(3) || !d.named(4) {
			t.Errorf("named: %v, the other %v", d.named(3), d.named(4))
		}
		<-start(d, d.t.Context(), "anna")
		if !d.named(3) {
			t.Error("a newer reading calls it public")
		}
	})
}
