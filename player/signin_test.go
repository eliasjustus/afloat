package player

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"afloat/library"
	"afloat/signin"
	"afloat/soundcloud"
	"afloat/source"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// standin is a browser of which the test decides what comes of it.
type standin struct {
	*desk
	keeper  *signin.Keeper
	file    string
	opened  int
	screen  []string
	left    chan struct{} // the listener is done there
	err     error
	renewed func(form string) (int, string) // what SoundCloud answers to a renewal value
}

// signs gives the desk a keeper and a browser. Whoever has access N is
// account N.
func signs(d *desk) *standin {
	o := &standin{desk: d, file: filepath.Join(d.t.TempDir(), "account.json"), left: make(chan struct{}, 9)}
	k, err := signin.Open(o.file, slog.New(slog.DiscardHandler))
	if err != nil {
		d.t.Fatal(err)
	}
	o.keeper = k
	d.from.account().Account.SignIn = soundcloud.SignIn(scSide{d.w}, func() *signin.Keeper { return k })
	k.Changed = func() { d.loop.Post(func() {}) }
	k.HTTP.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		raw, _ := io.ReadAll(r.Body)
		code, body := o.renewed(string(raw))
		return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	d.w.me = func(access string) (int64, string, error) {
		switch {
		case strings.HasPrefix(access, "invented-7"):
			return 7, "Anna", nil
		case strings.HasPrefix(access, "invented-8"):
			return 8, "Bert", nil
		}
		return 0, "", soundcloud.ErrSignIn
	}
	who := "7"
	d.SignIn = SignIn{Browser: func(ctx context.Context, at source.SignInPage, screen []string, opened func()) ([]string, error) {
		if at.Page != "https://soundcloud.com/signin" || !slices.Equal(at.Cookies, []string{"oauth_token", "oauth_refresh_token"}) {
			d.t.Errorf("opens %+v", at)
		}
		o.opened++
		o.screen = screen
		time.Sleep(time.Second)
		opened()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-o.left:
		}
		if o.err != nil && !errors.Is(o.err, signin.ErrFolder) {
			return nil, o.err
		}
		return []string{"invented-" + who, "invented-next-" + who}, o.err
	}}
	return o
}

// nothing checks that no value of a sign-in is anywhere it doesn't belong.
func (o *standin) nothing(v *view) {
	o.t.Helper()
	for part, raw := range o.saved {
		if strings.Contains(raw, "invented-") {
			o.t.Errorf("a value is in the %s", part)
		}
	}
	for _, a := range o.w.asked {
		if strings.Contains(a, "invented-") {
			o.t.Errorf("a value was asked for: %s", a)
		}
	}
	if v != nil && strings.Contains(strings.Join(v.said, " ")+v.account.Note, "invented-") {
		o.t.Error("a value was told to the window")
	}
}

func (o *standin) kept() bool { _, err := os.Stat(o.file); return err == nil }

