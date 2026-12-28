package engine

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"afloat/internal/testpath"
)

// opened waits until what is poised is ready, and says whether it has sound.
func (r *rig) opened(t *testing.T) bool {
	t.Helper()
	r.b.poiseMu.Lock()
	p := r.b.poise
	r.b.poiseMu.Unlock()
	if p == nil {
		return false
	}
	select {
	case <-p.ready:
	case <-time.After(10 * time.Second):
		t.Fatal("it is never opened")
	}
	r.b.poiseMu.Lock()
	defer r.b.poiseMu.Unlock()
	return p.t != nil
}

// A song that was pointed at sounds from its first sample, seeks and ends as
// any other, and nothing is asked for again: what it needs is there.
func TestPoisedPlaysAtOnce(t *testing.T) {
	for _, name := range []string{"src.wav", "fm.m3u8"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, nil)
			src := r.source(name, 24*time.Second)
			r.p.Poise(src)
			r.p.Poise(src) // the hand still rests there
			if !r.opened(t) {
				t.Fatal("it has no sound")
			}
			if r.f != nil && r.f.count() > 0 {
				t.Fatal("something plays though nobody asked")
			}
			decoders := func() int { r.mu.Lock(); defer r.mu.Unlock(); return len(r.programs) }
			gen := r.p.Load(src, 0, false)
			r.want(t, Started)
			r.sound(t, 0, sampleRate/10)
			if n := decoders(); n != 1 {
				t.Fatalf("%d decoders for one song", n)
			}
			r.seek(t, gen, 10*time.Second)
			if n := r.lookupCount(); n != 1 {
				t.Fatalf("%d lookups, want 1", n)
			}
			// Going back to it asks for nothing twice either.
			r.p.Load(r.source("short.wav", 3*time.Second), 0, false)
			r.want(t, Started)
			r.p.Load(src, 0, false)
			r.want(t, Started)
			if n := r.lookupCount(); n != 2 {
				t.Fatalf("%d lookups after going back, want 2", n)
			}
		})
	}
}

// A press that comes while it is still being opened waits for that.
func TestPoisedJoined(t *testing.T) {
	r := newRig(t, nil)
	src := r.source("src.wav", 24*time.Second)
	gate := make(chan struct{})
	r.mu.Lock()
	r.gate = gate
	r.mu.Unlock()
	r.p.Poise(src)
	await(t, "the decoder", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.programs) == 1 })
	r.p.Load(src, 0, false)
	time.Sleep(50 * time.Millisecond)
	close(gate)
	r.want(t, Started)
	r.sound(t, 0, sampleRate/10)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lookups != 1 || len(r.programs) != 1 {
		t.Fatalf("%d lookups and %d decoders, want one each", r.lookups, len(r.programs))
	}
}

// Only one stands ready, for a while, and none after its source was turned off.
// Whatever is let go leaves nothing running.
func TestPoisedLetGo(t *testing.T) {
	r := newRig(t, nil)
	may, stop := context.WithCancel(context.Background())
	r.b.cmds.Within = func(ctx context.Context, _ string) context.Context {
		its, end := context.WithCancel(ctx)
		context.AfterFunc(may, end)
		return its
	}
	all := func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.released == len(r.pids) }
	one, two := r.source("src.wav", 24*time.Second), r.source("short.wav", 3*time.Second)
	r.p.Poise(one)
	if !r.opened(t) {
		t.Fatal("it has no sound")
	}
	r.p.Poise(two)
	if !r.opened(t) {
		t.Fatal("the second has no sound")
	}
	r.mu.Lock()
	if r.released != 1 {
		t.Errorf("%d of 2 decoders ended, want the first", r.released)
	}
	r.mu.Unlock()
	r.p.Poise(Source{})
	await(t, "the second's end", all)

	r.p.Poise(one)
	if !r.opened(t) {
		t.Fatal("it has no sound the second time")
	}
	stop()
	await(t, "the end of what may be asked no more", all)
	if r.b.recall(one.Location) != nil {
		t.Error("its address is still used")
	}
	r.p.Load(one, 0, false)
	if e := r.want(t, Failed); e.Err == nil {
		t.Error("it plays though its source is off")
	}
}

