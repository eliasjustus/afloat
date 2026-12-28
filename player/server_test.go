package player

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"afloat/library"
	"afloat/source"
)

// nas is a home server that isn't there.
type nas struct {
	afterSave func()
	mu        sync.Mutex
	messages  bytes.Buffer
	at, user  string
	account   int64
	known     []library.Place
	err       error
	wait      time.Duration
	reads     int
	readErr   error
	tries     [][]string
	parts     []library.Part
	places    []library.Place
	stop      context.CancelFunc
	why       string        // it isn't asked any more
	kept      bool          // a newer Afloat's
	slow      time.Duration // a search there takes
}

func (n *nas) State() (string, string, string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.at, n.user, n.why
}
func (n *nas) Account() int64 {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.account
}
func (n *nas) CallOff() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.stop != nil {
		n.stop()
	}
}
func (n *nas) Kept() bool { return n.kept }
func (n *nas) Leave() error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.at, n.user, n.account, n.kept = "", "", 0, false
	return nil
}
func (n *nas) Connect(ctx context.Context, address, user, password string, plain bool, known []library.Place) error {
	n.mu.Lock()
	ctx, n.stop = context.WithCancel(ctx)
	n.known = known
	n.tries = append(n.tries, []string{address, user, password, map[bool]string{true: "plain"}[plain]})
	n.mu.Unlock()
	select {
	case <-time.After(n.wait):
	case <-ctx.Done():
		return ctx.Err()
	}
	if n.err != nil {
		return n.err
	}
	n.mu.Lock()
	n.at, n.user, n.why = address, user, ""
	n.account++
	n.mu.Unlock()
	if n.afterSave != nil {
		n.afterSave()
	}
	return nil
}
func (n *nas) Library(ctx context.Context) ([]library.Part, []library.Place, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.reads++
	return n.parts, n.places, n.readErr
}

func atHome(id, title string) library.Place {
	k := library.KeyOf(library.Server, "0123456789ab/"+id)
	return library.Place{Key: k, Address: "https://0123456789ab.home.invalid/song/" + id, Title: title, Artist: "Someone", Length: 200 * time.Second, Public: true}
}