func TestSignIn(t *testing.T) {
	at(t, func(d *desk) {
		o := signs(d)
		synctest.Wait()
		v := d.window(nil, nil)
		v.ask(ask{Do: "signin", Screen: []string{"DISPLAY=:1", "LD_PRELOAD=/x", "WAYLAND_DISPLAY="}})
		v.ask(ask{Do: "signin"})
		if v.account != (toldAccount{Step: stepOpening}) {
			t.Errorf("at first %+v", v.account)
		}
		d.rest(2 * time.Second)
		if v.account != (toldAccount{Step: stepWaiting}) || o.opened != 1 || !slices.Equal(o.screen, []string{"DISPLAY=:1"}) {
			t.Errorf("then %+v, opened %d times on %v", v.account, o.opened, o.screen)
		}
		d.w.parts = []library.Part{{Name: "likes"}, {Name: "playlists"}, {Name: "together"}}
		o.left <- struct{}{}
		d.rest(time.Second)
		if v.account != (toldAccount{Name: "Anna"}) || v.now.Profile != "Anna" || !o.kept() || !d.w.signed || v.read == nil || !v.read.OK {
			t.Errorf("signed in: %+v, %+v, read %+v", v.account, v.now, v.read)
		}
		if d.reader.due() < readEvery-time.Minute {
			t.Error("it is read again at once")
		}
		// How far it was is told the first time only: later readings aren't waited for.
		first := len(v.reading)
		if first < 3 || v.reading[first-2] != (toldReading{"playlists", 3, 12}) || v.reading[first-1] != (toldReading{}) {
			t.Errorf("how far it is: %+v", v.reading)
		}
		d.want(`likes and`, "sync")
		if len(v.reading) != first {
			t.Errorf("a later reading is told: %+v", v.reading)
		}
		d.want(`Signed in at SoundCloud as Anna`, "profile")
		d.want(`no: You are signed in as Anna. Sign out first`, "profile https://soundcloud.com/other-person")
		if _, err := o.here(); err == nil || o.opened != 1 {
			t.Error("it opens though one is signed in")
		}
		d.want(`signed out here`, "signout")
		if v.account != (toldAccount{}) || o.kept() || v.now.Profile != "" || len(d.Library.Parts()) != 0 {
			t.Errorf("signed out: %+v, %+v", v.account, d.Library.Parts())
		}
		d.want(`no: You aren't signed in`, "signout")
		o.nothing(v)
	})
}

func TestSignInThatComesToNothing(t *testing.T) {
	at(t, func(d *desk) {
		o := signs(d)
		synctest.Wait()
		v := d.window(nil, nil)
		v.ask(ask{Do: "signin"})
		d.rest(10 * time.Minute)
		v.ask(ask{Do: "signinstop"})
		if v.account != (toldAccount{}) || o.kept() {
			t.Errorf("called off: %+v", v.account)
		}
		for err, want := range map[error]string{signin.ErrNone: "found no browser it can open", signin.ErrStart: "didn't open", signin.ErrLeft: "found no sign-in in it", signin.ErrHidden: "doesn't let Afloat see"} {
			o.err = err
			o.left <- struct{}{}
			answer, got := o.here()
			synctest.Wait()
			if got == nil || !strings.Contains(got.Error(), want) {
				t.Errorf("%v: %q, %v", err, answer, got)
			}
			if !strings.Contains(v.account.Note, want) || v.account.Step != "" || o.kept() {
				t.Errorf("%v: %+v", err, v.account)
			}
		}
		// A network that comes back is no reason to sign in anew.
		o.err = nil
		me, n := d.w.me, 0
		d.w.me = func(a string) (int64, string, error) {
			if n++; n < 4 {
				return 0, "", &soundcloud.HTTPError{Status: 503}
			}
			return me(a)
		}
		o.left <- struct{}{}
		if answer, err := o.here(); err != nil || !strings.Contains(answer, "signed in as Anna") || n != 4 {
			t.Errorf("%q, %v after %d", answer, err, n)
		}
		o.nothing(v)
	})
	// A folder that stays is said, and no reason to fail.
	at(t, func(d *desk) {
		o := signs(d)
		synctest.Wait()
		o.err = signin.ErrFolder
		o.left <- struct{}{}
		if answer, err := o.here(); err != nil || !strings.Contains(answer, "could not be removed") {
			t.Errorf("%q, %v", answer, err)
		}
	})
}

