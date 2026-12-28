package soundcloud

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"afloat/library"
	"afloat/signin"
)

// account answers as site does, but only to who shows the value good, and
// says how often each value was shown.
func account(t *testing.T, good string, answers map[string]string) (*Client, map[string]int) {
	t.Helper()
	shown := map[string]int{}
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if !apiOrigin(r.URL) || q.Get("client_id") != newID || r.Header.Get("Cookie") != "" || strings.Contains(r.URL.String(), "invented-") {
			t.Errorf("unexpected request to %s%s", r.URL.Host, r.URL.Path)
		}
		access := strings.TrimPrefix(r.Header.Get("Authorization"), "OAuth ")
		if shown[access]++; access != good {
			return idResponse(401, "")
		}
		q.Del("client_id")
		what := r.URL.Path
		if len(q) > 0 {
			what += "?" + q.Encode()
		}
		if body, ok := answers[what]; ok {
			return idResponse(200, body)
		}
		return idResponse(404, "")
	})
	c.clientID = newID
	c.Access = func(_ context.Context, refused string) (string, error) {
		if refused == "" {
			return "invented-old", nil
		}
		return good, nil
	}
	return c, shown
}

const none200 = `{"collection":[]}`

func mine() map[string]string {
	const mix = "soundcloud:system-playlists:your-moods:7:1"
	return map[string]string{
		"/me":                            `{"kind":"user","id":7,"username":"Someone"}`,
		"/users/7/track_likes?limit=200": `{"collection":[{"track":` + track(1, public) + `},{"track":` + track(2, hiddenSong) + `}]}`,
		"/users/7/playlists_without_albums?limit=200": `{"collection":[{"id":10,"secret_token":"s-List"},{"id":11}]}`,
		"/users/7/playlist_likes?limit=200":           none200,
		"/playlists/10?secret_token=s-List":           listJSON(10, `,"sharing":"private","secret_token":"s-List"`, track(3, public)+`,{"id":4}`),
		"/playlists/11":                               listJSON(11, public, track(3, public)),
		"/tracks?ids=4":                               "[" + track(4, hiddenSong) + "]",
		"/mixed-selections?limit=200":                 `{"collection":[{"urn":"soundcloud:selections:charts","items":{"collection":[{"urn":"soundcloud:system-playlists:x:1"}]}},{"urn":"soundcloud:selections:your-moods","items":{"collection":[{"urn":"` + mix + `"},{"urn":"` + mix + `"},{"urn":"soundcloud:playlists:5"}]}}]}`,
		"/system-playlists/" + mix:                    `{"kind":"system-playlist","id":"` + mix + `","title":"Mood","permalink_url":"https://soundcloud.com/discover/sets/your-moods::7:1","tracks":[` + track(5, public) + `]}`,
	}
}

// The account's own reading has what is private, as such, and what SoundCloud
// puts together. A value that isn't taken is renewed once.
func TestSignedInReading(t *testing.T) {
	c, shown := account(t, "invented-new", mine())
	var private []string
	c.Private = func(k library.Key) { private = append(private, k.ID()) }
	var far []string
	parts, places, err := c.Library(t.Context(), 7, true, nil, func(what string, at, of int) { far = append(far, fmt.Sprint(what, " ", at, " ", of)) })
	if got := strings.Join(far, ", "); got != "likes 0 0, playlists 0 0, playlists 0 2, playlists 1 2, mixes 0 0, mixes 0 1" {
		t.Errorf("it is told as %s", got)
	}
	if err != nil || len(parts) != 3 {
		t.Fatalf("%+v, %v", parts, err)
	}
	if shown["invented-new"] == 0 || shown[""] != 0 {
		t.Errorf("shown: %v", shown)
	}
	for _, p := range parts {
		if !p.SignedIn {
			t.Errorf("%s isn't known as the account's", p.Name)
		}
	}
	if likes := parts[0].Likes; len(likes) != 2 {
		t.Errorf("likes %+v", likes)
	}
	lists := parts[1].Lists
	if len(lists) != 2 || !lists[0].Private || lists[1].Private || !slices.Equal(lists[0].Songs, []library.Key{"soundcloud:3", "soundcloud:4"}) || !strings.HasSuffix(lists[0].Address, "/s-List") {
		t.Errorf("lists %+v", lists)
	}
	if mixes := parts[2].Lists; len(mixes) != 1 || mixes[0].Kind != "mix" || mixes[0].Private || len(mixes[0].Songs) != 1 {
		t.Errorf("mixes %+v", mixes)
	}
	for _, p := range places {
		if want := p.Key.ID() != "2" && p.Key.ID() != "4"; p.Public != want {
			t.Errorf("song %s: public is %v", p.Key.ID(), p.Public)
		}
	}
	if slices.Sort(private); !slices.Equal(private, []string{"2", "4"}) {
		t.Errorf("private are %v", private)
	}
}

