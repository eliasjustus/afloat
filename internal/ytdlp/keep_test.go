package ytdlp

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"afloat/internal/paths"
	"afloat/source"
)

var testKey = sync.OnceValue(func() *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	return key
})

// signs makes a signature as gpg does.
func signs(key *rsa.PrivateKey, what []byte, at time.Time) []byte {
	p := append([]byte{4, 0, 1, 8, 0, 6, 5, 2}, binary.BigEndian.AppendUint32(nil, uint32(at.Unix()))...)
	h := sha256.New()
	h.Write(what)
	h.Write(p)
	h.Write(binary.BigEndian.AppendUint32([]byte{4, 0xff}, uint32(len(p))))
	sum := h.Sum(nil)
	sig, err := rsa.SignPKCS1v15(nil, key, crypto.SHA256, sum)
	if err != nil {
		panic(err)
	}
	p = append(append(p, 0, 0), sum[:2]...)
	p = append(binary.BigEndian.AppendUint16(p, uint16(len(sig)*8)), sig...)
	return append(binary.BigEndian.AppendUint16([]byte{0x89}, uint16(len(p))), p...)
}

// maker is where the releases are.
type maker struct {
	mu     sync.Mutex
	tag    string
	files  map[string][]byte
	asked  []string
	answer func(w http.ResponseWriter, r *http.Request) bool
}

func (m *maker) release(version string, age time.Duration, b []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sum := sha256.Sum256(b)
	sums := []byte("00" + strings.Repeat("11", 31) + "  yt-dlp_macos\n" + hex.EncodeToString(sum[:]) + "  " + release + "\n" + strings.Repeat("22", 32) + "  yt-dlp_linux\n")
	m.tag = version
	m.files = map[string][]byte{release: b, "SHA2-256SUMS": sums, "SHA2-256SUMS.sig": signs(testKey(), sums, time.Now().Add(-age))}
}

func (m *maker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	tag, name := m.tag, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	b, ok := m.files[name]
	answer := m.answer
	m.asked = append(m.asked, name)
	m.mu.Unlock()
	switch {
	case answer != nil && answer(w, r):
	case strings.HasSuffix(r.URL.Path, "/latest"):
		http.Redirect(w, r, "/releases/tag/"+tag, http.StatusFound)
	case ok && strings.HasPrefix(r.URL.Path, "/files/"):
		w.Write(b)
	case ok && r.URL.Path == "/releases/download/"+tag+"/"+name:
		http.Redirect(w, r, "/files/"+name, http.StatusFound)
	default:
		http.NotFound(w, r)
	}
}

func (m *maker) told() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := m.asked
	m.asked = nil
	return all
}

type shop struct {
	t      *testing.T
	m      *maker
	s      *httptest.Server
	cache  string
	bin    string
	needed atomic.Bool
	later  time.Duration
	stop   context.CancelFunc
	by     string // what ran last
	*Keeper
}

// plays says that the one that runs under ctx found a song that plays.
func (o *shop) plays(ctx context.Context) {
	o.runs(ctx)
	o.Played(ctx, o.by)
}

// fails says that it found one that doesn't.
func (o *shop) fails(ctx context.Context, err error) (context.Context, bool) {
	o.runs(ctx)
	return o.Again(ctx, o.by, err)
}

func open(t *testing.T) *shop {
	o := &shop{t: t, m: &maker{}, cache: t.TempDir(), bin: t.TempDir()}
	needs(t, o.bin)
	t.Setenv("PATH", o.bin)
	o.needed.Store(true)
	o.s = httptest.NewTLSServer(o.m)
	o.s.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, 0)
	t.Cleanup(o.s.Close)
	o.starts()
	t.Cleanup(func() { o.stop() })
	return o
}

// starts is a start of the player.
func (o *shop) starts() {
	if o.stop != nil {
		o.stop()
	}
	ctx, stop := context.WithCancel(context.Background())
	o.stop = stop
	o.Keeper = Keep(ctx, o.cache, true, o.needed.Load, slog.New(slog.DiscardHandler))
	o.key, o.from, o.direct.Transport = &testKey().PublicKey, o.s.URL+"/releases", o.s.Client().Transport
	o.now = func() time.Time { return time.Now().Add(o.later) }
}

