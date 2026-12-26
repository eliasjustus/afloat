package signin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"afloat/internal/testpath"
	"runtime"
)

// All values here are invented.
func jwt(name string, ends time.Time) string {
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	return enc(`{"alg":"none"}`) + "." + enc(fmt.Sprintf(`{"client_id":"client","exp":%d,"n":%q}`, ends.Unix(), name)) + "." + enc("signed")
}

func pair(t *testing.T, name string, lasts time.Duration) Pair {
	t.Helper()
	p, err := NewPair(jwt(name, time.Now().Add(lasts)), "refresh-"+name, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// desk is a keeper beside a SoundCloud that takes each renewal value once.
type desk struct {
	*Keeper
	t      *testing.T
	log    bytes.Buffer
	asked  atomic.Int32
	answer func(w http.ResponseWriter, form url.Values) bool // true: it answered
	mu     sync.Mutex
	spent  map[string]bool
}

func newDesk(t *testing.T) *desk {
	d := &desk{t: t, spent: map[string]bool{}}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := d.asked.Add(1)
		raw, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(raw))
		if r.Method != "POST" || r.URL.RawQuery != "" || form.Get("grant_type") != "refresh_token" || form.Get("client_id") != "client" {
			t.Errorf("asked %s %s %v", r.Method, r.URL, form)
		}
		if d.answer != nil && d.answer(w, form) {
			return
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		if v := form.Get("refresh_token"); d.spent[v] || !strings.HasPrefix(v, "refresh-") {
			w.WriteHeader(400)
			fmt.Fprint(w, `{"error":"invalid_grant","error_description":"gone"}`)
			return
		} else {
			d.spent[v] = true
		}
		fmt.Fprintf(w, `{"access_token":%q,"refresh_token":"refresh-new%d","expires_in":3600}`, jwt(fmt.Sprint("new", n), time.Now().Add(time.Hour)), n)
	}))
	t.Cleanup(server.Close)
	d.open(filepath.Join(t.TempDir(), "account.json"), server)
	return d
}

func (d *desk) open(file string, server *httptest.Server) {
	if err := d.reopen(file, server); err != nil {
		d.t.Fatal(err)
	}
}

func (d *desk) reopen(file string, server *httptest.Server) error {
	k, err := Open(file, slog.New(slog.NewTextHandler(&d.log, nil)))
	if server != nil {
		k.token, k.HTTP.Transport = server.URL, server.Client().Transport
	} else {
		k.token, k.HTTP = d.token, d.HTTP
	}
	d.Keeper = k
	return err
}

func (d *desk) access(refused string) string {
	d.t.Helper()
	v, err := d.Access(d.t.Context(), refused)
	if err != nil {
		d.t.Fatal(err)
	}
	return v
}

func TestPairs(t *testing.T) {
	good := jwt("a", time.Now().Add(time.Hour))
	for _, c := range []struct {
		access, refresh string
		ok              bool
	}{{good, "r", true}, {" \"" + good + "\"\n", "oauth_refresh_token: r", true}, {"oauth_token=" + good, "'r'", true}, {"2-invented", "r", true},
		{"", "r", false}, {good, "", false}, {good, good, false}, {"a b", "r", false}, {good, "a\nb", false}, {"ä", "r", false}, {strings.Repeat("a", 9000), "r", false}} {
		if p, err := NewPair(c.access, c.refresh, "other"); (err == nil) != c.ok || c.ok && p.Refresh != "r" {
			t.Errorf("%.40q %q: %+v %v", c.access, c.refresh, p, err)
		}
	}
	if p, _ := NewPair(good, "r", "other"); p.Client != "client" || time.Until(p.Ends) < 59*time.Minute {
		t.Errorf("%+v", p)
	}
	if _, err := NewPair("2-invented", "r", ""); err == nil {
		t.Error("a pair without a client")
	}
}