// Somebody else than the one whose music is here: asked first.
func TestSignInAsSomebodyElse(t *testing.T) {
	at(t, func(d *desk) {
		o := signs(d)
		synctest.Wait()
		d.w.parts = []library.Part{{Name: "likes"}, {Name: "playlists"}}
		d.want(`0 likes`, "profile https://soundcloud.com/somebody")
		before := d.set.Profile
		o.left <- struct{}{}
		if _, err := o.here(); err == nil || !strings.Contains(err.Error(), "That is Anna, and the music here is of somebody") {
			t.Errorf("the command: %v", err)
		}
		v := d.window(nil, nil)
		v.ask(ask{Do: "signin"})
		o.left <- struct{}{}
		d.rest(2 * time.Second)
		if v.account.Step != stepOther || v.account.Other != "Anna" || o.kept() || d.set.Profile != before {
			t.Fatalf("asked: %+v", v.account)
		}
		v.ask(ask{Do: "signinstop"})
		if v.account != (toldAccount{}) || o.kept() || d.set.Profile != before || len(d.Library.Parts()) != 2 {
			t.Errorf("no: %+v", v.account)
		}
		v.ask(ask{Do: "signin"})
		o.left <- struct{}{}
		d.rest(2 * time.Second)
		v.ask(ask{Do: "signinyes"})
		d.rest(time.Second)
		if v.account.Name != "Anna" || d.set.Profile.ID != 0 || slices.ContainsFunc(d.Library.Parts(), func(p library.Part) bool { return p.Account != 7 }) {
			t.Errorf("yes: %+v, %+v", v.account, d.set.Profile)
		}
		v.ask(ask{Do: "signout"})
		v.ask(ask{Do: "signin"})
		o.left <- struct{}{}
		d.rest(20 * time.Minute)
		if d.door.now != nil {
			t.Errorf("a question stands for ever: %+v", v.account)
		}
	})
}

// What only the sign-in shows goes with it.
func TestSignOut(t *testing.T) {
	at(t, func(d *desk) {
		o := signs(d)
		synctest.Wait()
		places, k := some(3)
		places[1].Public = false
		d.w.sc = places
		d.w.parts = []library.Part{{Name: "likes", Likes: []library.Like{{Key: k[0]}, {Key: k[1]}}},
			{Name: "playlists", Lists: []library.List{{ID: "soundcloud:10", Title: "Open", Songs: k}, {ID: "soundcloud:11", Title: "Closed", Private: true, Songs: k}}},
			{Name: "together", Lists: []library.List{{ID: "soundcloud:mix", Title: "Mix", Kind: "mix", Songs: k[2:]}}}}
		d.on(func() (string, error) { d.set.Profile = Profile{7, "Anna"}; return "", nil })
		o.left <- struct{}{}
		if _, err := o.here(); err != nil {
			t.Fatal(err)
		}
		d.rest(time.Second)
		if len(d.Library.Likes()) != 2 || len(d.Library.Lists()) != 3 {
			t.Fatalf("%+v", d.Library.Parts())
		}
		d.w.hold = make(chan struct{})
		d.w.down = true
		d.want(`likes and playlists stay`, "signout")
		if likes, lists := d.Library.Likes(), d.Library.Lists(); len(likes) != 1 || likes[0].Key != k[0] || len(lists) != 1 || lists[0].Title != "Open" || slices.Contains(lists[0].Songs, k[1]) {
			t.Errorf("likes %+v, lists %+v", likes, lists)
		}
		close(d.w.hold)
		d.rest(time.Second)
		if d.w.signed || d.set.Profile.ID != 7 || d.reader.due() != 0 {
			t.Errorf("it isn't read as a guest: signed %v, due %v", d.w.signed, d.reader.due())
		}
	})
	// Signed out while it is read: nothing comes back.
	at(t, func(d *desk) {
		o := signs(d)
		synctest.Wait()
		d.w.hold = make(chan struct{})
		d.w.parts = []library.Part{{Name: "likes"}, {Name: "playlists"}}
		o.left <- struct{}{}
		if _, err := o.here(); err != nil {
			t.Fatal(err)
		}
		d.rest(time.Second)
		d.want(`signed out`, "signout")
		close(d.w.hold)
		d.rest(time.Second)
		if len(d.Library.Parts()) != 0 || d.reader.now != nil {
			t.Errorf("%+v", d.Library.Parts())
		}
	})
	// With the profile everything goes.
	at(t, func(d *desk) {
		o := signs(d)
		synctest.Wait()
		d.w.parts = []library.Part{{Name: "likes"}, {Name: "playlists"}}
		d.on(func() (string, error) { d.set.Profile = Profile{7, "Anna"}; return "", nil })
		o.left <- struct{}{}
		o.here()
		d.rest(time.Second)
		d.want(`are gone from here`, "profile off")
		d.rest(time.Second)
		if o.kept() || d.signedIn().ID != 0 || d.set.Profile.ID != 0 || len(d.Library.Parts()) != 0 {
			t.Errorf("%+v, %+v", d.signedIn(), d.Library.Parts())
		}
	})
}

