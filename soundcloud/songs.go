package soundcloud

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"afloat/library"
	"afloat/source"
)

// SearchLimit is the most results a search gives.
const SearchLimit = 50

const (
	songCap   = 50_000 // songs read of one profile: its likes, and those of all its lists
	listCap   = 1_000  // lists read of one profile
	pageCap   = 1_000
	artistCap = 600 // songs shown of one artist: three questions
	batch     = 50  // songs asked for by number at once
)

func (c *Client) most() int { return cmp.Or(c.Most, songCap) }

// song is a track as api-v2 returns it. Inside a list it may be a stub with
// little more than its number.
type song struct {
	ID           int64           `json:"id"`
	Title        string          `json:"title"`
	Duration     float64         `json:"duration"` // ms, of the excerpt where only that plays
	FullDuration float64         `json:"full_duration"`
	Page         string          `json:"permalink_url"`
	Secret       json.RawMessage `json:"secret_token"`
	Sharing      json.RawMessage `json:"sharing"`
	Artwork      string          `json:"artwork_url"`
	Waveform     string          `json:"waveform_url"`
	Streamable   *bool           `json:"streamable"`
	Policy       string          `json:"policy"`
	User         struct {
		Name   string `json:"username"`
		Avatar string `json:"avatar_url"`
	} `json:"user"`
	Publisher json.RawMessage `json:"publisher_metadata"` // an object, or none

	hidden bool // some copy of it says that it is private
}

// read reads one song, or false for anything that isn't one. Of one that
// can't be read the number and hidden are given all the same where they are
// there.
func read(raw json.RawMessage) (song, bool) {
	var s song
	err := json.Unmarshal(raw, &s)
	if s.ID <= 0 {
		return song{}, false
	}
	s.hidden = private(s.Sharing, s.Secret, s.Page)
	if err != nil {
		return song{ID: s.ID, hidden: s.hidden}, false
	}
	return s, true
}

func (s song) full() bool { return s.Title != "" && strings.HasPrefix(s.Page, webSite+"/") }

// private is true for what may not be public. It fails closed: a sharing
// other than "public", any secret, or a page that isn't exactly a public
// address. A stub that says nothing isn't private by that.
func private(sharing, secret json.RawMessage, page string) bool {
	return sharing != nil && string(bytes.TrimSpace(sharing)) != `"public"` || hasSecret(secret) ||
		page != "" && !trackPage(page) && !listPage(page)
}

func hasSecret(raw json.RawMessage) bool {
	s := string(bytes.TrimSpace(raw))
	return s != "" && s != "null" && s != `""`
}

// withSecret is a page's address with its secret at the end, if it has one.
func withSecret(page string, secret json.RawMessage) string {
	var s string
	if json.Unmarshal(secret, &s) != nil || s == "" || strings.HasSuffix(strings.TrimRight(page, "/"), "/"+s) {
		return page
	}
	return strings.TrimRight(page, "/") + "/" + url.PathEscape(s)
}

var (
	trackAddress = regexp.MustCompile(`^https://soundcloud\.com/[A-Za-z0-9_-]+/([A-Za-z0-9_-]+)$`)
	listAddress  = regexp.MustCompile(`^https://soundcloud\.com/[A-Za-z0-9_-]+/sets/[A-Za-z0-9_-]+$`)
	profileName  = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
)

// trackPage says whether page is exactly a public track's address, so not a
// share link, whose third part is a secret.
func trackPage(page string) bool {
	m := trackAddress.FindStringSubmatch(page)
	return m != nil && m[1] != "sets"
}

func listPage(page string) bool {
	return listAddress.MatchString(page)
}

// place is the song as the library keeps it. It is public only if SoundCloud
// says so and nothing speaks against it.
func (s song) place() library.Place {
	ms := s.FullDuration
	if ms <= 0 {
		ms = s.Duration
	}
	if ms < 0 || ms > 1e10 {
		ms = 0
	}
	cover := s.Artwork
	if cover == "" { // the uploader's picture stands in
		cover = s.User.Avatar
	}
	var recorded struct {
		Artist string `json:"artist"`
	}
	if json.Unmarshal(s.Publisher, &recorded); strings.EqualFold(strings.TrimSpace(recorded.Artist), strings.TrimSpace(s.User.Name)) {
		recorded.Artist = ""
	}
	return library.Place{
		Key:      key(s.ID),
		Address:  withSecret(s.Page, s.Secret),
		Title:    s.Title,
		Artist:   s.User.Name,
		Recorded: recorded.Artist,
		Length:   time.Duration(ms) * time.Millisecond,
		Cover:    strings.Replace(cover, "-large.", "-t500x500.", 1),
		Waveform: s.Waveform,
		Public:   !s.hidden && string(bytes.TrimSpace(s.Sharing)) == `"public"` && trackPage(s.Page),
		Blocked:  s.Policy == "BLOCK" || s.Streamable != nil && !*s.Streamable,
		Preview:  s.Policy == "SNIP" || s.Policy == "SNIPPET", // SNIPPET is the older word
	}
}

