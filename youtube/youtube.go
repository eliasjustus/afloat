// Package youtube finds songs on YouTube without an account: YouTube Music's
// own search for the names, lengths and covers. The sound's address is
// looked up by the engine, through yt-dlp. All it finds is public: whoever has
// an address can see it.
package youtube

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"afloat/library"
	"afloat/source"
)

const (
	searchAddress = "https://music.youtube.com/youtubei/v1/search?prettyPrint=false"
	listAddress   = "https://music.youtube.com/youtubei/v1/browse?prettyPrint=false"
	radioAddress  = "https://music.youtube.com/youtubei/v1/next?prettyPrint=false"
	namesAddress  = "https://www.youtube.com/oembed?format=json&url="
	songsOnly     = "EgWKAQIIAWoKEAkQBRAKEAMQBA=="
	videosOnly    = "EgWKAQIQAWoKEAkQChAFEAMQBA=="
	answerLimit   = 8 << 20
	coverSide     = 544
)

var videoID = regexp.MustCompile(`^[0-9A-Za-z_-]{11}$`)

// ErrNetwork is no answer from YouTube at all.
var ErrNetwork = source.Fail(source.Passing, "YouTube: the request failed")

// Client asks YouTube. It keeps no cookies and signs in nowhere.
type Client struct {
	HTTP  *http.Client
	pages pages
}

func New() *Client { return &Client{HTTP: &http.Client{Timeout: 15 * time.Second}} }

// Page is a video's address.
func Page(id string) string { return "https://www.youtube.com/watch?v=" + id }

// at is the place of a video.
func at(id string) library.Place {
	return library.Place{Key: library.KeyOf(library.YouTube, id), Address: Page(id), Public: true}
}

// Video is the video an address names, "" for none.
func Video(address string) string {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Port() != "" {
		return ""
	}
	id := ""
	switch strings.ToLower(u.Hostname()) {
	case "youtu.be":
		id = strings.Trim(u.Path, "/")
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com":
		if id = u.Query().Get("v"); u.Path != "/watch" {
			id = strings.TrimPrefix(u.Path, "/shorts/")
		}
	}
	if !videoID.MatchString(id) {
		return ""
	}
	return id
}

// Search finds songs, and the videos YouTube Music lists beside them (edits,
// uploads by listeners), the first few of both ahead of the rest. An address
// of a video finds that one.
func (c *Client) Search(ctx context.Context, query string) ([]library.Place, error) {
	if id := Video(query); id != "" {
		t, err := c.named(ctx, id)
		if err != nil {
			return nil, err
		}
		return []library.Place{t}, nil
	}
	var found [2][]library.Place
	var errs [2]error
	var both sync.WaitGroup
	for i, kind := range [2]string{songsOnly, videosOnly} {
		both.Go(func() { found[i], errs[i] = c.list(ctx, query, kind) })
	}
	both.Wait()
	if errs[0] != nil && errs[1] != nil {
		return nil, errs[0]
	}
	return merge(found[0], found[1]), nil
}

// merge puts four songs, then two videos, ahead of the other songs and videos.
func merge(songs, videos []library.Place) []library.Place {
	s, v := min(4, len(songs)), min(2, len(videos))
	var out []library.Place
	seen := map[library.Key]bool{}
	for _, part := range [][]library.Place{songs[:s], videos[:v], songs[s:], videos[v:]} {
		for _, t := range part {
			if !seen[t.Key] {
				seen[t.Key] = true
				out = append(out, t)
			}
		}
	}
	return out
}

func (c *Client) list(ctx context.Context, query, kind string) ([]library.Place, error) {
	raw, err := c.ask(ctx, searchAddress, map[string]any{"query": query, "params": kind})
	if err != nil {
		return nil, err
	}
	return parse(raw)
}

func (c *Client) ask(ctx context.Context, address string, what map[string]any) ([]byte, error) {
	version := "1." + time.Now().UTC().AddDate(0, 0, -2).Format("20060102") + ".01.00"
	what["context"] = map[string]any{"client": map[string]string{"clientName": "WEB_REMIX", "clientVersion": version, "hl": "en"}}
	body, err := json.Marshal(what)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://music.youtube.com")
	return c.read(req)
}

