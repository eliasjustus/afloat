package updates

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"afloat/internal/paths"
	"afloat/internal/programs"
	"afloat/internal/testpath"
	"afloat/internal/version"
)

// entry is one thing in an archive.
type entry struct {
	name, text string
	kind       byte
	link       string
	mode       int64
}

const inside = "Afloat/.afloat/"

// whole is what an archive of v holds.
func whole(v string) []entry {
	e := []entry{{name: "Afloat/", kind: tar.TypeDir}, {name: "Afloat/Afloat", text: "a starter", mode: 0o755}, {name: inside, kind: tar.TypeDir},
		{name: inside + "afloat.svg", text: "x"}, {name: inside + "now", kind: tar.TypeSymlink, link: v}, {name: inside + v + "/", kind: tar.TypeDir}, {name: inside + v + "/parts/", kind: tar.TypeDir}}
	for _, name := range []string{"afloat", "afloat-window", "parts/ffmpeg", "parts/ffprobe"} {
		e = append(e, entry{name: inside + v + "/" + name + paths.Exe, text: testpath.Says("Afloat " + v), mode: 0o755})
	}
	return append(e, entry{name: inside + v + "/whole", text: "x"}, entry{name: inside + v + "/came", text: "yes"}, entry{name: inside + v + "/note", text: "of " + v})
}