// One list can stand in several groups. Where the first has no room for it, the next one brings it.
func TestMixInTwoGroups(t *testing.T) {
	answers := mine()
	var named []string
	for i := range 13 {
		name := fmt.Sprint("soundcloud:system-playlists:x:", i)
		named = append(named, `{"urn":"`+name+`"}`)
		answers["/system-playlists/"+name] = fmt.Sprintf(`{"kind":"system-playlist","id":"%s","title":"Mix %d","tracks":[%s]}`, name, i, track(5, public))
	}
	group := func(word string, lists []string) string {
		return `{"urn":"soundcloud:selections:` + word + `","items":{"collection":[` + strings.Join(lists, ",") + `]}}`
	}
	answers["/mixed-selections?limit=200"] = `{"collection":[` + group("made-for-you", named) + "," + group("liked-by", named[11:]) + `]}`
	c, _ := account(t, "invented-new", answers)
	last := ""
	parts, _, err := c.Library(t.Context(), 7, true, nil, func(what string, at, of int) { last = fmt.Sprint(what, " ", at, " ", of) })
	if err != nil || len(parts) != 3 {
		t.Fatalf("%+v, %v", parts, err)
	}
	if lists := parts[2].Lists; len(lists) != 13 || lists[12].Kind != "pick" || lists[12].Title != "Mix 12" {
		t.Errorf("%d lists: %+v", len(lists), lists)
	}
	if last != "mixes 12 13" {
		t.Errorf("at the end it is told as %s", last)
	}
}

// A song is private in all of the reading once one answer says so, also where
// an earlier one called it public.
func TestSignedInPrivateAnywhere(t *testing.T) {
	answers := mine()
	answers["/playlists/11"] = listJSON(11, public, track(1, hiddenSong))
	c, _ := account(t, "invented-old", answers)
	_, places, err := c.Library(t.Context(), 7, true, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range places {
		if p.Key == "soundcloud:1" && p.Public {
			t.Errorf("a private song may be named: %+v", p)
		}
	}
}

func TestAnotherAccountIsNotRead(t *testing.T) {
	c, _ := account(t, "invented-old", mine())
	if parts, places, err := c.Library(t.Context(), 8, true, nil, nil); !errors.Is(err, ErrOther) || len(parts)+len(places) != 0 {
		t.Errorf("%v, %v", parts, err)
	}
	c.Access = func(context.Context, string) (string, error) { return "", errors.New("ended") }
	if parts, _, err := c.Library(t.Context(), 7, true, nil, nil); !errors.Is(err, ErrSignIn) || len(parts) != 0 {
		t.Errorf("%v, %v", parts, err)
	}
	c, shown := account(t, "invented-new", mine())
	c.Access = func(_ context.Context, refused string) (string, error) { return "invented-old" + refused, nil }
	if _, _, err := c.Library(t.Context(), 7, true, nil, nil); !errors.Is(err, ErrSignIn) || len(shown) != 2 {
		t.Errorf("%v after %v", err, shown)
	}
	if c.clientID != newID {
		t.Error("the client id was blamed")
	}
}

func TestMe(t *testing.T) {
	for body, want := range map[string]string{
		`{"kind":"user","id":7,"username":" Someone "}`: "Someone", `{"id":7,"permalink":"some-one"}`: "some-one", `{"id":7}`: "account 7",
		`{"kind":"track","id":7}`: "", `{"id":0,"username":"x"}`: "", `null`: "", `[]`: "",
	} {
		c, _ := account(t, "invented-x", map[string]string{"/me": body})
		id, name, err := c.Me(t.Context(), "invented-x")
		if name != want || (err == nil) != (want != "") || err == nil && id != 7 {
			t.Errorf("%s: %d %q %v", body, id, name, err)
		}
	}
	c, _ := account(t, "invented-x", nil)
	if _, _, err := c.Me(t.Context(), "invented-y"); !errors.Is(err, ErrSignIn) {
		t.Error(err)
	}
}

// Public music plays whatever becomes of the sign-in.
// An old client id is refused with 403 too: a song that only the account may
// hear plays with the next one, still as the account.
func TestStreamWithAnOldID(t *testing.T) {
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		switch {
		case r.URL.Path == "/":
			return idResponse(200, `<script src="https://soundcloud.com/id.js"></script>`)
		case !apiOrigin(r.URL):
			return idResponse(200, `client_id:"`+newID+`"`)
		case r.URL.Query().Get("client_id") != newID:
			return idResponse(403, "")
		case r.Header.Get("Authorization") != "OAuth invented-a":
			return idResponse(404, "")
		case r.URL.Path == "/resolve":
			return idResponse(200, trackJSON(nil, offer("mp3_1_0", "progressive", "sq", false)))
		}
		return idResponse(200, `{"url":"https://cf-media.sndcdn.com/x.mp3"}`)
	})
	c.clientID, c.Access = oldID, func(_ context.Context, refused string) (string, error) {
		if refused != "" {
			t.Error("a pair is spent for a client id")
		}
		return "invented-a", nil
	}
	if got, err := c.Stream(t.Context(), "https://soundcloud.com/someone/song", "", nil); err != nil || got.URL == "" {
		t.Errorf("%+v, %v", got, err)
	}
}