func (o *shop) has(version string) {
	os.WriteFile(filepath.Join(o.bin, "yt-dlp"+paths.Exe), its(version), 0o755)
}

// runs is the version that runs.
func (o *shop) runs(ctx context.Context) string {
	o.t.Helper()
	path, args, by, err := o.Command(ctx)
	if err != nil {
		return err.Error()
	}
	o.by = by
	out, err := exec.Command(path, args...).CombinedOutput()
	if err != nil {
		return string(out)
	}
	return strings.TrimPrefix(strings.TrimSpace(string(out)), "ran ")
}

// rests waits until nothing is fetched.
func (o *shop) rests() {
	time.Sleep(20 * time.Millisecond)
	for i := 0; i < 1000; i++ {
		o.mu.Lock()
		f := o.fetching
		o.mu.Unlock()
		if f == nil {
			return
		}
		<-f.done
	}
}

// here are the releases that are kept.
func (o *shop) here() (all []string) {
	entries, _ := os.ReadDir(o.folder())
	for _, e := range entries {
		if e.Name() != "note.json" {
			all = append(all, e.Name())
		}
	}
	return all
}

var refused = errors.New("yt-dlp: exit status 1: requested format is not available")

func TestFetchedWhereThereIsNone(t *testing.T) {
	o := open(t)
	o.m.release("2027.01.05", time.Hour, tool("2027.01.05"))
	var said atomic.Int32
	o.OnChange(func() { said.Add(1) })
	if got := o.runs(t.Context()); got != "2027.01.05" {
		t.Fatal(got)
	}
	if s := o.State(); s != (source.Tool{Program: "yt-dlp", Version: "2027.01.05", Here: true, Ours: true, Kept: true}) || said.Load() < 2 {
		t.Errorf("%+v, told %d times", s, said.Load())
	}
	o.plays(t.Context())
	o.rests()
	o.m.told()
	o.starts()
	if got := o.runs(t.Context()); got != "2027.01.05" || len(o.m.told()) != 0 {
		t.Errorf("after a restart: %s", got)
	}
}

// What plays is only replaced by a release that has been out for some days,
// and the computer's own is left as it is.
func TestKeptUpToDate(t *testing.T) {
	o := open(t)
	o.has("2026.12.12")
	mine, _ := os.ReadFile(filepath.Join(o.bin, "yt-dlp"+paths.Exe))
	o.m.release("2027.01.05", 24*time.Hour, tool("2027.01.05"))
	o.plays(t.Context())
	o.rests()
	if got := o.runs(t.Context()); got != "2026.12.12" || strings.Join(o.m.told(), " ") != "latest SHA2-256SUMS SHA2-256SUMS SHA2-256SUMS.sig SHA2-256SUMS.sig" {
		t.Errorf("a release of yesterday: %s", got)
	}
	o.later = 23 * time.Hour
	o.plays(t.Context())
	if o.rests(); len(o.m.told()) != 0 {
		t.Error("it looks twice a day")
	}
	o.later = 73 * time.Hour
	o.plays(t.Context())
	o.rests()
	if got := o.runs(t.Context()); got != "2027.01.05" {
		t.Errorf("some days later: %s", got)
	}
	if b, _ := os.ReadFile(filepath.Join(o.bin, "yt-dlp"+paths.Exe)); !bytes.Equal(b, mine) {
		t.Error("the computer's own was changed")
	}
	o.has("2027.02.01") // the listener has a newer one now
	if got := o.runs(t.Context()); got != "2027.02.01" {
		t.Errorf("their own is newer: %s", got)
	}
	o.has("2026.12.12")
	os.Mkdir(filepath.Join(o.bin, "yt-dlp-plugins"), 0o755)
	if got := o.runs(t.Context()); got != "2026.12.12" {
		t.Errorf("with plugins: %s", got)
	}
}

