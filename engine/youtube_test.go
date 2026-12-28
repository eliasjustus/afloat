package engine

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"afloat/internal/patient"
	"afloat/internal/testpath"
)

// youTubeRig plays a YouTube page through a yt-dlp stand-in, which gives the
// whole file, or its pieces when asked for those, and notes what it was asked.
// how is one of ways.
func youTubeRig(t *testing.T, how, direct, pieces string) (r *rig, page string, asked func() []string) {
	page = "https://www.youtube.com/watch?v=aBcDeFgHiJk"
	var log string
	r = newRig(t, func(r *rig, c *Commands) {
		log = filepath.ToSlash(filepath.Join(filepath.Dir(r.tmp), "asked"))
		script := filepath.Join(filepath.Dir(r.tmp), "yt-dlp")
		answer := func(name, protocol string) string {
			return `echo '{"url": "` + r.s.URL + "/" + name + `", "protocol": "` + protocol + `", "duration": 24}'`
		}
		os.WriteFile(script, []byte("#!/bin/sh\ncat >/dev/null\ncase \"$*\" in\n"+
			"*'protocol^=m3u8'*|*protocol=m3u8*) echo pieces >> "+log+"; "+pieces+" "+answer("fm.m3u8", "m3u8_native")+";;\n"+
			"*visionos*) echo file >> "+log+"; "+direct+" "+answer("src.wav", "https")+";;\n"+
			"*) echo any >> "+log+"; "+answer("src.wav", "https")+";;\nesac\n"), 0o700)
		c.Program = func(name string) (string, []string, error) {
			if name == "yt-dlp" {
				return viaShell(script)
			}
			return testpath.FFmpeg, nil, nil
		}
		if c.Lookup = nil; how == addOn {
			throughAddOn(t, c, script)
		}
	})
	return r, page, func() []string {
		all, _ := os.ReadFile(log)
		return strings.Fields(string(all))
	}
}

// refuseFrom refuses the first n addresses' bytes from some place on, as
// YouTube does: the beginning is given, the rest is not.
func (r *rig) refuseFrom(from int64, lookups func() []string, n int) {
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != "/src.wav" || rangeFrom(req) < from || len(lookups()) > n {
			return false
		}
		http.Error(w, "no", http.StatusForbidden)
		return true
	})
}

// A song that YouTube cuts off goes on from a fresh address, and where that
// is cut off too, in pieces: at its place, with nothing left out.
func TestYouTubeCutOff(t *testing.T) { inEachWay(t, youTubeCutOff) }

func youTubeCutOff(t *testing.T, how string) {
	t.Parallel()
	for _, c := range []struct {
		name, want string
		refused    int
		at         time.Duration
	}{
		{"once", "file file", 1, 0},
		{"always", "file file pieces", 100, 0},
		{"always and opened beyond the cut", "file file pieces", 100, 15 * time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, page, asked := youTubeRig(t, how, "", "")
			r.refuseFrom(1<<20, asked, c.refused) // about 6 s
			r.p.Load(Source{Location: page, Duration: 24 * time.Second}, c.at, false)
			r.want(t, Started)
			if e := r.want(t, Ended); e.Err != nil {
				t.Fatalf("it ended with %v", e.Err)
			}
			if got := strings.Join(asked(), " "); got != c.want {
				t.Errorf("asked for %q, want %q", got, c.want)
			}
			if n, want := audible(r.f.heard()), framesAt(24*time.Second-c.at); n < want-sampleRate/2 || n > want+sampleRate/2 {
				t.Errorf("%d frames heard, want about %d", n, want)
			}
		})
	}
}

// Where YouTube names no whole file, the pieces are asked for before
// everything else that yt-dlp knows.
func TestYouTubeWithoutAFile(t *testing.T) { inEachWay(t, youTubeWithoutAFile) }

func youTubeWithoutAFile(t *testing.T, how string) {
	r, page, asked := youTubeRig(t, how, "echo 'ERROR: Requested format is not available' >&2; exit 1;", "")
	r.p.Load(Source{Location: page, Duration: 24 * time.Second}, 0, false)
	r.want(t, Started)
	r.sound(t, 0, sampleRate)
	if got := strings.Join(asked(), " "); got != "file pieces" {
		t.Errorf("asked for %q", got)
	}
}

