package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"afloat/library"
	"afloat/source"
)

// ErrNoList is the answer for a playlist that is private, empty or gone.
var ErrNoList = source.Fail(source.Missing, "YouTube: the playlist is private, empty or gone")

// errCut is a playlist whose songs broke off. Half of one is none.
var errCut = errors.New("YouTube: the playlist broke off")

// listPages is the most pages, of a hundred songs, read of one playlist.
const listPages = 100

// Playlists people make, their uploads, and albums. The mixes YouTube makes
// up for a listener (RD…) are never the same twice.
var listID = regexp.MustCompile(`^(PL|UU|FL|OLAK5uy_)[0-9A-Za-z_-]{10,60}$`)

// Playlist is the playlist an address names, "" for none. The address of a
// video that was opened from a playlist names the video.
func Playlist(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Port() != "" || u.Path != "/playlist" {
		return ""
	}
	switch strings.ToLower(u.Hostname()) {
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com":
		if id := u.Query().Get("list"); listID.MatchString(id) {
			return id
		}
	}
	return ""
}

// Link says that text is an address of a video or a playlist here.
func Link(text string) bool { return Video(text) != "" || Playlist(text) != "" }

// ListPage is a playlist's address.
func ListPage(id string) string { return "https://www.youtube.com/playlist?list=" + id }

// Open reads a whole playlist, public or unlisted, or an album.
func (c *Client) Open(ctx context.Context, id string) (library.List, []library.Place, error) {
	l := library.List{ID: "youtube:" + id, Kind: "playlist", Address: ListPage(id), Fetched: time.Now()}
	var places []library.Place
	if !listID.MatchString(id) {
		return l, nil, ErrNoList
	}
	ask := map[string]any{"browseId": "VL" + id}
	asked := map[string]bool{}
	for page := 0; ; page++ {
		raw, err := c.ask(ctx, listAddress, ask)
		if err != nil {
			return l, nil, err // half a playlist is none
		}
		found, err := parse(raw)
		if err != nil {
			return l, nil, err
		}
		var whole any
		if json.Unmarshal(raw, &whole) != nil {
			return l, nil, errors.New("YouTube: unreadable answer")
		}
		if l.Title == "" {
			l.Title = listTitle(whole)
		}
		if page > 0 && !goesOn(whole) {
			return l, nil, errCut
		}
		places = append(places, found...)
		next := nextPage(whole)
		if next == "" {
			break
		}
		if asked[next] || page+1 == listPages {
			return l, nil, errCut
		}
		asked[next] = true
		ask = map[string]any{"continuation": next}
	}
	if len(places) == 0 {
		return l, nil, ErrNoList
	}
	if l.Title == "" { // an album's answer has none
		if name, _, err := c.title(ctx, ListPage(id)); err == nil {
			l.Title = strings.TrimPrefix(name, "Album - ")
		} else {
			l.Title = "YouTube playlist"
		}
	}
	for _, p := range places {
		l.Songs = append(l.Songs, p.Key)
	}
	return l, places, nil
}

// each hands visit every value called name within v.
func each(v any, name string, visit func(map[string]any)) {
	switch v := v.(type) {
	case []any:
		for _, e := range v {
			each(e, name, visit)
		}
	case map[string]any:
		for k, e := range v {
			if m, ok := e.(map[string]any); ok && k == name {
				visit(m)
			}
			each(e, name, visit)
		}
	}
}

func listTitle(whole any) (title string) {
	each(whole, "musicResponsiveHeaderRenderer", func(h map[string]any) {
		var v struct {
			Title struct {
				Runs []run `json:"runs"`
			} `json:"title"`
		}
		if raw, err := json.Marshal(h); err == nil && json.Unmarshal(raw, &v) == nil && title == "" {
			for _, r := range v.Title.Runs {
				title += r.Text
			}
		}
	})
	return library.Short(title)
}

// goesOn says that an answer holds a playlist's following songs.
func goesOn(whole any) (yes bool) {
	each(whole, "appendContinuationItemsAction", func(map[string]any) { yes = true })
	return yes
}

// nextPage is the token for a playlist's following songs, "" at its end. The
// answer names other pages too (songs YouTube suggests); only the one that
// stands at the end of the songs is meant.
func nextPage(whole any) (token string) {
	last := func(songs any) {
		all, _ := songs.([]any)
		if len(all) > 0 && token == "" {
			each(all[len(all)-1], "continuationCommand", func(c map[string]any) { token, _ = c["token"].(string) })
		}
	}
	each(whole, "musicPlaylistShelfRenderer", func(s map[string]any) { last(s["contents"]) })
	each(whole, "appendContinuationItemsAction", func(s map[string]any) { last(s["continuationItems"]) })
	return token
}