func key(id int64) library.Key {
	return library.KeyOf(library.SoundCloud, strconv.FormatInt(id, 10))
}

// reading is one question to SoundCloud, or several that belong together.
// A song that any answer to it calls private is private in all of it, and is
// left out unless it was shared with the listener or is read with their
// sign-in: no others should come.
type reading struct {
	c      *Client
	shared bool // the listener was given the secret address
	signed bool // as the listener's account
	whole  bool // what can't be read is an error, not left out
	hidden map[int64]bool
	waited time.Duration                       // since SoundCloud last answered, because it refused
	first  func(library.Part, []library.Place) // is given what is there so far
	step   func(what string, at, of int)       // is told how far it is
}

// song reads one copy of a song and notes whether it says that it is private.
// Every song in an answer is read by this.
func (r *reading) song(raw json.RawMessage) (song, bool) {
	s, ok := read(raw)
	if s.hidden && !r.hidden[s.ID] {
		r.hidden[s.ID] = true
		if r.c.Private != nil {
			r.c.Private(key(s.ID))
		}
	}
	return s, ok
}

// inside has the songs that a list's stub shows noted.
func (r *reading) inside(list json.RawMessage) {
	var l struct {
		Songs []json.RawMessage `json:"tracks"`
	}
	json.Unmarshal(list, &l)
	for _, raw := range l.Songs {
		r.song(raw)
	}
}

// A whole profile can take hundreds of requests. SoundCloud refused everything
// for minutes, the music too, after about 190 without a pause.
const (
	atOnce   = 30 // requests without a pause
	between  = 1200 * time.Millisecond
	quiet    = 45 * time.Second // after a refusal, and longer after the next
	quietMax = 15 * time.Minute // it wants more, all in all: another time
)

// gently waits until another request of a whole profile may go. That counts for
// all of them together.
func (c *Client) gently(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	c.left = min(atOnce, c.left+float64(now.Sub(c.leftAt))/float64(between)) - 1
	c.leftAt = now
	c.keepPace()
	wait := time.Duration(max(0, -c.left) * float64(between))
	c.mu.Unlock()
	return pause(ctx, wait)
}

// ask is the client's, but a whole profile is read gently.
func (r *reading) ask(ctx context.Context, path string, query url.Values, out any) error {
	for wait := quiet; ; wait *= 2 {
		if r.whole {
			if err := r.c.gently(ctx); err != nil {
				return err
			}
		}
		ask := r.c.ask
		if r.signed {
			ask = r.c.signed
		}
		err := ask(ctx, path, query, out)
		if !r.whole || !Limited(err) {
			r.waited = 0
			return err
		}
		r.c.mu.Lock()
		still := max(wait, time.Until(r.c.notBefore))
		r.c.mu.Unlock()
		if r.waited += still; wait > 4*quiet || r.waited > quietMax {
			return err
		}
		r.c.mu.Lock()
		r.c.left, r.c.leftAt = 0, time.Now().Add(still) // for all, and for the next run
		r.c.keepPace()
		r.c.mu.Unlock()
		if pause(ctx, still) != nil {
			return err
		}
	}
}