// A song that fails with an old one gets the newest at once, however new.
func TestOldOnePlaysNothing(t *testing.T) {
	o := open(t)
	if os.WriteFile(filepath.Join(o.bin, "yt-dlp"), []byte("#!/usr/bin/env python3\nprint('2026.03.17')\n"), 0o755); runtime.GOOS == "windows" { // as a distribution has it
		o.has("2026.03.17")
	}
	o.m.release("2027.01.05", time.Hour, tool("2027.01.05"))
	o.plays(t.Context()) // it was seen, and left alone
	o.rests()
	o.m.told()
	for _, not := range []string{"yt-dlp: exit status 1: HTTP error 429", "yt-dlp: exit status 1: urlopen error: network is unreachable", "yt-dlp: timed out looking up the stream"} {
		if _, ok := o.fails(t.Context(), errors.New(not)); ok || len(o.m.told()) != 0 {
			t.Errorf("%q has another fetched", not)
		}
	}
	if !maybeOurs(failure(errors.New("it ended"), "ERROR: [youtube] x: Sign in to confirm you’re not a bot.")) {
		t.Error("an old one that YouTube takes for a bot stays")
	}
	ctx, ok := o.fails(t.Context(), refused)
	if got := o.runs(ctx); !ok || got != "2027.01.05" {
		t.Fatalf("%v, %s", ok, got)
	}
	o.plays(ctx)
	o.rests()
	o.m.told()
	if _, ok := o.fails(t.Context(), refused); ok || len(o.m.told()) != 0 { // the song's own failure
		t.Error("each song that fails has it look again")
	}
	o.later = 61 * time.Minute
	if _, ok := o.fails(t.Context(), refused); ok || len(o.m.told()) != 1 {
		t.Error("an hour later it doesn't look")
	}
}

// A release that plays nothing where the one before does is left again.
func TestBadRelease(t *testing.T) {
	for _, first := range []string{"computer's", "ours"} {
		o := open(t)
		if first == "ours" {
			o.m.release("2026.12.12", 100*time.Hour, tool("2026.12.12"))
			o.runs(t.Context())
			o.plays(t.Context())
			o.rests()
		} else {
			o.has("2026.12.12")
		}
		o.later = 25 * time.Hour
		o.m.release("2027.01.05", 100*time.Hour, tool("2027.01.05"))
		o.plays(t.Context())
		o.rests()
		if got := o.runs(t.Context()); got != "2027.01.05" {
			t.Fatal(got)
		}
		o.starts() // it stays on trial
		ctx, ok := o.fails(t.Context(), refused)
		if got := o.runs(ctx); !ok || got != "2026.12.12" {
			t.Fatalf("%s: the one before isn't tried: %v, %s", first, ok, got)
		}
		if _, ok := o.fails(ctx, refused); ok {
			t.Error("it goes on for ever")
		}
		if got := o.runs(t.Context()); got != "2027.01.05" { // both failed: it was the song
			t.Errorf("%s: the new one was given up: %s", first, got)
		}
		o.plays(ctx)
		o.rests()
		o.m.told()
		o.starts()
		o.later = 50 * time.Hour
		o.plays(t.Context())
		o.rests()
		if got := o.runs(t.Context()); got != "2026.12.12" || slices.Contains(o.m.told(), release) {
			t.Errorf("%s: it is taken again: %s", first, got)
		}
		o.m.release("2027.01.09", 100*time.Hour, tool("2027.01.09"))
		o.later = 80 * time.Hour
		o.plays(t.Context())
		o.rests()
		if got := o.runs(t.Context()); got != "2027.01.09" {
			t.Errorf("%s: the next release: %s", first, got)
		}
		o.stop()
	}
}