func pack(t *testing.T, entries []entry) []byte {
	t.Helper()
	var out bytes.Buffer
	z := gzip.NewWriter(&out)
	w := tar.NewWriter(z)
	for _, e := range entries {
		if e.kind == 0 {
			e.kind = tar.TypeReg
		}
		if e.mode == 0 {
			e.mode = 0o644
		}
		h := &tar.Header{Name: e.name, Typeflag: e.kind, Linkname: e.link, Mode: e.mode, Size: int64(len(e.text))}
		if e.kind != tar.TypeReg {
			h.Size = 0
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			io.WriteString(w, e.text)
		}
	}
	if err := errors.Join(w.Close(), z.Close()); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// shop is a stand-in for where versions come from, and a computer with 1.0.
type shop struct {
	t      *testing.T
	secret ed25519.PrivateKey
	place  programs.Place
	mu     sync.Mutex
	files  map[string][]byte
	asked  []string
	serve  func(w http.ResponseWriter, r *http.Request) bool // instead, if it says so
}

func open(t *testing.T) *shop {
	home := t.TempDir()
	for _, n := range []string{"HOME", "USERPROFILE"} {
		t.Setenv(n, home)
	}
	for _, n := range []string{"XDG_DATA_HOME", "XDG_CONFIG_HOME", "LOCALAPPDATA", "APPDATA"} {
		t.Setenv(n, "")
	}
	public, secret, _ := ed25519.GenerateKey(nil)
	s := &shop{t: t, secret: secret, place: programs.Usual(os.Getenv("HOME")), files: map[string][]byte{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.asked = append(s.asked, r.URL.Path)
		raw, ok := s.files[strings.TrimPrefix(r.URL.Path, "/")]
		serve := s.serve
		s.mu.Unlock()
		if serve != nil && serve(w, r) {
			return
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(raw)
	}))
	t.Cleanup(server.Close)
	key, from, number := Key, From, version.Number
	t.Cleanup(func() { Key, From, version.Number = key, from, number })
	Key, From, version.Number = base64.StdEncoding.EncodeToString(public), server.URL+"/", "1.0"
	s.has("1.0", true)
	return s
}

// has puts a version on the computer.
func (s *shop) has(v string, now bool) {
	f := s.place.Folder
	os.MkdirAll(filepath.Join(string(f), v, "parts"), 0o755)
	os.WriteFile(f.Program(v, "afloat"), []byte("x"), 0o755)
	os.WriteFile(filepath.Join(string(f), v, "whole"), nil, 0o644)
	if now {
		f.Point(programs.Now, v)
	}
}

// offers has it give out v.
func (s *shop) offers(v string, entries []entry) {
	raw := pack(s.t, entries)
	sum := sha256.Sum256(raw)
	list, sig, err := here.Sign(s.secret, v, "2026-12-24", int64(len(raw)), sum[:])
	if err != nil {
		s.t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[here.List], s.files[here.List+".sig"], s.files[here.Archive(v)] = list, sig, raw
}

func (s *shop) keeper() *Keeper {
	return Open(s.place.Folder.Program(version.Number, "afloat"), s.place, true, slog.New(slog.DiscardHandler))
}

func (s *shop) times(what string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, a := range s.asked {
		if strings.Contains(a, what) {
			n++
		}
	}
	return n
}

// asUsual says that nothing but what was there is there.
func (s *shop) asUsual(what string) {
	s.t.Helper()
	f := s.place.Folder
	if f.At(programs.Now) != "1.0" || !f.Runs("1.0") || f.At(programs.Next) != "" || len(f.Versions()) != 1 {
		s.t.Errorf("%s: now %q, next %q, there %q", what, f.At(programs.Now), f.At(programs.Next), f.Versions())
	}
	if parts, _ := filepath.Glob(filepath.Join(string(f), ".part-*")); len(parts) != 0 {
		s.t.Errorf("%s: %q stay", what, parts)
	}
}

// tree is all that is in the home, but the note.
func tree() string {
	var out strings.Builder
	filepath.WalkDir(os.Getenv("HOME"), func(path string, e fs.DirEntry, err error) error {
		if e.Name() != "updates.json" {
			fmt.Fprintln(&out, path, e.Type())
		}
		return err
	})
	return out.String()
}

func TestNewer(t *testing.T) {
	s := open(t)
	s.offers("1.1", whole("1.1"))
	k := s.keeper()
	told := 0
	k.Changed = func() { told++ }
	if st := k.State(); !st.Can || !st.On || st.Ready || st.Seen != "" || !st.Heard.IsZero() || st.From != "127.0.0.1" {
		t.Errorf("before: %+v", st)
	}
	k.once(t.Context())
	f := s.place.Folder
	if st := k.State(); !st.Ready || st.Seen != "1.1" || st.Heard.IsZero() || told != 1 {
		t.Errorf("after: %+v, told %d times", st, told)
	}
	if f.At(programs.Now) != "1.0" || f.At(programs.Next) != "1.1" || !f.Runs("1.1") || f.Came("1.1") {
		t.Errorf("now %q, next %q, came %v", f.At(programs.Now), f.At(programs.Next), f.Came("1.1"))
	}
	if raw, _ := os.ReadFile(filepath.Join(string(f), "1.1", "note")); string(raw) != "of 1.1" {
		t.Errorf("it holds %q", raw)
	}
	if info, err := os.Stat(f.Program("1.1", "afloat")); err != nil || !testpath.Has(info, 0o755) {
		t.Errorf("the program: %v, %v", info, err)
	}
	for _, name := range []string{"Afloat", "afloat.svg"} { // the starter isn't touched
		if _, err := os.Lstat(filepath.Join(string(f), name)); err == nil {
			t.Error(name + " was written")
		}
	}
	// Again: it is ready already. Then a second one comes before a start, one is skipped.
	k.once(t.Context())
	if n := s.times("1.1"); n != 1 {
		t.Errorf("fetched %d times", n)
	}
	s.offers("1.3", whole("1.3"))
	k.once(t.Context())
	if !k.State().Ready || k.State().Seen != "1.3" || f.At(programs.Next) != "1.3" {
		t.Errorf("then %+v", k.State())
	}
	if err := f.Settle(); err != nil || f.At(programs.Now) != "1.3" {
		t.Errorf("taken: %q, %v", f.At(programs.Now), err)
	}
	version.Number = "1.3"
	k = s.keeper()
	if st := k.State(); st.Ready || st.Seen != "" || st.Heard.IsZero() {
		t.Errorf("when it runs: %+v", st)
	}
	// An old list doesn't say that this is the newest today.
	heard := k.State().Heard
	k.now = func() time.Time { return time.Now().Add(100 * time.Hour) }
	s.offers("1.1", whole("1.1"))
	k.once(t.Context())
	if st := k.State(); !st.Heard.Equal(heard) || k.note.Bad != 1 {
		t.Errorf("an old list: heard %v, then %v", heard, st.Heard)
	}
	// One that a click on a download put there is known without asking.
	s.has("1.5", false)
	f.Point(programs.Next, "1.5")
	if st := k.State(); !st.Ready || st.Seen != "1.5" {
		t.Errorf("clicked: %+v", st)
	}
}

// Whatever comes that isn't right leaves all as it is.
func TestNotTaken(t *testing.T) {
	stranger := func(s *shop) { _, s.secret, _ = ed25519.GenerateKey(nil) }
	list := func(from, to string) func(*shop) { // and signed: a mistake of ours, or another product of the same key
		return func(s *shop) {
			raw := bytes.Replace(s.files[here.List], []byte(from), []byte(to), 1)
			s.files[here.List] = raw
			s.files[here.List+".sig"] = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(s.secret, append([]byte(header), raw...))))
		}
	}
	with := func(e ...entry) func(*shop) { return func(s *shop) { s.offers("1.1", append(whole("1.1"), e...)) } }
	in := inside + "1.1/"
	many := make([]entry, 5000)
	for i := range many {
		many[i] = entry{name: "elsewhere"}
	}
	for what, spoil := range map[string]func(*shop){
		"another key":        func(s *shop) { stranger(s); s.offers("1.1", whole("1.1")) },
		"no signature":       func(s *shop) { delete(s.files, here.List+".sig") },
		"an empty signature": func(s *shop) { s.files[here.List+".sig"] = nil },
		"a changed list":     func(s *shop) { s.files[here.List] = bytes.Replace(s.files[here.List], []byte("1.1"), []byte("1.2"), 1) },
		"the list alone was signed": func(s *shop) {
			s.files[here.List+".sig"] = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(s.secret, s.files[here.List])))
		},
		"another product":   list(`"afloat `, `"afloat-source `),
		"another processor": list("x86_64 1", "aarch64 1"),
		"another system": func(s *shop) {
			raw := s.files[here.Archive("1.1")]
			sum := sha256.Sum256(raw)
			other := Systems[map[string]string{"linux": "windows", "windows": "linux"}[runtime.GOOS]]
			s.files[here.List], s.files[here.List+".sig"], _ = other.Sign(s.secret, "1.1", "2026-12-24", int64(len(raw)), sum[:])
		},
		"another form":      list("x86_64 1", "x86_64 2"),
		"a path for a file": list(`"afloat-1.1`, `"../afloat-1.1`),
		"no version":        list(`"version": "1.1"`, `"version": "../1.1"`),
		"a huge size":       list(`"size": `, `"size": 99999999999`),
		"a huge list":       func(s *shop) { s.files[here.List] = bytes.Repeat([]byte(" "), mostList+1) },
		"no JSON":           list("{", "["),
		"a changed byte":    func(s *shop) { s.files[here.Archive("1.1")][200] ^= 1 },
		"a byte more":       func(s *shop) { s.files[here.Archive("1.1")] = append(s.files[here.Archive("1.1")], 0) },
		"less":              func(s *shop) { s.files[here.Archive("1.1")] = s.files[here.Archive("1.1")][:300] },
		"no archive":        func(s *shop) { delete(s.files, here.Archive("1.1")) },
		"broken off": func(s *shop) {
			raw := s.files[here.Archive("1.1")]
			s.serve = func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, ".gz") {
					return false
				}
				w.Header().Set("Content-Length", "100000")
				w.Write(raw)
				return true
			}
		},
		"led elsewhere": func(s *shop) {
			other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				s.t.Error("followed an unsafe redirect")
			}))
			s.t.Cleanup(other.Close)
			s.serve = func(w http.ResponseWriter, r *http.Request) bool {
				http.Redirect(w, r, strings.Replace(other.URL, "127.0.0.1", "localhost", 1), http.StatusFound)
				return true
			}
		},
		"a link that leads out":   with(entry{name: in + "out", kind: tar.TypeSymlink, link: "/etc"}),
		"a hard link":             with(entry{name: in + "hard", kind: tar.TypeLink, link: "Afloat/Afloat"}),
		"a device":                with(entry{name: in + "device", kind: tar.TypeChar}),
		"a pipe":                  with(entry{name: in + "pipe", kind: tar.TypeFifo}),
		"a way up":                with(entry{name: in + "../../x", text: "x"}),
		"a way up inside":         with(entry{name: in + "parts/../y", text: "x"}),
		"an absolute path inside": with(entry{name: in + "/etc/x", text: "x"}),
		"a file twice":            with(entry{name: in + "afloat" + paths.Exe, text: "x"}),
		"too many files":          with(many...),
		"another version in it":   func(s *shop) { s.offers("1.1", whole("1.2")) },
		"it says another version": func(s *shop) {
			e := whole("1.1")
			e[7].text = testpath.Says("Afloat 1.2")
			s.offers("1.1", e)
		},
		"a program that fails": func(s *shop) {
			e := whole("1.1")
			e[9].text = testpath.Says("")
			s.offers("1.1", e)
		},
		"no archive at all": func(s *shop) {
			raw := []byte("no archive")
			sum := sha256.Sum256(raw)
			s.files[here.List], s.files[here.List+".sig"], _ = here.Sign(s.secret, "1.1", "2026-12-24", int64(len(raw)), sum[:])
			s.files[here.Archive("1.1")] = raw
		},
	} {
		t.Run(what, func(t *testing.T) {
			s := open(t)
			s.offers("1.1", whole("1.1"))
			spoil(s)
			k := s.keeper()
			before := tree()
			k.once(t.Context())
			s.asUsual("then")
			if st := k.State(); st.Ready {
				t.Errorf("%+v", st)
			}
			if k.note.Bad != 1 {
				t.Errorf("it counts as gone well: %+v", k.note)
			}
			if after := tree(); after != before {
				t.Errorf("before:\n%s\nafter:\n%s", before, after)
			}
			// What is right is taken later all the same.
			s.serve = nil
			Key = base64.StdEncoding.EncodeToString(s.secret.Public().(ed25519.PublicKey))
			s.offers("1.4", whole("1.4"))
			k = s.keeper()
			k.once(t.Context())
			if !k.State().Ready || k.State().Seen != "1.4" {
				t.Errorf("a good one isn't taken after it: %+v", k.note)
			}
		})
	}
}