func pause(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (c *Client) reading(shared bool) *reading {
	return &reading{c: c, shared: shared, hidden: map[int64]bool{}}
}

// keeps says that private songs are the listener's to see.
func (r *reading) keeps() bool { return r.shared || r.signed }

// take reads the songs in items, in order.
func (r *reading) take(items []json.RawMessage) ([]song, error) {
	songs := make([]song, 0, len(items))
	for _, raw := range items {
		if s, ok := r.song(raw); ok {
			songs = append(songs, s)
		}
	}
	if r.whole && len(songs) < len(items) {
		return nil, errBadData
	}
	return slices.DeleteFunc(songs, func(s song) bool { return !r.keeps() && r.hidden[s.ID] }), nil
}

// complete asks for what stubs leave out and gives the songs in their order.
// Those SoundCloud doesn't return are left out: they are gone.
func (r *reading) complete(ctx context.Context, stubs []song) ([]library.Place, error) {
	full := map[int64]song{}
	var missing []string
	for _, s := range stubs {
		if _, asked := full[s.ID]; !asked {
			full[s.ID] = s
			if !s.full() {
				missing = append(missing, strconv.FormatInt(s.ID, 10))
			}
		}
	}
	for i := 0; i < len(missing); i += batch {
		var got []json.RawMessage
		ids := strings.Join(missing[i:min(i+batch, len(missing))], ",")
		if err := r.ask(ctx, "/tracks", url.Values{"ids": {ids}}, &got); err != nil {
			return nil, err
		}
		if got == nil {
			return nil, errBadData
		}
		bad := false
		for _, raw := range got {
			s, ok := r.song(raw)
			bad = bad || !ok || !s.hidden && !s.full()
			if ok {
				full[s.ID] = s
			}
		}
		if r.whole && bad {
			return nil, errBadData
		}
	}
	out := make([]library.Place, 0, len(stubs))
	for _, stub := range stubs {
		s := full[stub.ID]
		if s.hidden = r.hidden[stub.ID]; s.full() && (r.keeps() || !s.hidden) {
			if !hasSecret(s.Secret) {
				s.Secret = stub.Secret
			}
			out = append(out, s.place())
		}
	}
	return out, nil
}

// open is what was read without the songs that a later answer called private,
// or, where those are kept, with them as such.
func (r *reading) open(parts []library.Part, places []library.Place) ([]library.Part, []library.Place) {
	private := map[library.Key]bool{}
	for id, hidden := range r.hidden {
		private[key(id)] = hidden
	}
	if r.keeps() {
		for i, p := range places {
			places[i].Public = p.Public && !private[p.Key]
		}
		return parts, places
	}
	for i, p := range parts {
		parts[i].Likes = slices.DeleteFunc(p.Likes, func(l library.Like) bool { return private[l.Key] })
		for j, l := range p.Lists {
			p.Lists[j].Songs = slices.DeleteFunc(l.Songs, func(k library.Key) bool { return private[k] })
		}
	}
	return parts, slices.DeleteFunc(places, func(p library.Place) bool { return private[p.Key] })
}

// Search finds public songs, at most SearchLimit.
func (c *Client) Search(ctx context.Context, query string) ([]library.Place, error) {
	var r struct {
		Songs []json.RawMessage `json:"collection"`
	}
	if err := c.ask(ctx, "/search/tracks", url.Values{"q": {query}, "limit": {strconv.Itoa(SearchLimit)}}, &r); err != nil {
		return nil, err
	}
	if r.Songs == nil {
		return nil, errBadData
	}
	out, seen := []library.Place{}, map[int64]bool{}
	songs, _ := c.reading(false).take(r.Songs)
	for _, s := range songs {
		if s.full() && !seen[s.ID] && len(out) < SearchLimit {
			seen[s.ID] = true
			out = append(out, s.place())
		}
	}
	return out, nil
}

// Drawn are the columns of the picture SoundCloud draws of a song's sound. It
// draws one of every song, also of those it offers only encrypted.
func (c *Client) Drawn(ctx context.Context, p library.Place) ([]float64, error) {
	u, err := url.Parse(p.Waveform)
	if err != nil || !ownHost(u) || apiOrigin(u) {
		return nil, ErrNotFound
	}
	raw, err := c.fetch(ctx, u.String(), "")
	if err != nil {
		return nil, err
	}
	var picture struct {
		Columns []float64 `json:"samples"`
	}
	if json.Unmarshal(raw, &picture) != nil || len(picture.Columns) == 0 || len(picture.Columns) > 100_000 {
		return nil, errBadData
	}
	return picture.Columns, nil
}

// Station gives what SoundCloud plays after a song, at most fifty, without
// the song itself and those that skip names.
func (c *Client) Station(ctx context.Context, seed library.Key, skip func(library.Key) bool) ([]library.Place, error) {
	var r struct {
		Songs []json.RawMessage `json:"tracks"`
	}
	if err := c.ask(ctx, "/system-playlists/soundcloud:system-playlists:track-stations:"+url.PathEscape(seed.ID()), nil, &r); err != nil {
		return nil, err
	}
	station := c.reading(false)
	songs, _ := station.take(r.Songs)
	want := make([]song, 0, batch)
	for _, s := range songs {
		if k := key(s.ID); len(want) < batch && k != seed && (skip == nil || !skip(k)) {
			want = append(want, s)
		}
	}
	return station.complete(ctx, want)
}

// Link says that text is an address on SoundCloud.
func Link(text string) bool {
	u, err := url.Parse(strings.TrimSpace(text))
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.User != nil || u.Port() != "" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "soundcloud.com", "www.soundcloud.com", "m.soundcloud.com", "on.soundcloud.com":
		return strings.Trim(u.Path, "/") != ""
	}
	return false
}