func TestStreamWithoutTheSignIn(t *testing.T) { synctest.Test(t, streamWithoutTheSignIn) }

func streamWithoutTheSignIn(t *testing.T) {
	refusal := map[string]int{"forbidden": 403}
	for name, access := range map[string]func(context.Context, string) (string, error){
		"refused twice": func(_ context.Context, refused string) (string, error) {
			return "invented-" + refused[min(len(refused), 9):] + "x", nil
		},
		"forbidden": func(_ context.Context, refused string) (string, error) {
			if refused != "" {
				t.Error("a pair is spent for a song that isn't for this account")
			}
			return "invented-a", nil
		},
		"ended": func(context.Context, string) (string, error) { return "", errors.New("ended") },
		"ends": func(_ context.Context, refused string) (string, error) {
			return map[string]string{"": "invented-a"}[refused], nil
		},
		"late": func(ctx context.Context, _ string) (string, error) { <-ctx.Done(); return "", ctx.Err() },
	} {
		var shown []string
		c := idClient(t, func(r *http.Request) (*http.Response, error) {
			a := strings.TrimPrefix(r.Header.Get("Authorization"), "OAuth ")
			if apiOrigin(r.URL) {
				shown = append(shown, a)
			} else if a != "" {
				t.Errorf("%s: shown to %s", name, r.URL.Host)
			}
			switch {
			case a != "":
				return idResponse(cmp.Or(refusal[name], 401), "")
			case r.URL.Path == "/resolve":
				return idResponse(200, trackJSON(nil, offer("mp3_1_0", "progressive", "sq", false)))
			}
			return idResponse(200, `{"url":"https://cf-media.sndcdn.com/x.mp3"}`)
		})
		c.clientID, c.Access = newID, access
		start := time.Now()
		if got, err := c.Stream(t.Context(), "https://soundcloud.com/someone/song", "", nil); err != nil || got.URL == "" {
			t.Errorf("%s: %+v, %v after %q", name, got, err, shown)
		}
		if len(shown) > 4 || time.Since(start) > signInWait+time.Second {
			t.Errorf("%s: %q in %v", name, shown, time.Since(start))
		}
	}
}

// Without a connection the sign-in can't be renewed. That is no refusal of it.
func TestSignInCantBeRenewedNow(t *testing.T) {
	c, _ := account(t, "invented-new", mine())
	c.Access = func(context.Context, string) (string, error) { return "", signin.ErrRenewal }
	if _, _, err := c.Library(t.Context(), 7, true, nil, nil); errors.Is(err, ErrSignIn) || !Passing(err) {
		t.Errorf("%v", err)
	}
}

// Where none of the lists that SoundCloud put together can be read, they aren't gone.
func TestNoMixCouldBeRead(t *testing.T) {
	answers := mine()
	for k := range answers {
		if strings.HasPrefix(k, "/system-playlists/") {
			answers[k] = `{"kind":"system-playlist"}`
		}
	}
	c, _ := account(t, "invented-new", answers)
	parts, _, err := c.Library(t.Context(), 7, true, nil, nil)
	if err == nil || slices.ContainsFunc(parts, func(p library.Part) bool { return p.Name == "together" }) {
		t.Errorf("given as if there were none: %+v, %v", parts, err)
	}
}