// Older than what runs, than what was seen, or left: not again.
func TestNotAgain(t *testing.T) {
	s := open(t)
	f := s.place.Folder
	for _, v := range []string{"1.0", "0.9"} {
		s.offers(v, whole(v))
		k := s.keeper()
		k.once(t.Context())
		s.asUsual(v)
		if k.note.Bad != 0 && v == "1.0" {
			t.Error("that there is nothing newer counts as trouble")
		}
	}
	s.offers("1.5", whole("1.5"))
	s.keeper().once(t.Context())
	s.offers("1.4", whole("1.4")) // an old list, given out again
	k := s.keeper()
	k.once(t.Context())
	if f.At(programs.Next) != "1.5" || s.times("1.4") != 0 {
		t.Errorf("an older list is taken: next %q", f.At(programs.Next))
	}
	// It is taken, and doesn't come up.
	os.WriteFile(filepath.Join(string(f), "1.0", "came"), nil, 0o644)
	if err := errors.Join(f.Settle(), f.Leave("1.5", "It didn't start.")); err != nil || f.At(programs.Now) != "1.0" {
		t.Fatalf("now %q, %v", f.At(programs.Now), err)
	}
	f.Tidy()
	s.offers("1.5", whole("1.5"))
	k = s.keeper()
	k.once(t.Context())
	if st := k.State(); st.Ready || !st.Left || st.Back || st.Seen != "1.5" || s.times("1.5") != 1 || f.At(programs.Next) != "" {
		t.Errorf("what was left is taken again: %+v", st)
	}
	s.offers("1.6", whole("1.6"))
	k.once(t.Context())
	if st := k.State(); !st.Ready || st.Left || st.Seen != "1.6" {
		t.Errorf("the one after it: %+v", st)
	}
}