// Nothing runs or stays that isn't the makers' newest.
func TestNotTheirs(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("followed a redirect to plain HTTP")
	}))
	defer plain.Close()
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	for name, change := range map[string]func(m *maker){
		"another key":        func(m *maker) { m.files["SHA2-256SUMS.sig"] = signs(other, m.files["SHA2-256SUMS"], time.Now()) },
		"no signature":       func(m *maker) { delete(m.files, "SHA2-256SUMS.sig") },
		"an empty signature": func(m *maker) { m.files["SHA2-256SUMS.sig"] = nil },
		"another file":       func(m *maker) { m.files[release] = tool("2027.01.06") },
		"half a file":        func(m *maker) { m.files[release] = m.files[release][:300] },
		"other sums":         func(m *maker) { m.files["SHA2-256SUMS"] = append(m.files["SHA2-256SUMS"], '\n') },
		"not in the sums": func(m *maker) {
			m.files["SHA2-256SUMS"] = []byte(strings.Repeat("11", 32) + "  yt-dlp.exe\n")
			m.files["SHA2-256SUMS.sig"] = signs(testKey(), m.files["SHA2-256SUMS"], time.Now())
		},
		"an old one as new": func(m *maker) { m.tag = "2027.02.01" },
		"no version":        func(m *maker) { m.tag = "../../x" },
		"too large": func(m *maker) {
			m.answer = func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path != "/files/SHA2-256SUMS" {
					return false
				}
				for range 1000 {
					w.Write(make([]byte, 1000))
				}
				return true
			}
		},
		"without https": func(m *maker) {
			m.answer = func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasPrefix(r.URL.Path, "/files/") {
					return false
				}
				http.Redirect(w, r, plain.URL, http.StatusFound)
				return true
			}
		},
		"broken": func(m *maker) {
			m.answer = func(w http.ResponseWriter, r *http.Request) bool { http.Error(w, "no", 500); return true }
		},
	} {
		o := open(t)
		o.m.release("2027.01.05", 100*time.Hour, tool("2027.01.05"))
		o.m.mu.Lock()
		change(o.m)
		o.m.mu.Unlock()
		if got := o.runs(t.Context()); got != ErrNone.Error() {
			t.Errorf("%s: %s runs", name, got)
		}
		if left := o.here(); len(left) != 0 {
			t.Errorf("%s: %v is left", name, left)
		}
		if trouble := o.State().Trouble; !strings.HasPrefix(trouble, "Afloat can't fetch") {
			t.Errorf("%s: %q", name, trouble)
		}
		o.m.told()
		if got := o.runs(t.Context()); got != ErrNone.Error() || len(o.m.told()) != 0 {
			t.Errorf("%s: it is tried at once again", name)
		}
		o.m.mu.Lock()
		o.m.answer = nil
		o.m.mu.Unlock()
		o.m.release("2027.01.05", 100*time.Hour, tool("2027.01.05"))
		o.later = 2 * time.Minute
		if got := o.runs(t.Context()); got != "2027.01.05" {
			t.Errorf("%s: soon after: %s", name, got)
		}
		o.stop()
	}
	o := open(t) // the makers' own, but long gone
	o.m.release("2026.10.21", 100*time.Hour, tool("2026.10.21"))
	if got := o.runs(t.Context()); got != ErrNone.Error() || len(o.here()) != 0 {
		t.Errorf("an old release where there is none: %s", got)
	}
}

// One that doesn't start here isn't fetched again and again.
func TestDoesntRunHere(t *testing.T) {
	o := open(t)
	o.has("2026.12.12")
	o.m.release("2027.01.05", 100*time.Hour, unfitTool("2027.01.05"))
	if _, ok := o.fails(t.Context(), refused); ok {
		t.Error("it is tried")
	}
	if got := o.runs(t.Context()); got != "2026.12.12" || len(o.here()) != 0 {
		t.Errorf("%s runs, %v is left", got, o.here())
	}
	if trouble := o.State().Trouble; trouble != unfit() {
		t.Errorf("%q", trouble)
	}
	o.m.told()
	o.starts()
	o.later = 100 * time.Hour
	o.fails(t.Context(), refused)
	if all := strings.Join(o.m.told(), " ") + " "; strings.Contains(all, release+" ") || !strings.Contains(all, "latest") {
		t.Errorf("asked %s", all)
	}
	if trouble := o.State().Trouble; trouble != unfit() {
		t.Errorf("later: %q", trouble)
	}
	o.starts()
	if trouble := o.State().Trouble; trouble != unfit() {
		t.Errorf("after a restart: %q", trouble)
	}
	o.plays(t.Context())
	if trouble := o.State().Trouble; trouble != "" {
		t.Errorf("though songs play: %q", trouble)
	}
	// With another Python it is tried again.
	o.rests()
	if !another(o.bin) {
		return
	}
	o.later += 100 * time.Hour
	o.m.told()
	o.fails(t.Context(), refused)
	if all := strings.Join(o.m.told(), " ") + " "; !strings.Contains(all, release+" ") {
		t.Errorf("with another Python only %s was asked for", all)
	}
}

