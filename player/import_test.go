package player

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"afloat/internal/listfile"
	"afloat/internal/testpath"
	"afloat/library"
)

func csv(t *testing.T, name string, rows ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("Track Name,Artist Name(s),Duration (ms)\n"+strings.Join(rows, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestListsFromAFile(t *testing.T) {
	at(t, func(d *desk) {
		v := d.window(nil, nil)
		a := csv(t, "Night drive (1).csv", `"Blue, evening",Ana,200000`, "Second,Ben,180000", "Third,Cy,190000")
		b := csv(t, "Summer.csv", "Fourth,Di,200000")
		v.ask(ask{Do: "lists", Values: []string{a, b, filepath.Join(filepath.Dir(a), "none.csv")}})
		if !strings.HasPrefix(v.offer.Text, "2 playlists, 4 songs. To play a song from it") || !strings.HasSuffix(v.offer.Text, " none.csv: it isn't there.") || len(v.lists) != 0 {
			d.t.Fatalf("offered %+v, lists %v", v.offer, v.lists)
		}
		// No: nothing is here, and nothing was asked outside.
		v.ask(ask{Do: "take"})
		if v.offer != (toldOffer{}) || len(v.lists) != 0 {
			d.t.Fatalf("offered %+v, lists %v", v.offer, v.lists)
		}
		v.ask(ask{Do: "take", On: true})
		if len(v.lists) != 0 {
			d.t.Fatal("yes to nothing brought lists")
		}
		v.ask(ask{Do: "lists", Values: []string{a, b}})
		v.ask(ask{Do: "take", On: true})
		if len(v.lists) != 2 || v.lists[0].Title != "Night drive" || v.lists[1].Title != "Summer" || !v.lists[0].Kept || v.offer != (toldOffer{}) || !slices.Contains(v.said, "Added: 2 playlists, 4 songs") {
			d.t.Fatalf("offered %+v, lists %+v, said %q", v.offer, v.lists, v.said)
		}
		if s := v.songs[v.lists[0].Keys[0]]; s.Title != "Blue, evening" || s.Artist != "Ana" || s.Length != 200 || s.Away || s.Lost != "" {
			d.t.Errorf("%+v", s)
		}
		if len(d.w.asked) != 0 {
			d.t.Fatalf("asked %v", d.w.asked)
		}
		// One plays from where it is found.
		p := place(yt(1), "Second")
		p.Artist, p.Length = "Ben - Topic", 181*time.Second
		d.w.yt = []library.Place{p}
		v.ask(ask{Do: "play", Keys: v.lists[0].Keys, N: 1})
		if v.title() != "Second" || !v.now.Playing || d.s.loads[0].at != page(yt(1)) || !v.now.Guess || d.w.asked[0] != "yt Ben Second" {
			d.t.Fatalf("%q, %+v, loads %v, asked %v", v.title(), v.now, d.s.loads, d.w.asked)
		}
		// The next one is nowhere: both were asked, and its row says so.
		time.Sleep(time.Second)
		if s := v.songs[v.lists[0].Keys[2]]; s.Lost != "not found" || !slices.Equal(d.w.asked[1:3], []string{"yt Cy Third", "sc Cy Third"}) {
			d.t.Errorf("%+v, asked %v", s, d.w.asked)
		}
		// That is another song: the next that fits.
		q := p
		q.Key, q.Address, q.Artist = yt(2), page(yt(2)), "Ben"
		d.w.yt = []library.Place{p, q}
		v.ask(ask{Do: "wrong"})
		if l := d.s.loads[len(d.s.loads)-1]; l.at != page(yt(2)) || v.queue.Keys[v.queue.At] != v.lists[0].Keys[1] {
			d.t.Errorf("plays %v", l)
		}
	})
}

func TestListsFromAFileAgain(t *testing.T) {
	at(t, func(d *desk) {
		was := csv(t, "Mix.csv", "One,Ana,200000", "Two,Ana,200000", "Three,Ana,200000")
		d.want(`(?s)^“Mix”, 3 songs\. To play .* say it again with yes`, "keep "+was)
		d.want(`^No playlists`, "lists")
		d.want(`^Added: Mix, 3 songs$`, "keep "+was+" yes")
		d.want(`^“Mix”, 3 songs\. It is here already, with the same songs\. `, "keep "+was)
		now := csv(t, "Mix (1).csv", "Four,Ana,200000", "Three,Ana,200000", "one,ANA,", "Five,Ana,200000")
		d.want(`It is here already: 2 songs new, 1 gone\. `, "keep "+now)
		d.want(`^Added`, "keep "+now+" yes")
		if l := d.Library.Lists(); len(l) != 1 || l[0].ID != "from-file:1" || len(l[0].Songs) != 4 {
			d.t.Fatalf("%+v", l)
		}
		// One of the same name with other songs is another one.
		other := csv(t, "Mix.csv", "Six,Ana,200000", "Seven,Ana,200000")
		d.want(`^“Mix”, 2 songs\. To play`, "keep "+other)
		d.want(`^Added`, "keep "+other+" yes")
		if l := d.Library.Lists(); len(l) != 2 || l[0].ID != "from-file:2" {
			d.t.Fatalf("%+v", l)
		}
		d.want(`^no: No playlists in it\. A CSV`, "keep "+csv(t, "x.json"))
		d.want(`^no: It isn't there`, "keep nowhere.csv yes")
	})
}

// Songs that are here already are those, and a private name isn't told.
func TestListsFromAFileMeetTheLibrary(t *testing.T) {
	at(t, func(d *desk) {
		liked, private, file := place(sc(1), "One"), place(sc(2), "Two"), place(library.KeyOf(library.File, testpath.Of("/songs/three.mp3")), "Three")
		private.Public = false
		d.has([]library.Place{liked, private, file})
		d.want(`^Added`, "keep "+csv(t, "Mix.csv", "One,Someone,200000", "Two,Someone,200000", "Three,Someone,200000")+" yes")
		d.want(`Mix`, "lists")
		d.want(`One`, "lists 1")
		d.want(`Three`, "play 3")
		if d.s.loads[0].at != testpath.Of("/songs/three.mp3") {
			d.t.Errorf("plays %v", d.s.loads)
		}
		d.want(`Two|One`, "play 2")
		d.want(`One`, "play 1")
		for _, a := range d.w.asked {
			if strings.HasPrefix(a, "yt ") && strings.Contains(a, "Two") || strings.HasPrefix(a, "sc ") && strings.Contains(a, "Two") {
				d.t.Errorf("asked %v", d.w.asked)
			}
		}
		if l := d.s.loads[len(d.s.loads)-1].at; l != page(sc(1)) {
			d.t.Errorf("plays %v", l)
		}
	})
}

// While very many come in, everything else has its turn between them.
func TestManyListsFromAFile(t *testing.T) {
	at(t, func(d *desk) {
		var places []library.Place
		for i := range 5000 {
			p := place(sc(i), fmt.Sprintf("Song %d of the evening", i))
			p.Artist, p.Length = fmt.Sprintf("Artist %d", i%400), time.Duration(120+i%200)*time.Second
			places = append(places, p)
		}
		d.has(places)
		var rows []string
		for i := range listfile.SongLimit + 5 {
			rows = append(rows, fmt.Sprintf("Song %d of the evening,Artist %d,%d", i, i%400, 1000*(120+i%200)))
		}
		path := csv(t, "All.csv", rows...)
		o, question, err := d.offered([]string{path})
		if err != nil || !strings.Contains(question, "“All”, 10,000 songs. To play") || !strings.Contains(question, "5 songs more are left out") {
			d.t.Fatal(question, err)
		}
		// Ended in the middle, nothing is here.
		ctx, stop := context.WithCancel(d.t.Context())
		stop()
		if _, err := d.takeOffer(ctx, o); !errors.Is(err, context.Canceled) || len(d.Library.Lists()) != 0 {
			d.t.Fatal("it came in all the same:", err)
		}
		if answer, err := d.takeOffer(d.t.Context(), o); err != nil || answer != "Added: All, 10,000 songs" {
			d.t.Fatal(answer, err)
		}
		if l := d.Library.Lists()[0]; len(l.Songs) != listfile.SongLimit || !d.Library.Same(l.Songs[7], sc(7)) || len(d.Library.Places(l.Songs[7000])) != 1 {
			d.t.Error("not every song is where it belongs")
		}
	})
}

// The terminal says of each song where it plays, or why it doesn't.
func TestListsFromAFileInTheTerminal(t *testing.T) {
	at(t, func(d *desk) {
		path := filepath.Join(t.TempDir(), "Mix.csv")
		if err := os.WriteFile(path, []byte("Track URI,Track Name,Artist Name(s)\nspotify:track:1,One,Someone\nspotify:track:2,Two,Someone\nspotify:local:3,Mine,Me\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		d.want(`^Added`, "keep "+path+" yes")
		d.want(`Mix`, "lists")
		d.want(`(?s)One – Someone  · not looked for yet\n.*Mine – Me  · a file that isn't here$`, "lists 1")
		p := place(yt(1), "One")
		d.w.yt = []library.Place{p}
		d.want(`One`, "play 1")
		time.Sleep(time.Second)
		d.want(`Mix`, "lists")
		d.want(`(?s)One – Someone  · YouTube\n.*Two – Someone  · not found\n`, "lists 1")
		for _, a := range d.w.asked {
			if strings.Contains(a, "Mine") {
				d.t.Errorf("a file of the listener's own was named: %v", d.w.asked)
			}
		}
	})
}