// Where YouTube names no pieces, a third address of the file may be whole.
func TestYouTubeWithoutPieces(t *testing.T) { inEachWay(t, youTubeWithoutPieces) }

func youTubeWithoutPieces(t *testing.T, how string) {
	r, page, asked := youTubeRig(t, how, "", "echo 'ERROR: Requested format is not available' >&2; exit 1;")
	r.refuseFrom(1<<20, asked, 3) // the lookup for pieces is the third
	r.p.Load(Source{Location: page, Duration: 24 * time.Second}, 0, false)
	r.want(t, Started)
	if e := r.want(t, Ended); e.Err != nil {
		t.Fatalf("it ended with %v", e.Err)
	}
	if got := strings.Join(asked(), " "); got != "file file pieces file" {
		t.Errorf("asked for %q", got)
	}
}

// The way to the pieces takes recoveries of its own: one piece that is refused
// right after it doesn't end the song.
func TestYouTubePieceRefusedAfterTheSwitch(t *testing.T) {
	inEachWay(t, youTubePieceRefusedAfterTheSwitch)
}

func youTubePieceRefusedAfterTheSwitch(t *testing.T, how string) {
	r, page, asked := youTubeRig(t, how, "", "")
	var once atomic.Bool
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		file := req.URL.Path == "/src.wav" && rangeFrom(req) >= 1<<20
		if !file && (path.Ext(req.URL.Path) == ".m3u8" || req.URL.Path == "/src.wav" || once.Swap(true)) {
			return false
		}
		http.Error(w, "no", http.StatusForbidden)
		return true
	})
	r.p.Load(Source{Location: page, Duration: 24 * time.Second}, 0, false)
	r.want(t, Started)
	if e := r.want(t, Ended); e.Err != nil {
		t.Fatalf("it ended with %v", e.Err)
	}
	if got := strings.Join(asked(), " "); got != "file file pieces pieces" {
		t.Errorf("asked for %q", got)
	}
	if n := r.f.heard(); audible(n) < framesAt(23500*time.Millisecond) || audible(n) > framesAt(24500*time.Millisecond) {
		t.Errorf("%d frames heard", audible(n))
	}
}

// A page that may be asked for no more is let go at once, whatever it was
// fetched for: the yt-dlp that runs ends, and no other way is tried.
func TestPageThatIsLetGo(t *testing.T) { inEachWay(t, pageThatIsLetGo) }

func pageThatIsLetGo(t *testing.T, how string) {
	t.Parallel()
	for _, what := range []string{"look-ahead", "look-ahead of the song before", "open", "peaks"} {
		t.Run(what, func(t *testing.T) {
			r, page, asked := youTubeRig(t, how, "exec sleep 20;", "")
			may, stop := context.WithCancel(t.Context())
			defer stop()
			var limits atomic.Int32
			r.b.cmds.Within = func(ctx context.Context, p string) context.Context {
				if p != page {
					return ctx
				}
				its, end := context.WithCancel(ctx)
				first := limits.Add(1) == 1
				context.AfterFunc(may, func() {
					if first { // a limit within this one would end before it
						time.Sleep(200 * time.Millisecond)
					}
					end()
				})
				return its
			}
			over := make(chan error, 1)
			switch what {
			case "look-ahead of the song before":
				gen := r.p.Load(Source{Location: filepath.Join(fixtures(t), "src.wav"), Duration: 24 * time.Second}, 0, false)
				r.want(t, Started)
				if !r.p.LookAhead(gen, page) {
					t.Fatal("look-ahead refused")
				}
			case "open":
				r.p.Load(Source{Location: page}, 0, false)
			case "peaks":
				go func() { _, err := r.p.Peaks(t.Context(), Source{Location: page}, 10); over <- err }()
			default:
				r.b.LookAhead(page)
			}
			await(t, "yt-dlp", func() bool { return len(asked()) == 1 })
			if how != addOn && ownRunning.Load() == 0 {
				t.Fatal("it doesn't run")
			}
			if what == "look-ahead of the song before" {
				r.p.Load(Source{Location: filepath.Join(fixtures(t), "short.wav"), Duration: 3 * time.Second}, 0, true)
				r.want(t, Started)
			}
			stop()
			await(t, "its end", func() bool {
				r.b.lookMu.Lock()
				defer r.b.lookMu.Unlock()
				return r.b.look == nil || r.b.look.cancel == nil
			})
			if what == "open" {
				if e := r.want(t, Failed); e.Err == nil {
					t.Error("it goes on opening")
				}
			}
			if what == "peaks" {
				select {
				case err := <-over:
					if err == nil {
						t.Error("it was read all the same")
					}
				case <-patient.Context(t, 3*time.Second).Done():
					t.Error("it is read on")
				}
			}
			time.Sleep(300 * time.Millisecond)
			if got := asked(); len(got) != 1 {
				t.Errorf("asked %v", got)
			}
			if what == "look-ahead" { // it wasn't a failure: once it may be asked again, it is
				r.b.cmds.Within = nil
				r.b.LookAhead(page)
				await(t, "another look", func() bool { return len(asked()) == 2 })
			}
		})
	}
}