func TestRenewedOnceForAll(t *testing.T) {
	d := newDesk(t)
	if v := d.access(""); v != "" {
		t.Fatalf("signed out, but %q", v)
	}
	first := pair(t, "one", time.Hour)
	if err := d.Take(7, "Somebody", first); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(d.file); !testpath.Has(info, 0o600) {
		t.Error(info.Mode())
	}
	if d.access("") != first.Access || d.asked.Load() != 0 {
		t.Fatal("renewed without need")
	}
	var all sync.WaitGroup
	for range 20 {
		all.Go(func() {
			if v := d.access(first.Access); v == first.Access || v == "" {
				t.Errorf("still %q", v)
			}
		})
	}
	all.Wait()
	if n := d.asked.Load(); n != 1 {
		t.Fatalf("asked %d times", n)
	}
	now := d.access("")
	d.open(d.file, nil) // and after a restart
	if d.access("") != now || d.State().Name != "Somebody" {
		t.Error("not saved")
	}
	if time.Until(d.now.Ends) < 59*time.Minute {
		t.Error(d.now.Ends)
	}
	// Near its end it is renewed before.
	d.now.Ends = time.Now().Add(time.Minute)
	if d.access("") != now { // nobody waits for it
		t.Error("the value was good yet")
	}
	d.Settle()
	if d.access("") == now || d.asked.Load() != 2 {
		t.Error("not renewed before its end")
	}
	for _, v := range []string{first.Access, first.Refresh, d.now.Access, d.now.Refresh} {
		if strings.Contains(d.log.String(), v) {
			t.Error("a value is in the log")
		}
	}
	if !d.Holds("x "+url.QueryEscape(d.now.Access)) || !d.Holds("a"+d.now.Refresh) || d.Holds("nothing") {
		t.Error("Holds")
	}
}

func TestOnlyTheEndEndsIt(t *testing.T) {
	for _, c := range []struct {
		status        int
		body          string
		ended, thrice bool
	}{{400, `{"error":"invalid_grant"}`, true, true}, {400, `{"error":"invalid_grant","error_description":"x"}`, true, true}, {400, `{"error":"invalid_client"}`, false, true},
		{400, `invalid_grant`, false, true}, {401, ``, false, true}, {403, `<html>`, false, true}, {429, ``, false, false}, {500, `{"error":"invalid_grant"}`, false, false},
		{200, `<html>a hotel</html>`, false, false}, {200, `{}`, false, false}, {302, ``, false, false}, {200, `{"access_token":"a b","refresh_token":"c"}`, false, false}} {
		d := newDesk(t)
		d.answer = func(w http.ResponseWriter, _ url.Values) bool {
			w.Header().Set("Location", "https://elsewhere.invalid/")
			w.WriteHeader(c.status)
			fmt.Fprint(w, c.body)
			return true
		}
		p := pair(t, "one", time.Hour)
		d.Take(7, "Somebody", p)
		_, err := d.Access(t.Context(), p.Access)
		if want := ErrRenewal; c.ended && !errors.Is(err, ErrEnded) || !c.ended && !errors.Is(err, want) {
			t.Errorf("%d %s: %v", c.status, c.body, err)
		}
		// It isn't tried again at once, also after a restart; then it is.
		d.open(d.file, nil)
		d.Access(t.Context(), p.Access)
		if n := d.asked.Load(); n != 1 {
			t.Errorf("%d %s: asked %d times", c.status, c.body, n)
		}
		if !c.ended {
			if v := d.access(""); v != p.Access { // it may be good yet
				t.Errorf("%d: %q", c.status, v)
			}
			for range 2 {
				d.now.FailedAt = d.now.FailedAt.Add(-longest)
				d.Access(t.Context(), p.Access)
			}
			if d.State().Ended != c.thrice {
				t.Errorf("%d %s: after three: %+v", c.status, c.body, d.State())
			}
			if d.now.Refresh != p.Refresh {
				t.Errorf("%d: the value is gone", c.status)
			}
			d.answer = nil
			d.now.FailedAt = time.Now().Add(1000 * time.Hour) // a clock that was wrong
			if v := d.access(p.Access); v == p.Access || d.State().Ended {
				t.Errorf("%d: not good again: %+v", c.status, d.State())
			}
		} else if raw, _ := os.ReadFile(d.file); bytes.Contains(raw, []byte(p.Refresh)) {
			t.Error("a dead value is kept")
		}
	}
}