// bare is an address without what isn't needed to find its page: who shared
// it, and whatever else somebody pasted with it.
func bare(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host != "on.soundcloud.com" {
		host = "soundcloud.com"
	}
	page := strings.TrimRight(u.Path, "/")
	if secret := "/" + u.Query().Get("secret_token"); secretSegment.FindString(secret) == secret && shareSecret(page) == "" {
		page += secret // the other way to share what is private
	}
	return (&url.URL{Scheme: "https", Host: host, Path: page}).String()
}

// Open reads the song or the list at an address, a share link too. For a
// song the list has no ID.
func (c *Client) Open(ctx context.Context, address string) (library.List, []library.Place, error) {
	if !Link(address) {
		return library.List{}, nil, ErrNotFound
	}
	address = bare(address)
	var raw json.RawMessage
	if err := c.ask(ctx, "/resolve", url.Values{"url": {address}}, &raw); err != nil {
		return library.List{}, nil, err
	}
	var what struct {
		Kind string `json:"kind"`
	}
	if json.Unmarshal(raw, &what) != nil {
		return library.List{}, nil, errBadData
	}
	switch what.Kind {
	case "track":
		s, ok := c.reading(true).song(raw)
		if !ok || !s.full() {
			return library.List{}, nil, errBadData
		}
		if secret := shareSecret(address); secret != "" {
			// Shared by its secret address: that is where it plays, and its
			// name stays here.
			s.hidden, s.Secret = true, json.RawMessage(strconv.Quote(secret))
		}
		return library.List{}, []library.Place{s.place()}, nil
	case "playlist", "system-playlist":
		return c.reading(false).list(ctx, raw, shareSecret(address))
	case "user":
		return c.reading(false).artist(ctx, raw, address)
	}
	return library.List{}, nil, ErrNotFound
}

// artistID is what the ID of a list of somebody's own songs begins with; the
// name in their page's address follows.
const artistID = "soundcloud:@"

// Artist is the list of the songs of whoever a public song is from, by the
// song's address: no songs, and only what the address says.
func Artist(page string) (library.List, bool) {
	if !trackPage(page) {
		return library.List{}, false
	}
	name, _, _ := strings.Cut(strings.TrimPrefix(page, webSite+"/"), "/")
	return ArtistList(artistID + strings.ToLower(name))
}

// ArtistList is such a list by its ID.
func ArtistList(id string) (library.List, bool) {
	name, ok := strings.CutPrefix(id, artistID)
	if !ok || !profileName.MatchString(name) || name != strings.ToLower(name) {
		return library.List{}, false
	}
	return library.List{ID: id, Kind: "artist", Address: webSite + "/" + name}, true
}

// artist reads the public songs of the person raw is, newest first.
func (r *reading) artist(ctx context.Context, raw json.RawMessage, address string) (library.List, []library.Place, error) {
	var p person
	if json.Unmarshal(raw, &p) != nil || p.ID <= 0 || p.Name == "" {
		return library.List{}, nil, errBadData
	}
	page, ok := ProfilePage(address)
	if !ok { // a short address
		if page, ok = ProfilePage(p.Page); !ok {
			return library.List{}, nil, errBadData
		}
	}
	l, ok := ArtistList(artistID + strings.ToLower(strings.TrimPrefix(page, webSite+"/")))
	if !ok {
		return library.List{}, nil, errBadData
	}
	items, err := r.newest(ctx, fmt.Sprintf("/users/%d/tracks", p.ID), artistCap)
	if err != nil {
		return library.List{}, nil, err
	}
	songs, err := r.take(items)
	if err != nil {
		return library.List{}, nil, err
	}
	places, err := r.complete(ctx, songs)
	if err != nil {
		return library.List{}, nil, err
	}
	l.Title, l.Fetched = library.Short(p.Name), time.Now()
	for _, p := range places {
		l.Songs = append(l.Songs, p.Key)
	}
	return l, places, nil
}

