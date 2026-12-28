package homeserver

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"afloat/library"
	"afloat/source"
)

const (
	found    = 40     // songs of a search
	mostList = 1000   // lists that are read
	mostSong = 200000 // songs of all lists
)

// site ends the host of every address made here. The name can't exist on the
// internet (RFC 2606), so an address that got anywhere else leads nowhere.
const site = ".home.invalid"

// Own says that an address was made here, for whichever server.
func Own(text string) bool {
	u, err := url.Parse(text)
	return err == nil && strings.HasSuffix(u.Host, site)
}

func address(number, what, id string) string {
	return "https://" + number + site + "/" + what + "/" + url.PathEscape(id)
}

// key is the key of a song: the server's number and the song's own.
func key(number, id string) library.Key {
	return library.KeyOf(ID, number+"/"+url.PathEscape(id))
}

func split(k library.Key) (n, id string, ok bool) {
	n, escaped, _ := strings.Cut(k.ID(), "/")
	id, err := url.PathUnescape(escaped)
	return n, id, k.Source() == ID && err == nil && number(n) && id != ""
}

// takes gives what an address made here is of.
func takes(text string) (n, what, id string, ok bool) {
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return "", "", "", false
	}
	n, ours := strings.CutSuffix(u.Host, site)
	what, escaped, _ := strings.Cut(strings.TrimPrefix(u.EscapedPath(), "/"), "/")
	id, err = url.PathUnescape(escaped)
	return n, what, id, ours && number(n) && err == nil && id != "" && (what == "song" || what == "cover")
}

// text is a string, or a number that some server gives in its place.
type text string

func (t *text) UnmarshalJSON(raw []byte) error {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		*t = text(s)
		return nil
	}
	var n json.Number
	if json.Unmarshal(raw, &n) == nil {
		*t = text(n)
	}
	return nil // something else says nothing
}

func (t text) number() float64 { n, _ := strconv.ParseFloat(string(t), 64); return n }

type child struct {
	ID      text `json:"id"`
	Title   text `json:"title"`
	Artist  text `json:"artist"`
	Seconds text `json:"duration"`
	Cover   text `json:"coverArt"`
	Dir     bool `json:"isDir"`
	Video   bool `json:"isVideo"`
	Starred text `json:"starred"`
}

// place is a song as the library keeps it. It is never public: its name could
// be one that nobody else has.
func (s child) place(n string) (library.Place, bool) {
	if s.ID == "" || strings.TrimSpace(string(s.Title)) == "" || s.Dir || s.Video {
		return library.Place{}, false
	}
	p := library.Place{Key: key(n, string(s.ID)), Address: address(n, "song", string(s.ID)), Title: library.Short(string(s.Title)), Artist: library.Short(string(s.Artist))}
	if len(p.Key.ID()) > 300 {
		return library.Place{}, false
	}
	if l := s.Seconds.number(); l > 0 && l < 1e6 {
		p.Length = time.Duration(l * float64(time.Second))
	}
	if s.Cover != "" && len(s.Cover) < 300 {
		p.Cover = address(n, "cover", string(s.Cover))
	}
	return p, true
}

func places(n string, songs []child) []library.Place {
	var out []library.Place
	for _, s := range songs {
		if p, ok := s.place(n); ok {
			out = append(out, p)
		}
	}
	return out
}

// Search finds songs by words.
func (c *Client) Search(ctx context.Context, words string) ([]library.Place, error) {
	var a struct {
		Found struct {
			Songs []child `json:"song"`
		} `json:"searchResult3"`
	}
	r, err := c.ask(ctx, nil, "search3", url.Values{"query": {words}, "songCount": {strconv.Itoa(found)}, "artistCount": {"0"}, "albumCount": {"0"}}, &a)
	if err != nil {
		return nil, err
	}
	return places(r.Number, a.Found.Songs[:min(len(a.Found.Songs), found)]), nil
}

// After gives songs like one of its own, as far as the server knows any.
func (c *Client) After(ctx context.Context, p library.Place) ([]library.Place, error) {
	server, id, err := c.own(p.Key)
	if err != nil {
		return nil, err
	}
	var a struct {
		Like struct {
			Songs []child `json:"song"`
		} `json:"similarSongs"`
	}
	r, err := c.ask(ctx, server, "getSimilarSongs", url.Values{"id": {id}, "count": {"50"}}, &a)
	if source.Has(err, source.Missing) || source.Has(err, source.Odd) { // not every server can do that
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return places(r.Number, a.Like.Songs[:min(len(a.Like.Songs), 100)]), nil
}

// Ask reads a song anew.
func (c *Client) Ask(ctx context.Context, p library.Place) ([]library.Place, error) {
	server, id, err := c.own(p.Key)
	if err != nil {
		return nil, err
	}
	var a struct {
		Song child `json:"song"`
	}
	r, err := c.ask(ctx, server, "getSong", url.Values{"id": {id}}, &a)
	if err != nil {
		return nil, err
	}
	o, ok := a.Song.place(r.Number)
	if !ok || o.Key != p.Key {
		return nil, errMissing
	}
	return []library.Place{o}, nil
}

func song(ctx context.Context, direct *http.Client, r *record, id string) (child, error) {
	var a struct {
		Song child `json:"song"`
	}
	err := ask(ctx, direct, r, "getSong", url.Values{"id": {id}}, &a)
	return a.Song, err
}

// own is the song's number at the server that is connected.
func (c *Client) own(k library.Key) (*record, string, error) {
	n, id, ok := split(k)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !ok || c.now == nil || c.now.Number != n {
		return nil, "", errNone
	}
	return c.now, id, nil
}

// Account is a number for whose likes and lists are read: of the server and
// the name there.
func (c *Client) Account() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now == nil {
		return 0
	}
	h := fnv.New64a()
	h.Write([]byte(c.now.Number + "\n" + c.now.User))
	return int64(h.Sum64()>>1) | 1
}

