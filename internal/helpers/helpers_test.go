package helpers

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"afloat/engine"
	"afloat/internal/ytdlp"
	"afloat/library"
	"afloat/soundcloud"
	"afloat/source"
	"afloat/youtube"
)

// streams is SoundCloud as f answers for it.
func streams(f func(page string) (source.Stream, error)) []source.Source {
	return []source.Source{{ID: library.SoundCloud, Takes: soundcloud.Link, Stream: func(_ context.Context, w source.Want) (source.Stream, error) { return f(w.Address) }}}
}

func look(find func(context.Context, engine.Want) (engine.Found, error), page string) (string, bool, time.Duration, error) {
	got, err := find(context.Background(), engine.Want{Page: page})
	return got.URL, got.HLS, got.Length, err
}

func TestLookup(t *testing.T) {
	var locked, asked []string
	refused := errors.New("refused")
	find := lookup(streams(func(page string) (source.Stream, error) {
		asked = append(asked, page)
		switch filepath.Base(page) {
		case "locked":
			return source.Stream{}, soundcloud.ErrLocked
		case "odd":
			return source.Stream{}, soundcloud.ErrNotUnderstood
		case "refused":
			return source.Stream{}, refused
		}
		return source.Stream{URL: "https://media.invalid/x", HLS: true, Length: time.Minute}, nil
	}), func(page string, excerpt bool) { locked = append(locked, page) }, slog.New(slog.DiscardHandler))
	const site = "https://soundcloud.com/a/"
	if u, hls, length, err := look(find, site+"b"); err != nil || u != "https://media.invalid/x" || !hls || length != time.Minute {
		t.Errorf("%q %v %v %v", u, hls, length, err)
	}
	for page, want := range map[string]error{site + "locked": soundcloud.ErrLocked, site + "odd": engine.ErrLookupNotUnderstood, site + "refused": refused,
		"https://www.youtube.com/watch?v=abcdefghij1": engine.ErrLookupNotUnderstood} {
		if _, _, _, err := look(find, page); !errors.Is(err, want) {
			t.Errorf("%s: %v", page, err)
		}
	}
	// Whose page it is is settled first: another source that says so, too, isn't asked.
	other := source.Source{ID: "other", Takes: func(string) bool { return true }, Stream: func(context.Context, source.Want) (source.Stream, error) {
		return source.Stream{URL: "https://other.invalid"}, nil
	}}
	find = lookup([]source.Source{{ID: library.File}, {ID: library.YouTube, Takes: youtube.Link}, other}, nil, slog.New(slog.DiscardHandler))
	if u, _, _, err := look(find, "https://www.youtube.com/watch?v=abcdefghij1"); !errors.Is(err, engine.ErrLookupNotUnderstood) {
		t.Errorf("another source answered for YouTube: %q %v", u, err)
	}
	other.Stream = nil
	find = lookup([]source.Source{other}, nil, slog.New(slog.DiscardHandler))
	if _, _, _, err := look(find, "https://other.example/a"); err == nil || errors.Is(err, engine.ErrLookupNotUnderstood) {
		t.Errorf("a page of a source from outside is left to yt-dlp: %v", err)
	}
	// One that is turned off isn't asked, nor yt-dlp for it.
	off := source.Switched(source.Source{ID: library.YouTube, Name: "YouTube", Takes: youtube.Link})
	find = lookup([]source.Source{off}, nil, slog.New(slog.DiscardHandler))
	for _, on := range []bool{false, true} {
		off.Switch.Set(on)
		if _, _, _, err := look(find, "https://www.youtube.com/watch?v=abcdefghij1"); source.Has(err, source.Off) == on || errors.Is(err, engine.ErrLookupNotUnderstood) != on {
			t.Errorf("on %v: %v", on, err)
		}
		for page, may := range map[string]bool{"https://www.youtube.com/watch?v=abcdefghij1": on, "https://soundcloud.com/a/b": true, "/a.mp3": true} {
			if (within([]source.Source{off})(t.Context(), page).Err() == nil) != may {
				t.Errorf("on %v: %s", on, page)
			}
		}
	}
	if len(locked) != 1 || locked[0] != site+"locked" || len(asked) != 4 {
		t.Errorf("told of %v, asked for %v", locked, asked)
	}
}