// A decoder that can't be ended, as on a drive that dies, keeps no other song
// from sounding, and as long as it is there none more is opened ahead.
func TestPoisedBehindOneThatStays(t *testing.T) {
	r := newRig(t, nil)
	src, other := r.source("src.wav", 24*time.Second), r.source("short.wav", 3*time.Second)
	stays := &poised{page: "stays", ready: make(chan struct{}), taken: make(chan struct{}), gone: make(chan struct{})}
	stays.ctx, stays.cancel = context.WithCancel(context.Background())
	r.b.poiseMu.Lock()
	r.b.poise = stays
	r.b.poiseMu.Unlock()
	gone := sync.OnceFunc(func() { close(stays.gone) })
	t.Cleanup(gone) // before the rig's own end
	r.p.Poise(other)
	r.p.Poise(src)
	r.p.Load(src, 0, false)
	r.want(t, Started)
	r.sound(t, 0, sampleRate/10)
	r.p.Poise(other)
	if r.opened(t) {
		t.Error("one more is opened ahead")
	}
	gone()
	await(t, "the end of the wait", func() bool { r.b.poiseMu.Lock(); defer r.b.poiseMu.Unlock(); return r.b.poise == nil })
	r.p.Poise(other)
	if !r.opened(t) {
		t.Error("after it none is opened ahead any more")
	}
}

// One that fails says nothing, and a press finds out itself. Pointing at many
// songs asks for no more than some of them.
func TestPoisedAsksLittle(t *testing.T) {
	r := newRig(t, nil)
	r.p.Poise(Source{Location: pagePrefix + "none"})
	if r.opened(t) {
		t.Fatal("it found what isn't there")
	}
	r.p.Load(Source{Location: pagePrefix + "none"}, 0, false)
	r.want(t, Failed)
	if n := r.lookupCount(); n != 2 {
		t.Fatalf("%d lookups, want 2", n)
	}
	for i := range 3 * poiseLookups {
		r.p.Poise(Source{Location: pagePrefix + "none" + string(rune('a'+i))})
		r.opened(t)
	}
	if n := r.lookupCount(); n != poiseLookups+1 {
		t.Fatalf("%d lookups, want %d", n, poiseLookups+1)
	}
	r.load("src.wav", 0, false) // what is asked for always goes out
	r.want(t, Started)
}

// Those near it are looked up, not opened: a press on one opens at once from
// that, also while it is still under way.
func TestPoisedNear(t *testing.T) {
	hold := make(chan struct{})
	r := newRig(t, func(r *rig, c *Commands) {
		was := c.Lookup
		c.Lookup = func(ctx context.Context, w Want) (Found, error) {
			if w.Page == pagePrefix+"short.wav" && r.b.recall(pagePrefix+"src.wav") == nil {
				t.Error("one near it went before the one pointed at")
			}
			if w.Page == pagePrefix+"fm.m3u8" {
				select {
				case <-hold:
				case <-ctx.Done():
					return Found{}, ctx.Err()
				}
			}
			return was(ctx, w)
		}
	})
	one, two, three := r.source("src.wav", 24*time.Second), r.source("short.wav", 3*time.Second), r.source("fm.m3u8", 24*time.Second)
	looking := func(page string) func() bool {
		return func() bool {
			r.b.poiseMu.Lock()
			defer r.b.poiseMu.Unlock()
			return r.b.near != nil && r.b.near.page == page
		}
	}
	r.p.Poise(one, two.Location, three.Location)
	await(t, "the third", looking(three.Location))
	r.mu.Lock()
	if r.lookups != 2 || len(r.programs) != 1 {
		t.Errorf("%d lookups and %d decoders, want 2 and 1", r.lookups, len(r.programs))
	}
	r.mu.Unlock()
	r.p.Poise(two, three.Location) // the hand moves on; what is under way goes on
	if !r.opened(t) || r.lookupCount() != 2 {
		t.Errorf("%d lookups for one that was near, want none more than 2", r.lookupCount())
	}
	r.p.Load(three, 0, false)
	time.Sleep(50 * time.Millisecond)
	close(hold)
	r.want(t, Started)
	if n := r.lookupCount(); n != 3 {
		t.Errorf("%d lookups for three songs", n)
	}
}

