package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"afloat/library"
)

// Radio is what YouTube Music plays after a video, its first the video itself.
func (c *Client) Radio(ctx context.Context, id string) ([]library.Place, error) {
	if !videoID.MatchString(id) {
		return nil, errors.New("YouTube: not a video")
	}
	return c.radio(ctx, id, "")
}

// Further is what YouTube Music plays behind what Radio or Further gave for
// the video last. It stays near that video, however far it goes. Without an
// error and without songs there is no more. Where that isn't known any more, it
// begins anew.
func (c *Client) Further(ctx context.Context, id string) ([]library.Place, error) {
	c.pages.Lock()
	page, known := c.pages.next[id]
	c.pages.Unlock()
	if known && page == "" {
		return nil, nil
	}
	return c.radio(ctx, id, page)
}

// pages are where the next songs behind a video are, for the videos asked for
// last.
type pages struct {
	sync.Mutex
	next map[string]string
}

const pagesKept = 20

func (c *Client) radio(ctx context.Context, id, page string) ([]library.Place, error) {
	what := map[string]any{"videoId": id, "playlistId": "RDAMVM" + id, "isAudioOnly": true}
	if page != "" {
		what["continuation"] = page
	}
	raw, err := c.ask(ctx, radioAddress, what)
	if err != nil {
		return nil, err
	}
	var whole any
	if json.Unmarshal(raw, &whole) != nil {
		return nil, errors.New("YouTube: unreadable answer")
	}
	var out []library.Place
	add := func(panel map[string]any) {
		songs, _ := panel["contents"].([]any)
		for _, song := range songs { // in their order
			if row, ok := song.(map[string]any); ok {
				if pair, ok := row["playlistPanelVideoWrapperRenderer"].(map[string]any); ok {
					song = pair["primaryRenderer"] // with it comes its video, the same song once more
				}
			}
			each(song, "playlistPanelVideoRenderer", func(v map[string]any) {
				if t, ok := panelTrack(v); ok && len(out) < 100 {
					out = append(out, t)
				}
			})
		}
	}
	each(whole, "playlistPanelRenderer", add)
	each(whole, "playlistPanelContinuation", add)
	next := ""
	each(whole, "nextRadioContinuationData", func(v map[string]any) { next, _ = v["continuation"].(string) })
	c.pages.Lock()
	defer c.pages.Unlock()
	if c.pages.next == nil || len(c.pages.next) >= pagesKept && c.pages.next[id] == "" {
		c.pages.next = map[string]string{}
	}
	if c.pages.next[id] = next; next == page {
		c.pages.next[id] = "" // it leads nowhere
	}
	return out, nil
}

func panelTrack(found map[string]any) (library.Place, bool) {
	var v struct {
		Video string `json:"videoId"`
		Title struct {
			Runs []run `json:"runs"`
		} `json:"title"`
		Byline struct {
			Runs []run `json:"runs"`
		} `json:"longBylineText"`
		Length struct {
			Runs []run `json:"runs"`
		} `json:"lengthText"`
		Thumbnail struct {
			Thumbnails thumbnails `json:"thumbnails"`
		} `json:"thumbnail"`
	}
	raw, err := json.Marshal(found)
	if err != nil || json.Unmarshal(raw, &v) != nil || !videoID.MatchString(v.Video) || len(v.Length.Runs) == 0 {
		return library.Place{}, false
	}
	t := at(v.Video)
	t.Length = clock(v.Length.Runs[0].Text)
	for _, r := range v.Title.Runs {
		t.Title += r.Text
	}
	for _, r := range v.Byline.Runs { // "Artist, Artist • Album • 2001"
		if strings.TrimSpace(r.Text) == "•" {
			break
		}
		t.Artist += r.Text
	}
	t.Title, t.Artist = library.Short(t.Title), library.Short(t.Artist)
	from := ""
	if n := len(v.Thumbnail.Thumbnails); n > 0 {
		from = v.Thumbnail.Thumbnails[n-1].URL
	}
	t.Cover = cover(v.Video, from)
	return t, t.Title != "" && t.Length > 0
}