// Library reads the liked songs and the lists that the server shows its
// listener. Nothing is ever written there. What could be read comes with the
// error.
func (c *Client) Library(ctx context.Context) (parts []library.Part, in []library.Place, err error) {
	var liked struct {
		All struct {
			Songs []child `json:"song"`
		} `json:"starred2"`
	}
	c.mu.Lock()
	c.sure = nil // every few hours it is looked again
	c.mu.Unlock()
	r, err := c.ask(ctx, nil, "getStarred2", nil, &liked)
	if err == nil {
		likes := library.Part{Name: "likes", Fetched: time.Now(), SignedIn: true}
		for _, s := range liked.All.Songs[:min(len(liked.All.Songs), mostSong)] {
			if p, ok := s.place(r.Number); ok {
				at, _ := time.Parse(time.RFC3339, string(s.Starred))
				likes.Likes, in = append(likes.Likes, library.Like{Key: p.Key, At: at}), append(in, p)
			}
		}
		slices.SortStableFunc(likes.Likes, func(a, b library.Like) int { return b.At.Compare(a.At) })
		parts = append(parts, likes)
	}
	if ctx.Err() != nil || r == nil {
		return nil, nil, err
	}
	lists, songs, failed := c.lists(ctx, r)
	c.mu.Lock()
	same := c.now == r
	c.mu.Unlock()
	if !same {
		return nil, nil, errors.Join(err, failed, errNone)
	}
	if failed == nil {
		parts, in = append(parts, lists), append(in, songs...)
	}
	return parts, in, errors.Join(err, failed)
}

func (c *Client) lists(ctx context.Context, server *record) (part library.Part, in []library.Place, err error) {
	var a struct {
		All struct {
			Lists []struct {
				ID   text `json:"id"`
				Name text `json:"name"`
			} `json:"playlist"`
		} `json:"playlists"`
	}
	if _, err := c.ask(ctx, server, "getPlaylists", nil, &a); err != nil {
		return part, nil, err
	}
	part = library.Part{Name: "playlists", Fetched: time.Now(), SignedIn: true}
	seen := map[text]bool{}
	for _, l := range a.All.Lists[:min(len(a.All.Lists), mostList)] {
		if l.ID == "" || seen[l.ID] {
			continue
		}
		seen[l.ID] = true
		var one struct {
			List struct {
				Name  text    `json:"name"`
				Songs []child `json:"entry"`
			} `json:"playlist"`
		}
		r, err := c.ask(ctx, server, "getPlaylist", url.Values{"id": {string(l.ID)}}, &one)
		if err != errNone && source.Has(err, source.Missing) { // gone meanwhile
			continue
		}
		if err == errLong { // the others don't go with it
			one.List.Name = cmp.Or(l.Name, "Without a name") + " (too long for Afloat)"
		} else if err != nil {
			return part, nil, err
		}
		songs := places(r.Number, one.List.Songs[:min(len(one.List.Songs), max(0, mostSong-len(in)))])
		li := library.List{ID: string(ID) + ":" + r.Number + "/" + url.PathEscape(string(l.ID)), Title: library.Short(string(one.List.Name)), Private: true, Fetched: part.Fetched, Songs: []library.Key{}}
		if li.Title == "" {
			li.Title = "Without a name"
		}
		for _, p := range songs {
			li.Songs = append(li.Songs, p.Key)
		}
		part.Lists, in = append(part.Lists, li), append(in, songs...)
	}
	return part, in, nil
}

// refusal is the error in an answer that should have been sound or a picture.
func refusal(raw []byte) error {
	var said struct {
		Is answer `json:"subsonic-response"`
	}
	if json.Unmarshal(raw, &said) == nil && said.Is.Status != "" && said.Is.Status != "ok" {
		return said.Is.err()
	}
	if i := bytes.Index(raw, []byte("code=")); i >= 0 && bytes.Contains(raw, []byte("subsonic-response")) { // it says it in XML, whatever was asked for
		code, _ := strconv.Atoi(string(bytes.Trim(raw[i+5:min(len(raw), i+9)], "\"' ")))
		a := answer{Status: "failed", Error: &struct {
			Code int `json:"code"`
		}{code}}
		return a.err()
	}
	return errOdd
}