// Windows may refuse one later that it let run before.
func TestDoesntRunAnyMore(t *testing.T) {
	o := open(t)
	o.m.release("2027.01.05", 100*time.Hour, tool("2027.01.05"))
	o.plays(t.Context())
	o.rests()
	settles := func(what, want string) {
		t.Helper()
		for i := 0; o.State().Trouble != want; i++ {
			if time.Sleep(20 * time.Millisecond); i > 500 {
				t.Fatalf("%s: %q", what, o.State().Trouble)
			}
		}
	}
	asked := func() bool { o.mu.Lock(); defer o.mu.Unlock(); return !o.asks }
	o.fails(t.Context(), refused) // a song that nobody can play
	for !asked() {
		time.Sleep(20 * time.Millisecond)
	}
	settles("though it runs", "")
	o.mu.Lock()
	begin := filepath.Join(o.copies[o.file(o.note.Now)].app, begins)
	o.mu.Unlock()
	good, _ := os.ReadFile(begin)
	os.WriteFile(begin, []byte("no program ("), 0o755)
	if _, ok := o.Again(t.Context(), o.by, refused); ok {
		t.Error("another try")
	}
	settles("refused", unfit())
	o.starts()
	settles("after a restart", unfit())
	os.WriteFile(begin, good, 0o755)
	o.plays(t.Context())
	settles("though songs play", "")
}

// Nobody has to wait for it, and nothing is fetched for whoever doesn't want it.
func TestCalledOff(t *testing.T) {
	idle = 300 * time.Millisecond
	defer func() { idle = 20 * time.Second }()
	o := open(t)
	o.m.release("2027.01.05", 100*time.Hour, tool("2027.01.05"))
	hang := func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/files/"+release {
			return false
		}
		w.Write([]byte("#!"))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		return true
	}
	o.m.answer = hang
	ctx, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	began := time.Now()
	if _, _, _, err := o.Command(ctx); !errors.Is(err, context.DeadlineExceeded) || time.Since(began) > 250*time.Millisecond {
		t.Errorf("%v after %v", err, time.Since(began))
	}
	if !o.State().Fetched {
		t.Error("it ended with the song")
	}
	if o.rests(); time.Since(began) > 3*time.Second { // nothing came for so long
		t.Errorf("it waited %v", time.Since(began))
	}
	idle = 20 * time.Second
	o.later = time.Hour
	go func() { time.Sleep(200 * time.Millisecond); o.needed.Store(false) }()
	began = time.Now()
	if got := o.runs(t.Context()); got != ErrNone.Error() || time.Since(began) > 5*time.Second {
		t.Errorf("its source was turned off: %s after %v", got, time.Since(began))
	}
	o.m.told()
	o.later = 100 * time.Hour
	for _, off := range []*atomic.Bool{&o.needed, &o.kept} {
		o.needed.Store(true)
		off.Store(false)
		o.plays(t.Context())
		o.runs(t.Context())
		o.rests()
		if all := o.m.told(); len(all) != 0 {
			t.Errorf("asked %v", all)
		}
	}
	if left := o.here(); len(left) != 0 {
		t.Errorf("%v is left", left)
	}
}

