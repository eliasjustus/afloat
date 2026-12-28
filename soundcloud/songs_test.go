package soundcloud

import (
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
)

// site answers requests to the API by path and query, and notes them.
func site(t *testing.T, answers map[string]string) (*Client, *[]string) {
	t.Helper()
	var asked []string
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if !apiOrigin(r.URL) || q.Get("client_id") != newID || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected request to %s%s", r.URL.Host, r.URL.Path)
		}
		q.Del("client_id")
		what := r.URL.Path
		if len(q) > 0 {
			what += "?" + q.Encode()
		}
		asked = append(asked, what)
		if body, ok := answers[what]; ok {
			return idResponse(200, body)
		}
		return idResponse(404, "")
	})
	c.clientID = newID
	return c, &asked
}

func track(id int, more string) string {
	return fmt.Sprintf(`{"kind":"track","id":%d,"title":"Song %d","full_duration":%d,"duration":30000,"permalink_url":"https://soundcloud.com/someone/t%d",
 "user":{"username":"Someone","avatar_url":"https://i1.sndcdn.com/avatar-large.jpg"}%s}`, id, id, 100000+id, id, more)
}

const public = `,"sharing":"public"`

func keys(places []library.Place) (out []string) {
	for _, p := range places {
		out = append(out, p.Key.ID())
	}
	return out
}

func want(t *testing.T, places []library.Place, err error, ids ...string) {
	t.Helper()
	if got := keys(places); err != nil || !slices.Equal(got, ids) {
		t.Fatalf("got %v, %v; want %v", got, err, ids)
	}
}

func TestSongIsReadWhole(t *testing.T) {
	c, _ := site(t, map[string]string{"/search/tracks?limit=50&q=blue+song": `{"collection":[` +
		track(1, public+`,"artwork_url":"https://i1.sndcdn.com/a-large.jpg","waveform_url":"https://wave.sndcdn.com/x.json"`) + "," +
		track(2, `,"policy":"SNIP"`+public) + "," + track(3, `,"policy":"BLOCK"`+public) + "," + track(4, `,"streamable":false`+public) + "," +
		track(5, "") + "," + track(1, public) + `,{"id":"x"},{"id":6},7,null,` + track(8, public+`,"title":["no name"]`) + `]}`})
	got, err := c.Search(t.Context(), "blue song")
	want(t, got, err, "1", "2", "3", "4", "5")
	if p := got[0]; p.Title != "Song 1" || p.Artist != "Someone" || p.Length != 100001*time.Millisecond || !p.Public || !p.Whole() ||
		p.Address != "https://soundcloud.com/someone/t1" || p.Cover != "https://i1.sndcdn.com/a-t500x500.jpg" || p.Waveform == "" {
		t.Errorf("%+v", p)
	}
	if !got[1].Preview || !got[2].Blocked || !got[3].Blocked || got[1].Cover != "https://i1.sndcdn.com/avatar-t500x500.jpg" {
		t.Errorf("limits or cover not seen: %+v", got[1:4])
	}
	if got[4].Public {
		t.Error("called public although SoundCloud doesn't say so")
	}
	if n := len(library.New().Put(got...)); n != 5 {
		t.Errorf("the library takes %d of 5", n)
	}
}

// What SoundCloud calls private anywhere isn't asked for and doesn't appear,
// however it says so.
func TestPrivateSongsStayOut(t *testing.T) {
	for name, more := range map[string]string{
		"sharing": `,"sharing":"private"`, "no sharing": `,"sharing":null`, "secret": public + `,"secret_token":"s-Invented"`,
		"odd secret": public + `,"secret_token":["x"]`, "secret page": public + `,"permalink_url":"https://soundcloud.com/someone/t2/s-Invented"`,
		"elsewhere": public + `,"permalink_url":"https://example.invalid/a/b"`,
	} {
		c, asked := site(t, map[string]string{
			"/search/tracks?limit=50&q=x": `{"collection":[` + track(1, public) + "," + track(2, public) + "," + track(2, more) + `]}`,
			"/tracks?ids=3":               `[` + track(3, more) + `]`, // only the song itself says so
			"/users/7/track_likes?limit=200": `{"collection":[{"track":{"id":3}},{"track":` + track(2, more) + `},{"track":{"id":2}},{"track":` +
				track(1, public) + `}]}`,
		})
		got, err := c.Search(t.Context(), "x")
		want(t, got, err, "1")
		_, got, err = c.Likes(t.Context(), 7)
		want(t, got, err, "1")
		if slices.ContainsFunc(*asked, func(a string) bool { return strings.Contains(a, "ids=") && strings.Contains(a, "2") }) {
			t.Errorf("%s: asked for a private song: %v", name, *asked)
		}
	}
}

