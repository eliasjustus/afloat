package soundcloud

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"afloat/library"
)

// Likes and Playlists read one part of a profile by itself.
func (c *Client) Likes(ctx context.Context, profile int64) (library.Part, []library.Place, error) {
	return onePart(ctx, profile, c.reading(false), (*reading).likes)
}

func (c *Client) Playlists(ctx context.Context, profile int64) (library.Part, []library.Place, error) {
	return onePart(ctx, profile, c.reading(false), (*reading).playlists)
}

func onePart(ctx context.Context, profile int64, r *reading, read func(*reading, context.Context, int64) (library.Part, []library.Place, error)) (library.Part, []library.Place, error) {
	r.whole = true
	part, places, err := read(r, ctx, profile)
	if err != nil {
		return part, nil, err
	}
	parts, places := r.open([]library.Part{part}, places)
	return parts[0], places, nil
}

func listJSON(id int, more, songs string) string {
	return fmt.Sprintf(`{"kind":"playlist","id":%d,"title":"List %d","permalink_url":"https://soundcloud.com/someone/sets/l%d","tracks":[%s]%s}`, id, id, id, songs, more)
}

const hiddenSong = `,"sharing":"private","secret_token":"s-Invented"`

// One word that a song is private counts for the whole reading, wherever in
// it that word stands.
func TestPrivateAnywhereIsPrivate(t *testing.T) {
	for name, answers := range map[string]map[string]string{
		"in another list": {
			"/users/7/track_likes?limit=200":              `{"collection":[{"track":` + track(1, public) + `},{"track":` + track(2, public) + `}]}`,
			"/users/7/playlists_without_albums?limit=200": `{"collection":[{"id":10},{"id":11}]}`,
			"/users/7/playlist_likes?limit=200":           `{"collection":[]}`,
			"/playlists/10":                               listJSON(10, public, track(1, public)+","+track(2, public)),
			"/playlists/11":                               listJSON(11, public, track(1, hiddenSong)),
		},
		"in one answer": {
			"/users/7/track_likes?limit=200":              `{"collection":[{"track":{"id":1}},{"track":` + track(2, public) + `}]}`,
			"/users/7/playlists_without_albums?limit=200": `{"collection":[]}`,
			"/users/7/playlist_likes?limit=200":           `{"collection":[]}`,
			"/tracks?ids=1":                               "[" + track(1, hiddenSong) + "," + track(1, public) + "]",
		},
	} {
		c, _ := site(t, answers)
		var private []library.Key
		c.Private = func(k library.Key) { private = append(private, k) }
		parts, places, err := c.Library(t.Context(), 7, false, nil, nil)
		if err != nil || len(parts) != 2 {
			t.Fatalf("%s: %v, %v", name, parts, err)
		}
		l := library.New()
		l.Mirror(library.SoundCloud, 7, parts, places)
		if p, ok := l.Name("soundcloud:1"); ok || l.Has("soundcloud:1") {
			t.Errorf("%s: a private song can be named: %+v", name, p)
		}
		if len(private) != 1 || private[0] != "soundcloud:1" {
			t.Errorf("%s: private are %v", name, private)
		}
		if likes := l.Likes(); len(likes) != 1 || likes[0].Key != "soundcloud:2" {
			t.Errorf("%s: likes %v", name, likes)
		}
	}
}

// What can't be read leaves out the part it belongs to, never a song of it.
func TestUnreadableAnswerIsNoLibrary(t *testing.T) {
	good := map[string]string{
		"/users/7/track_likes?limit=200":              `{"collection":[{"track":{"id":1}},{"track":{"id":2}}]}`,
		"/tracks?ids=1%2C2":                           "[" + track(1, public) + "," + track(2, public) + "]",
		"/users/7/playlists_without_albums?limit=200": `{"collection":[{"id":10}]}`,
		"/users/7/playlist_likes?limit=200":           `{"collection":[{"playlist":null}]}`,
		"/playlists/10":                               listJSON(10, public, track(1, public)),
	}
	for _, bad := range []struct{ at, body, left string }{
		{"", "", "likes playlists"},
		{"/tracks?ids=1%2C2", "null", "playlists"}, {"/tracks?ids=1%2C2", "[{}]", "playlists"}, {"/tracks?ids=1%2C2", "[null]", "playlists"},
		{"/tracks?ids=1%2C2", `[{"id":1}]`, "playlists"}, {"/tracks?ids=1%2C2", "[]", "likes playlists"}, // really gone
		{"/users/7/track_likes?limit=200", `{"collection":[1,2]}`, "playlists"},
		{"/users/7/track_likes?limit=200", `{"collection":[{"track":{"title":"x"}}]}`, "playlists"},
		{"/users/7/playlist_likes?limit=200", `{"collection":[5]}`, "likes"}, {"/users/7/playlist_likes?limit=200", `{"collection":[{}]}`, "likes"},
		{"/users/7/track_likes?limit=200", `{"collection":[{},{}]}`, "playlists"}, {"/users/7/track_likes?limit=200", `{"collection":[null]}`, "playlists"},
		{"/users/7/playlists_without_albums?limit=200", `{"collection":[{}]}`, "likes"},
		{"/playlists/10", "null", "likes"}, {"/playlists/10", "{}", "likes"}, {"/playlists/10", `{"id":10}`, "likes"},
	} {
		answers := map[string]string{}
		for k, v := range good {
			answers[k] = v
		}
		if bad.at != "" {
			answers[bad.at] = bad.body
		}
		c, _ := site(t, answers)
		parts, _, err := c.Library(t.Context(), 7, false, nil, nil)
		var left []string
		for _, p := range parts {
			left = append(left, p.Name)
		}
		if strings.Join(left, " ") != bad.left || (err == nil) != (len(parts) == 2) {
			t.Errorf("%s answers %s: %v, %v", bad.at, bad.body, left, err)
		}
	}
}