// A song that its source lends goes to the engine as lent, with its length.
func TestLookupOfALentSong(t *testing.T) {
	find := lookup(streams(func(string) (source.Stream, error) {
		return source.Stream{Length: time.Minute, Lend: func(context.Context) (string, func() error, error) { return "http://127.0.0.1:1/x", nil, nil }}, nil
	}), func(string, bool) {}, slog.New(slog.DiscardHandler))
	got, err := find(t.Context(), engine.Want{Page: "https://soundcloud.com/a/b"})
	if err != nil || got.Relay == nil || got.Length != time.Minute {
		t.Fatalf("%+v, %v", got, err)
	}
	if address, _, err := got.Relay(t.Context()); address != "http://127.0.0.1:1/x" || err != nil {
		t.Fatalf("%q, %v", address, err)
	}
}

// An excerpt isn't given for the song, except to whoever asks once more.
func TestLookupOfAnExcerpt(t *testing.T) {
	var told []string
	find := lookup(streams(func(page string) (source.Stream, error) {
		return source.Stream{URL: "https://media.invalid/x", Length: 30 * time.Second, Excerpt: !strings.HasSuffix(page, "/whole")}, nil
	}), func(page string, excerpt bool) { told = append(told, fmt.Sprint(page, " ", excerpt)) }, slog.New(slog.DiscardHandler))
	const site = "https://soundcloud.com/a/"
	if _, _, _, err := look(find, site+"whole"); err != nil {
		t.Error(err)
	}
	if u, _, _, err := look(find, site+"part"); !errors.Is(err, source.ErrExcerpt) || u != "" {
		t.Errorf("%q, %v", u, err)
	}
	if u, _, _, err := look(find, site+"part"); err != nil || u == "" {
		t.Errorf("%q, %v", u, err)
	}
	if !slices.Equal(told, []string{site + "part true"}) {
		t.Errorf("told %q", told)
	}
}

func TestLoudnessIsKept(t *testing.T) {
	file, log := filepath.Join(t.TempDir(), "loudness.json"), slog.New(slog.DiscardHandler)
	l := openLoudness(file, log)
	l.measured("a", -8.26)
	if v, ok := openLoudness(file, log).known("a"); !ok || v != -8.3 {
		t.Errorf("%v %v", v, ok)
	}
	os.WriteFile(file, []byte(`{"a":1e9,"b":`), 0o600)
	l = openLoudness(file, log)
	if _, ok := l.known("a"); ok {
		t.Error("a level that can't be is used")
	}
	l.measured("b", -5)
	levels := fmt.Sprintf(`{"%s":-100,"%s":20,"%s":-12}`, mark("low"), mark("high"), mark("valid"))
	if err := os.WriteFile(file, []byte(levels), 0600); err != nil {
		t.Fatal(err)
	}
	l = openLoudness(file, log)
	for _, page := range []string{"low", "high", "valid"} {
		if _, ok := l.known(page); ok != (page == "valid") {
			t.Errorf("loudness for %s: known %v", page, ok)
		}
	}
	os.WriteFile(file, []byte(`null`), 0o600)
	openLoudness(file, log).measured("c", -5)
}

// An address can hold the secret of a private song: none is kept, and those
// kept before go, with what was measured staying.
func TestLoudnessKeepsNoAddress(t *testing.T) {
	file, log := filepath.Join(t.TempDir(), "loudness.json"), slog.New(slog.DiscardHandler)
	const page = "https://soundcloud.com/someone/unreleased/s-Invented"
	os.WriteFile(file, []byte(`{"`+page+`":-8.3,"/music/a.flac":-9}`), 0o600)
	l := openLoudness(file, log)
	for range 2 {
		raw, _ := os.ReadFile(file)
		if strings.Contains(string(raw), "/") || strings.Contains(string(raw), "Invented") {
			t.Fatalf("%s", raw)
		}
		if v, ok := l.known(page); !ok || v != -8.3 {
			t.Fatal(v, ok)
		}
		if v, ok := l.known("/music/a.flac"); !ok || v != -9 {
			t.Fatal(v, ok)
		}
		l.measured("https://soundcloud.com/someone/other/s-Invented", -5)
		l = openLoudness(file, log)
	}
}