func TestLikesKeepTheirOrderAndDates(t *testing.T) {
	c, asked := site(t, map[string]string{
		"/users/7/track_likes?limit=200": `{"next_href":"https://api-v2.soundcloud.com/users/7/track_likes?offset=x&limit=200&client_id=old","collection":[
 {"created_at":"2030-01-05T00:00:00Z","track":` + track(1, public) + `},{"created_at":"2030-01-04T00:00:00Z","track":{"id":2}},{"track":{"id":3}},{"kind":"playlist"}]}`,
		"/users/7/track_likes?limit=200&offset=x": `{"collection":[{"created_at":"2030-01-01T00:00:00Z","track":{"id":4}},{"created_at":"2030-01-01T00:00:00Z","track":{"id":5}}]}`,
		"/tracks?ids=2%2C3%2C4%2C5":               `[` + track(4, public) + "," + track(3, public) + "," + track(2, public) + `]`, // 5 is gone
	})
	then := time.Now().AddDate(10, 0, 0) // whatever the clock of this computer says
	part, places, err := c.Likes(t.Context(), 7)
	want(t, places, err, "1", "2", "3", "4")
	if len(*asked) != 3 || part.Name != "likes" || part.Fetched.IsZero() || part.Fetched.After(then) {
		t.Fatalf("%v, %+v", *asked, part)
	}
	for i := 1; i < len(part.Likes); i++ {
		if part.Likes[i].At.After(part.Likes[i-1].At) {
			t.Fatalf("not the newest first: %v", part.Likes)
		}
	}
	l := library.New()
	l.Mirror(library.SoundCloud, 7, []library.Part{part}, places)
	var order []string
	for _, k := range l.Likes() {
		order = append(order, k.Key.ID())
	}
	if !slices.Equal(order, []string{"1", "2", "3", "4"}) {
		t.Fatalf("in the library: %v", order)
	}
}

func TestPlaylistsAreReadWhole(t *testing.T) {
	c, asked := site(t, map[string]string{
		"/users/7/playlists_without_albums?limit=200": `{"collection":[` + listJSON(10, public, "") + "," + listJSON(11, `,"sharing":"private"`, "") + `,{"id":12}]}`,
		"/users/7/playlist_likes?limit=200":           `{"collection":[{"playlist":{"id":10}},{"playlist":{"id":13}},{"playlist":{"id":14}}]}`,
		"/playlists/10":                               listJSON(10, public, track(1, public)+`,{"id":2},{"id":2},{"id":1}`),
		"/playlists/13":                               listJSON(13, `,"sharing":"private"`, track(3, public)),
		"/playlists/14":                               listJSON(14, public, ""),
		"/tracks?ids=2":                               `[` + track(2, public) + `]`,
	})
	part, places, err := c.Playlists(t.Context(), 7)
	want(t, places, err, "1", "2", "2", "1")
	if len(part.Lists) != 2 || part.Lists[0].ID != "soundcloud:10" || part.Lists[0].Title != "List 10" || len(part.Lists[0].Songs) != 4 ||
		part.Lists[1].ID != "soundcloud:14" || part.Lists[0].Address != "https://soundcloud.com/someone/sets/l10" {
		t.Fatalf("%+v", part.Lists)
	}
	if slices.Contains(*asked, "/playlists/11") {
		t.Error("asked for a private list")
	}
}