// Programs that don't load here aren't fetched for ever.
func TestNeverRuns(t *testing.T) {
	s := open(t)
	bad := whole("1.1")
	bad[7].text = testpath.Says("")
	s.offers("1.1", bad)
	for range 5 {
		s.keeper().once(t.Context())
	}
	if n := s.times("1.1"); n != oftenNot {
		t.Errorf("fetched %d times", n)
	}
	if st := s.keeper().State(); !st.Left || st.Seen != "1.1" {
		t.Errorf("%+v", st)
	}
	s.offers("1.2", whole("1.2"))
	k := s.keeper()
	k.once(t.Context())
	if st := k.State(); !st.Ready || st.Left || st.Seen != "1.2" {
		t.Errorf("then %+v", st)
	}
}

func TestWhoAsks(t *testing.T) {
	s := open(t)
	s.offers("1.1", whole("1.1"))
	program := s.place.Folder.Program("1.0", "afloat")
	for what, k := range map[string]func() *Keeper{
		"built from source":   func() *Keeper { version.Number = ""; return s.keeper() },
		"without a key":       func() *Keeper { Key = ""; return s.keeper() },
		"with half a key":     func() *Keeper { Key = Key[:20]; return s.keeper() },
		"without an address":  func() *Keeper { From = ""; return s.keeper() },
		"from another folder": func() *Keeper { return Open("/opt/afloat/1.0/afloat", s.place, true, slog.New(slog.DiscardHandler)) },
		"from the installer's": func() *Keeper {
			return Open(filepath.Join(os.Getenv("HOME"), ".local/lib/afloat/afloat"), s.place, true, slog.New(slog.DiscardHandler))
		},
		"that isn't whole": func() *Keeper {
			os.Remove(filepath.Join(string(s.place.Folder), "1.0", "whole"))
			return Open(program, s.place, true, slog.New(slog.DiscardHandler))
		},
	} {
		key, from := Key, From
		k := k()
		ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
		k.Run(ctx, 0)
		stop()
		if st := k.State(); st.Can || s.times("") != 0 {
			t.Errorf("%s: %+v, asked %d times", what, st, s.times(""))
		}
		Key, From, version.Number = key, from, "1.0"
		s.has("1.0", true)
	}
}

