package youtube

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"afloat/library"
)

func TestRadio(t *testing.T) {
	song := func(id, title, length string) string {
		return `{"playlistPanelVideoRenderer":{"videoId":"` + id + `","title":{"runs":[{"text":"` + title + `"}]},
 "longBylineText":{"runs":[{"text":"One"},{"text":", "},{"text":"Two"},{"text":" • "},{"text":"Album"},{"text":" • "},{"text":"2001"}]},
 "lengthText":{"runs":[{"text":"` + length + `"}]}}}`
	}
	lost := false
	c := &Client{HTTP: &http.Client{Transport: answers(func(_ *http.Request, body string) string {
		switch {
		case lost:
			return "<html>"
		case strings.Contains(body, `"continuation":"p1"`):
			return `{"continuationContents":{"playlistPanelContinuation":{"contents":[` + song("abcdefghij4", "Fourth", "3:00") + `],"continuations":[{"nextRadioContinuationData":{"continuation":"p2"}}]}}}`
		case strings.Contains(body, `"continuation":"p2"`): // the last leads to itself
			return `{"continuationContents":{"playlistPanelContinuation":{"contents":[` + song("abcdefghij5", "Fifth", "3:00") + `],"continuations":[{"nextRadioContinuationData":{"continuation":"p2"}}]}}}`
		}
		return `{"contents":[{"playlistPanelRenderer":{"contents":[` + song("abcdefghij1", "First", "3:00") + "," + song("abcdefghij2", "Second", "4:10") + "," +
			song("abcdefghij3", "Live", "") + `],"continuations":[{"nextRadioContinuationData":{"continuation":"p1"}}]}}]}`
	})}}
	got, err := c.Radio(t.Context(), "abcdefghij1")
	if err != nil || len(got) != 2 || got[1].Title != "Second" || got[1].Artist != "One, Two" || got[1].Length != 250*time.Second ||
		got[1].Key != "youtube:abcdefghij2" || got[1].Cover == "" {
		t.Fatalf("%+v, %v", got, err)
	}
	further := func(want library.Key) {
		t.Helper()
		if got, err := c.Further(t.Context(), "abcdefghij1"); err != nil || len(got) != 1 || got[0].Key != want {
			t.Fatalf("%+v, %v; want %s", got, err, want)
		}
	}
	further("youtube:abcdefghij4")
	lost = true
	if _, err := c.Further(t.Context(), "abcdefghij1"); err == nil {
		t.Fatal("an answer that can't be read is taken for the end")
	}
	lost = false
	further("youtube:abcdefghij5") // it goes on where it was
	if got, err := c.Further(t.Context(), "abcdefghij1"); err != nil || len(got) != 0 {
		t.Fatalf("behind the last: %+v, %v", got, err)
	}
	if got, err := (&Client{HTTP: c.HTTP}).Further(t.Context(), "abcdefghij1"); err != nil || len(got) != 2 {
		t.Fatalf("one that doesn't know any more where it was: %+v, %v", got, err)
	}
}

// YouTube Music pairs a song with its video. They are one song.
func TestRadioOfPairs(t *testing.T) {
	song := func(id, title string) string {
		return `{"playlistPanelVideoRenderer":{"videoId":"` + id + `","title":{"runs":[{"text":"` + title + `"}]},"longBylineText":{"runs":[{"text":"One"}]},"lengthText":{"runs":[{"text":"3:00"}]}}}`
	}
	c := &Client{HTTP: &http.Client{Transport: answers(func(*http.Request, string) string {
		return `{"contents":[{"playlistPanelRenderer":{"contents":["odd",` + song("abcdefghij1", "First") + `,{"playlistPanelVideoWrapperRenderer":{"primaryRenderer":` + song("abcdefghij2", "Second") +
			`,"counterpart":[{"counterpartRenderer":` + song("abcdefghij3", "Second (Official Video)") + `}]}}]}}]}`
	})}}
	for range 20 { // in whatever order the parts of an answer are looked through
		if got, err := c.Radio(t.Context(), "abcdefghij1"); err != nil || len(got) != 2 || got[1].Key != "youtube:abcdefghij2" {
			t.Fatalf("%+v, %v", got, err)
		}
	}
}