// A cleaning program may delete the cache while Afloat runs: files play on.
func TestDeletedCacheIsMadeAgain(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("no ffmpeg")
	}
	cache, song := filepath.Join(t.TempDir(), "cache"), filepath.Join(t.TempDir(), "song.wav")
	const rate, seconds = 8000, 2
	wav := []byte("RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x01\x00")
	wav = binary.LittleEndian.AppendUint32(wav, rate)
	wav = binary.LittleEndian.AppendUint32(wav, 2*rate)
	wav = append(wav, "\x02\x00\x10\x00data"...)
	wav = binary.LittleEndian.AppendUint32(wav, 2*rate*seconds)
	wav = append(wav, make([]byte, 2*rate*seconds)...)
	binary.LittleEndian.PutUint32(wav[4:], uint32(len(wav)-8))
	if err := os.WriteFile(song, wav, 0o600); err != nil {
		t.Fatal(err)
	}
	stop, err := SetUp(cache, ytdlp.Keep(t.Context(), cache, false, func() bool { return false }, slog.New(slog.DiscardHandler)), nil, nil, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stop(); engine.SetCommands(engine.Commands{}) })
	sound := engine.Open()
	for _, when := range []string{"before", "after"} {
		if _, err := sound.Peaks(t.Context(), song, seconds*time.Second, 10); err != nil {
			t.Errorf("%s the cache was deleted: %v", when, err)
		}
		if err := os.RemoveAll(cache); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDropsAreKept(t *testing.T) {
	file, log := filepath.Join(t.TempDir(), "drops.json"), slog.New(slog.DiscardHandler)
	const page = "https://soundcloud.com/someone/unreleased/s-Invented"
	want := []engine.Drop{{At: 30500 * time.Millisecond, Hard: .75}, {At: 91 * time.Second, Hard: 1}}
	d := openDrops(file, log)
	if _, ok := d.known(page, 0); ok {
		t.Error("known before it was found")
	}
	d.found(page, 180*time.Second, want)
	d.found("none", 0, nil)
	d = openDrops(file, log)
	for _, long := range []time.Duration{0, 180 * time.Second, 181 * time.Second} {
		if got, ok := d.known(page, long); !ok || !slices.Equal(got, want) {
			t.Errorf("%v: %v %v", long, got, ok)
		}
	}
	if got, ok := d.known(page, 30*time.Second); ok {
		t.Errorf("an excerpt has the drops of its song: %v", got)
	}
	if got, ok := d.known("none", time.Minute); !ok || len(got) != 0 { // or it would be looked for each time
		t.Errorf("%v %v", got, ok)
	}
	if raw, _ := os.ReadFile(file); strings.Contains(string(raw), "/") || strings.Contains(string(raw), "Invented") {
		t.Errorf("an address is kept: %s", raw)
	}
	for _, odd := range []string{`{"drops":[[-1,1]]}`, `{"drops":[[5,1],[4,1]]}`, `{"drops":[[5,0]]}`, `{"drops":[[5,2]]}`, `{"drops":[[1e300,1]]}`, `{"drops":[[5]]}`, `{"drops":5}`, "{}", "null", "5", "[]"} {
		os.WriteFile(file, []byte(`{"`+mark(page)+`":`+odd+`}`), 0o600)
		if got, ok := openDrops(file, log).known(page, 0); ok {
			t.Errorf("%s is taken for %v", odd, got)
		}
	}
	for _, broken := range []string{"null", "{", `{"a":5}`} {
		os.WriteFile(file, []byte(broken), 0o600)
		d := openDrops(file, log)
		d.found(page, 0, want)
		if _, ok := d.known(page, 0); !ok {
			t.Errorf("after %s nothing is kept", broken)
		}
	}
}