// A home that is reached through a link: a program is told where it really lies.
func TestLinkedHome(t *testing.T) {
	s := open(t)
	link := os.Getenv("HOME") + "-link"
	if err := os.Symlink(os.Getenv("HOME"), link); err != nil {
		t.Skip(err) // Windows lets only some
	}
	defer os.Remove(link)
	k := Open(s.place.Folder.Program("1.0", "afloat"), programs.Usual(link), true, slog.New(slog.DiscardHandler))
	if !k.State().Can {
		t.Error("it can't look for newer ones")
	}
}

// It asks once a day, by the clock on the wall, and not while it is off.
func TestWhen(t *testing.T) {
	s := open(t)
	s.offers("1.0", whole("1.0"))
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	k := s.keeper()
	k.now = func() time.Time { return now }
	due := func(what string, want bool) {
		t.Helper()
		if got := k.due() <= 0; got != want {
			t.Errorf("%s: due %v", what, got)
		}
	}
	due("at first", true)
	k.once(t.Context())
	due("just asked", false)
	now = now.Add(23 * time.Hour)
	due("before a day is over", false)
	now = now.Add(2 * time.Hour)
	due("after it", true)
	now = now.Add(-300 * 24 * time.Hour)
	due("the clock was wrong", true)
	k.once(t.Context())
	due("asked then", false)
	delete(s.files, here.List)
	now = now.Add(25 * time.Hour)
	for _, wait := range []time.Duration{2, 4, 8, 16, 24, 24, 24} {
		k.once(t.Context())
		now = now.Add(wait*time.Hour - time.Minute)
		due("too early after trouble", false)
		now = now.Add(2 * time.Minute)
		due("after trouble", true)
	}
	if k = s.keeper(); k.note.Bad != 7 {
		t.Errorf("another start knows of %d", k.note.Bad)
	}

	// Off: nothing goes out. On again: at once.
	k.Let(false)
	n := s.times("")
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan bool)
	go func() { k.Run(ctx, 0); close(done) }()
	time.Sleep(100 * time.Millisecond)
	if s.times("") != n || k.State().On {
		t.Error("it asks though it is off")
	}
	k.mu.Lock()
	k.note.Asked = time.Time{}
	k.mu.Unlock()
	k.Let(true)
	for end := time.Now().Add(5 * time.Second); s.times("") == n && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
	}
	if s.times("") == n {
		t.Error("it doesn't ask though it is on")
	}
	stop()
	<-done
}

