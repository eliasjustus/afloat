package addon

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"afloat/library"
	"afloat/signin"
	"afloat/source"
	"runtime"

	"afloat/internal/testpath"
)

// signedBy sends what is asked with a sign-in, or renews one, to the test's
// cloud at that socket, and the rest to others.
func signedBy(at string, others http.RoundTripper) http.RoundTripper {
	there := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", at)
	}}
	return transport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") == "" && r.URL.Path != "/oauth/token" {
			return others.RoundTrip(r)
		}
		r = r.Clone(r.Context())
		r.URL.Scheme = "http"
		return there.RoundTrip(r)
	})
}

// cloud is SoundCloud as far as signing in goes: each value renews once, and
// only the newest opens the account.
type cloud struct {
	t  *testing.T
	at string

	mu    sync.Mutex
	n     int // of the pair that is good
	twice int // a spent value came again
	shown int // requests with a value
	// stands has a renewal wait: before its value is spent, or after, before
	// anybody hears of the new one. The first is told that it is there, and it
	// goes on with the second, or not at all where that says so.
	stands string
	there  chan struct{}
	goOn   chan bool
}

func (c *cloud) wait(step string) bool {
	c.mu.Lock()
	is := c.stands == step
	if is {
		c.stands = ""
	}
	c.mu.Unlock()
	if !is {
		return true
	}
	c.there <- struct{}{}
	return <-c.goOn
}

func (c *cloud) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/oauth/token" {
		r.ParseForm()
		if !c.wait("before") {
			panic(http.ErrAbortHandler)
		}
		c.mu.Lock()
		good := r.PostForm.Get("refresh_token") == fmt.Sprint("invented-next-", c.n)
		if good {
			c.n++
		} else {
			c.twice++
		}
		n := c.n
		c.mu.Unlock()
		if !good {
			w.WriteHeader(400)
			io.WriteString(w, `{"error":"invalid_grant"}`)
			return
		}
		c.wait("spent")
		fmt.Fprintf(w, `{"access_token":"invented-access-%d","refresh_token":"invented-next-%d","expires_in":3600}`, n, n)
		return
	}
	c.mu.Lock()
	c.shown++
	good := r.Header.Get("Authorization") == fmt.Sprint("OAuth invented-access-", c.n)
	c.mu.Unlock()
	switch {
	case !good:
		w.WriteHeader(401)
	case r.URL.Path == "/me":
		io.WriteString(w, `{"kind":"user","id":7,"username":"Anna"}`)
	default:
		io.WriteString(w, `{"collection":[]}`)
	}
}

func (c *cloud) counts() (n, twice, shown int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n, c.twice, c.shown
}

// clouded has folders whose add-on signs in at a cloud. With days there is a
// sign-in, whose value lasts as long.
func clouded(t *testing.T, lasts time.Duration) (folders, *cloud) {
	f := temporary(t)
	short, err := os.MkdirTemp("", "c") // a socket's name may not be long
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(short) })
	c := &cloud{t: t, at: short + "/s", n: 1, there: make(chan struct{}), goOn: make(chan bool)}
	door, err := net.Listen("unix", c.at)
	if err != nil {
		t.Fatal(err)
	}
	s := &http.Server{Handler: c, ErrorLog: slog.NewLogLogger(slog.DiscardHandler, 0)}
	go s.Serve(door)
	t.Cleanup(func() { s.Close() })
	f.cloud, f.account = c.at, filepath.Join(t.TempDir(), "account.json")
	if lasts != 0 {
		raw, _ := json.Marshal(map[string]any{"version": 1, "id": 7, "name": "Anna", "access": "invented-access-1", "refresh": "invented-next-1", "client": "client", "ends": time.Now().Add(lasts)})
		if err := os.WriteFile(f.account, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return f, c
}

// one is the value on disk, which has to be the good one.
func (c *cloud) one(f folders) {
	c.t.Helper()
	var r struct{ Access, Refresh string }
	raw, err := os.ReadFile(f.account)
	n, twice, _ := c.counts()
	if err != nil || json.Unmarshal(raw, &r) != nil || r.Refresh != fmt.Sprint("invented-next-", n) || r.Access != fmt.Sprint("invented-access-", n) || twice != 0 {
		c.t.Errorf("there is %+v (%v), good is %d, spent ones came %d times", r, err, n, twice)
	}
	if all, _ := filepath.Glob(filepath.Join(filepath.Dir(f.account), ".account.json.*")); len(all) != 0 {
		c.t.Error("left", all)
	}
}

func reads(ctx context.Context, s source.Source) error {
	_, _, err := s.Account.Library(ctx, 7, true, nil, nil)
	return err
}

var anna = source.Signed{ID: 7, Name: "Anna"}

func is(t *testing.T, s source.Source, want source.Signed) {
	t.Helper()
	soon(t, fmt.Sprintf("%+v", want), func() bool { return s.Account.SignIn.State() == want })
}

func soon(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(time.Minute); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not in time: " + what)
		}
	}
}