// Half an answer is none: the rest would look as if it had been taken out.
func TestHalfACollectionIsNone(t *testing.T) {
	first := func(next string) string {
		return `{"collection":[{"track":` + track(1, public) + `}],"next_href":` + next + `}`
	}
	for name, answers := range map[string]map[string]string{
		"second page missing": {"/users/7/track_likes?limit=200": first(`"https://api-v2.soundcloud.com/users/7/track_likes?offset=x"`)},
		"round in a circle":   {"/users/7/track_likes?limit=200": first(`"https://api-v2.soundcloud.com/users/7/track_likes?limit=200"`)},
		"next page elsewhere": {"/users/7/track_likes?limit=200": first(`"https://example.invalid/users/7/track_likes?offset=x"`)},
		"next is no address":  {"/users/7/track_likes?limit=200": first(`7`)},
		"no collection":       {"/users/7/track_likes?limit=200": `{}`},
		"songs not given":     {"/users/7/track_likes?limit=200": `{"collection":[{"track":{"id":9}}]}`},
	} {
		c, _ := site(t, answers)
		if _, places, err := c.Likes(t.Context(), 7); err == nil || places != nil {
			t.Errorf("%s: %v, %v", name, keys(places), err)
		}
	}
}

func TestStationAsksForWhatIsWanted(t *testing.T) {
	stubs := ""
	for id := 1; id <= 60; id++ {
		stubs += fmt.Sprintf(`{"id":%d},`, id)
	}
	c, asked := site(t, map[string]string{"/system-playlists/soundcloud:system-playlists:track-stations:1": `{"tracks":[` + strings.TrimSuffix(stubs, ",") + `]}`})
	c.HTTP.Transport = wrap(c.HTTP.Transport, func(r *http.Request) string {
		if r.URL.Path != "/tracks" {
			return ""
		}
		var full []string
		for id := range strings.SplitSeq(r.URL.Query().Get("ids"), ",") {
			n := 0
			fmt.Sscan(id, &n)
			full = append(full, track(n, public))
		}
		return "[" + strings.Join(full, ",") + "]"
	})
	got, err := c.Station(t.Context(), "soundcloud:1", func(k library.Key) bool { return k == "soundcloud:3" })
	if err != nil || len(got) != 50 || got[0].Key != "soundcloud:2" || got[1].Key != "soundcloud:4" || len(*asked) != 1 {
		t.Fatalf("%v, %v, %v", keys(got), err, *asked)
	}
}

// wrap answers with body where it gives one, and like inner elsewhere.
func wrap(inner http.RoundTripper, body func(*http.Request) string) idTransport {
	return func(r *http.Request) (*http.Response, error) {
		if b := body(r); b != "" {
			return idResponse(200, b)
		}
		return inner.RoundTrip(r)
	}
}

func TestOpenAnAddress(t *testing.T) {
	const secret = "https://soundcloud.com/someone/t2/s-Invented"
	const list = "https://soundcloud.com/someone/sets/l3/s-Invented"
	answers := map[string]string{
		"/users/7/tracks?limit=200":                                             `{"collection":[` + track(1, public) + `]}`,
		"/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fsomeone%2Ft1":              track(1, public),
		"/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fsomeone%2Ft2%2Fs-Invented": track(2, public), // it doesn't say that it is private
		"/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fsomeone":                   `{"kind":"user","id":7,"username":" Someone "}`,
		"/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fsomeone%2Fsets%2Fl3%2Fs-Invented": `{"kind":"playlist","id":3,"title":"Shared","sharing":"private","secret_token":"s-Invented",
 "permalink_url":"https://soundcloud.com/someone/sets/l3","tracks":[` + track(1, public) + "," + track(4, `,"sharing":"private","secret_token":"s-Own"`) + `]}`,
	}
	c, asked := site(t, answers)
	_, got, err := c.Open(t.Context(), " https://soundcloud.com/someone/t1 ")
	if want(t, got, err, "1"); !got[0].Public {
		t.Error("a public song isn't public")
	}
	_, got, err = c.Open(t.Context(), secret)
	if want(t, got, err, "2"); got[0].Public || got[0].Address != secret {
		t.Errorf("a shared secret: %+v", got[0])
	}
	// What else stands in an address stays here, but not what a shared song needs.
	_, got, err = c.Open(t.Context(), "http://M.soundcloud.com/someone/t1/?si=0123456789abcdef&secret=value#part")
	want(t, got, err, "1")
	_, got, err = c.Open(t.Context(), "https://soundcloud.com/someone/t2?secret_token=s-Invented&si=1") // the other form of it
	if want(t, got, err, "2"); len(got) == 1 && (got[0].Public || got[0].Address != secret) {
		t.Errorf("a shared secret: %+v", got[0])
	}
	l, got, err := c.Open(t.Context(), list)
	if want(t, got, err, "1", "4"); !l.Private || l.Address != list || l.ID != "soundcloud:3" ||
		got[1].Public || got[1].Address != "https://soundcloud.com/someone/t4/s-Own" || !got[0].Public {
		t.Errorf("a shared list: %+v, %+v", l, got)
	}
	if id, name, err := c.Profile(t.Context(), "https://soundcloud.com/someone"); err != nil || id != 7 || name != "Someone" {
		t.Errorf("profile %d %q %v", id, name, err)
	}
	before := len(*asked)
	for _, no := range []string{"https://soundcloud.com/", "https://soundcloud.com.example.com/a/b", "https://me@soundcloud.com/a/b", "file:///etc/passwd", "a song's name"} {
		if _, _, err := c.Open(t.Context(), no); !errors.Is(err, ErrNotFound) || Link(no) {
			t.Errorf("%q: %v", no, err)
		}
	}
	if len(*asked) != before {
		t.Error("asked SoundCloud for what isn't its own")
	}
	artist, songs, err := c.Open(t.Context(), "https://soundcloud.com/someone")
	if want(t, songs, err, "1"); artist.Kind != "artist" || artist.ID != "soundcloud:@someone" {
		t.Errorf("a profile opened as a song: %+v", artist)
	}
	delete(answers, "/users/7/tracks?limit=200")
	if _, _, err := c.Open(t.Context(), "https://soundcloud.com/someone"); !errors.Is(err, ErrNotFound) || (*asked)[len(*asked)-1] != "/users/7/tracks?limit=200" {
		t.Errorf("missing artist tracks: %v, asked %v", err, *asked)
	}
	if _, _, err := c.Profile(t.Context(), "https://soundcloud.com/someone/t1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a song taken for a profile: %v", err)
	}
}