// Turned off or ended while it fetches, it ends, and doesn't count as asked.
func TestCutOff(t *testing.T) {
	for _, off := range []bool{true, false} {
		s := open(t)
		s.offers("1.1", whole("1.1"))
		begun, over := make(chan bool), make(chan bool)
		s.serve = func(w http.ResponseWriter, r *http.Request) bool {
			if !strings.HasSuffix(r.URL.Path, ".gz") {
				return false
			}
			w.Write([]byte("a little"))
			w.(http.Flusher).Flush()
			close(begun)
			<-r.Context().Done()
			return true
		}
		k := s.keeper()
		ctx, stop := context.WithCancel(t.Context())
		go func() { k.once(ctx); close(over) }()
		<-begun
		if off {
			k.Let(false)
		} else {
			stop()
		}
		select {
		case <-over:
		case <-time.After(5 * time.Second):
			t.Fatal("it goes on")
		}
		stop()
		s.asUsual("cut off")
		if k.note.Bad != 0 || !k.note.Asked.IsZero() {
			t.Errorf("noted: %+v", k.note)
		}
	}
	// Nothing comes any more.
	s := open(t)
	s.serve = func(w http.ResponseWriter, r *http.Request) bool { <-r.Context().Done(); return true }
	k := s.keeper()
	k.idle = 50 * time.Millisecond
	k.once(t.Context())
	if s.asUsual("silence"); k.note.Bad != 1 {
		t.Errorf("noted: %+v", k.note)
	}
}

// A note that can't be read is no reason to stop.
func TestBrokenNote(t *testing.T) {
	s := open(t)
	s.offers("1.1", whole("1.1"))
	os.WriteFile(filepath.Join(string(s.place.Folder), "updates.json"), []byte("{\"seen\": 7"), 0o644)
	k := s.keeper()
	if k.once(t.Context()); !k.State().Ready {
		t.Errorf("%+v", k.note)
	}
}

func TestNewerDownloadWaits(t *testing.T) {
	for _, when := range []string{"already", "during", "broken"} {
		t.Run(when, func(t *testing.T) {
			s := open(t)
			s.offers("1.2", whole("1.2"))
			k, f := s.keeper(), s.place.Folder
			newer := func() {
				if when != "broken" {
					s.has("1.3", false)
				}
				if err := f.Point(programs.Next, "1.3"); err != nil {
					t.Fatal(err)
				}
			}
			if when == "during" {
				run := k.tries
				k.tries = func(ctx context.Context, dir, v string) error {
					newer()
					return run(ctx, dir, v)
				}
			} else {
				newer()
			}
			k.once(t.Context())
			want := "1.3"
			if when == "broken" {
				want = "1.2"
			}
			if st := k.State(); !st.Ready || st.Seen != want || f.At(programs.Next) != want || f.At(programs.Now) != "1.0" {
				t.Errorf("now %q, next %q, ready %+v", f.At(programs.Now), f.At(programs.Next), st)
			}
			if when == "already" && s.times(here.Archive("1.2")) != 0 {
				t.Error("an older version is fetched")
			}
		})
	}
}
