package player

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"
	"time"

	"afloat/feedback"
	"afloat/library"
)

const lineSamples = "../window/player/testdata/"

// What the window is told, once each: its own tests read this file. UPDATE=1
// writes it anew.
func TestWhatTheWindowIsTold(t *testing.T) {
	one, file := library.KeyOf(library.SoundCloud, "1"), library.KeyOf(library.File, "/a b.mp3")
	left := "Mornings"
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	for _, m := range []message{
		{Songs: []toldSong{{one, "Größe / 大きさ \"x\"", "Someone", 200, true, "slowed", false, "soundcloud:@someone", true, "not found"}, {Key: file, Title: "A", Preview: true}}},
		{Queue: &toldQueue{1, []uint64{1, 2, 18446744073709551}, []library.Key{one, file, one}, []library.Why{library.Chosen, library.Added, library.Similar}, "Evening", one, true, &left}},
		{Likes: &[]library.Key{one}},
		{Lists: &[]toldList{{"l1", "Evening", []library.Key{one, file}, true, true, 1798160400, "l0"}}},
		{Changed: &toldChange{"l1", "In “Evening” now", true, true}},
		{Played: &[]library.Key{file, one}, Opened: &toldOpened{"l2", "Night", []library.Key{one}, true, "a note"}},
		{Now: &toldNow{true, false, 12.5, 200, "a note", 110, true, true, true, "all", true, "ana", true, "Rock", "on", true, false, true}},
		{Sounds: []string{"Flat", "Rock"}, Said: "a word"},
		{Self: &toldSelf{"1.0", "1.0, the newest on 24 Dec 2026", "on", "example.org", "1.1", true, "a.example b.example"}},
		{Found: &toldFound{"one", []library.Key{"list:l2", one}, []toldSet{{"list:l2", "l2", "Night", "Ana", 7, true}}, true, true, "a note", "someone"}},
		{People: &toldPeople{"ana", []toldPerson{{"person:7", "Ana", 12, 3}}, "a note"}},
		{Words: &toldWords{one, []toldLine{{1.5, "first"}, {-1, "second"}}, "a note", "lrclib.net"}},
		{Wave: &toldWave{one, []float64{0, .25, 1}}},
		{Cover: &toldCover{one, "/covers/1.jpg"}, Read: &toldRead{"somebody: 2 likes", true}},
		{Levels: [][3]float64{{.1, .2, .3}, {0, 1, .75}}, Strokes: [][2]float64{{.085, .8}, {-.01, -.5}}, Drop: &[2]float64{-1.25, .8}},
		{Account: &toldAccount{"Ana", true, "other", "Ben", "a note"}, Reading: &toldReading{"playlists", 3, 12}},
		{Sources: &[]toldSource{{ID: library.File, Name: "Your music", On: true, Fixed: true, Folder: "/a b", Chosen: true, Songs: 1204},
			{ID: library.SoundCloud, Name: "SoundCloud", On: true, Asked: true, Who: "ana", Trouble: "a note"}, {ID: library.YouTube, Name: "YouTube", Tool: toldTool{"yt-dlp", "2027.01.05", true, true}, AddOn: toldAddOn{true, true, true, true, "adding", "a note", "example.org"}},
			{ID: library.Server, Name: "Home server", On: true, Asked: true, Who: "ana", Server: toldServer{"https://music.example", true, "a note", true}}}},
		{More: &toldMore{true, true, "Another", "a note"}},
		{Offer: &toldOffer{"2 playlists, 30 songs.", true}},
		{Offer: &toldOffer{}},
		{Front: &toldFront{"a token"}},
		{Feedback: &toldFeedback{feedback.Told{Due: "back", Clicked: true, Arrived: true, Lies: true, Answers: "a \"wish\"\n夜", Try: feedback.Try{ID: "0123abcd", Text: "a \"text\"\n", Over: true, Why: "a note"}, Went: feedback.Went{Text: "a \"text\"\n", At: 1798160400123}, Version: "dcb65225", System: "Linux"}, 3, "“A” by B"}},
		{Ended: true},
	} {
		enc.Encode(m)
	}
	if os.Getenv("UPDATE") != "" {
		os.WriteFile(lineSamples+"told.jsonl", out.Bytes(), 0o644)
	}
	if was, err := os.ReadFile(lineSamples + "told.jsonl"); err != nil || !bytes.Equal(was, out.Bytes()) {
		t.Errorf("the window's tests know another line (%v). Is WindowLine still right? UPDATE=1 writes the file anew.", err)
	}
}

// What the window asks, as its own tests have written it down: all of it is
// understood and does what it says.
func TestWhatTheWindowAsks(t *testing.T) {
	raw, err := os.ReadFile(lineSamples + "asked.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	at(t, func(d *desk) {
		places, k := some(5)
		d.has(places)
		v := d.window(func(context.Context, []library.Place) (string, error) { return "/c.jpg", nil }, nil)
		lines := bufio.NewScanner(bytes.NewReader(raw))
		n := 0
		for ; lines.Scan(); n++ {
			dec := json.NewDecoder(bytes.NewReader(lines.Bytes()))
			dec.DisallowUnknownFields()
			var a ask
			if err := dec.Decode(&a); err != nil {
				t.Fatalf("%s: %v", lines.Bytes(), err)
			}
			v.ask(a)
			if a.Do == "find" && len(v.found.Keys) != 4 {
				t.Errorf("find: %+v", v.found)
			}
		}
		time.Sleep(time.Second)
		if n != 74 || v.over {
			t.Fatalf("%d asks, over %v", n, v.over)
		}
		q := v.queue
		// The fourth was stepped back from at once: it still comes next.
		if want := []library.Key{k[0], k[3], k[1], k[4]}; !slices.Equal(q.Keys, want) || q.At != 0 {
			t.Errorf("queue %v at %d, want %v", q.Keys, q.At, want)
		}
		if w := v.now; w.Playing || w.Position != 12.5 || w.Volume != 40 || !w.Even || w.Shuffle || !w.Autoplay || w.Repeat != "all" || w.Titles || w.Sound != "Rock" || w.Sung {
			t.Errorf("%+v", w)
		}
		if !slices.Equal(v.likes, k[1:2]) {
			t.Errorf("likes %v", v.likes)
		}
		if v.found == nil || v.found.For != "a \"song\"\n" || !v.found.Done || v.words == nil || v.read == nil || v.people == nil || len(v.covers) != 2 {
			t.Errorf("found %+v, words %+v, read %+v, covers %v", v.found, v.words, v.read, v.covers)
		}
	})
}