// A pair that was pasted is renewed at once. Refused, it leaves what was.
func TestPastedSignIn(t *testing.T) {
	at(t, func(d *desk) {
		o := signs(d)
		synctest.Wait()
		v := d.window(nil, nil)
		o.renewed = func(form string) (int, string) {
			if !strings.Contains(form, "client_id=client") || !strings.Contains(form, "invented-next-8") {
				t.Errorf("asked with %s", form)
			}
			return 200, `{"access_token":"invented-8b","refresh_token":"invented-next-8b","expires_in":3600}`
		}
		for _, bad := range [][]string{{}, {"x"}, {"", ""}, {"invented-8", "invented-8"}, {"in vented", "x"}} {
			v.ask(ask{Do: "signin", Values: bad})
			if v.account.Note == "" || o.kept() || o.opened != 0 {
				t.Errorf("%q: %+v", bad, v.account)
			}
		}
		v.ask(ask{Do: "signin", Values: []string{` "invented-8" `, "oauth_refresh_token: invented-next-8"}})
		d.rest(time.Second)
		if v.account.Name != "Bert" || o.opened != 0 || !o.keeper.Holds("invented-next-8b") {
			t.Errorf("%+v", v.account)
		}
		o.nothing(v)
	})
	at(t, func(d *desk) {
		o := signs(d)
		synctest.Wait()
		v := d.window(nil, nil)
		o.renewed = func(string) (int, string) { return 400, `{"error":"invalid_grant"}` }
		v.ask(ask{Do: "signin", Values: []string{"invented-8", "invented-next-8"}})
		d.rest(time.Second)
		if v.account.Name != "" || !strings.Contains(v.account.Note, "doesn't take") || o.kept() {
			t.Errorf("%+v", v.account)
		}
	})
}

// An ended sign-in is said; what was read stays, and nothing is read.
func TestSignInEnds(t *testing.T) {
	at(t, func(d *desk) {
		o := signs(d)
		synctest.Wait()
		v := d.window(nil, nil)
		d.w.parts = []library.Part{{Name: "likes"}, {Name: "playlists"}}
		o.left <- struct{}{}
		if _, err := o.here(); err != nil {
			t.Fatal(err)
		}
		d.rest(time.Second)
		o.renewed = func(string) (int, string) { return 400, `{"error":"invalid_grant"}` }
		if _, err := o.keeper.Access(d.t.Context(), "invented-7"); err == nil {
			t.Fatal("it was renewed")
		}
		d.rest(time.Second)
		if v.account != (toldAccount{Name: "Anna", Ended: true}) || len(d.Library.Parts()) != 2 || d.reader.due() != readEvery {
			t.Errorf("%+v, due %v", v.account, d.reader.due())
		}
		d.want("no: "+signInEnded, "sync")
		d.want(signInEnded, "profile")
		o.left <- struct{}{} // the same one: not asked
		if _, err := o.here(); err != nil || d.signedIn().Ended {
			t.Error(err)
		}
	})
	// The one who is signed in turns out to be somebody else.
	at(t, func(d *desk) {
		o := signs(d)
		synctest.Wait()
		d.w.broken = soundcloud.ErrOther
		o.left <- struct{}{}
		o.here()
		if d.rest(time.Second); o.kept() || d.signedIn().ID != 0 || !strings.Contains(d.door.told().Note, "another account") {
			t.Errorf("%+v", d.door.told())
		}
	})
}