// Whatever a power cut left, the next start has one that is whole, and what
// runs isn't disturbed by an update.
func TestWholeAfterAnything(t *testing.T) {
	o := open(t)
	o.m.release("2027.01.05", 100*time.Hour, tool("2027.01.05"))
	o.runs(t.Context())
	o.plays(t.Context())
	o.rests()
	path, args, _, _ := o.Command(t.Context())
	o.later = 25 * time.Hour
	o.m.release("2027.01.09", 100*time.Hour, tool("2027.01.09"))
	o.plays(t.Context())
	o.rests()
	if out, err := exec.Command(path, args...).CombinedOutput(); err != nil || !strings.Contains(string(out), "2027.01.05") {
		t.Errorf("one that was running: %s, %v", out, err)
	}
	if got := o.runs(t.Context()); got != "2027.01.09" {
		t.Fatal(got)
	}
	newest := filepath.Join(o.folder(), "2027.01.09", release)
	whole, _ := os.ReadFile(newest)
	os.WriteFile(newest, whole[:100], 0o600)
	o.starts()
	if got := o.runs(t.Context()); got != "2027.01.05" || len(o.here()) != 1 {
		t.Errorf("half a file: %s, %v", got, o.here())
	}
	os.MkdirAll(filepath.Join(o.folder(), "2027.01.10"), 0o700) // begun
	os.MkdirAll(filepath.Join(o.cache, apps, "x.tmp-1"), 0o700)
	os.WriteFile(o.noteFile(), []byte("{"), 0o600)
	o.starts()
	if copies, _ := os.ReadDir(filepath.Join(o.cache, apps)); len(o.here()) != 0 || len(copies) != 0 {
		t.Errorf("%v, %v", o.here(), copies)
	}
	if got := o.runs(t.Context()); got != "2027.01.09" {
		t.Errorf("a note that can't be read: %s", got)
	}
	o.plays(t.Context())
	o.rests()
	o.note.Looked = time.Now().Add(1000 * time.Hour) // the clock was wrong
	o.save()
	o.starts()
	o.later = 0
	o.m.told()
	o.plays(t.Context())
	if o.rests(); len(o.m.told()) == 0 {
		t.Error("it doesn't look until then")
	}
}

// A release that plays nothing is replaced by the next one, which the makers
// repaired it in: songs that fail go on asking for it.
func TestStuckOnTrial(t *testing.T) {
	for _, first := range []string{"", "2026.12.12"} {
		o := open(t)
		if first != "" {
			o.has(first)
		}
		o.later = 25 * time.Hour
		o.m.release("2027.01.05", 100*time.Hour, tool("2027.01.05"))
		o.plays(t.Context())
		o.rests()
		if first == "" { // the song that fetched it played nothing
			o.note.Trial = true
		}
		if got := o.runs(t.Context()); got != "2027.01.05" || !o.note.Trial {
			t.Fatal(got)
		}
		o.m.release("2027.01.07", time.Hour, tool("2027.01.07"))
		o.later += 2 * time.Hour
		ctx, ok := o.fails(t.Context(), refused)
		if first != "" { // by the one before, first
			if got := o.runs(ctx); !ok || got != first {
				t.Fatalf("%v, %s", ok, got)
			}
			ctx, ok = o.fails(ctx, refused)
		}
		if got := o.runs(ctx); !ok || got != "2027.01.07" {
			t.Errorf("with %q before: %v, %s", first, ok, got)
		}
		o.stop()
	}
}

// What a cleaning program takes away while music plays is fetched again, and
// the computer's own runs meanwhile.
func TestCacheIsDeleted(t *testing.T) {
	// Only its file is, while Afloat is off: the next one doesn't wait for the hour.
	t.Run("off", func(t *testing.T) {
		o := open(t)
		o.later = 25 * time.Hour
		o.m.release("2027.01.05", 100*time.Hour, tool("2027.01.05"))
		o.plays(t.Context())
		o.rests()
		o.runs(t.Context())
		os.Remove(o.file(o.note.Now))
		o.starts()
		if got := o.runs(t.Context()); got != "2027.01.05" {
			t.Errorf("%s runs", got)
		}
	})
	for _, own := range []bool{false, true} {
		o := open(t)
		if own {
			o.has("2026.12.12")
		}
		o.later = 25 * time.Hour
		o.m.release("2027.01.05", 100*time.Hour, tool("2027.01.05"))
		o.plays(t.Context())
		o.rests()
		if got := o.runs(t.Context()); got != "2027.01.05" {
			t.Fatal(got)
		}
		os.RemoveAll(o.cache)
		if s := o.State(); own && (s.Ours || s.Version != "2026.12.12") || !own && s.Here {
			t.Errorf("own %v: %+v", own, s)
		}
		want := "2027.01.05"
		if own {
			want = "2026.12.12"
		}
		if got := o.runs(t.Context()); got != want {
			t.Errorf("own %v: %s runs", own, got)
		}
		o.plays(t.Context())
		o.rests()
		if got := o.runs(t.Context()); got != "2027.01.05" {
			t.Errorf("own %v: then %s", own, got)
		}
		o.stop()
	}
}

