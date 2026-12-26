package youtube

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type answers func(*http.Request, string) string

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		body, _ = io.ReadAll(r.Body)
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Request: r, Body: io.NopCloser(strings.NewReader(a(r, string(body))))}, nil
}

func row(id string) string {
	return `{"musicResponsiveListItemRenderer":{"playlistItemData":{"videoId":"` + id + `"},
 "flexColumns":[{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Song ` + id + `"}]}}},
 {"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Someone"}]}}}],
 "fixedColumns":[{"musicResponsiveListItemFixedColumnRenderer":{"text":{"runs":[{"text":"4:28"}]}}}]}}`
}

func next(token string) string {
	return `{"continuationItemRenderer":{"continuationEndpoint":{"continuationCommand":{"token":"` + token + `"}}}}`
}

func TestOpenReadsEveryPage(t *testing.T) {
	const id = "PLabcdefghijklmnop"
	c := &Client{HTTP: &http.Client{Transport: answers(func(_ *http.Request, body string) string {
		switch {
		case strings.Contains(body, `"browseId":"VL`+id+`"`):
			return `{"header":{"musicResponsiveHeaderRenderer":{"title":{"runs":[{"text":"Evening"}]}}},"contents":[{"musicPlaylistShelfRenderer":{"contents":[` +
				row("abcdefghij1") + "," + row("abcdefghij2") + "," + next("two") + `]}},` + next("suggestions") + `]}`
		case strings.Contains(body, `"continuation":"two"`):
			return `{"onResponseReceivedActions":[{"appendContinuationItemsAction":{"continuationItems":[` + row("abcdefghij3") + `]}}]}`
		}
		t.Errorf("asked for something else: %s", body)
		return `{}`
	})}}
	l, songs, err := c.Open(t.Context(), id)
	if err != nil || l.Title != "Evening" || len(songs) != 3 || songs[2].Title != "Song abcdefghij3" || songs[0].Length.Seconds() != 268 {
		t.Fatalf("%+v, %v", l, err)
	}
}

func TestOpenAnAlbumAndNothing(t *testing.T) {
	songs := row("abcdefghij1")
	c := &Client{HTTP: &http.Client{Transport: answers(func(r *http.Request, _ string) string {
		if r.URL.Path == "/oembed" {
			return `{"title":"Album - Blue"}`
		}
		return `{"contents":[{"musicPlaylistShelfRenderer":{"contents":[` + songs + `]}}]}`
	})}}
	if l, _, err := c.Open(t.Context(), "OLAK5uy_abcdefghijkl"); err != nil || l.Title != "Blue" {
		t.Fatalf("album: %q, %v", l.Title, err)
	}
	songs = ""
	if _, _, err := c.Open(t.Context(), "PLabcdefghijklmnop"); !errors.Is(err, ErrNoList) {
		t.Fatalf("nothing in it: %v", err)
	}
}

func TestPlaylist(t *testing.T) {
	for address, want := range map[string]string{
		"https://www.youtube.com/playlist?list=PLabcdefghijklmnop&si=x":        "PLabcdefghijklmnop",
		" https://music.youtube.com/playlist?list=OLAK5uy_abcdefghijkl ":       "OLAK5uy_abcdefghijkl",
		"https://www.youtube.com/watch?v=abcdefghij1&list=PLabcdefghijklmnop":  "",
		"https://www.youtube.com/playlist?list=RDabcdefghijklmnop":             "",
		"https://www.youtube.com/playlist?list=PL../../abcdefghijk":            "",
		"https://www.youtube.com.example.com/playlist?list=PLabcdefghijklmnop": "",
		"https://user@www.youtube.com/playlist?list=PLabcdefghijklmnop":        "",
		"PLabcdefghijklmnop": "",
	} {
		if got := Playlist(address); got != want {
			t.Errorf("Playlist(%q) = %q, want %q", address, got, want)
		}
	}
}