// Signing in, being asked, signing out; and no value anywhere it doesn't belong.
func TestSignInThroughTheLine(t *testing.T) {
	t.Parallel()
	f, c := clouded(t, 0)
	var mu sync.Mutex
	var said []string
	var cmd *exec.Cmd
	note := func(what string) { mu.Lock(); said = append(said, what); mu.Unlock() }
	f.set = func(p *source.Program) {
		p.Log = func(_ library.Source, line string) { note(line) }
		p.Remember = func(r source.Remembered) error { raw, _ := json.Marshal(r); note(string(raw)); return nil }
		p.Command = func() *exec.Cmd { cmd = f.command(); return cmd }
	}
	_, s := f.starts(t, &told{})
	in, ctx := s.Account.SignIn, t.Context()
	is(t, s, source.Signed{})
	if in.Page.Page != "https://soundcloud.com/signin" || in.Page.Site != "soundcloud.com" || !slices.Equal(in.Page.Cookies, []string{"oauth_token", "oauth_refresh_token"}) {
		t.Errorf("%+v", in.Page)
	}
	refused := func(what string, err error, kind source.Kind) {
		t.Helper()
		if source.KindOf(err) != kind {
			t.Errorf("%s: %v", what, err)
			return
		}
		note(err.Error())
	}
	_, _, err := in.Who(ctx, []string{"invented-access-1"})
	refused("half", err, source.Unfit)
	_, _, err = in.Who(ctx, []string{"invented access", "x"})
	refused("no value", err, source.Unfit)
	_, _, err = in.Who(ctx, []string{"invented-access-9", "invented-next-9"})
	refused("another", err, source.SignIn)
	refused("nothing given", in.Take(ctx, 7, false), source.Passing)
	refused("not signed in", reads(ctx, s), source.SignIn)

	id, name, err := in.Who(ctx, []string{"invented-access-1", "invented-next-1"})
	if id != 7 || name != "Anna" || err != nil {
		t.Fatal(id, name, err)
	}
	if _, err := os.Stat(f.account); err == nil || in.State() != (source.Signed{}) {
		t.Error("signed in before that was taken")
	}
	refused("somebody else", in.Take(ctx, 8, false), source.Passing)
	in.Who(ctx, []string{"invented-access-1", "invented-next-1"})
	if err := in.Take(ctx, 7, false); err != nil || in.State() != anna { // when it answers, not some time later
		t.Fatal(err, in.State())
	}
	if is, err := os.Stat(f.account); err != nil || !testpath.Has(is, 0o600) {
		t.Error(is, err)
	}
	c.one(f)
	if err := reads(ctx, s); err != nil {
		t.Error(err)
	}
	for _, of := range []string{"cmdline", "environ"} {
		if runtime.GOOS != "linux" {
			break // it isn't to be read there as easily
		}
		raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/%s", cmd.Process.Pid, of))
		if err != nil {
			t.Error(err)
		}
		note(string(raw))
	}
	if err := in.Out(ctx); err != nil || in.State() != (source.Signed{}) {
		t.Error(err, in.State())
	}
	if _, err := os.Stat(f.account); err == nil {
		t.Error("it is still there")
	}
	// Pasted, it is renewed at once: whoever else has the two can't use them.
	in.Who(ctx, []string{"invented-access-1", "invented-next-1"})
	if err := in.Take(ctx, 7, true); err != nil || in.State() != anna {
		t.Error(err, in.State())
	}
	if n, _, _ := c.counts(); n != 2 {
		t.Error("not renewed")
	}
	c.one(f)
	mu.Lock()
	defer mu.Unlock()
	if all := strings.Join(said, "\n"); strings.Contains(all, "invented-") || !strings.Contains(all, "Anna") {
		t.Errorf("a value got out, or nothing was noted: %s", all)
	}
}