// A song that the one before found says nothing of the new one.
func TestTrialByAnother(t *testing.T) {
	o := open(t)
	o.has("2026.12.12")
	o.runs(t.Context()) // looks the next song up
	before := o.by
	o.later = 25 * time.Hour
	o.m.release("2027.01.05", 100*time.Hour, tool("2027.01.05"))
	o.plays(t.Context())
	o.rests()
	o.Played(t.Context(), before)
	if !o.note.Trial {
		t.Fatal("the trial is over")
	}
	if ctx, ok := o.Again(t.Context(), before, refused); !ok || o.runs(ctx) != "2027.01.05" {
		t.Error("where the old one fails the new one isn't tried")
	}
	ctx, ok := o.fails(t.Context(), refused)
	if got := o.runs(ctx); !ok || got != "2026.12.12" {
		t.Errorf("there is no way back: %v, %s", ok, got)
	}
	o.plays(ctx)
	if got := o.runs(t.Context()); got != "2026.12.12" {
		t.Errorf("%s runs", got)
	}
}

// A song doesn't wait for ever for what trickles in.
func TestTrickle(t *testing.T) {
	patience = 300 * time.Millisecond
	defer func() { patience = 2 * time.Minute }()
	o := open(t)
	file := tool("2027.01.05")
	o.m.release("2027.01.05", time.Hour, file)
	o.m.answer = func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/files/"+release) {
			return false
		}
		for part := range slices.Chunk(file, len(file)/1000+1) {
			w.Write(part)
			w.(http.Flusher).Flush()
			time.Sleep(time.Millisecond)
		}
		return true
	}
	begin := time.Now()
	if got := o.runs(t.Context()); got != ErrNone.Error() || time.Since(begin) > 2*time.Second {
		t.Errorf("%s after %v", got, time.Since(begin))
	}
	o.rests()
	if got := o.runs(t.Context()); got != "2027.01.05" {
		t.Errorf("what was fetched meanwhile: %s, %+v, asked %v", got, o.note, o.m.told())
	}
}

// One that keeps none of its own runs what another keeps, and leaves it alone.
func TestLent(t *testing.T) {
	other := open(t)
	other.m.release("2027.01.05", time.Hour, tool("2027.01.05"))
	may := true
	o := &shop{t: t, m: other.m, cache: t.TempDir(), bin: other.bin}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	o.Keeper = Keep(ctx, o.cache, false, func() bool { return false }, slog.New(slog.DiscardHandler))
	o.Lent = func() string {
		if !may {
			return ""
		}
		return other.cache
	}
	if got := o.runs(ctx); got != ErrNone.Error() {
		t.Fatalf("before the other has any: %s", got)
	}
	other.plays(ctx)
	other.rests()
	for range 2 {
		if got := o.runs(ctx); got != "2027.01.05" {
			t.Fatalf("it runs %s", got)
		}
	}
	if _, again := o.fails(ctx, refused); again || len(o.here()) != 0 {
		t.Errorf("tried again: %v, kept: %v", again, o.here())
	}
	other.later = 80 * time.Hour
	other.m.release("2027.01.09", 79*time.Hour, tool("2027.01.09"))
	other.plays(ctx)
	other.rests()
	if got := o.runs(ctx); got != "2027.01.09" {
		t.Errorf("after the other's update: %s", got)
	}
	may = false
	if got := o.runs(ctx); got != ErrNone.Error() {
		t.Errorf("where it may not: %s", got)
	}
	may = true
	o.has("2027.02.01")
	if got := o.runs(ctx); got != "2027.02.01" {
		t.Errorf("the computer's is newer: %s", got)
	}
	os.Remove(filepath.Join(o.bin, "yt-dlp"+paths.Exe))
	path := other.file(other.note.Now)
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho ran something else\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := o.runs(ctx); got != ErrNone.Error() {
		t.Errorf("one that was changed: %s", got)
	}
}

// A probe can finish while the caller connects the keeper to the window.
func TestChangeRegistration(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	k := &Keeper{}
	var calls atomic.Int32
	cb := func() { k.State(); calls.Add(1) }
	k.OnChange(cb)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 10 {
			k.changed()
		}
	}()
	for range 10 {
		k.OnChange(cb)
	}
	<-done
	if calls.Load() != 10 {
		t.Fatalf("%d changes", calls.Load())
	}
}