// A list's public address gives its public songs; its secret address gives
// all, and the list stays secret also when the answer doesn't say so.
func TestPublicListGivesNoPrivateSongs(t *testing.T) {
	songs := track(1, public) + `,{"id":4},` + track(5, hiddenSong)
	at := func(id string) string { return "/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fsomeone%2Fsets%2F" + id }
	c, _ := site(t, map[string]string{at("l3"): listJSON(3, public, songs), at("l3%2Fs-Invented"): listJSON(3, "", songs), "/tracks?ids=4": "[" + track(4, hiddenSong) + "]"})
	l, got, err := c.Open(t.Context(), "https://soundcloud.com/someone/sets/l3")
	if want(t, got, err, "1"); l.Private || len(l.Songs) != 1 {
		t.Errorf("%+v", l)
	}
	const secret = "https://soundcloud.com/someone/sets/l3/s-Invented"
	l, got, err = c.Open(t.Context(), secret)
	if want(t, got, err, "1", "4", "5"); !l.Private || l.Address != secret || got[1].Public || got[2].Public {
		t.Errorf("%+v, %+v", l, got)
	}
}

func TestSongElsewhereIsNone(t *testing.T) {
	for _, page := range []string{"javascript:1", "x", "https://example.invalid/a/b", "http://soundcloud.com/a/b"} {
		c, _ := site(t, map[string]string{"/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fa%2Fb": track(1, public+`,"permalink_url":"`+page+`"`)})
		if _, got, err := c.Open(t.Context(), "https://soundcloud.com/a/b"); err == nil || len(got) != 0 {
			t.Errorf("%s: %+v", page, got)
		}
	}
}

func TestOldWordForAnExcerpt(t *testing.T) {
	c, _ := site(t, map[string]string{"/search/tracks?limit=50&q=x": `{"collection":[` + track(1, public+`,"policy":"SNIPPET"`) + `]}`})
	got, err := c.Search(t.Context(), "x")
	if want(t, got, err, "1"); !got[0].Preview || got[0].Whole() {
		t.Errorf("%+v", got[0])
	}
}

// One thing SoundCloud refuses doesn't take the rest of it away: the client
// id is looked for again once, found to be the same, and kept.
func TestOneRefusalLeavesTheRest(t *testing.T) {
	scripts, refused := 0, 0
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		switch {
		case r.URL.Path == "/":
			return idResponse(200, `<script src="https://a-v2.sndcdn.com/x.js"></script>`)
		case r.URL.Host == "a-v2.sndcdn.com":
			scripts++
			return idResponse(200, `client_id:"`+newID+`"`)
		case r.URL.Path == "/playlists/10":
			refused++
			return idResponse(403, "")
		}
		return idResponse(200, `{"collection":[`+track(1, public)+`]}`)
	})
	c.clientID = newID
	for range 5 {
		var h *HTTPError
		if err := c.ask(t.Context(), "/playlists/10", nil, new(any)); !errors.As(err, &h) || h.Status != 403 {
			t.Fatalf("%v", err)
		}
		got, err := c.Search(t.Context(), "x")
		want(t, got, err, "1")
	}
	if scripts != 1 || refused != 6 {
		t.Errorf("%d searches for an id, %d requests refused", scripts, refused)
	}
	c.idKept = time.Now() // later it is looked for again: it could have changed
	_ = c.ask(t.Context(), "/playlists/10", nil, new(any))
	if scripts != 2 {
		t.Errorf("%d searches for an id", scripts)
	}
}

// Why no id was found is why the last script gave none.
func TestWhyNoClientID(t *testing.T) {
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/" {
			return idResponse(200, `<script src="https://a-v2.sndcdn.com/a.js"></script><script src="https://a-v2.sndcdn.com/b.js"></script>`)
		}
		if r.URL.Path == "/b.js" {
			return idResponse(404, "")
		}
		return idResponse(403, "")
	})
	var h *HTTPError
	if _, err := c.id(t.Context()); !errors.As(err, &h) || h.Status != 403 {
		t.Fatalf("%v", err)
	}
}