func atHomeServer(t *testing.T, f func(d *desk, n *nas, v *view)) {
	at(t, func(d *desk) {
		n := &nas{}
		ready := func() bool { at, _, _ := n.State(); return at != "" }
		o := source.Switched(source.Source{ID: library.Server, Name: "Home server", Ready: ready, Late: true, Takes: func(text string) bool { return ready() && strings.Contains(text, ".home.invalid/") },
			Search: func(ctx context.Context, words string) ([]library.Place, error) {
				if n.why != "" {
					return nil, source.Fail(source.SignIn, n.why)
				}
				select {
				case <-time.After(n.slow):
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				if n.slow >= 15*time.Second {
					return nil, source.Fail(source.Passing, "away")
				}
				return n.places, d.w.ask("server " + words)
			},
			Ask: func(_ context.Context, p library.Place) ([]library.Place, error) { return []library.Place{p}, nil }})
		d.on(func() (string, error) {
			d.from.All = append(d.from.All, o)
			d.out = d.from
			d.Server = n
			return "", nil
		})
		ctx, stop := context.WithCancel(d.t.Context())
		over := make(chan struct{})
		go func() { defer close(over); d.home.keep(ctx) }()
		defer func() { stop(); <-over }()
		d.outbound = &n.messages
		f(d, n, d.window(nil, nil))
	})
}

func (v *view) server() toldSource {
	synctest.Wait()
	v.updates.Lock()
	defer v.updates.Unlock()
	i := slices.IndexFunc(v.sources, func(t toldSource) bool { return t.ID == library.Server })
	if i < 0 {
		return toldSource{}
	}
	return v.sources[i]
}

func TestHomeServer(t *testing.T) {
	atHomeServer(t, func(d *desk, n *nas, v *view) {
		if s := v.server(); !s.On || s.Asked || s.Server != (toldServer{}) {
			t.Errorf("without a server: %+v", s)
		}
		d.want("Home server +not connected", "sources")
		a, b := atHome("a", "Harbour"), atHome("b", "Fern")
		n.places = []library.Place{a, b}
		n.parts = []library.Part{{Name: "likes", Fetched: time.Now(), Likes: []library.Like{{Key: a.Key}}}, {Name: "playlists", Fetched: time.Now(), Lists: []library.List{{ID: "server:0123456789ab/1", Title: "Evening", Songs: []library.Key{b.Key}}}}}

		// In vain, and what was typed is told to nobody.
		n.err, n.wait = source.Fail(source.Plain, "This server has no encryption."), time.Second
		v.ask(ask{Do: "server", Values: []string{"nas:4533", "ana", "geheim"}})
		if s := v.server(); !s.Server.Trying {
			t.Errorf("nothing says that it is tried: %+v", s)
		}
		time.Sleep(2 * time.Second)
		if s := v.server(); s.Server != (toldServer{Note: "This server has no encryption.", Plain: true}) {
			t.Errorf("%+v", s)
		}
		n.err, n.wait = nil, time.Hour // it doesn't answer
		v.ask(ask{Do: "server", Values: []string{"nas:4533", "ana", "geheim"}, On: true})
		time.Sleep(2 * time.Minute)
		if s := v.server(); s.Server != (toldServer{Note: "The server doesn't answer."}) {
			t.Errorf("%+v", s)
		}
		v.ask(ask{Do: "server", Values: []string{"nas:4533", "ana", "geheim"}, On: true})
		time.Sleep(time.Second)
		v.ask(ask{Do: "serverstop"})
		time.Sleep(time.Second)
		if s := v.server(); s.Server != (toldServer{}) {
			t.Errorf("after calling it off: %+v", s)
		}

		// Connected: its likes and lists come at once.
		n.wait = 0
		d.want("off", "sources server off")
		v.ask(ask{Do: "server", Values: []string{"nas:4533", "ana", "geheim"}, On: true})
		time.Sleep(time.Second)
		if s := v.server(); s.Server != (toldServer{Address: "nas:4533"}) || s.Who != "ana" || !s.Asked || !s.On {
			t.Errorf("connected: %+v", s)
		}
		if got := n.tries[len(n.tries)-1]; !slices.Equal(got, []string{"nas:4533", "ana", "geheim", "plain"}) {
			t.Errorf("%q", got)
		}
		d.want("Home server +on, nas:4533, ana", "sources")
		d.want("Harbour", "likes")
		d.want("Evening", "lists")
		n.mu.Lock()
		reads := n.reads
		n.mu.Unlock()
		time.Sleep(time.Hour)
		n.mu.Lock()
		if n.reads != reads {
			t.Errorf("read %d times in an hour", n.reads-reads)
		}
		n.mu.Unlock()
		time.Sleep(readEvery)
		synctest.Wait()
		if n.reads == reads {
			t.Error("never read again")
		}

		// A name from there is told to nobody, and it keeps no public place from telling its own.
		if _, ok := d.Library.Name(a.Key); ok {
			t.Error("a song of the server has a name for others")
		}
		public := place(sc(7), "Harbour")
		public.Length, public.Artist = a.Length, a.Artist
		d.on(func() (string, error) { d.Library.Put(public); d.Library.Join(a.Key, public.Key); return "", nil })
		if p, ok := d.Library.Name(a.Key); !ok || p.Key != public.Key {
			t.Errorf("the public place's name: %+v, %v", p, ok)
		}
		if got := d.places(public.Key, true); len(got) != 2 || got[0] != a.Key {
			t.Errorf("the own server doesn't come first: %v", got)
		}

		// Disconnected: the listener's own stays.
		d.want("^▶ Fern", "play Fern")
		d.on(func() (string, error) { d.Library.SetLiked(b.Key, true, time.Now()); return "", nil })
		v.ask(ask{Do: "serveroff"})
		time.Sleep(time.Second)
		if s := v.server(); s.Server != (toldServer{}) || s.Asked || s.Who != "" {
			t.Errorf("left: %+v", s)
		}
		if likes := d.Library.Likes(); len(likes) != 1 || likes[0].Key != b.Key || len(d.Library.Parts()) != 0 {
			t.Errorf("%v %v", likes, d.Library.Parts())
		}
		d.want("no: No home server is connected", "sources server leave")
		n.kept = true
		d.on(func() (string, error) {
			song := atHome("one", "One")
			d.Library.Mirror(library.Server, 7, []library.Part{{Name: "likes", Likes: []library.Like{{Key: song.Key}}}}, []library.Place{song})
			return "", nil
		})
		full := errors.New("read-only")
		copy := library.New()
		copy.Mirror(library.Server, 7, []library.Part{{Name: "likes", Account: 7}}, nil)
		d.Copies = func(change func(*library.Library)) error { change(copy); return full }
		d.want("a newer Afloat connected is forgotten.*can't be taken out of the copy", "sources server leave")
		if slices.ContainsFunc(d.Library.Parts(), func(p library.Part) bool { return p.From == library.Server }) {
			t.Errorf("its likes stay: %+v", d.Library.Parts())
		}
		if len(copy.Parts()) != 0 {
			t.Error("they stay in the copy")
		}
		copy.Mirror(library.Server, 7, []library.Part{{Name: "likes", Account: 7}}, nil)
		v.said = nil
		v.ask(ask{Do: "server", Values: []string{"nas:4533", "ana", "geheim"}, On: true})
		time.Sleep(time.Second)
		if len(copy.Parts()) != 0 || !slices.ContainsFunc(v.said, func(s string) bool { return strings.Contains(s, "can't be taken out of the copy") }) {
			t.Errorf("another connected: %+v, said %q", copy.Parts(), v.said)
		}
		d.want("The home server is disconnected.*can't be taken out of the copy", "sources server leave")
		full = nil
		d.want("no: No home server is connected", "sources server leave")
		time.Sleep(time.Minute)
		for part, raw := range d.saved {
			if strings.Contains(raw, "geheim") {
				t.Errorf("%s holds the password", part)
			}
		}
		synctest.Wait()
		if !bytes.Contains(n.messages.Bytes(), []byte("nas:4533")) {
			t.Fatal("no server messages captured")
		}
		if bytes.Contains(n.messages.Bytes(), []byte("geheim")) {
			t.Error("the window is told the password")
		}
	})
}

// Nobody waits for a server that is slow or away: what the others found is
// there at once, and what comes later moves none of it. Without a server
// nothing is said of one.
func TestHomeServerIsLate(t *testing.T) {
	atHomeServer(t, func(d *desk, n *nas, v *view) {
		n.places = []library.Place{atHome("a", "Blue Harbour"), atHome("b", "Blue Fern")}
		d.w.yt = []library.Place{place(yt(2), "Blue song"), place(yt(3), "Blue other")}
		theirs := []library.Key{yt(2), yt(3)}
		took := func(f func()) time.Duration { was := time.Now(); f(); return time.Since(was) }
		asked := func(want ...string) {
			t.Helper()
			d.w.asked = slices.DeleteFunc(d.w.asked, func(q string) bool { return !strings.HasPrefix(q, "server ") })
			if !slices.Equal(d.w.asked, want) {
				t.Errorf("asked %v", d.w.asked)
			}
			d.w.asked = nil
		}
		result := func() *toldFound { v.updates.Lock(); defer v.updates.Unlock(); return v.found }
		search := func(words string) {
			v.found = nil
			v.ask(ask{Do: "search", Text: words})
			synctest.Wait()
		}
		d.w.down = true
		if answer := d.want("reached", "search nothing there"); strings.Contains(answer, "Home server") {
			t.Errorf("without a server: %s", answer)
		}
		d.w.down = false
		asked()

		v.ask(ask{Do: "server", Values: []string{"nas", "ana", "x"}})
		time.Sleep(time.Second)
		// It answers in time, not at the very moment of the others: they come in turns.
		all := d.from.All
		d.from.All = slices.Clone(all)
		for i := range all {
			if at := all[i].Search; at != nil && !all[i].Late {
				d.from.All[i].Search = func(ctx context.Context, words string) ([]library.Place, error) {
					time.Sleep(time.Millisecond)
					return at(ctx, words)
				}
			}
		}
		search("blue")
		time.Sleep(2 * time.Millisecond)
		synctest.Wait()
		d.from.All = all
		if v.found == nil || !slices.Equal(v.found.Keys, []library.Key{yt(2), n.places[0].Key, yt(3), n.places[1].Key}) {
			t.Errorf("%+v", v.found)
		}
		asked("server blue")

		n.slow = 5 * time.Second
		search("blue s")
		if v := result(); v == nil || !slices.Equal(v.Keys, theirs) || !v.Done || v.Note != "" {
			t.Errorf("before it answers: %+v", v)
		}
		time.Sleep(6 * time.Second)
		synctest.Wait()
		if v := result(); !slices.Equal(v.Keys, append(theirs, n.places[0].Key, n.places[1].Key)) {
			t.Errorf("after: %+v", v)
		}
		asked("server blue s")
		if d := took(func() { d.want(`(?s)Blue song.*Blue other.*Home server takes too long`, "search blue") }); d > patience {
			t.Errorf("a search took %v", d)
		}
		if d := took(func() { d.want(`▶ Blue song`, "play blue s") }); d > 2*patience {
			t.Errorf("playing took %v", d)
		}

		n.slow = 15 * time.Second // it is away
		search("blue so")
		if v := result(); v == nil || !slices.Equal(v.Keys, theirs) {
			t.Errorf("%+v", v)
		}
		time.Sleep(16 * time.Second)
		synctest.Wait()
		if v := result(); !slices.Equal(v.Keys, theirs) || v.Note != "Home server can't be reached." {
			t.Errorf("away: %+v", v)
		}

		d.w.yt, n.slow = nil, 5*time.Second // nobody else has it: it is worth the time
		d.want(`Blue Harbour`, "search blue h")
		search("blue ha")
		if v := result(); v != nil {
			t.Errorf("nothing is known yet: %+v", v)
		}
		time.Sleep(6 * time.Second)
		synctest.Wait()
		if v := result(); v == nil || len(v.Keys) != 2 {
			t.Errorf("%+v", v)
		}
	})
}

// One that isn't asked any more says why, and nothing of that is left once it
// is connected again.
func TestHomeServerRefuses(t *testing.T) {
	atHomeServer(t, func(d *desk, n *nas, v *view) {
		n.places = []library.Place{atHome("a", "Harbour")}
		again := func() {
			v.ask(ask{Do: "server", Values: []string{"nas", "ana", "x"}})
			time.Sleep(time.Second)
		}
		again()
		n.why = "Connect it again."
		d.want("no: .*sign-in", "search harbour")
		if s := v.server(); s.Trouble != n.why || s.Asked || !s.On {
			t.Errorf("%+v", s)
		}
		again()
		if s := v.server(); s.Trouble != "" || !s.Asked {
			t.Errorf("connected again: %+v", s)
		}
	})
}

// A reading that fails takes nothing away, and comes again soon.
func TestHomeServerAway(t *testing.T) {
	atHomeServer(t, func(d *desk, n *nas, v *view) {
		a := atHome("a", "Harbour")
		n.places, n.parts = []library.Place{a}, []library.Part{{Name: "likes", Fetched: time.Now(), Likes: []library.Like{{Key: a.Key}}}}
		n.readErr = errors.Join(source.Fail(source.Passing, "away"))
		v.ask(ask{Do: "server", Values: []string{"nas", "ana", "x"}})
		time.Sleep(time.Second)
		d.want("Harbour", "likes")
		n.mu.Lock()
		n.parts, n.places = nil, nil
		reads := n.reads
		n.mu.Unlock()
		time.Sleep(readAgain + time.Second)
		synctest.Wait()
		if n.reads != reads+1 {
			t.Errorf("read %d times", n.reads-reads)
		}
		d.want("Harbour", "likes")
		// Another server: the first one's likes aren't its own.
		v.ask(ask{Do: "server", Values: []string{"other", "ana", "x"}})
		time.Sleep(time.Second)
		synctest.Wait()
		if likes := d.Library.Likes(); len(likes) != 0 {
			t.Errorf("%v", likes)
		}
		if len(n.known) != 1 || n.known[0].Key != a.Key {
			t.Errorf("it isn't told what is known: %v", n.known)
		}
	})
}

// While Afloat ends the server is left whole or not at all: forgotten alone,
// its lists would stay for good.
func TestLeavingAServerInTheEnd(t *testing.T) {
	at(t, func(d *desk) {
		n := &nas{at: "nas.local", user: "ana", account: 1}
		d.on(func() (string, error) { d.Server = n; return "", nil })
		d.loop.Do(d.Player.Close)
		if _, err := d.home.leave(); err == nil || n.at == "" {
			t.Fatalf("%v, and the server at %q", err, n.at)
		}
	})
}

func TestStopAfterServerCommit(t *testing.T) {
	atHomeServer(t, func(d *desk, n *nas, v *view) {
		d.loop.Do(func() {
			d.Library.Mirror(library.Server, 7, []library.Part{{Name: "likes", Account: 7, Likes: []library.Like{{Key: atHome("1", "Old").Key}}}}, []library.Place{atHome("1", "Old")})
		})
		n.afterSave = func() { d.home.stop() }
		v.ask(ask{Do: "server", Values: []string{"nas", "ana", "x"}})
		synctest.Wait()
		if n.Account() == 0 || len(d.Library.Likes()) != 0 {
			t.Errorf("account %d, old likes %v", n.Account(), d.Library.Likes())
		}
	})
}

func TestServerRequestsInWindowOrder(t *testing.T) {
	atHomeServer(t, func(d *desk, n *nas, v *view) {
		n.wait = time.Second
		for i := range 12 {
			if _, err := v.conn.Write([]byte("{\"do\":\"server\",\"values\":[\"nas\",\"ana\",\"x\"]}\n{\"do\":\"serverstop\"}\n")); err != nil {
				d.t.Fatal(err)
			}
			time.Sleep(2 * time.Second)
			synctest.Wait()
			if n.Account() != 0 || v.server().Server.Trying {
				d.t.Fatalf("request %d connected after stop", i)
			}
		}
	})
}

func TestRestoreServerWithOldLists(t *testing.T) {
	for _, tc := range []struct {
		name    string
		account int64
		kept    bool
		err     error
		want    bool
	}{
		{"disconnected", 0, false, nil, false},
		{"replaced", 2, false, nil, false},
		{"unchanged", 1, false, nil, true},
		{"newer", 0, true, nil, true},
		{"unreadable", 0, false, errors.New("temporarily unavailable"), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			at(t, func(d *desk) {
				d.loop.Do(func() {
					a := atHome("1", "Harbour")
					d.Library.Mirror(library.Server, 1, []library.Part{
						{Name: "likes", Likes: []library.Like{{Key: a.Key}}},
						{Name: "playlists", Lists: []library.List{{ID: "server:0123456789ab/1", Title: "Shared", Songs: []library.Key{a.Key}}}},
					}, []library.Place{a})
					d.Library.KeepList(library.List{ID: "mix", Title: "Mine", Songs: []library.Key{a.Key}})
					d.RestoreServer(&nas{account: tc.account, kept: tc.kept}, tc.err)
				})
				synctest.Wait()
				_, shared := d.Library.List("server:0123456789ab/1")
				if _, mine := d.Library.List("mix"); !mine || shared != tc.want || (len(d.Library.Likes()) > 0) != tc.want {
					d.t.Errorf("lists %v, likes %v", d.Library.Lists(), d.Library.Likes())
				}
			})
		})
	}
}