// Whoever a public song is from, and their public songs, newest first.
func TestArtist(t *testing.T) {
	for page, want := range map[string]string{
		"https://soundcloud.com/Some-One/t1": "soundcloud:@some-one", "https://soundcloud.com/some-one/t1/s-Secret": "", "https://soundcloud.com/some-one/sets/x": "",
		"https://soundcloud.com/some-one": "", "https://www.youtube.com/watch?v=abcdefghijk": "", "": "",
	} {
		if l, ok := Artist(page); l.ID != want || ok != (want != "") {
			t.Errorf("%q: %+v", page, l)
		}
	}
	for _, id := range []string{"soundcloud:@", "soundcloud:@a/b", "soundcloud:@A", "soundcloud:@..", "soundcloud:5", "youtube:@a"} {
		if l, ok := ArtistList(id); ok {
			t.Errorf("%q: %+v", id, l)
		}
	}
	const user = "/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fsomeone"
	c, asked := site(t, map[string]string{
		user:                                 `{"kind":"user","id":7,"username":" Someone ","permalink_url":"https://soundcloud.com/someone"}`,
		"/users/7/tracks?limit=200":          `{"collection":[` + track(9, `,"sharing":"public"`) + `,` + track(4, `,"sharing":"private"`) + `],"next_href":"https://api-v2.soundcloud.com/users/7/tracks?limit=200&offset=2"}`,
		"/users/7/tracks?limit=200&offset=2": `{"collection":[` + track(3, `,"sharing":"public"`) + `],"next_href":null}`,
	})
	l, got, err := c.Open(t.Context(), "https://soundcloud.com/Someone/")
	if err == nil {
		t.Fatalf("another page answered: %+v", l) // the site here knows one address only
	}
	l, got, err = c.Open(t.Context(), "https://soundcloud.com/someone/?utm=x")
	if err != nil || l.ID != "soundcloud:@someone" || l.Title != "Someone" || l.Kind != "artist" || l.Address != "https://soundcloud.com/someone" || l.Private || l.Fetched.IsZero() {
		t.Fatalf("%+v, %v", l, err)
	}
	if len(got) != 2 || got[0].Key != "soundcloud:9" || got[1].Key != "soundcloud:3" || len(l.Songs) != 2 || l.Songs[0] != "soundcloud:9" || !got[0].Public {
		t.Errorf("%+v", got)
	}
	if len(*asked) != 4 {
		t.Errorf("asked %v", *asked)
	}
}