// Many near ones leave enough for the one that is pointed at.
func TestPoisedNearAsksLess(t *testing.T) {
	r := newRig(t, nil)
	var near []string
	for i := range 3 * poiseLookups {
		near = append(near, pagePrefix+"none"+string(rune('a'+i)))
	}
	r.p.Poise(Source{}, near...)
	await(t, "their end", func() bool { r.b.poiseMu.Lock(); defer r.b.poiseMu.Unlock(); return r.b.near == nil })
	if n := r.lookupCount(); n != nearLookups {
		t.Fatalf("%d lookups, want %d", n, nearLookups)
	}
	r.p.Poise(r.source("src.wav", 24*time.Second))
	if !r.opened(t) {
		t.Error("the one pointed at isn't opened")
	}
}

// A song that broke off is looked up afresh when it is opened again, as its
// address may be why, also when it only ended much too early.
func TestBrokenOffIsLookedUpAgain(t *testing.T) {
	r := newRig(t, nil)
	src := r.source("short.wav", 60*time.Second) // three seconds of a minute
	r.length = 60 * time.Second
	r.p.Load(src, 0, false)
	r.want(t, Started)
	r.want(t, Ended)
	if r.b.recall(src.Location) != nil {
		t.Error("its address is still used")
	}
}

// Once a source asks for quiet, only what is asked for goes out.
func TestPoisedKeepsQuiet(t *testing.T) {
	r := newRig(t, func(r *rig, c *Commands) {
		was := c.Lookup
		c.Lookup = func(ctx context.Context, w Want) (Found, error) {
			if w.Early != (w.Page == pagePrefix+"many") {
				t.Errorf("%s: early %v", w.Page, w.Early)
			}
			if w.Early {
				was(ctx, w)
				return Found{}, errors.New("ERROR: [youtube] x: Sign in to confirm you're not a bot.")
			}
			return was(ctx, w)
		}
	})
	r.p.Poise(Source{Location: pagePrefix + "many"})
	r.opened(t)
	src := r.source("src.wav", 24*time.Second)
	r.p.Poise(src)
	if r.opened(t) || r.lookupCount() != 1 {
		t.Fatalf("%d lookups, want none after it asked for quiet", r.lookupCount()-1)
	}
	r.p.Load(src, 0, false)
	r.want(t, Started)
}

// A remembered address that isn't good any more is looked up again.
func TestRememberedAddressGone(t *testing.T) {
	r := newRig(t, nil)
	r.load("src.wav", 0, false)
	r.want(t, Started)
	r.b.recentMu.Lock()
	bad := &source{address: r.s.URL + "/nothing-there"}
	r.b.recent[pagePrefix+"src.wav"].src = bad
	r.b.recentMu.Unlock()
	r.load("src.wav", 0, false)
	r.want(t, Started)
	r.sound(t, 0, sampleRate/10)
	if n := r.lookupCount(); n != 2 {
		t.Fatalf("%d lookups, want 2", n)
	}
}