// list reads a whole list. secret is what the address it was opened at ends
// with. One that is private all the same was given to the listener too, unless
// it came up in a profile: then it is ErrNotFound.
func (r *reading) list(ctx context.Context, raw json.RawMessage, secret string) (library.List, []library.Place, error) {
	var l struct {
		ID      json.RawMessage   `json:"id"` // a number, or a name for one SoundCloud put together
		Title   string            `json:"title"`
		Short   string            `json:"short_title"`
		Page    string            `json:"permalink_url"`
		Sharing json.RawMessage   `json:"sharing"`
		Secret  json.RawMessage   `json:"secret_token"`
		Songs   []json.RawMessage `json:"tracks"`
	}
	r.inside(raw) // also of one that can't be read, or is too long
	id := ""
	if json.Unmarshal(raw, &l) == nil && len(l.ID) > 0 {
		if json.Unmarshal(l.ID, &id) != nil {
			id = string(l.ID)
		}
	}
	page := l.Page
	if strings.HasPrefix(page, webSite+"/discover/") {
		page = "" // what SoundCloud puts together has pages of another form
	}
	if id == "" || id == "null" || l.Songs == nil {
		return library.List{}, nil, errBadData
	}
	if len(l.Songs) > r.c.most() {
		return library.List{}, nil, errTooMany
	}
	hidden := secret != "" || private(l.Sharing, l.Secret, page)
	if hidden && r.whole && !r.signed {
		return library.List{}, nil, ErrNotFound
	}
	if secret != "" && !hasSecret(l.Secret) {
		l.Secret = json.RawMessage(strconv.Quote(secret))
	}
	r.shared = hidden
	songs, err := r.take(l.Songs)
	if err != nil {
		return library.List{}, nil, err
	}
	places, err := r.complete(ctx, songs)
	if err != nil {
		return library.List{}, nil, err
	}
	out := library.List{ID: "soundcloud:" + id, Title: l.Title, Kind: "playlist", Private: hidden,
		Address: withSecret(l.Page, l.Secret), Fetched: time.Now()}
	if out.Title == "" {
		out.Title = l.Short
	}
	for _, p := range places {
		out.Songs = append(out.Songs, p.Key)
	}
	return out, places, nil
}

// Songs are the public ones among those with these numbers.
func (c *Client) Songs(ctx context.Context, numbers []string) ([]library.Place, error) {
	var stubs []song
	for _, n := range numbers {
		if id, err := strconv.ParseInt(n, 10, 64); err == nil && id > 0 {
			stubs = append(stubs, song{ID: id})
		}
	}
	places, err := c.reading(false).complete(ctx, stubs)
	return slices.DeleteFunc(places, func(p library.Place) bool { return !p.Public }), err
}

// FoundList is a playlist as a search tells of it: without its songs.
type FoundList = source.FoundList

// SearchLists finds public playlists, without their songs: Open reads one.
func (c *Client) SearchLists(ctx context.Context, query string) ([]FoundList, error) {
	var r struct {
		Lists []json.RawMessage `json:"collection"`
	}
	if err := c.ask(ctx, "/search/playlists", url.Values{"q": {query}, "limit": {"20"}}, &r); err != nil {
		return nil, err
	}
	if r.Lists == nil {
		return nil, errBadData
	}
	out := []FoundList{}
	songs := c.reading(false)
	for _, raw := range r.Lists {
		songs.inside(raw)
		if s, ok := read(raw); ok && !s.hidden && s.Title != "" && listPage(s.Page) {
			var l struct {
				Songs  int `json:"track_count"`
				Tracks []struct {
					Artwork string `json:"artwork_url"`
				} `json:"tracks"`
			}
			json.Unmarshal(raw, &l)
			cover := s.Artwork
			for _, t := range l.Tracks {
				cover = cmp.Or(cover, t.Artwork)
			}
			out = append(out, FoundList{List: library.List{ID: fmt.Sprintf("soundcloud:%d", s.ID), Title: s.Title, Kind: "playlist", Address: s.Page},
				By: library.Short(s.User.Name), Songs: max(0, l.Songs), Cover: strings.Replace(cover, "-large.", "-t500x500.", 1)})
		}
	}
	return out, nil
}

// ProfilePage is the address of a profile, from its address or its name.
func ProfilePage(text string) (string, bool) {
	text, _, _ = strings.Cut(strings.TrimSpace(text), "?")
	name := strings.Trim(text, "/")
	if strings.Contains(name, "/") {
		if !strings.Contains(name, "://") {
			name = "https://" + name
		}
		if !Link(name) {
			return "", false
		}
		u, _ := url.Parse(name)
		if strings.EqualFold(u.Hostname(), "on.soundcloud.com") {
			return "", false // a short address, which can lead to anything
		}
		name = strings.Trim(u.Path, "/")
	}
	if !profileName.MatchString(name) {
		return "", false
	}
	return webSite + "/" + name, true
}