// Of one with very many songs the newest are read, and no more is asked for.
func TestArtistWithManySongs(t *testing.T) {
	answers := map[string]string{"/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fsomeone": `{"kind":"user","id":7,"username":"Someone"}`}
	for page := range 5 {
		var songs []string
		for i := range 200 {
			songs = append(songs, track(1000-page*200-i, `,"sharing":"public"`))
		}
		at := "/users/7/tracks?limit=200"
		if page > 0 {
			at += fmt.Sprint("&offset=", page)
		}
		answers[at] = fmt.Sprintf(`{"collection":[%s],"next_href":"https://api-v2.soundcloud.com/users/7/tracks?limit=200&offset=%d"}`, strings.Join(songs, ","), page+1)
	}
	c, asked := site(t, answers)
	l, got, err := c.Open(t.Context(), "https://soundcloud.com/someone")
	if err != nil || len(got) != artistCap || len(l.Songs) != artistCap || got[0].Key != "soundcloud:1000" || len(*asked) != 4 {
		t.Fatalf("%d songs, %v, asked %v", len(got), err, *asked)
	}
}

func TestProfilePage(t *testing.T) {
	for text, want := range map[string]string{
		"some-one": "https://soundcloud.com/some-one", " https://m.soundcloud.com/some_one/?a=b ": "https://soundcloud.com/some_one",
		"soundcloud.com/x": "https://soundcloud.com/x", "https://soundcloud.com/x/y": "", "https://example.invalid/x": "", "": "", "a b": "", "../x": "",
		"https://on.soundcloud.com/AbCd3": "", "on.soundcloud.com/AbCd3": "", // what "share" gives: it can lead to anything
	} {
		if got, ok := ProfilePage(text); got != want || ok != (want != "") {
			t.Errorf("%q: %q", text, got)
		}
	}
}

func TestSearchLists(t *testing.T) {
	c, _ := site(t, map[string]string{"/search/playlists?limit=20&q=x": `{"collection":[
 {"id":1,"title":"One","sharing":"public","permalink_url":"https://soundcloud.com/a/sets/one","track_count":7,"user":{"username":"Ana"},"tracks":[{"id":5},{"id":6,"artwork_url":"https://i1.sndcdn.com/x-large.jpg"}]},
 {"id":2,"title":"Secret","secret_token":"s-Invented","permalink_url":"https://soundcloud.com/a/sets/two"},
 {"id":3,"title":"A song","permalink_url":"https://soundcloud.com/a/song"}]}`})
	got, err := c.SearchLists(t.Context(), "x")
	if err != nil || len(got) != 1 || got[0].ID != "soundcloud:1" || got[0].Address != "https://soundcloud.com/a/sets/one" || got[0].By != "Ana" || got[0].Songs != 7 || got[0].Cover != "https://i1.sndcdn.com/x-t500x500.jpg" {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestSongsByNumber(t *testing.T) {
	c, _ := site(t, map[string]string{"/tracks?ids=5%2C6%2C7": `[` + strings.Join([]string{
		`{"id":5,"title":"One","sharing":"public","permalink_url":"https://soundcloud.com/a/one","user":{"username":"Ana"}}`,
		`{"id":6,"title":"Hidden","sharing":"private","permalink_url":"https://soundcloud.com/a/two"}`,
		`{"id":7,"title":"Unsaid","permalink_url":"https://soundcloud.com/a/three"}`}, ",") + `]`})
	got, err := c.Songs(t.Context(), []string{"5", "x", "6", "7"})
	if err != nil || len(got) != 1 || got[0].Title != "One" || !got[0].Public {
		t.Fatalf("%+v, %v", got, err)
	}
}

// One refusal makes the client look for another id; "too many requests" keeps
// every kind of request quiet for as long as SoundCloud asks.
func TestRefusalAndQuiet(t *testing.T) {
	status, after := 401, ""
	var asked []string
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		asked = append(asked, r.URL.Host)
		switch {
		case r.URL.Host == "soundcloud.com":
			return idResponse(200, `<script src="https://a-v2.sndcdn.com/x.js"></script>`)
		case r.URL.Host == "a-v2.sndcdn.com":
			return idResponse(200, `client_id:"`+newID+`"`)
		case r.URL.Query().Get("client_id") == oldID || status != 401:
			resp, _ := idResponse(status, "")
			resp.Header.Set("Retry-After", after)
			return resp, nil
		}
		return idResponse(200, `{"collection":[]}`)
	})
	c.clientID = oldID
	if _, err := c.Search(t.Context(), "x"); err != nil || len(asked) != 4 {
		t.Fatalf("%v after %v", err, asked)
	}
	asked, status, after = nil, 429, "60"
	_, err := c.Search(t.Context(), "x")
	if !Passing(err) || len(asked) != 1 {
		t.Fatalf("%v after %v", err, asked)
	}
	_, likes := c.SearchLists(t.Context(), "x")
	_, stream := c.Stream(t.Context(), "https://soundcloud.com/a/b", "", nil)
	if !Passing(likes) || !errors.Is(stream, errLookupLimited) || len(asked) != 1 {
		t.Fatalf("%v and %v, asked %v", likes, stream, asked)
	}
	c.notBefore = time.Now()
	status = 302
	if _, err := c.Search(t.Context(), "x"); err == nil || Passing(err) || len(asked) != 2 {
		t.Fatalf("a redirect: %v, %v", err, asked)
	}
}