// Every answer that calls a song private is heard, whatever was asked, and
// also where the rest of it can't be used.
func TestPrivateIsHeardInEveryAnswer(t *testing.T) {
	const likes, own, liked = "/users/7/track_likes?limit=200", "/users/7/playlists_without_albums?limit=200", "/users/7/playlist_likes?limit=200"
	none, secret, odd := `{"collection":[]}`, track(1, hiddenSong), `{"id":"x"}`
	library7 := func(c *Client) { c.Library(t.Context(), 7, false, nil, nil) }
	open := func(c *Client) { c.Open(t.Context(), "https://soundcloud.com/someone/t1") }
	page := "/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fsomeone%2Ft1"
	for name, c := range map[string]struct {
		do      func(*Client)
		answers map[string]string
	}{
		"search":  {func(c *Client) { c.Search(t.Context(), "x") }, map[string]string{"/search/tracks?limit=50&q=x": `{"collection":[` + odd + `,` + secret + `]}`}},
		"lists":   {func(c *Client) { c.SearchLists(t.Context(), "x") }, map[string]string{"/search/playlists?limit=20&q=x": `{"collection":[` + listJSON(1, public, secret) + `]}`}},
		"station": {func(c *Client) { c.Station(t.Context(), "soundcloud:2", nil) }, map[string]string{"/system-playlists/soundcloud:system-playlists:track-stations:2": `{"tracks":[` + secret + `]}`}},
		"station, asked for more": {func(c *Client) { c.Station(t.Context(), "soundcloud:2", nil) }, map[string]string{
			"/system-playlists/soundcloud:system-playlists:track-stations:2": `{"tracks":[{"id":1}]}`, "/tracks?ids=1": `[` + secret + `]`}},
		"page":                    {open, map[string]string{page: secret}},
		"page, unreadable":        {open, map[string]string{page: `{"kind":"track","id":1,"title":5,"sharing":"private"}`}},
		"list":                    {open, map[string]string{page: listJSON(9, public, secret)}},
		"list, unreadable":        {open, map[string]string{page: `{"kind":"playlist","title":5,"tracks":[` + secret + `]}`}},
		"to play it":              {func(c *Client) { c.Stream(t.Context(), "https://soundcloud.com/someone/t1", "", nil) }, map[string]string{page: secret}},
		"likes":                   {library7, map[string]string{likes: `{"collection":[{"track":` + secret + `}]}`, own: none, liked: none}},
		"likes, one unreadable":   {library7, map[string]string{likes: `{"collection":[5,{"track":` + odd + `},{"track":` + secret + `}]}`, own: none, liked: none}},
		"likes, no second page":   {library7, map[string]string{likes: `{"collection":[{"track":` + secret + `}],"next_href":"https://api-v2.soundcloud.com/gone"}`, own: none, liked: none}},
		"likes, asked for more":   {library7, map[string]string{likes: `{"collection":[{"track":{"id":1}}]}`, "/tracks?ids=1": `[` + odd + `,` + secret + `]`, own: none, liked: none}},
		"a list, one unreadable":  {library7, map[string]string{likes: none, own: `{"collection":[{"id":10}]}`, liked: none, "/playlists/10": listJSON(10, public, odd+","+secret)}},
		"a list that isn't given": {library7, map[string]string{likes: none, own: `{"collection":[` + listJSON(10, public, secret) + `]}`, liked: none}},
		"a liked list, not given": {library7, map[string]string{likes: none, own: none, liked: `{"collection":[{"playlist":` + listJSON(10, public, secret) + `}]}`}},
	} {
		client, _ := site(t, c.answers)
		said := 0
		client.Private = func(k library.Key) {
			if said++; k != "soundcloud:1" {
				t.Errorf("%s: %s", name, k)
			}
		}
		c.do(client)
		if said == 0 {
			t.Errorf("%s: not heard", name)
		}
	}
}

// Lists have numbers of their own: a private list says nothing of a song.
func TestPrivateListIsNoPrivateSong(t *testing.T) {
	list := listJSON(1, hiddenSong, track(2, public))
	c, _ := site(t, map[string]string{
		"/resolve?url=https%3A%2F%2Fsoundcloud.com%2Fsomeone%2Fsets%2Fl1": list,
		"/search/playlists?limit=20&q=x":                                  `{"collection":[` + list + `]}`,
		"/users/7/track_likes?limit=200":                                  `{"collection":[]}`,
		"/users/7/playlists_without_albums?limit=200":                     `{"collection":[` + list + `]}`,
		"/users/7/playlist_likes?limit=200":                               `{"collection":[]}`,
		"/playlists/1":                                                    list,
	})
	c.Private = func(k library.Key) { t.Errorf("%s", k) }
	const address = "https://soundcloud.com/someone/sets/l1"
	c.Open(t.Context(), address)
	c.Stream(t.Context(), address, "", nil)
	c.SearchLists(t.Context(), "x")
	c.Library(t.Context(), 7, false, nil, nil)
}