// For a song that nobody asked for yt-dlp runs once, whatever comes of it. A
// press then tries every way.
func TestPoisedAsksOnce(t *testing.T) {
	inEachWay(t, func(t *testing.T, how string) {
		var log string
		r := newRig(t, func(r *rig, c *Commands) {
			dir := t.TempDir()
			log = filepath.ToSlash(filepath.Join(dir, "runs"))
			script := filepath.Join(dir, "yt-dlp")
			os.WriteFile(script, []byte("#!/bin/sh\necho run >> "+log+"\necho 'ERROR: HTTP Error 403: Forbidden' >&2\nexit 1\n"), 0o700)
			c.Program = func(name string) (string, []string, error) {
				if name == "yt-dlp" {
					return viaShell(script)
				}
				return testpath.FFmpeg, nil, nil
			}
			c.Lookup = nil
			if how == addOn {
				throughAddOn(t, c, script)
			}
		})
		runs := func() int { raw, _ := os.ReadFile(log); return strings.Count(string(raw), "run") }
		src := Source{Location: "https://www.youtube.com/watch?v=abcdefghij1"}
		r.p.Poise(src)
		if r.opened(t) || runs() != 1 {
			t.Fatalf("%d runs, want 1", runs())
		}
		r.p.Load(src, 0, false)
		r.want(t, Failed)
		if n := runs(); n != 4 {
			t.Errorf("%d runs after a press, want 3 more", n)
		}
	})
}

// Also where every address is refused, and asked for afresh, no more goes out
// than some questions, and none once a source wants quiet, whoever asked.
func TestPoisedRefused(t *testing.T) {
	for _, quiet := range []bool{false, true} {
		t.Run(map[bool]string{false: "refused", true: "then quiet"}[quiet], func(t *testing.T) {
			r := newRig(t, func(r *rig, c *Commands) {
				was := c.Lookup
				c.Lookup = func(ctx context.Context, w Want) (Found, error) {
					found, err := was(ctx, w)
					if quiet && r.lookupCount() > 1 {
						return Found{}, errors.New("yt-dlp: it failed: HTTP error 429")
					}
					return found, err
				}
			})
			r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
				w.WriteHeader(http.StatusForbidden)
				return true
			})
			for i := range poiseLookups {
				page := pagePrefix + "refused" + string(rune('a'+i))
				r.mu.Lock()
				r.pages[page] = "src.wav"
				r.mu.Unlock()
				r.p.Poise(Source{Location: page})
				if r.opened(t) {
					t.Fatal("it has sound")
				}
			}
			want := poiseLookups
			if quiet {
				want = 2
			}
			if n := r.lookupCount(); n != want {
				t.Errorf("%d lookups, want %d", n, want)
			}
		})
	}
}

// A press that is told to be quiet counts for what nobody asked for, too.
func TestPressKeepsQuiet(t *testing.T) {
	r := newRig(t, func(r *rig, c *Commands) {
		was := c.Lookup
		c.Lookup = func(ctx context.Context, w Want) (Found, error) {
			if found, err := was(ctx, w); w.Page != pagePrefix+"many" {
				return found, err
			}
			return Found{}, errors.New("yt-dlp: it failed: HTTP error 429")
		}
	})
	r.p.Load(Source{Location: pagePrefix + "many"}, 0, false)
	r.want(t, Failed)
	n := r.lookupCount()
	r.p.Poise(r.source("src.wav", 24*time.Second))
	if r.opened(t) || r.lookupCount() != n {
		t.Errorf("%d lookups more, want none", r.lookupCount()-n)
	}
}