func TestStoppedIsNoFailure(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	c := idClient(t, func(r *http.Request) (*http.Response, error) { stop(); return nil, r.Context().Err() })
	c.clientID = newID
	if _, err := c.Search(ctx, "x"); !errors.Is(err, context.Canceled) || Passing(err) {
		t.Fatalf("%v", err)
	}
}

func TestDrawn(t *testing.T) {
	answer, asked := `{"width":1800,"height":140,"samples":[0,70.5,140]}`, 0
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		asked++
		if r.URL.String() != "https://wave.sndcdn.com/x.json" || r.Header.Get("Authorization") != "" {
			t.Errorf("asked %s", r.URL)
		}
		return idResponse(200, answer)
	})
	p := library.Place{Waveform: "https://wave.sndcdn.com/x.json"}
	if got, err := c.Drawn(t.Context(), p); err != nil || !slices.Equal(got, []float64{0, 70.5, 140}) {
		t.Fatalf("%v, %v", got, err)
	}
	for _, answer = range []string{"", "null", `{"samples":[]}`, `{"samples":["x"]}`} {
		if got, err := c.Drawn(t.Context(), p); err == nil {
			t.Errorf("%q: %v", answer, got)
		}
	}
	asked = 0
	for _, elsewhere := range []string{"", "https://example.invalid/x.json", "http://wave.sndcdn.com/x.json", "https://api-v2.soundcloud.com/x"} {
		if _, err := c.Drawn(t.Context(), library.Place{Waveform: elsewhere}); err == nil || asked != 0 {
			t.Errorf("%q: %v, asked %d times", elsewhere, err, asked)
		}
	}
}

// Who is named with a recording is kept where it is somebody else than whose
// page it is on, and none of the forms it comes in spoils the song.
func TestRecordedBy(t *testing.T) {
	for in, want := range map[string]string{`{"artist":"The Harbour"}`: "The Harbour", `{"artist":" someone "}`: "", `{"artist":null}`: "", `{"artist":7}`: "", `null`: "", `[]`: "", `{}`: ""} {
		s, ok := read([]byte(`{"id":1,"title":"Low Tide","permalink_url":"https://soundcloud.com/a/b","sharing":"public","user":{"username":"Someone"},"publisher_metadata":` + in + `}`))
		if p := s.place(); !ok || p.Recorded != want || p.Title != "Low Tide" || !p.Public {
			t.Errorf("%s: %v %+v", in, ok, p)
		}
	}
}