// Profile finds whose page an address is: a number that stays the same when
// the name changes, and the name.
func (c *Client) Profile(ctx context.Context, page string) (id int64, name string, err error) {
	var p struct {
		ID   int64  `json:"id"`
		Kind string `json:"kind"`
		Name string `json:"username"`
	}
	if err := c.ask(ctx, "/resolve", url.Values{"url": {page}}, &p); err != nil {
		return 0, "", err
	}
	if p.Kind != "user" || p.ID <= 0 {
		return 0, "", ErrNotFound
	}
	return p.ID, library.Short(p.Name), nil
}

// far tells how far the reading is: at of so many are read.
func (r *reading) far(what string, at, of int) {
	if r.step != nil {
		r.step(what, at, of)
	}
}

// Library reads what a profile likes publicly, the newest first, and its
// public playlists with the ones it likes. A part that can't be read whole is
// missing, and the error says why. Songs that SoundCloud calls private are in
// no part.
//
// A large profile takes minutes. first, if there is one, is given what is there
// so far: the likes, then the playlists again and again with one more, as read
// at no time, and the places that are new with it. A later playlist may still
// say that one of them is private (MirrorSoFar).
//
// signed reads it as the account that is signed in: with what is private, and
// with what SoundCloud puts together for it. Private songs come as such.
//
// step is told how far it is: that so many of the "likes", "playlists" or
// "mixes" are read, of 0 while it isn't known how many there are.
func (c *Client) Library(ctx context.Context, profile int64, signed bool, first func(library.Part, []library.Place), step func(what string, at, of int)) (parts []library.Part, places []library.Place, failed error) {
	r := c.reading(false)
	r.whole, r.signed, r.step = true, signed, step
	r.far("likes", 0, 0)
	kinds := []func(context.Context, int64) (library.Part, []library.Place, error){r.likes, r.playlists}
	if signed {
		id, _, err := c.Me(ctx, "")
		if err == nil && id != profile {
			err = ErrOther
		}
		if err != nil {
			return nil, nil, err
		}
		kinds = append(kinds, r.together)
	}
	if first != nil {
		r.first = func(part library.Part, places []library.Place) {
			part.Likes, part.Lists, places = slices.Clone(part.Likes), slices.Clone(part.Lists), slices.Clone(places)
			for i := range part.Lists {
				part.Lists[i].Songs = slices.Clone(part.Lists[i].Songs)
			}
			parts, places := r.open([]library.Part{part}, places)
			parts[0].Fetched, parts[0].SignedIn = time.Time{}, signed
			first(parts[0], places)
		}
	}
	for _, read := range kinds {
		part, in, err := read(ctx, profile)
		if err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		if part.Name == "likes" && first != nil {
			r.first(part, in)
		}
		part.SignedIn = signed
		parts, places = append(parts, part), append(places, in...)
	}
	parts, places = r.open(parts, places)
	return parts, places, failed
}

// ErrOther says that the sign-in is another account's than was thought.
var ErrOther = source.Fail(source.Other, "soundcloud: another account is signed in")

// ClientID is what SoundCloud knows a guest's browser by.
func (c *Client) ClientID(ctx context.Context) (string, error) { return c.id(ctx) }

// Me is the account that access is of, or, where that is "", the one that is
// signed in.
func (c *Client) Me(ctx context.Context, access string) (id int64, name string, err error) {
	var p struct {
		ID   int64  `json:"id"`
		Kind string `json:"kind"`
		Name string `json:"username"`
		Page string `json:"permalink"`
	}
	if access == "" {
		err = c.signed(ctx, "/me", nil, &p)
	} else {
		err = c.askAs(ctx, access, "/me", nil, &p)
	}
	var h *HTTPError
	switch {
	case errors.As(err, &h) && (h.Status == 401 || h.Status == 403):
		return 0, "", ErrSignIn
	case err != nil:
		return 0, "", err
	case p.ID <= 0 || p.Kind != "" && p.Kind != "user":
		return 0, "", errBadData
	}
	return p.ID, library.Short(cmp.Or(strings.TrimSpace(p.Name), p.Page, "account "+strconv.FormatInt(p.ID, 10))), nil
}