// Where yt-dlp finds nothing, or nothing that gives sound, an opening is tried
// once more with another one, if there is any, and whoever keeps them hears
// which of them played.
func TestAnotherYTDL(t *testing.T) {
	t.Parallel()
	type other struct{}
	for name, first := range map[string]string{"finds nothing": "echo 'ERROR: Requested format is not available' >&2; exit 1", "no sound": `echo '{"url": "%s/gone.wav", "protocol": "https", "duration": 24}'`} {
		for _, better := range []bool{true, false} {
			t.Run(name, func(t *testing.T) {
				var played, again atomic.Int32
				r := newRig(t, func(r *rig, c *Commands) {
					dir := filepath.Dir(r.tmp)
					says := func(name, what string) string {
						file := filepath.Join(dir, name)
						os.WriteFile(file, []byte("#!/bin/sh\ncat >/dev/null\n"+strings.ReplaceAll(what, "%s", r.s.URL)+"\n"), 0o700)
						return file
					}
					old, new := says("old", first), says("new", `echo '{"url": "%s/src.wav", "protocol": "https", "duration": 24}'`)
					if !better {
						new = old
					}
					c.YTDL = func(ctx context.Context) (string, []string, string, error) {
						name, by := old, "old"
						if ctx.Value(other{}) != nil {
							name, by = new, "new"
						}
						path, args, err := viaShell(name)
						return path, args, by, err
					}
					c.Again = func(ctx context.Context, by string, failed error) (context.Context, bool) {
						second := ctx.Value(other{}) != nil
						if failed == nil || by != map[bool]string{false: "old", true: "new"}[second] {
							t.Errorf("asked again after %v by %s", failed, by)
						}
						if second {
							return ctx, false
						}
						again.Add(1)
						return context.WithValue(ctx, other{}, true), true
					}
					c.Played = func(ctx context.Context, by string) {
						if ctx.Value(other{}) == nil || by != "new" {
							t.Errorf("%q is said to play", by)
						}
						played.Add(1)
					}
					c.Lookup = nil
				})
				r.p.Load(Source{Location: "https://www.youtube.com/watch?v=aBcDeFgHiJk", Duration: 24 * time.Second}, 0, false)
				if better {
					r.want(t, Started)
				} else {
					r.want(t, Failed)
				}
				if want := map[bool]int32{true: 1}[better]; again.Load() != 1 || played.Load() != want {
					t.Errorf("asked %d times, played %d", again.Load(), played.Load())
				}
			})
		}
	}
}

// Where no yt-dlp is, the song has waited for one: another way to ask it
// doesn't wait anew.
func TestNoYTDLIsWaitedForOnce(t *testing.T) {
	var waits atomic.Int32
	r := newRig(t, func(r *rig, c *Commands) {
		c.YTDL = func(ctx context.Context) (string, []string, string, error) {
			waits.Add(1)
			return "", nil, "", errors.New("none")
		}
		c.Lookup = nil
	})
	r.p.Load(Source{Location: "https://www.youtube.com/watch?v=aBcDeFgHiJk", Duration: 24 * time.Second}, 0, false)
	r.want(t, Failed)
	if waits.Load() != 1 {
		t.Errorf("waited %d times", waits.Load())
	}
}