// Signing out while one signs in calls that off, and says so.
func TestSignOutCallsOff(t *testing.T) {
	at(t, func(d *desk) {
		o := signs(d)
		v := d.window(nil, nil)
		v.ask(ask{Do: "signin"})
		d.want(`^Signing in was called off`, "signout")
		if v.account != (toldAccount{}) || o.kept() {
			t.Errorf("%+v", v.account)
		}
	})
}

// Afloat ends while a browser is open: nothing is left under way.
func TestEndWhileSigningIn(t *testing.T) {
	at(t, func(d *desk) {
		o := signs(d)
		synctest.Wait()
		v := d.window(nil, nil)
		v.ask(ask{Do: "signin"})
		d.rest(3 * time.Second)
		d.loop.Do(d.Player.Close)
		d.SignIn.Browser = nil
		d.door.now.stop() // as the end of everything does
		d.Settle()
		if o.kept() {
			t.Error("somebody is signed in")
		}
	})
}

type loginEntry struct{ on, broken bool }

func (l *loginEntry) On() bool { return l.on }
func (l *loginEntry) Set(on bool) error {
	if l.broken {
		return os.ErrPermission
	}
	l.on = on
	return nil
}

func TestStartsAtLogin(t *testing.T) {
	at(t, func(d *desk) {
		v := d.window(nil, nil)
		if v.ask(ask{Do: "starts", On: true}); v.now.Starts != "" {
			t.Errorf("not installed: %q", v.now.Starts)
		}
		l := &loginEntry{}
		d.on(func() (string, error) { d.Login = l; return "", nil })
		v = d.window(nil, nil)
		first := v.now.Starts
		if v.ask(ask{Do: "starts", On: true}); first != "off" || v.now.Starts != "on" || !l.on {
			t.Errorf("%q, then %q", first, v.now.Starts)
		}
		l.broken = true
		if v.ask(ask{Do: "starts"}); v.now.Starts != "on" || len(v.said) != 1 {
			t.Errorf("%q, %q", v.now.Starts, v.said)
		}
	})
}

// Whatever may be a key goes nowhere, wherever it is given.
func TestKeysAreNotSent(t *testing.T) {
	long := "aB3dE5fG7hJ9kL1mN3pQ5rS7tU9vW1xY3z"
	keys := []string{long, "2-290059-1234567-AbCdEfGhIjKl", "oauth_token=abc", "oauth_refresh_token abc", "eyJhbGciOiJub25l.eyJzdWIiOjF9.c2lnbmVk", "OAuth " + long, "play " + long + " now", `"` + long + `"`,
		"aB3dE5fG7hJ9/kL1mN3pQ5rS7tU9vW1xY3z8K", "q7Zk/2mB9x+Tt4Lr0Vn8/PwE3sYc6Hd1Ju5Kg==", "token:" + long, "17|" + long, "aB3dE5fG7hJ9~kL1mN3pQ5rS7tU9vW1xY3z", "\u200b" + long[:17] + "\u200b" + long[17:], "AC/DC " + long, "(" + long + ")",
		"https://soundcloud.com/signin?oauth_token=" + long, "soundcloud.com/someone/song#oauth_token=" + long, "https://soundcloud.com/someone/song?access_token=" + long, "https://soundcloud.com/oauth_token=" + long, "https://soundcloud.com/" + long, "soundcloud.com/someone/" + long + "?x=1", "https://www.youtube.com/" + long,
		"https://www.youtube.com/watch?v=abcdefghi01&oauth_token=" + long}
	at(t, func(d *desk) {
		v := d.window(nil, nil)
		for _, k := range keys {
			for _, do := range []string{"search", "play", "add", "insert", "profile", "keep"} {
				if _, err := d.Do(d.t.Context(), "/", []string{do, k}); err == nil {
					t.Errorf("%s %s is done", do, k)
				}
			}
			for _, do := range []string{"search", "people", "profile", "find"} {
				v.ask(ask{Do: do, Text: k})
			}
			d.rest(time.Second)
			if v.found.Note != errKey.Error() && v.found.Note != "" {
				t.Errorf("%s: %q", k, v.found.Note)
			}
		}
		if len(d.w.asked) != 0 {
			t.Errorf("asked: %q", d.w.asked)
		}
	})
	for _, name := range []string{"Someone - A Song (Extended Mix) [2024 Remaster]", "Donaudampfschifffahrtsgesellschaftskapitän", "Taumatawhakatangihangakoauauotamatea", "https://soundcloud.com/someone/a-very-long-name-of-a-song-with-2024-in-it", "one-two-three", "Bearer of bad news", "AC/DC", "House/Techno/Trance 2019", "soundcloud.com/someone/a-very-long-name-of-a-song-with-2024-in-it", "https://soundcloud.com/someone/song?si=0123456789abcdef0123456789abcdef&utm_source=clipboard", "https://soundcloud.com/someone/song/s-Invented1", "https://on.soundcloud.com/aB3dE5fG7hJ9kL1mN3", "https://www.youtube.com/playlist?list=PLaB3dE5fG7hJ9kL1mN3pQ5rS7tU9vW1xY", "https://soundcloud.com/someone/a_very_long_name_of_a_song_with_2024_in_it"} {
		if opensAccount(name) {
			t.Errorf("%s isn't searched for", name)
		}
	}
}