// Whoever asked can leave, and the player can end: what was sent is saved.
func TestLeavingDuringARenewal(t *testing.T) {
	d := newDesk(t)
	came, on := make(chan struct{}), make(chan struct{})
	d.answer = func(http.ResponseWriter, url.Values) bool { close(came); <-on; d.answer = nil; return false }
	p := pair(t, "one", time.Hour)
	d.Take(7, "Somebody", p)
	ctx, leave := context.WithCancel(t.Context())
	go func() { <-came; leave() }()
	if _, err := d.Access(ctx, p.Access); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	go func() { time.Sleep(50 * time.Millisecond); close(on) }()
	d.Settle()
	d.open(d.file, nil)
	if v := d.access(""); v == p.Access || v == "" {
		t.Errorf("lost: %q", v)
	}
}

func TestSignedOutDuringARenewal(t *testing.T) {
	d := newDesk(t)
	came, on := make(chan struct{}), make(chan struct{})
	d.answer = func(http.ResponseWriter, url.Values) bool { close(came); <-on; return false }
	p := pair(t, "one", time.Hour)
	d.Take(7, "Somebody", p)
	done := make(chan string)
	go func() { v, _ := d.Access(t.Context(), p.Access); done <- v }()
	<-came
	if err := d.SignOut(); err != nil {
		t.Fatal(err)
	}
	close(on)
	if v := <-done; v != "" {
		t.Errorf("came back with %q", v)
	}
	if _, err := os.Stat(d.file); !errors.Is(err, os.ErrNotExist) || d.State().ID != 0 {
		t.Error("the sign-in is back")
	}
}

func TestNoRoom(t *testing.T) {
	d := newDesk(t)
	real := d.write
	full := func(string, []byte) error { return &os.PathError{Op: "write", Path: "x", Err: syscall.ENOSPC} }
	p := pair(t, "one", time.Hour)
	d.write = full
	if err := d.Take(7, "Somebody", p); err == nil || d.State().ID != 0 {
		t.Fatalf("%v %+v", err, d.State())
	}
	d.write = real
	d.Take(7, "Somebody", p)
	// No room before: nothing is spent.
	d.write = full
	if _, err := d.Access(t.Context(), p.Access); !errors.Is(err, ErrRenewal) || d.asked.Load() != 0 {
		t.Fatalf("%v, asked %d times", err, d.asked.Load())
	}
	// No room after: it is used, and saved once there is.
	n := 0
	d.write = func(f string, b []byte) error {
		if n++; n == 1 {
			return real(f, b)
		}
		return full(f, b)
	}
	v := d.access(p.Access)
	if v == p.Access {
		t.Fatal("the old one")
	}
	d.write = real
	d.Settle()
	d.open(d.file, nil)
	if d.access("") != v {
		t.Error("the new one was not saved")
	}
}

// Another account is let go only for one that works.
func TestProve(t *testing.T) {
	d := newDesk(t)
	d.Take(7, "Somebody", pair(t, "one", time.Hour))
	d.spent["refresh-old"] = true
	if err := d.Prove(t.Context(), 8, "Other", pair(t, "old", time.Hour)); !errors.Is(err, ErrEnded) || d.State() != (State{ID: 7, Name: "Somebody"}) {
		t.Fatalf("%v %+v", err, d.State())
	}
	d.open(d.file, nil)
	if d.State().ID != 7 {
		t.Fatal("the one before is lost")
	}
	p := pair(t, "two", time.Hour)
	if err := d.Prove(t.Context(), 8, "Other", p); err != nil || d.State().ID != 8 || d.access("") == p.Access || !d.spent[p.Refresh] {
		t.Fatalf("%v %+v", err, d.State())
	}
	// No connection just then doesn't cost it.
	d.answer = func(w http.ResponseWriter, _ url.Values) bool { w.WriteHeader(502); return true }
	if err := d.Prove(t.Context(), 9, "Third", pair(t, "three", time.Hour)); err != nil || d.State().ID != 9 {
		t.Fatalf("%v %+v", err, d.State())
	}
}

