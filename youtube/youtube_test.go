package youtube

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"afloat/library"
)

const answer = `{"contents":{"tabbedSearchResultsRenderer":{"tabs":[{"tabRenderer":{"content":{"sectionListRenderer":{"contents":[
{"musicShelfRenderer":{"contents":[
{"musicResponsiveListItemRenderer":{"playlistItemData":{"videoId":"abcdefghij1"},
 "flexColumns":[{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"First"}]}}},
 {"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"One"},{"text":" & "},{"text":"Two"},{"text":" • "},{"text":"Album"},{"text":" • "},{"text":"3:47"}]}}}],
 "thumbnail":{"musicThumbnailRenderer":{"thumbnail":{"thumbnails":[{"url":"https://yt3.googleusercontent.com/x=w120-h120-l90-rj"}]}}}}},
{"musicResponsiveListItemRenderer":{"playlistItemData":{"videoId":"abcdefghij2"},
 "flexColumns":[{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Edit"}]}}},
 {"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Someone"},{"text":" • "},{"text":"1M views"},{"text":" • "},{"text":"1:02:03"}]}}}],
 "thumbnail":{"musicThumbnailRenderer":{"thumbnail":{"thumbnails":[{"url":"https://i.ytimg.com/vi/abcdefghij2/hqdefault.jpg?a=b"}]}}}}},
{"musicResponsiveListItemRenderer":{"playlistItemData":{"videoId":"abcdefghij3"},
 "flexColumns":[{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Live"}]}}},
 {"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Someone"},{"text":" • "},{"text":"12 watching"}]}}}]}}
]}}]}}}}]}}}`

func TestParse(t *testing.T) {
	got, err := parse([]byte(answer))
	if err != nil || len(got) != 2 {
		t.Fatalf("got %d songs, %v", len(got), err)
	}
	a, b := got[0], got[1]
	if a.Title != "First" || a.Artist != "One & Two" || a.Length != 227*time.Second || a.Key != "youtube:abcdefghij1" || !a.Public ||
		a.Address != "https://www.youtube.com/watch?v=abcdefghij1" || a.Cover != "https://yt3.googleusercontent.com/x=w544-h544-l90-rj" {
		t.Errorf("song: %+v", a)
	}
	if b.Artist != "Someone" || b.Length != time.Hour+2*time.Minute+3*time.Second || b.Cover != "https://i.ytimg.com/vi/abcdefghij2/hq720.jpg" {
		t.Errorf("video: %+v", b)
	}
	if n := len(library.New().Put(got...)); n != 2 {
		t.Errorf("the library takes %d of 2", n)
	}
}

func TestVideo(t *testing.T) {
	for address, want := range map[string]string{
		"https://www.youtube.com/watch?v=abcdefghij1":             "abcdefghij1",
		"https://music.youtube.com/watch?v=abcdefghij1&list=RD":   "abcdefghij1",
		"https://youtu.be/abcdefghij1?si=x":                       "abcdefghij1",
		"https://www.youtube.com/shorts/abcdefghij1":              "abcdefghij1",
		"https://www.youtube.com.example.com/watch?v=abcdefghij1": "",
		"https://user@www.youtube.com/watch?v=abcdefghij1":        "",
		"https://www.youtube.com/watch?v=--exec":                  "",
		"file:///watch?v=abcdefghij1":                             "",
		"never gonna give you up":                                 "",
	} {
		if got := Video(address); got != want {
			t.Errorf("Video(%q) = %q, want %q", address, got, want)
		}
	}
}

func TestMerge(t *testing.T) {
	list := func(from, n int) (out []library.Place) {
		for i := range n {
			out = append(out, library.Place{Key: library.Key(fmt.Sprint(from + i))})
		}
		return
	}
	got := merge(list(1, 8), list(7, 4)) // 7 and 8 are in both
	want := []library.Key{"1", "2", "3", "4", "7", "8", "5", "6", "9", "10"}
	if len(got) != len(want) {
		t.Fatalf("%d songs", len(got))
	}
	for i := range want {
		if got[i].Key != want[i] {
			t.Errorf("place %d: %s, want %s", i, got[i].Key, want[i])
		}
	}
}

func TestNamesAreCutBeforeTheyAreShown(t *testing.T) {
	var it item
	raw := `{"playlistItemData":{"videoId":"abcdefghij1"},"flexColumns":[
		{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"` + strings.Repeat("é ", 1e5) + `"}]}}},
		{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"` + strings.Repeat("b", 1e5) + `"},{"text":" • "},{"text":"3:47"}]}}}]}`
	if err := json.Unmarshal([]byte(raw), &it); err != nil {
		t.Fatal(err)
	}
	if got, ok := it.track(); !ok || len([]rune(got.Title)) > 301 || len(got.Artist) > 310 || got.Length == 0 {
		t.Fatalf("%v, title of %d, artist of %d, %v", ok, len(got.Title), len(got.Artist), got.Length)
	}
}