func (c *Client) read(req *http.Request) ([]byte, error) {
	req.Header.Set("User-Agent", "Mozilla/5.0")
	direct := *c.HTTP // what is asked goes nowhere else
	direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := direct.Do(req)
	if err != nil {
		if ctx := req.Context(); ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrNetwork
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("YouTube: HTTP error %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, answerLimit+1))
	if ctx := req.Context(); err != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, ErrNetwork
	}
	if len(raw) > answerLimit {
		return nil, errors.New("YouTube: the answer is too long")
	}
	return raw, nil
}

type run struct {
	Text string `json:"text"`
}
type thumbnails []struct {
	URL string `json:"url"`
}
type item struct {
	Data struct {
		Video string `json:"videoId"`
	} `json:"playlistItemData"`
	Columns []struct {
		Column struct {
			Text struct {
				Runs []run `json:"runs"`
			} `json:"text"`
		} `json:"musicResponsiveListItemFlexColumnRenderer"`
	} `json:"flexColumns"`
	Fixed []struct {
		Column struct {
			Text struct {
				Runs []run `json:"runs"`
			} `json:"text"`
		} `json:"musicResponsiveListItemFixedColumnRenderer"`
	} `json:"fixedColumns"` // a playlist's lengths stand here
	Thumbnail struct {
		Music struct {
			Thumbnail struct {
				Thumbnails thumbnails `json:"thumbnails"`
			} `json:"thumbnail"`
		} `json:"musicThumbnailRenderer"`
	} `json:"thumbnail"`
}

// parse reads the songs out of a search's answer, wherever they stand in it.
func parse(raw []byte) ([]library.Place, error) {
	var whole any
	if err := json.Unmarshal(raw, &whole); err != nil {
		return nil, errors.New("YouTube: unreadable answer")
	}
	return songsIn(whole), nil
}

// songsIn walks search and playlist responses in display order.
func songsIn(whole any) []library.Place {
	var out []library.Place
	var walk func(any)
	walk = func(v any) {
		switch v := v.(type) {
		case []any:
			for _, e := range v {
				walk(e)
			}
		case map[string]any:
			if found, ok := v["musicResponsiveListItemRenderer"]; ok {
				again, err := json.Marshal(found)
				var it item
				if err == nil && json.Unmarshal(again, &it) == nil {
					if t, ok := it.track(); ok {
						out = append(out, t)
					}
				}
				return
			}
			for _, name := range []string{"contents", "tabbedSearchResultsRenderer", "tabs", "tabRenderer", "content",
				"sectionListRenderer", "musicShelfRenderer", "itemSectionRenderer", "twoColumnBrowseResultsRenderer", "secondaryContents",
				"musicPlaylistShelfRenderer", "onResponseReceivedActions", "appendContinuationItemsAction", "continuationItems"} {
				if e, ok := v[name]; ok {
					walk(e)
				}
			}
		}
	}
	walk(whole)
	return out
}

func (it item) track() (library.Place, bool) {
	id := it.Data.Video
	if !videoID.MatchString(id) || len(it.Columns) < 2 {
		return library.Place{}, false
	}
	t := at(id)
	for _, r := range it.Columns[0].Column.Text.Runs {
		t.Title += r.Text
	}
	if t.Title = library.Short(t.Title); t.Title == "" {
		return library.Place{}, false
	}
	// "Artist, Artist & Artist • Album • 3:47", or "Uploader • 1M views • 3:47".
	parts, part := []string{}, ""
	for _, r := range it.Columns[1].Column.Text.Runs {
		if strings.TrimSpace(r.Text) == "•" {
			parts, part = append(parts, part), ""
			continue
		}
		part += r.Text
	}
	parts = append(parts, part)
	t.Artist = library.Short(parts[0])
	t.Length = clock(parts[len(parts)-1])
	if len(it.Fixed) > 0 && len(it.Fixed[0].Column.Text.Runs) > 0 {
		t.Length = clock(it.Fixed[0].Column.Text.Runs[0].Text)
	}
	if t.Length == 0 || t.Length > 3*time.Hour {
		return library.Place{}, false // a live broadcast, or no song
	}
	if all := it.Thumbnail.Music.Thumbnail.Thumbnails; len(all) > 0 {
		t.Cover = cover(id, all[len(all)-1].URL)
	}
	return t, true
}

// clock reads "3:47" or "1:02:03", 0 for anything else.
func clock(s string) time.Duration {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0
	}
	total := 0
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return 0
		}
		total = total*60 + n
	}
	return time.Duration(total) * time.Second
}

var coverSize = regexp.MustCompile(`=w\d+-h\d+(-[^/]*)?$`)

// cover is the address of the larger cover: a record's own square one, or
// the video's still, which is cut to a square once it is here.
func cover(id, small string) string {
	u, err := url.Parse(small)
	if err == nil && picture(u) && coverSize.MatchString(small) {
		return coverSize.ReplaceAllString(small, fmt.Sprintf("=w%d-h%d-l90-rj", coverSide, coverSide))
	}
	return "https://i.ytimg.com/vi/" + id + "/hq720.jpg"
}

// picture reports an address covers are fetched from.
func picture(u *url.URL) bool {
	host := strings.ToLower(u.Hostname())
	return u.Scheme == "https" && u.User == nil && u.Port() == "" &&
		(host == "i.ytimg.com" || strings.HasSuffix(host, ".googleusercontent.com"))
}

// named is one video by its address: YouTube tells its name and uploader.
func (c *Client) named(ctx context.Context, id string) (library.Place, error) {
	title, author, err := c.title(ctx, Page(id))
	if err != nil {
		return library.Place{}, err
	}
	t := at(id)
	t.Title, t.Artist, t.Cover = title, strings.TrimSuffix(author, " - Topic"), cover(id, "")
	return t, nil
}

// title asks for the title, and the author where there is one, of a page.
func (c *Client) title(ctx context.Context, page string) (title, author string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, namesAddress+url.QueryEscape(page), nil)
	if err != nil {
		return "", "", err
	}
	raw, err := c.read(req)
	if err != nil {
		return "", "", err
	}
	var v struct {
		Title  string `json:"title"`
		Author string `json:"author_name"`
	}
	if json.Unmarshal(raw, &v) != nil || strings.TrimSpace(v.Title) == "" {
		return "", "", errors.New("YouTube: unreadable answer")
	}
	return library.Short(v.Title), library.Short(v.Author), nil
}
