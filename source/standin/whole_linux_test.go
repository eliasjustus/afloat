package standin

import (
	"context"
	"encoding/pem"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"afloat/engine"
	"afloat/files"
	"afloat/internal/helpers"
	"afloat/internal/ytdlp"
	"afloat/player"
	"afloat/source"
	"afloat/state"
)

func TestMain(m *testing.M) {
	if how := os.Getenv("AFLOAT_STANDIN"); how != "" {
		Run(how)
		return
	}
	os.Exit(m.Run())
}

// A source outside, through everything but the window: found, played, gone on
// from, saved, gone and back; and one that fails beside a file of the song.
// It runs in a process of its own, whose sound goes nowhere, much faster than
// it is heard, and which trusts
// the test's certificate.
func TestWhole(t *testing.T) {
	if os.Getenv("AFLOAT_WHOLE") == "" {
		dir := t.TempDir()
		for _, song := range []string{"a", "b"} {
			if out, err := exec.Command("ffmpeg", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "sine=duration=1800:sample_rate=8000", "-metadata", "title=Song "+song,
				"-metadata", "artist=Nobody", filepath.Join(dir, song+".flac")).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		}
		s := httptest.NewTLSServer(http.StripPrefix("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.ServeFile(w, r, filepath.Join(dir, filepath.Base(r.URL.Path)+".flac"))
		})))
		defer s.Close()
		os.WriteFile(dir+"/ca.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: s.Certificate().Raw}), 0o600)
		os.WriteFile(dir+"/alsa.conf", []byte("pcm.!default { type null }\nctl.!default { type null }\n"), 0o600)
		self, _ := os.Executable()
		c := exec.Command(self, "-test.run=^TestWhole$", "-test.v")
		c.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + dir, "TMPDIR=" + dir, "XDG_RUNTIME_DIR=" + dir, "ALSA_CONFIG_PATH=" + dir + "/alsa.conf", "SSL_CERT_FILE=" + dir + "/ca.pem",
			"AFLOAT_WHOLE=" + dir, "AFLOAT_STANDIN_MEDIA=" + s.URL, "AFLOAT_STANDIN_LONG=1800"}
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	dir := os.Getenv("AFLOAT_WHOLE")
	dirs := state.Dirs{State: dir + "/state", Cache: dir + "/cache"}

	d := start(t, dirs, "well")
	d.want("Song a", "search", "song")
	d.want("", "autoplay", "on")
	d.want("Song a", "play", "https://standin.example/a")
	d.await("Song a", "Stand-in")
	d.await("Song b", "Stand-in") // what plays next at the same source
	d.want("", "like")
	d.want("", "pause")
	d.want("All", "search", "https://standin.example/l")
	d.end()

	d = start(t, dirs, "")
	d.want("Song b", "likes")
	d.want("Song b", "queue")
	d.want("", "autoplay", "off")
	d.ask("play", "1")
	d.await("Could not play, standin isn't here: Song", "standin (not here)")
	d.end()

	d = start(t, dirs, "well")
	d.want("Song b", "likes")
	d.want("", "queue")
	d.want("", "play", "2")
	d.await("Song b", "Stand-in")
	d.end()

	// The song is also a file: that plays, whatever the source does.
	for _, how := range []string{"", "hangs", "crashes", "rubbish"} {
		os.RemoveAll(dirs.State)
		d := start(t, dirs, "well")
		d.want("", "autoplay", "off") // to nowhere, songs are over in a moment
		d.want("Song a", "play", "https://standin.example/a")
		d.want("Song a", "search", dir+"/a.flac")
		d.end()
		d = start(t, dirs, how)
		d.want("Song a", "queue")
		began := time.Now()
		d.want("", "play", "1")
		d.await("Song a", "file")
		if took := time.Since(began); took > 10*time.Second {
			t.Errorf("%q: %v until it played", how, took)
		}
		d.end()
	}
	next(t, dirs, dir+"/b.flac")
}