// rest waits until nothing moves any more either. What the test has read or
// set by now is over for the others.
func (d *desk) rest(long time.Duration) {
	d.loop.Do(func() {})
	time.Sleep(long)
	synctest.Wait()
}

// here gives the command and waits until all have heard what came of it.
func (o *standin) here() (string, error) {
	answer, err := o.door.here(o.t.Context(), nil)
	synctest.Wait()
	return answer, err
}

// A sign-in that a newer Afloat left can be let go of, with what it showed.
func TestSignOutOfANewerOne(t *testing.T) {
	at(t, func(d *desk) {
		o := signs(d)
		os.WriteFile(o.file, []byte(`{"version":2}`), 0o600)
		k, err := signin.Open(o.file, slog.New(slog.DiscardHandler))
		if err == nil {
			t.Fatal("it isn't told")
		}
		d.from.account().Account.SignIn = soundcloud.SignIn(scSide{d.w}, func() *signin.Keeper { return k })
		places, keys := some(1)
		d.on(func() (string, error) {
			d.Library.Mirror(library.SoundCloud, 7, []library.Part{{Name: "likes", SignedIn: true, Likes: []library.Like{{Key: keys[0]}}}}, places)
			return "", nil
		})
		copy := library.New()
		copy.Mirror(library.SoundCloud, 7, []library.Part{{Name: "likes", SignedIn: true, Likes: []library.Like{{Key: keys[0]}}}}, places)
		full := errors.New("no space left on device")
		d.Copies = func(change func(*library.Library)) error {
			if full == nil {
				change(copy)
			}
			return full
		}
		d.want("^no: You aren't signed out", "signout")
		if !o.kept() {
			t.Error("erased all the same")
		}
		full = nil
		d.want("^You are signed out here", "signout")
		if o.kept() || len(d.Library.Parts()) != 0 || len(copy.Parts()) != 0 {
			t.Errorf("kept %v, %+v, %v", o.kept(), d.Library.Parts(), copy.Parts())
		}
		d.want("^no: You aren't signed in", "signout")
	})
}