// A try to sign in that comes to nothing doesn't cost what a newer Afloat
// left there, nor what can't be read.
func TestInVainBesideANewerOne(t *testing.T) {
	const text = `{"version":2,"values":["secret-value"]}`
	d := newDesk(t)
	real := d.write
	is := func(when, want string) {
		t.Helper()
		if raw, _ := os.ReadFile(d.file); string(raw) != want {
			t.Errorf("%s: it holds %q", when, raw)
		}
	}
	os.WriteFile(d.file, []byte(text), 0o600)
	d.reopen(d.file, nil)
	d.write = func(string, []byte) error { return syscall.ENOSPC }
	if err := d.Take(7, "Somebody", pair(t, "one", time.Hour)); err == nil || d.State() != (State{Kept: true}) {
		t.Errorf("%v %+v", err, d.State())
	}
	is("no room", text)
	n := 0
	d.write = func(f string, b []byte) error { // written, and it says that it wasn't
		if n++; n == 1 {
			real(f, b)
			return syscall.EIO
		}
		return real(f, b)
	}
	if err := d.Take(7, "Somebody", pair(t, "one", time.Hour)); err == nil || !d.State().Kept {
		t.Errorf("%v %+v", err, d.State())
	}
	is("written all the same", text)

	d.write = real
	d.spent["refresh-old"] = true
	if err := d.Prove(t.Context(), 8, "Other", pair(t, "old", time.Hour)); !errors.Is(err, ErrEnded) || d.State() != (State{Kept: true}) {
		t.Errorf("%v %+v", err, d.State())
	}
	is("refused", text)
	// Refused, and no room just then to put it back.
	n = 0
	d.write = func(f string, b []byte) error {
		if n++; string(b) == text && n < 9 {
			return syscall.ENOSPC
		}
		return real(f, b)
	}
	d.Prove(t.Context(), 8, "Other", pair(t, "old", time.Hour))
	n = 9
	d.Settle()
	is("room at the end", text)

	d.write = real
	if err := d.Take(7, "Somebody", pair(t, "one", time.Hour)); err != nil || d.State() != (State{ID: 7, Name: "Somebody"}) {
		t.Errorf("%v %+v", err, d.State())
	}
	d.open(d.file, nil)
	if d.State().ID != 7 {
		t.Error("the new sign-in isn't there")
	}
	if runtime.GOOS == "windows" {
		return // what is shut out by a file's mode is so only on Linux
	}
	d.SignOut()
	os.WriteFile(d.file, []byte("what it is"), 0o000)
	d.reopen(d.file, nil)
	d.write = func(string, []byte) error { return syscall.ENOSPC }
	d.Take(7, "Somebody", pair(t, "one", time.Hour))
	os.Chmod(d.file, 0o600)
	is("can't be read", "what it is")
}

// says is what a value holds.
func says(value string) string {
	raw, _ := base64.RawURLEncoding.DecodeString(strings.Split(value+"..", ".")[1])
	return string(raw)
}