// next is the song that a failing source's is followed by, a file.
func next(t *testing.T, dirs state.Dirs, file string) {
	for _, how := range []string{"hangs", "crashes", "rubbish", "endless", "busy"} {
		os.RemoveAll(dirs.State)
		d := start(t, dirs, "well")
		d.want("", "autoplay", "off")
		d.want("Song a", "play", "https://standin.example/a")
		d.want("", "add", file)
		d.want("", "pause")
		d.end()
		d = start(t, dirs, how)
		if how == "busy" {
			d.ask("search", "song") // from then on it wants its quiet
		}
		began := time.Now()
		d.want("Song a", "queue")
		d.ask("play", "1")
		d.await("Song b", "file")
		if took := time.Since(began); took > 10*time.Second {
			t.Errorf("%q: %v until the next song played", how, took)
		}
		d.end()
	}
}

type afloat struct {
	t       *testing.T
	c       *player.Control
	outside *source.Program
	end     func()
}

// start is what serve.go does, without what the test has no use for.
func start(t *testing.T, dirs state.Dirs, how string) *afloat {
	t.Helper()
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	set, err := state.LoadSettings(dirs, player.UsualSettings())
	if err != nil {
		t.Fatal(err)
	}
	lib, err := dirs.LoadLibrary()
	if err != nil {
		t.Fatal(err)
	}
	queue, offset, err := dirs.LoadQueue(lib)
	if err != nil {
		t.Fatal(err)
	}
	all := []source.Source{files.Source()}
	d := &afloat{t: t}
	if how != "" {
		d.outside = &source.Program{Wait: 3 * time.Second, Command: func() *exec.Cmd {
			c := exec.Command(os.Args[0])
			c.Env = append(os.Environ(), "AFLOAT_STANDIN="+how)
			return c
		}}
		s, err := d.outside.Load(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, s)
	}
	os.MkdirAll(dirs.State, 0o700)
	os.MkdirAll(dirs.Cache, 0o700)
	clean, err := helpers.SetUp(dirs.Cache, ytdlp.Keep(t.Context(), dirs.Cache, false, func() bool { return false }, log), all, func(string, bool) {}, log)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	loop := player.NewLoop()
	var p *player.Player
	sound := engine.New(engine.Open(), func(ev engine.Event) { loop.Post(func() { p.Event(ev) }) })
	from := player.Sources{All: all, Files: files.Here(), Peaks: sound.Peaks}
	writer := state.NewWriter(log)
	where := map[string]string{"queue": dirs.QueueFile(), "library": dirs.LibraryFile(), "settings": dirs.SettingsFile()}
	p = player.New(ctx, sound, from, lib, queue, offset, loop.Post, func(part string, raw []byte) { writer.Save(where[part], raw) }, log)
	d.c = player.NewControl(p, loop, from, sound, set, writer.Err, log)
	quit, over := make(chan struct{}), make(chan struct{})
	go func() { loop.Run(quit, p.Busy, p.Tick, d.c.EndTurn); close(over) }()
	go d.c.Keep(ctx)
	d.end = func() {
		close(quit)
		<-over
		p.Close()
		if err := writer.Close(); err != nil {
			t.Error(err)
		}
		stop()
		if n := engine.WaitCommands(3 * time.Second); n != 0 {
			t.Error("helpers left:", n)
		}
		if d.outside != nil {
			d.outside.Close()
		}
		clean()
	}
	return d
}

func (d *afloat) ask(words ...string) string {
	got, err := d.c.Do(d.t.Context(), "/", words)
	if err != nil {
		return "error: " + err.Error()
	}
	return got
}

func (d *afloat) want(part string, words ...string) {
	d.t.Helper()
	if got := d.ask(words...); !strings.Contains(got, part) || strings.HasPrefix(got, "error") {
		d.t.Fatalf("%v: %q, want %q", words, got, part)
	}
}

// await waits until the status holds all of that.
func (d *afloat) await(parts ...string) {
	d.t.Helper()
	got := ""
	for range 400 {
		got = d.ask("status")
		all := true
		for _, p := range parts {
			all = all && strings.Contains(got, p)
		}
		if all {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	d.t.Fatalf("%q, want %q", got, parts)
}