// What SoundCloud puts together for an account, by a word in its name there.
var together = []struct {
	word, kind string
	most       int
}{{"made-for-you", "mix", 12}, {"your-moods", "mix", 12}, {"artist-stations", "station", 6}, {"personalized-tracks", "related", 6}, {"liked-by", "pick", 6}}

// together reads those lists.
func (r *reading) together(ctx context.Context, _ int64) (library.Part, []library.Place, error) {
	part := library.Part{Name: "together", Fetched: time.Now()}
	r.far("mixes", 0, 0)
	groups, err := r.pages(ctx, "/mixed-selections", listCap, func(json.RawMessage) {})
	if err != nil {
		return part, nil, err
	}
	var places []library.Place
	names, all := make([][]string, len(together)), 0
	planned := map[string]bool{} // if every list can be read; one that can't only makes it fewer
	for i, kind := range together {
		for _, raw := range groups {
			var group struct {
				Name  string `json:"urn"`
				Items struct {
					Lists []struct {
						Name string `json:"urn"`
					} `json:"collection"`
				} `json:"items"`
			}
			if json.Unmarshal(raw, &group) != nil || !strings.Contains(group.Name, ":"+kind.word) {
				continue
			}
			for _, l := range group.Items.Lists {
				if strings.Contains(l.Name, ":system-playlists:") {
					names[i] = append(names[i], l.Name)
				}
			}
		}
		n := 0
		for _, name := range names[i] {
			if n < kind.most && !planned[name] {
				planned[name] = true
				n++
			}
		}
		all += n
	}
	var bad error
	done, seen := 0, map[string]bool{} // done: of the kinds before this one
	for i, kind := range together {
		n := 0
		for _, name := range names[i] {
			if n == kind.most || seen[name] { // beyond what there is room for it may still come with the next kind
				continue
			}
			seen[name] = true
			r.far("mixes", done+n, all)
			var raw json.RawMessage
			err := r.ask(ctx, "/system-playlists/"+url.PathEscape(name), nil, &raw)
			var got library.List
			var in []library.Place
			if err == nil {
				got, in, err = r.list(ctx, raw, "")
			}
			if errors.Is(err, ErrSignIn) || Passing(err) || ctx.Err() != nil {
				return part, nil, err
			}
			if err != nil {
				bad = err
			}
			if err != nil || len(got.Songs) == 0 {
				continue // one of many
			}
			n++
			got.Kind, got.Private = kind.kind, false
			part.Lists, places = append(part.Lists, got), append(places, in...)
			if r.first != nil {
				r.first(part, in)
			}
		}
		done += n
	}
	if len(part.Lists) == 0 && bad != nil { // they aren't gone by that
		return part, nil, bad
	}
	return part, places, nil
}

func (r *reading) likes(ctx context.Context, profile int64) (library.Part, []library.Place, error) {
	part := library.Part{Name: "likes", Fetched: time.Now()}
	items, err := r.pages(ctx, fmt.Sprintf("/users/%d/track_likes", profile), r.c.most(), func(like json.RawMessage) {
		var l struct {
			Song json.RawMessage `json:"track"`
		}
		json.Unmarshal(like, &l)
		r.song(l.Song)
	})
	if err != nil {
		return part, nil, err
	}
	songs, at := make([]json.RawMessage, 0, len(items)), map[library.Key]time.Time{}
	last, missing := part.Fetched, 0
	for _, raw := range items {
		var like struct {
			At   string          `json:"created_at"`
			Song json.RawMessage `json:"track"`
		}
		if json.Unmarshal(raw, &like) != nil {
			return part, nil, errBadData
		}
		if none(like.Song) {
			missing++
			continue
		}
		// SoundCloud gives the newest first. One without a date, or with one
		// that doesn't fit, stands where it was given.
		if t, err := time.Parse(time.RFC3339, like.At); err == nil && t.Before(last) {
			last = t
		}
		songs = append(songs, like.Song)
		if s, ok := read(like.Song); ok && at[key(s.ID)].IsZero() {
			at[key(s.ID)] = last
		}
	}
	if missing > 0 && missing == len(items) {
		return part, nil, errBadData // no like at all has a song: that is no answer
	}
	stubs, err := r.take(songs)
	if err != nil {
		return part, nil, err
	}
	places, err := r.complete(ctx, stubs)
	if err != nil {
		return part, nil, err
	}
	for _, p := range places {
		part.Likes = append(part.Likes, library.Like{Key: p.Key, At: at[p.Key]})
	}
	return part, places, nil
}

// none is a value that isn't there, or is given as none.
func none(raw json.RawMessage) bool { return len(raw) == 0 || string(raw) == "null" }