// Killed while a pair was being written: the newer one isn't lost when it is
// whole, and nothing of it is left, least of all after signing out.
func TestStoppedWhileWriting(t *testing.T) {
	record := func(id int64, name string, ended bool) string {
		r := record{Version: 1, ID: id, Name: "Someone", Ended: ended}
		if !ended {
			r.Pair = pair(t, name, time.Hour)
		}
		raw, _ := json.Marshal(r)
		return string(raw)
	}
	past, now := time.Now().Add(-time.Hour), time.Now()
	type part struct {
		text string
		at   time.Time
	}
	for name, c := range map[string]struct {
		file  string
		parts []part
		want  string // whose value is shown
	}{
		"whole":             {record(7, "old", false), []part{{record(7, "next", false), now}}, "next"},
		"the newest":        {record(7, "old", false), []part{{record(7, "between", false), now.Add(-time.Minute)}, {record(7, "next", false), now}}, "next"},
		"after its end":     {record(7, "", true), []part{{record(7, "next", false), now}}, "next"},
		"half":              {record(7, "old", false), []part{{record(7, "next", false)[:90], now}}, "old"},
		"empty":             {record(7, "old", false), []part{{"", now}}, "old"},
		"older":             {record(7, "old", false), []part{{record(7, "before", false), past.Add(-time.Hour)}}, "old"},
		"another's":         {record(7, "old", false), []part{{record(8, "other", false), now}}, "old"},
		"never signed in":   {"", []part{{record(7, "next", false), now}}, ""},
		"damaged beside it": {"{", []part{{record(7, "next", false), now}}, ""},
	} {
		file := filepath.Join(t.TempDir(), "account.json")
		if c.file != "" {
			os.WriteFile(file, []byte(c.file), 0o600)
			os.Chtimes(file, past, past)
		}
		for i, p := range c.parts {
			f := filepath.Join(filepath.Dir(file), fmt.Sprintf(".account.json.%d.tmp", 100+i))
			os.WriteFile(f, []byte(p.text), 0o600)
			os.Chtimes(f, p.at, p.at)
		}
		k, _ := Open(file, slog.New(slog.DiscardHandler))
		got, err := k.Access(t.Context(), "")
		if want := c.want; want == "" && got != "" || want != "" && !strings.Contains(says(got), `"n":"`+want+`"`) || err != nil {
			t.Errorf("%s: shows %q, %v", name, got, err)
		}
		if left, _ := filepath.Glob(filepath.Join(filepath.Dir(file), ".account*")); len(left) != 0 {
			t.Errorf("%s: left %v", name, left)
		}
		if c.want != "" {
			if again, _ := Open(file, slog.New(slog.DiscardHandler)); again.now == nil || again.now.Access != got {
				t.Errorf("%s: it isn't kept", name)
			}
		}
		// One that is left while it runs goes with the sign-in.
		os.WriteFile(filepath.Join(filepath.Dir(file), ".account.json.7.tmp"), []byte(record(7, "late", false)), 0o600)
		if err := k.SignOut(); err != nil {
			t.Error(err)
		}
		if left, _ := os.ReadDir(filepath.Dir(file)); len(left) != 0 {
			t.Errorf("%s: after signing out %v", name, left)
		}
	}
}

func TestDamagedFile(t *testing.T) {
	for _, text := range []string{"", "{", `{"version":0}`, `{"version":1,"id":7,"access":"secret-value"}`, `{"version":1,"id":0,"access":"a","refresh":"b","client":"c"}`} {
		file := filepath.Join(t.TempDir(), "account.json")
		os.WriteFile(file, []byte(text), 0o644)
		k, err := Open(file, slog.New(slog.DiscardHandler))
		if err == nil || k.State().ID != 0 || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %v", text, err)
		}
		if left, _ := os.ReadDir(filepath.Dir(file)); len(left) != 0 {
			t.Errorf("%s: left %v", text, left)
		}
	}
}

// Whoever goes back to an older Afloat isn't signed out by it for good.
func TestOneOfANewerAfloat(t *testing.T) {
	for _, text := range []string{`{"version":2}`, `{"version":2,"id":"seven","values":{"access":"secret-value"}}`, `{"version":11,"id":7,"access":"a","refresh":"b","client":"c"}`} {
		dir := t.TempDir()
		file, part := filepath.Join(dir, "account.json"), filepath.Join(dir, ".account.json.7.tmp")
		os.WriteFile(file, []byte(text), 0o600)
		os.WriteFile(part, []byte(text), 0o600)
		for range 2 {
			k, err := Open(file, slog.New(slog.DiscardHandler))
			if err == nil || !strings.Contains(err.Error(), "newer Afloat") || strings.Contains(err.Error(), "secret") || k.State().ID != 0 {
				t.Errorf("%s: %v", text, err)
			}
			if got, _ := k.Access(t.Context(), ""); got != "" {
				t.Errorf("%s: it shows %q", text, got)
			}
			for _, f := range []string{file, part} {
				if is, _ := os.ReadFile(f); string(is) != text {
					t.Errorf("%s: %s holds %q", text, filepath.Base(f), is)
				}
			}
		}
		// Signing out is the listener's own word, and leaves nothing of it.
		k, _ := Open(file, slog.New(slog.DiscardHandler))
		if err := k.SignOut(); err != nil {
			t.Error(err)
		}
		if left, _ := os.ReadDir(dir); len(left) != 0 {
			t.Errorf("%s: after signing out %v", text, left)
		}
	}
}