// line is an add-on whose Afloat is the test, which can be gone at once.
type line struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out io.ReadCloser
}

func (f folders) byHand(t *testing.T, questions ...string) line {
	c := f.command()
	in, _ := c.StdinPipe()
	out, _ := c.StdoutPipe()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	for _, q := range questions {
		fmt.Fprintln(in, q)
	}
	return line{c, in, out}
}

const readsIt = `{"n":9,"ask":"library","profile":7,"signed":true}`

// Afloat is killed while the add-on renews, before or after the value is
// spent, and started again at once: exactly one value is good, and on disk.
func TestAfloatKilledWhileItRenews(t *testing.T) {
	for _, step := range []string{"before", "spent"} {
		for _, how := range []string{"read", "pasted"} {
			t.Run(step+" "+how, func(t *testing.T) {
				t.Parallel()
				lasts, ask := -time.Hour, []string{readsIt}
				if how == "pasted" {
					lasts, ask = 0, []string{`{"n":1,"ask":"who","values":["invented-access-1","invented-next-1"]}`}
				}
				f, c := clouded(t, lasts)
				c.stands = step
				a := f.byHand(t, ask...)
				if how == "pasted" {
					buf, all := make([]byte, 4096), ""
					for !strings.Contains(all, `"people":[{`) {
						n, err := a.out.Read(buf)
						if err != nil {
							t.Fatal(err, all)
						}
						all += string(buf[:n])
					}
					fmt.Fprintln(a.in, `{"n":2,"ask":"take","profile":7,"pasted":true}`)
				}
				<-c.there
				a.out.Close() // what it says goes nowhere, before it learns that its input has ended
				time.AfterFunc(3300*time.Millisecond, func() { a.in.Close() })
				over := make(chan error, 1)
				var s source.Source
				go func() {
					_, s = f.starts(t, &told{})
					over <- reads(t.Context(), s)
				}()
				select { // longer than it takes to say once more that it is at it, to nobody
				case err := <-over:
					t.Error("it didn't wait for the one before:", err)
					c.goOn <- true
				case <-time.After(4 * time.Second):
					c.goOn <- true
					if err := <-over; err != nil {
						t.Error(err)
					}
				}
				if err := a.cmd.Wait(); err != nil {
					t.Error("the one before:", err)
				}
				is(t, s, anna)
				if n, _, _ := c.counts(); n != 2 {
					t.Error("renewed", n-1, "times")
				}
				c.one(f)
			})
		}
	}
}

// The add-on is killed itself, alone or with its Afloat.
func TestAddOnKilledWhileItRenews(t *testing.T) {
	for _, both := range []bool{false, true} {
		for _, step := range []string{"before", "after", "spent"} {
			t.Run(fmt.Sprint(step, " with Afloat: ", both), func(t *testing.T) {
				t.Parallel()
				f, c := clouded(t, -time.Hour)
				var cmd *exec.Cmd
				var noted source.Remembered
				f.set = func(p *source.Program) {
					p.Command = func() *exec.Cmd { cmd = f.command(); return cmd }
					p.Was, p.Remember = noted, func(r source.Remembered) error { noted = r; return nil }
				}
				p, s := f.starts(t, &told{})
				is(t, s, anna)
				if step != "after" {
					c.stands = step
				}
				over := make(chan error, 1)
				go func() { over <- reads(t.Context(), s) }()
				if step != "after" {
					<-c.there
				} else if err := <-over; err != nil {
					t.Error(err)
				}
				cmd.Process.Kill()
				if step != "after" {
					if <-over == nil {
						t.Error("it was read all the same")
					}
					c.goOn <- step == "spent"
				}
				if is(t, s, anna); both { // silence isn't signed out
					p.Close()
					_, s = f.starts(t, &told{})
					is(t, s, anna)
				}
				err := reads(t.Context(), s)
				if source.KindOf(err) == source.Passing { // its end wasn't noticed yet
					time.Sleep(200 * time.Millisecond)
					err = reads(t.Context(), s)
				}
				if step == "spent" { // nobody has the new one: that is said, and nothing is forgotten
					if source.KindOf(err) != source.SignIn {
						t.Error(err)
					}
					is(t, s, source.Signed{ID: 7, Name: "Anna", Ended: true})
					return
				}
				if err != nil {
					t.Error(err)
				}
				c.one(f)
			})
		}
	}
}

