package engine

import (
	"bytes"
	"context"
	"math/rand/v2"
	"net/http"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// The first whole answer stops partway into the requested bytes. The
// second breaks even earlier, in the prefix the decoder has already had
// or never wanted. Neither the file nor a byte-range piece may rewind.
func TestRetryInSkippedPrefix(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 8192)
	for _, kind := range []string{"file", "piece", "unbounded"} {
		for _, last := range []string{"whole", "range", "cut", "short", "exact", "one more"} {
			t.Run(kind+"/"+last, func(t *testing.T) {
				s := newStand(t, t.TempDir())
				b := &backend{client: s.Client()}
				src := &source{address: s.URL}
				from, end := 0, len(data)
				if kind == "unbounded" {
					src.hls = true
					src.pieces = []piece{{address: s.URL, n: -1}}
				} else if kind == "piece" {
					from, end = 8192, len(data)-4096
					src.hls = true
					src.pieces = []piece{{address: s.URL, off: int64(from), n: int64(end - from)}}
				}
				rng := rand.New(rand.NewPCG(42, 17))
				for range 5 {
					cut := 40000 + rng.IntN(60000)
					prefix := rng.IntN(cut)
					var requests atomic.Int32
					s.setHook(func(w http.ResponseWriter, r *http.Request) bool {
						n := requests.Add(1)
						want := cut
						if n == 1 {
							want = from
						}
						if n == 4 && last == "one more" {
							want++
						}
						if got := rangeFrom(r); got != int64(want) {
							t.Errorf("request %d from %d, want %d", n, got, want)
						}
						if n > 2 && last == "range" {
							http.ServeContent(w, r, "track", time.Time{}, bytes.NewReader(data))
							return true
						}
						length := len(data)
						if n == 2 && (last == "short" || last == "exact" || last == "one more") {
							length = prefix
						}
						if n == 3 && (last == "exact" || last == "one more") {
							length = cut
							if last == "one more" {
								length++
							}
						}
						w.Header().Set("Content-Length", strconv.Itoa(length))
						switch {
						case n == 1:
							w.Write(data[:cut])
						case n == 2 || last == "cut":
							w.Write(data[:prefix])
						default:
							w.Write(data[:length])
						}
						return true
					})
					tr := &track{b: b, src: src}
					var got bytes.Buffer
					err := tr.feed(t.Context(), &got, 0, make(chan time.Duration, 1))
					want := data[from:end]
					if last == "cut" {
						if err == nil || requests.Load() != 4 {
							t.Fatalf("retries did not stop with an error after four requests: %d, %v", requests.Load(), err)
						}
						want = data[from:cut]
					} else {
						attempts := int32(3)
						if last == "exact" || last == "one more" {
							attempts++
						}
						if err != nil || requests.Load() != attempts {
							t.Fatalf("recovery took %d requests: %v", requests.Load(), err)
						}
					}
					if !bytes.Equal(got.Bytes(), want) {
						t.Fatalf("decoder got %d bytes, want the exact %d bytes from %d", got.Len(), len(want), from)
					}
				}
			})
		}
	}
}

// A named lookup is refused, then the native one supplies the sound.
// Neither a fresh start nor preparation credits the old address. A seek
// takes the new address too, without announcing another opening.
func TestRefreshChangesProvider(t *testing.T) {
	for _, action := range []string{"play", "prepare", "seek"} {
		t.Run(action, func(t *testing.T) {
			var lookups atomic.Int32
			var played []string
			r := newRig(t, func(r *rig, c *Commands) {
				c.Lookup = func(context.Context, Want) (Found, error) {
					if lookups.Add(1) == 1 {
						return Found{URL: r.s.URL + "/old", By: "old"}, nil
					}
					return Found{URL: r.s.URL + "/src.wav"}, nil
				}
				c.Played = func(_ context.Context, by string) { played = append(played, by) }
			})
			r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
				if req.URL.Path != "/old" {
					return false
				}
				if action == "seek" && req.Header.Get("Range") != "bytes=0-9" {
					http.ServeFile(w, req, filepath.Join(fix.dir, "src.wav"))
				} else {
					http.Error(w, "gone", http.StatusForbidden)
				}
				return true
			})
			const length = 24 * time.Second
			const page = pagePrefix + "track"
			if action == "prepare" {
				r.p.Load(Source{Location: filepath.Join(fix.dir, "src.wav"), Duration: length}, 0, true)
				r.want(t, Started)
				if err := r.b.Preload(t.Context(), page, length, r.b.BeginPreload()); err != nil {
					t.Fatal(err)
				}
			} else {
				gen := r.p.Load(Source{Location: page, Duration: length}, 0, true)
				r.want(t, Started)
				if action == "seek" {
					r.seek(t, gen, 5*time.Second)
					if at, _ := r.b.PositionAndDuration(); at != 5*time.Second {
						t.Fatalf("seek landed at %v", at)
					}
				}
			}
			if lookups.Load() != 2 || (action == "seek" && (len(played) != 1 || played[0] != "old")) || (action != "seek" && len(played) != 0) {
				t.Fatalf("looked up %d times, credited %v", lookups.Load(), played)
			}
		})
	}
}
