package soundcloud

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"afloat/library"
)

// profileOf is somebody with that many playlists of one song each, and one
// like. It notes when it was asked; no says when it refuses.
func profileOf(t *testing.T, lists int, no func(n int) bool) (*Client, *[]time.Time) {
	var ids []string
	for i := range lists {
		ids = append(ids, fmt.Sprintf(`{"id":%d}`, 10+i))
	}
	var times []time.Time
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		times = append(times, time.Now())
		if no != nil && no(len(times)) {
			return idResponse(429, "")
		}
		switch p := r.URL.Path; {
		case p == "/users/7/track_likes":
			return idResponse(200, `{"collection":[{"track":`+track(1, public)+`}]}`)
		case p == "/users/7/playlists_without_albums":
			return idResponse(200, `{"collection":[`+strings.Join(ids, ",")+`]}`)
		case p == "/users/7/playlist_likes":
			return idResponse(200, `{"collection":[]}`)
		case strings.HasPrefix(p, "/playlists/"):
			var id int
			fmt.Sscanf(p, "/playlists/%d", &id)
			return idResponse(200, listJSON(id, public, track(id+1000, public)))
		}
		return idResponse(404, "")
	})
	c.clientID = newID
	return c, &times
}

// Hundreds of requests at once had SoundCloud refuse everything for minutes,
// the music too. A large profile is read slowly, a small one at once.
func TestLargeProfileIsReadGently(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, times := profileOf(t, 300, nil)
		var first time.Duration
		lists := 0
		var far []string
		start := time.Now()
		parts, places, err := c.Library(t.Context(), 7, false, func(p library.Part, places []library.Place) {
			if p.Name == "playlists" {
				if lists++; len(p.Lists) != lists || len(places) != 1 || !p.Fetched.IsZero() {
					t.Errorf("then %d lists, %+v", len(p.Lists), places)
				}
				return
			}
			first = time.Since(start)
			if p.Name != "likes" || len(p.Likes) != 1 || len(places) != 1 || !p.Fetched.IsZero() {
				t.Errorf("first %+v %+v", p, places)
			}
		}, func(what string, at, of int) { far = append(far, fmt.Sprint(what, " ", at, " ", of)) })
		if len(far) != 302 || far[0] != "likes 0 0" || far[1] != "playlists 0 0" || far[2] != "playlists 0 300" || far[301] != "playlists 299 300" {
			t.Errorf("it is told as %d steps, %.4q", len(far), far)
		}
		if err != nil || len(parts) != 2 || len(parts[1].Lists) != 300 || len(places) != 301 || !places[0].Public {
			t.Fatalf("%d parts, %d places, %v", len(parts), len(places), err)
		}
		if lists != 300 {
			t.Errorf("%d lists were shown as they came", lists)
		}
		if first != 0 {
			t.Errorf("the likes come after %v", first)
		}
		for i := range *times {
			if n := i + 60; n < len(*times) && (*times)[n].Sub((*times)[i]) < 30*time.Second {
				t.Fatalf("60 requests within %v, from the %dth", (*times)[n].Sub((*times)[i]), i)
			}
		}
		if took := time.Since(start); took > 6*time.Minute {
			t.Errorf("it takes %v", took)
		}
		start = time.Now()
		c, _ = profileOf(t, 8, nil)
		if _, _, err := c.Library(t.Context(), 7, false, nil, nil); err != nil || time.Since(start) != 0 {
			t.Errorf("a small one takes %v, %v", time.Since(start), err)
		}
	})
}

// SoundCloud asks for quiet in the middle: it is given, and what was read
// isn't thrown away. If it goes on refusing, the reading ends.
func TestReadingWaitsWhenAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, times := profileOf(t, 5, func(n int) bool { return n == 5 || n == 6 })
		parts, _, err := c.Library(t.Context(), 7, false, nil, nil)
		if err != nil || len(parts) != 2 || len(parts[1].Lists) != 5 {
			t.Fatalf("%+v, %v", parts, err)
		}
		if quiet := (*times)[5].Sub((*times)[4]); quiet < 30*time.Second {
			t.Errorf("asked again after %v", quiet)
		}
		for i := 7; i < len(*times); i++ { // and no rush after it
			if (*times)[i].Sub((*times)[i-1]) < time.Second {
				t.Errorf("the %dth came %v after the one before", i+1, (*times)[i].Sub((*times)[i-1]))
			}
		}
		c, times = profileOf(t, 5, func(n int) bool { return n > 4 })
		start := time.Now()
		parts, _, err = c.Library(t.Context(), 7, false, nil, nil)
		if !Limited(err) || !slices.ContainsFunc(parts, func(p library.Part) bool { return p.Name == "likes" }) || len(*times) > 9 || time.Since(start) > 20*time.Minute {
			t.Errorf("%d requests in %v: %+v, %v", len(*times), time.Since(start), parts, err)
		}
		// Who doesn't want it any more doesn't wait.
		c, _ = profileOf(t, 5, func(n int) bool { return n > 4 })
		ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
		defer stop()
		start = time.Now()
		if c.Library(ctx, 7, false, nil, nil); time.Since(start) > 5*time.Second {
			t.Errorf("it went on for %v", time.Since(start))
		}
	})
}

// The quiet after a refusal without a time holds for the next run, too: it
// begins its reading only then. A clock that was set back holds nothing up.
func TestNextRunKeepsTheQuiet(t *testing.T) {
	file := filepath.Join(t.TempDir(), "pace.json")
	synctest.Test(t, func(t *testing.T) {
		c, _ := profileOf(t, 5, func(n int) bool { return n == 3 })
		c.ReadPace(file)
		ctx, stop := context.WithTimeout(t.Context(), 5*time.Second) // it ends in its quiet
		defer stop()
		c.Library(ctx, 7, false, nil, nil)
		next, times := profileOf(t, 5, nil)
		next.ReadPace(file)
		if _, _, err := next.Library(t.Context(), 7, false, nil, nil); err != nil {
			t.Fatal(err)
		}
		if quiet := (*times)[0].Sub(ctxEnd(ctx)); quiet < 35*time.Second || quiet > time.Minute {
			t.Errorf("asked again after %v", quiet)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		raw, _ := json.Marshal(pace{Left: 5, LeftAt: time.Now().Add(time.Hour)})
		os.WriteFile(file, raw, 0o600)
		c, times := profileOf(t, 5, nil)
		c.ReadPace(file)
		start := time.Now()
		if _, _, err := c.Library(t.Context(), 7, false, nil, nil); err != nil || (*times)[0].Sub(start) > time.Minute {
			t.Error("a clock that was set back holds it up", err)
		}
	})
}

func ctxEnd(ctx context.Context) time.Time { at, _ := ctx.Deadline(); return at }

// The clock was hours ahead when SoundCloud asked for quiet, and is right again.
func TestQuietOfAWrongClock(t *testing.T) {
	c, _ := site(t, map[string]string{"/search/tracks?limit=50&q=x": `{"collection":[` + track(1, public) + `]}`})
	file, wrong := filepath.Join(t.TempDir(), "pace.json"), time.Now().Add(5*time.Hour)
	raw, _ := json.Marshal(pace{Quiet: wrong.Add(30 * time.Second), Left: 20, LeftAt: wrong})
	os.WriteFile(file, raw, 0o600)
	c.ReadPace(file)
	got, err := c.Search(t.Context(), "x")
	want(t, got, err, "1")
}