// Two Afloats with folders of their own never share a sign-in.
func TestTwoAfloats(t *testing.T) {
	t.Parallel()
	f, c := clouded(t, -time.Hour)
	_, s := f.starts(t, &told{})
	if err := reads(t.Context(), s); err != nil {
		t.Error(err)
	}
	g := temporary(t)
	g.account, g.cloud = f.account, f.cloud
	var noted []source.Remembered
	g.set = func(p *source.Program) {
		p.Was = source.Remembered{Signed: anna}
		p.Remember = func(r source.Remembered) error { noted = append(noted, r); return nil }
	}
	p, other := g.starts(t, &told{})
	is(t, other, source.Signed{ID: 7, Name: "Anna", Held: true}) // whoever it was isn't forgotten
	p.Close()
	for _, r := range noted {
		if r != (source.Remembered{Signed: anna}) {
			t.Errorf("remembered: %+v", r)
		}
	}
	g.set = nil
	_, other = g.starts(t, &told{})
	is(t, other, source.Signed{Held: true})
	_, _, before := c.counts()
	in := other.Account.SignIn
	_, _, who := in.Who(t.Context(), []string{"invented-access-2", "invented-next-2"})
	for what, err := range map[string]error{"read": reads(t.Context(), other), "who": who, "take": in.Take(t.Context(), 7, false), "out": in.Out(t.Context())} {
		if err == nil {
			t.Error(what)
		}
	}
	if _, _, now := c.counts(); now != before {
		t.Error("asked with it")
	}
	if _, err := other.Search(t.Context(), "blue"); err != nil {
		t.Error("nor as a guest:", err)
	}
	if err := reads(t.Context(), s); err != nil {
		t.Error(err)
	}
	c.one(f)
}

// From the built-in one to the add-on and back.
func TestChangeOver(t *testing.T) {
	t.Parallel()
	f, c := clouded(t, -time.Hour)
	built := func() {
		t.Helper()
		k, err := signin.Open(f.account, slog.New(slog.DiscardHandler))
		if err != nil || k.State() != (signin.State{ID: 7, Name: "Anna"}) {
			t.Fatal(err, k.State())
		}
		n, _, _ := c.counts()
		k.HTTP.Transport = signedBy(c.at, nil)
		if got, err := k.Access(t.Context(), fmt.Sprint("invented-access-", n)); err != nil || got != fmt.Sprint("invented-access-", n+1) {
			t.Error(got, err)
		}
		k.Settle()
		c.one(f)
	}
	built()
	p, s := f.starts(t, &told{})
	is(t, s, anna)
	if err := reads(t.Context(), s); err != nil {
		t.Error(err)
	}
	p.Close()
	c.one(f)
	built()
}

// What was damaged is said, and one that can't note the sign-out doesn't say
// that it comes later.
func TestSignInThatWasDamaged(t *testing.T) {
	t.Parallel()
	f, _ := clouded(t, 0)
	if err := os.WriteFile(f.account, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var noted source.Remembered
	f.set = func(p *source.Program) {
		mu.Lock()
		p.Was = noted
		mu.Unlock()
		p.Remember = func(r source.Remembered) error { mu.Lock(); noted = r; mu.Unlock(); return nil }
	}
	damaged := func(s source.Source) func() bool {
		return func() bool { return strings.Contains(s.Account.SignIn.State().Why, "damaged") }
	}
	p, s := f.starts(t, &told{})
	soon(t, "why", damaged(s))
	p.Close()
	// The next one finds nothing wrong: the file is gone. It is said until
	// somebody signs in.
	_, s = f.starts(t, &told{})
	in := s.Account.SignIn
	if _, err := s.Search(t.Context(), "blue"); err != nil || !damaged(s)() {
		t.Error("it isn't said any more:", err, in.State())
	}
	if _, _, err := in.Who(t.Context(), []string{"invented-access-1", "invented-next-1"}); err != nil {
		t.Fatal(err)
	}
	if err := in.Take(t.Context(), 7, false); err != nil {
		t.Fatal(err)
	}
	is(t, s, anna)
	soon(t, "that it is over", func() bool { mu.Lock(); defer mu.Unlock(); return noted.Why == "" && noted.ID == 7 })
}