func TestRestoreServerAfterLibraryWasSavedFirst(t *testing.T) {
	for _, keep := range []bool{false, true} {
		at(t, func(d *desk) {
			d.loop.Do(func() {
				a := atHome("1", "Harbour")
				songs := d.Library.Put(a)
				origin := library.Origin{ID: "server:0123456789ab/3", Name: "Shared"}
				if keep {
					origin = library.Origin{ID: "mix", Name: "Mine"}
				}
				d.Library.KeepList(library.List{ID: "mix", Title: "Mine", Songs: songs})
				var ok bool
				d.Queue, ok = library.Restore(library.Saved{Songs: songs, Origin: origin, Away: &library.Away{Origin: origin, Songs: songs}})
				if !ok || d.Queue.Away() == nil {
					d.t.Error("invalid starting queue")
					return
				}
				d.RestoreServer(&nas{}, nil)
				if !slices.Equal(d.Queue.Save().Songs, songs) || (d.Queue.Away() != nil) != keep || (d.Queue.Origin().Name != "") != keep {
					d.t.Errorf("listener list %v: %+v", keep, d.Queue.Save())
				}
			})
		})
	}
}

func TestServerQueueOnAccountChange(t *testing.T) {
	const id = "server:0123456789ab/3"
	for _, tc := range []struct {
		when                                    string
		account                                 int64
		kept, listenerBack, keepTitle, keepBack bool
	}{
		{"leave kept account", 0, true, false, false, false},
		{"replace with own back", 1, false, true, false, true},
		{"another title", 2, false, false, false, false},
		{"another song", 2, false, false, true, false},
		{"same list", 2, false, false, true, true},
	} {
		t.Run(tc.when, func(t *testing.T) {
			at(t, func(d *desk) {
				d.loop.Do(func() {
					a, b := atHome("1", "Harbour"), atHome("2", "Lake")
					songs := d.Library.Put(a)
					origin := library.Origin{ID: id, Name: "Shared"}
					back := origin
					if tc.listenerBack {
						back = library.Origin{ID: "mix", Name: "Mine"}
					}
					d.Library.KeepList(library.List{ID: "mix", Title: "Mine", Songs: songs})
					if tc.account != 0 {
						list := library.List{ID: id, Title: origin.Name, Songs: songs}
						if tc.when == "another title" {
							list.Title = "Other"
						}
						if tc.when == "another song" {
							list.Songs = []library.Key{b.Key}
						}
						d.Library.Mirror(library.Server, tc.account, []library.Part{{Name: "playlists", Lists: []library.List{list}}}, []library.Place{a, b})
					}
					d.Queue, _ = library.Restore(library.Saved{Songs: songs, Origin: origin, Away: &library.Away{Origin: back, Songs: songs}})
					d.RestoreServer(&nas{kept: tc.kept, account: 2}, nil)
				})
				if tc.kept {
					if _, err := d.home.leave(); err != nil {
						t.Fatal(err)
					}
				}
				d.loop.Do(func() {
					if (d.Queue.Away() != nil) != tc.keepBack || (d.Queue.Origin().Name != "") != tc.keepTitle || d.Queue.Len() != 1 {
						d.t.Errorf("after change: %+v", d.Queue.Save())
					}
				})
			})
		})
	}
}