// Whoever wants a song never waits for another that is only pointed at, and
// one that lies beside itself opens, too.
func TestPoisedKeepsNobodyWaiting(t *testing.T) {
	hold := func(r *rig, c *Commands) { // src.wav is never found
		was := c.Lookup
		c.Lookup = func(ctx context.Context, w Want) (Found, error) {
			if w.Page == pagePrefix+"src.wav" {
				<-ctx.Done()
				return Found{}, ctx.Err()
			}
			return was(ctx, w)
		}
	}
	t.Run("pressed", func(t *testing.T) {
		r := newRig(t, hold)
		below := r.source("short.wav", 3*time.Second)
		r.p.Poise(r.source("src.wav", 24*time.Second), below.Location)
		await(t, "the one near it", func() bool { r.b.poiseMu.Lock(); defer r.b.poiseMu.Unlock(); return r.b.near != nil })
		r.p.Load(below, 0, false)
		r.want(t, Started)
	})
	t.Run("next in the queue", func(t *testing.T) {
		r := newRig(t, hold)
		gen := r.p.Load(r.source("short.wav", 3*time.Second), 0, false)
		r.want(t, Started)
		next := r.source("fm.m3u8", 24*time.Second)
		r.p.Poise(r.source("src.wav", 24*time.Second), next.Location)
		r.p.Prepare(&Plan{Gen: gen, Entry: 1, Src: next})
		r.want(t, Advanced)
	})
	for name, file := range map[string]bool{"twice, from a service": false, "twice, a file": true} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, nil)
			src := r.source("src.wav", 24*time.Second)
			if file {
				src.Location = filepath.Join(fix.dir, "src.wav")
			}
			r.p.Poise(src, src.Location, r.source("short.wav", 3*time.Second).Location)
			if !r.opened(t) {
				t.Fatal("it isn't opened")
			}
			r.p.Load(src, 0, false)
			r.want(t, Started)
		})
	}
}

// Quiet is kept whoever asks for it, and at what: the server with the songs,
// or yt-dlp's first try though the next one finds the song.
func TestPoisedQuietFromAnyone(t *testing.T) {
	more := func(t *testing.T, r *rig, asked func() int) {
		t.Helper()
		was := asked()
		for i := range 4 {
			r.p.Poise(Source{Location: "https://www.youtube.com/watch?v=abcdefghi" + string(rune('a'+i))})
			r.opened(t)
		}
		if n := asked() - was; n != 0 {
			t.Errorf("%d lookups after it asked for quiet", n)
		}
	}
	for _, pressed := range []bool{false, true} {
		t.Run(map[bool]string{false: "its songs, pointed at", true: "its songs, pressed"}[pressed], func(t *testing.T) {
			r := newRig(t, nil)
			r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
				w.WriteHeader(http.StatusTooManyRequests)
				return true
			})
			src := r.source("src.wav", 24*time.Second)
			if pressed {
				r.p.Load(src, 0, false)
				r.want(t, Failed)
			} else if r.p.Poise(src); r.opened(t) || r.lookupCount() != 1 {
				t.Errorf("%d lookups, want 1", r.lookupCount())
			}
			more(t, r, r.lookupCount)
		})
	}
	inEachWay(t, func(t *testing.T, how string) {
		var log string
		r := newRig(t, func(r *rig, c *Commands) {
			dir := t.TempDir()
			log = filepath.ToSlash(filepath.Join(dir, "runs"))
			script := filepath.Join(dir, "yt-dlp")
			answer := `{"url": "` + r.s.URL + `/src.wav", "protocol": "https", "duration": 24, "http_headers": {}, "cookies": ""}`
			os.WriteFile(script, []byte("#!/bin/sh\necho run >> "+log+"\n[ $(wc -l < "+log+") = 1 ] && { echo 'ERROR: HTTP Error 429: Too Many Requests' >&2; exit 1; }\necho '"+answer+"'\n"), 0o700)
			c.Program = func(name string) (string, []string, error) {
				if name == "yt-dlp" {
					return viaShell(script)
				}
				return testpath.FFmpeg, nil, nil
			}
			c.Lookup = nil
			if how == addOn {
				throughAddOn(t, c, script)
			}
		})
		r.p.Load(Source{Location: "https://www.youtube.com/watch?v=abcdefghij1"}, 0, false)
		r.want(t, Started)
		more(t, r, func() int { raw, _ := os.ReadFile(log); return strings.Count(string(raw), "run") })
	})
}