// Somebody else signs in: what only the one before saw isn't in the copies for
// older versions any more, and what the same one saw stays.
func TestAnotherSignsInBesideCopies(t *testing.T) {
	for account, stay := range map[int64]int{7: 1, 8: 0} { // the one who signs in is 7
		at(t, func(d *desk) {
			o := signs(d)
			synctest.Wait()
			places, keys := some(1)
			copy := library.New()
			copy.Mirror(library.SoundCloud, account, []library.Part{{Name: "likes", Account: account, SignedIn: true, Likes: []library.Like{{Key: keys[0]}}}}, places)
			var full error
			d.Copies = func(change func(*library.Library)) error {
				if o.kept() && len(copy.Parts()) != stay {
					t.Error("the sign-in is there before the copy is changed")
				}
				change(copy)
				return full
			}
			o.left <- struct{}{}
			if said, err := o.here(); err != nil || strings.Contains(said, "older Afloat") {
				t.Fatal(said, err)
			}
			if n := len(copy.Parts()); n != stay {
				t.Errorf("account %d: %d parts in the copy, want %d", account, n, stay)
			}
			d.want("signed out", "signout")
			full = os.ErrPermission
			o.left <- struct{}{}
			if said, _ := o.here(); !strings.Contains(said, "can't be taken out of the copy") {
				t.Errorf("%q", said)
			}
		})
	}
}

// Nor does the queue keep the name of a private list that plays, a public one's stays.
func TestSignOutTakesTheListsName(t *testing.T) {
	for _, private := range []bool{true, false} {
		at(t, func(d *desk) {
			o := signs(d)
			synctest.Wait()
			places, k := some(2)
			d.w.sc = places
			d.w.parts = []library.Part{{Name: "likes"}, {Name: "playlists", Lists: []library.List{{ID: "7", Title: "Hidden evening", Private: private, Songs: k}}}}
			d.on(func() (string, error) { d.set.Profile = Profile{7, "Anna"}; return "", nil })
			o.left <- struct{}{}
			if _, err := o.here(); err != nil {
				t.Fatal(err)
			}
			d.rest(time.Second)
			d.on(func() (string, error) {
				l := d.Library.Lists()
				i := slices.IndexFunc(l, func(l library.List) bool { return l.Title == "Hidden evening" })
				if i < 0 {
					t.Fatalf("%+v", l)
				}
				d.PlayAll(k, 0, library.Origin{ID: l[i].ID, Name: l[i].Title})
				return "", nil
			})
			d.w.down = true
			d.want(`.`, "signout")
			d.rest(time.Second)
			for part, raw := range d.saved {
				if part == "queue" && strings.Contains(string(raw), "Hidden evening") == private || private && strings.Contains(string(raw), "Hidden evening") {
					t.Errorf("private %v: %s is %s", private, part, raw)
				}
			}
		})
	}
}

// Signed out, the way back to a list goes: it would keep what only the sign-in
// showed, here and on the disk. So it is where the profile is taken away.
func TestSignOutTakesTheWayBack(t *testing.T) {
	for _, by := range []string{"signout", "profile off"} {
		at(t, func(d *desk) {
			o := signs(d)
			synctest.Wait()
			places, k := some(4)
			places[1].Public, places[1].Title = false, "Hidden tune"
			d.w.sc = places
			d.w.parts = []library.Part{{Name: "likes", Likes: []library.Like{{Key: k[0]}, {Key: k[1]}}}, {Name: "playlists"}}
			d.on(func() (string, error) { d.set.Profile = Profile{7, "Anna"}; return "", nil })
			o.left <- struct{}{}
			if _, err := o.here(); err != nil {
				t.Fatal(err)
			}
			d.rest(time.Second)
			d.on(func() (string, error) {
				d.PlayAll(k[:2], 0, library.Origin{ID: "likes", Name: "Likes"})
				d.PlayAll(k[2:], 0, library.Origin{ID: "l", Name: "Evening"})
				if d.Queue.Away() == nil {
					t.Error("nothing to go back to")
				}
				return "", nil
			})
			d.w.down = true
			d.want(`.`, by)
			d.rest(time.Second)
			d.on(func() (string, error) {
				if d.Queue.Away() != nil || d.Back() {
					t.Errorf("%s: %+v", by, d.Queue.Away())
				}
				return "", nil
			})
			for part, raw := range d.saved {
				if strings.Contains(string(raw), "Hidden tune") {
					t.Errorf("%s: it is still in %s", by, part)
				}
			}
		})
	}
}