func (r *reading) playlists(ctx context.Context, profile int64) (library.Part, []library.Place, error) {
	part := library.Part{Name: "playlists", Fetched: time.Now()}
	r.far("playlists", 0, 0)
	stubs, err := r.pages(ctx, fmt.Sprintf("/users/%d/playlists_without_albums", profile), listCap, r.inside)
	if err != nil {
		return part, nil, err
	}
	liked, err := r.pages(ctx, fmt.Sprintf("/users/%d/playlist_likes", profile), listCap, func(like json.RawMessage) {
		var l struct {
			List json.RawMessage `json:"playlist"`
		}
		json.Unmarshal(like, &l)
		r.inside(l.List)
	})
	if err != nil {
		return part, nil, err
	}
	for _, raw := range liked {
		var like struct {
			List json.RawMessage `json:"playlist"`
		}
		if json.Unmarshal(raw, &like) != nil || like.List == nil {
			return part, nil, errBadData
		}
		if !none(like.List) {
			stubs = append(stubs, like.List)
		}
	}
	// A list's stub reads like a song's. The numbers of the two are apart.
	names := &reading{c: &Client{}, whole: true, signed: r.signed, hidden: map[int64]bool{}}
	lists, err := names.take(stubs)
	if err != nil {
		return part, nil, err
	}
	var places []library.Place
	var failed error // of a list or a few; those after them are shown all the same
	bad, seen := 0, map[int64]bool{}
	lists = slices.DeleteFunc(lists, func(l song) bool { was := seen[l.ID]; seen[l.ID] = true; return was })
	for i, stub := range lists {
		r.far("playlists", i, len(lists))
		var raw json.RawMessage
		var query url.Values
		var secret string
		if r.signed && json.Unmarshal(stub.Secret, &secret) == nil && secret != "" {
			query = url.Values{"secret_token": {secret}}
		}
		err := r.ask(ctx, "/playlists/"+strconv.FormatInt(stub.ID, 10), query, &raw)
		var l library.List
		var in []library.Place
		if err == nil {
			l, in, err = r.list(ctx, raw, "")
		}
		if errors.Is(err, ErrNotFound) {
			continue // gone, or private
		}
		if err != nil && answered(err) && !Limited(err) && bad < 3 {
			bad, failed = bad+1, err
			continue
		}
		if err != nil {
			return part, nil, err
		}
		part.Lists, places = append(part.Lists, l), append(places, in...)
		if len(part.Lists) > listCap || len(places) > r.c.most() {
			return part, nil, errTooMany
		}
		if r.first != nil {
			r.first(part, in)
		}
	}
	return part, places, failed
}

// pages reads a whole collection. Half of one is none: what is missing in it
// would look as if the listener had taken it out. each sees all that came.
func (r *reading) pages(ctx context.Context, path string, most int, each func(json.RawMessage)) ([]json.RawMessage, error) {
	return r.collection(ctx, path, most, false, each)
}

// newest reads the first so many of a collection, or all where it has fewer.
func (r *reading) newest(ctx context.Context, path string, most int) ([]json.RawMessage, error) {
	return r.collection(ctx, path, most, true, func(json.RawMessage) {})
}

func (r *reading) collection(ctx context.Context, path string, most int, cut bool, each func(json.RawMessage)) ([]json.RawMessage, error) {
	var items []json.RawMessage
	query, asked := url.Values{"limit": {"200"}}, map[string]bool{}
	for range pageCap {
		asked[path+"?"+query.Encode()] = true
		var page struct {
			Items []json.RawMessage `json:"collection"`
			Next  string            `json:"next_href"`
		}
		if err := r.ask(ctx, path, query, &page); err != nil {
			return nil, err
		}
		if page.Items == nil {
			return nil, errBadData
		}
		for _, item := range page.Items {
			each(item)
		}
		items = append(items, page.Items...)
		if cut && len(items) >= most {
			return items[:most], nil
		}
		if len(items) > most {
			return nil, errTooMany
		}
		if page.Next == "" {
			return items, nil
		}
		u, err := url.Parse(page.Next)
		if err != nil || !apiOrigin(u) || u.Fragment != "" {
			return nil, errBadData
		}
		if query, err = url.ParseQuery(u.RawQuery); err != nil {
			return nil, errBadData
		}
		query.Del("client_id")
		if path = u.EscapedPath(); asked[path+"?"+query.Encode()] {
			return nil, errBadData
		}
	}
	return nil, errTooMany
}