// The address of a public song or list may begin as a share link's secret does.
func TestPublicNamesLikeASecret(t *testing.T) {
	bahn, klasse := strings.Replace(track(1, public), "someone/t1", "someone/s-bahn", 1), strings.Replace(listJSON(3, public, track(1, public)), "sets/l3", "sets/s-klasse", 1)
	c, _ := site(t, map[string]string{
		"/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fsomeone%2Fs-bahn": bahn, "/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fsomeone%2Fsets%2Fs-klasse": klasse,
		"/users/7/track_likes?limit=200": none200, "/users/7/playlist_likes?limit=200": none200,
		"/users/7/playlists_without_albums?limit=200": `{"collection":[{"id":3},{"id":4}]}`, "/playlists/3": klasse, "/playlists/4": listJSON(4, public, track(1, public)),
	})
	_, got, err := c.Open(t.Context(), "https://soundcloud.com/someone/s-bahn")
	if want(t, got, err, "1"); !got[0].Public {
		t.Errorf("a public song is taken for private: %+v", got[0])
	}
	if l, _, err := c.Open(t.Context(), "https://soundcloud.com/someone/sets/s-klasse"); err != nil || l.Private {
		t.Errorf("a public list is taken for private: %+v, %v", l, err)
	}
	if parts, _, err := c.Library(t.Context(), 7, false, nil, nil); err != nil || len(parts) != 2 || len(parts[1].Lists) != 2 {
		t.Errorf("a public list is missing without a word: %+v, %v", parts, err)
	}
	for page, secret := range map[string]string{"https://soundcloud.com/someone/t1/s-Hidden": "s-Hidden", "https://soundcloud.com/someone/sets/l1/s-Hidden": "s-Hidden",
		"https://soundcloud.com/someone/s-bahn/s-Hidden": "s-Hidden", "https://soundcloud.com/someone/sets/s-klasse/": ""} {
		if got := shareSecret(page); got != secret {
			t.Errorf("%s: %q", page, got)
		}
	}
}

// An artist goes by another name now, which is in the addresses of their songs.
// The numbers stay.
func TestAskAfterARename(t *testing.T) {
	now := strings.Replace(track(1, public), "com/someone/", "com/newname/", 1)
	c, asked := site(t, map[string]string{"/tracks?ids=1": "[" + now + "]", "/tracks?ids=2": "[]", "/tracks?ids=3": "[" + track(3, `,"sharing":"private","secret_token":"s-Hidden"`) + "]"})
	at := func(id, more string) library.Place {
		return library.Place{Key: library.Key("soundcloud:" + id), Address: "https://soundcloud.com/someone/t" + id + more, Public: more == ""}
	}
	got, err := Source(c).Ask(t.Context(), at("1", ""))
	if want(t, got, err, "1"); got[0].Address != "https://soundcloud.com/newname/t1" || !got[0].Public {
		t.Errorf("%+v", got[0])
	}
	for _, p := range []library.Place{at("2", ""), at("3", ""), at("1", "/s-Hidden")} { // gone, private, and one whose secret isn't good any more
		if got, err := Source(c).Ask(t.Context(), p); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %+v, %v", p.Address, got, err)
		}
	}
	if n := len(*asked); n != 7 {
		t.Errorf("asked %v", *asked)
	}
}

// Somebody likes songs since years, and has them in many lists.
func TestVeryLargeProfile(t *testing.T) { synctest.Test(t, veryLargeProfile) }
func veryLargeProfile(t *testing.T) {
	const likes, lists, each = 20_050, 45, 500
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		var n, id int
		var all []string
		switch path := r.URL.Path; {
		case path == "/users/7/track_likes":
			fmt.Sscan(r.URL.Query().Get("offset"), &n)
			for i := n; i < min(n+200, likes); i++ {
				all = append(all, `{"track":`+track(i+1, public)+`}`)
			}
			next := ""
			if n+200 < likes {
				next = fmt.Sprintf(`,"next_href":"https://api-v2.soundcloud.com/users/7/track_likes?limit=200&offset=%d"`, n+200)
			}
			return idResponse(200, `{"collection":[`+strings.Join(all, ",")+`]`+next+`}`)
		case path == "/users/7/playlists_without_albums":
			for i := range lists {
				all = append(all, fmt.Sprintf(`{"id":%d}`, i+1))
			}
		case strings.HasPrefix(path, "/playlists/"):
			fmt.Sscan(strings.TrimPrefix(path, "/playlists/"), &id)
			for i := range each {
				all = append(all, track(id*each+i+1, public))
			}
			return idResponse(200, listJSON(id, public, strings.Join(all, ",")))
		}
		return idResponse(200, `{"collection":[`+strings.Join(all, ",")+`]}`)
	})
	c.clientID = newID
	parts, _, err := c.Library(t.Context(), 7, false, nil, nil)
	if err != nil || len(parts) != 2 || len(parts[0].Likes) != likes || len(parts[1].Lists) != lists {
		t.Errorf("%d parts, %v", len(parts), err)
	}
}
