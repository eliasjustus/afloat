package player

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"afloat/library"
)

func (v *view) list(id string) toldList {
	v.d.t.Helper()
	i := slices.IndexFunc(v.lists, func(l toldList) bool { return l.ID == id })
	if i < 0 {
		v.d.t.Fatalf("no list %q among %+v", id, v.lists)
	}
	return v.lists[i]
}

// change asks for one, and gives what the window is told of it.
func (v *view) change(a ask) toldChange {
	v.d.t.Helper()
	n := len(v.changed)
	v.ask(a)
	if len(v.changed) != n+1 {
		v.d.t.Fatalf("%+v: told %+v", a, v.changed[n:])
	}
	return v.changed[n]
}

// A playlist is made, filled from everywhere, put in order, named and deleted
// in the window, and each of it is saved with its turn and can be taken back.
func TestAPlaylistOfOnesOwn(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		places = append(places, place(yt(1), "Mill"), file("snow.mp3", "Snow"))
		k = append(k, yt(1), places[4].Key)
		d.has(places)
		v, other := d.window(nil, nil), d.window(nil, nil)
		made := v.change(ask{Do: "make", Text: "Road"})
		if made.ID == "" || made.Text != "" || !v.list(made.ID).Own || !strings.Contains(d.saved["library"], "Road") {
			t.Fatalf("%+v, %+v", made, v.lists)
		}
		id := made.ID
		for _, q := range k {
			if got := v.change(ask{Do: "putin", List: id, Keys: []library.Key{q}}); got.Text != "In “Road” now" || !got.Undo {
				t.Errorf("%+v", got)
			}
		}
		if got := v.change(ask{Do: "putin", List: id, Keys: k[:1]}); got.Text != "Already in “Road”" || got.Undo || !got.There {
			t.Errorf("%+v", got)
		}
		want := func(what string, keys ...library.Key) {
			t.Helper()
			if got := v.list(id).Keys; !slices.Equal(got, keys) || !slices.Equal(other.list(id).Keys, keys) {
				t.Errorf("%s: %v, want %v", what, got, keys)
			}
			l, err := library.Decode([]byte(d.saved["library"]))
			if err != nil {
				t.Fatal(err)
			}
			if li, _ := l.List(id); !slices.Equal(li.Songs, keys) {
				t.Errorf("%s: %v is saved, want %v", what, li.Songs, keys)
			}
		}
		want("filled", k...)
		if n := len(v.lists[0].Keys); n != 5 {
			t.Errorf("%d songs", n)
		}
		v.change(ask{Do: "shift", List: id, N: 4, Keys: k[4:], To: 0})
		want("moved", k[4], k[0], k[1], k[2], k[3])
		v.change(ask{Do: "takeout", List: id, N: 1, Keys: k[:1]})
		want("taken out", k[4], k[1], k[2], k[3])
		v.change(ask{Do: "putin", List: id, Keys: k[4:], On: true})
		want("twice, as was asked for", k[4], k[1], k[2], k[3], k[4])
		v.change(ask{Do: "undo"})
		other.change(ask{Do: "undo"})
		want("taken back in another window", k[4], k[0], k[1], k[2], k[3])
		if got := v.change(ask{Do: "rename", List: id, Text: " Sea\n"}); got.Text != "Called “Sea” now" || v.list(id).Title != "Sea" {
			t.Errorf("%+v, %+v", got, v.list(id))
		}
		if got := v.change(ask{Do: "discard", List: id}); got.Text != "Deleted “Sea”" || len(v.lists) != 0 {
			t.Errorf("%+v, %+v", got, v.lists)
		}
		if got := v.change(ask{Do: "undo"}); got.Text != "“Sea” is back" || got.Undo {
			t.Errorf("%+v", got)
		}
		want("deleted and back", k[4], k[0], k[1], k[2], k[3])
		if got := v.change(ask{Do: "putin", List: id, Keys: []library.Key{"soundcloud:99"}}); got.There || !strings.Contains(got.Text, "isn't known") {
			t.Errorf("%+v", got)
		}
		v.change(ask{Do: "takeout", List: id, N: 1, Keys: k[:1]})
		if got := v.change(ask{Do: "takeout", List: id, N: 1, Keys: k[:1]}); got.ID != "" || !strings.Contains(got.Text, "changed meanwhile") { // another window was quicker
			t.Errorf("a song that lies elsewhere now: %+v", got)
		}
		v.change(ask{Do: "undo"})
		want("taken back", k[4], k[0], k[1], k[2], k[3])
		if got := v.change(ask{Do: "takeout", List: "own:none", Keys: k[:1]}); got.ID != "" || !strings.Contains(got.Text, "isn't there") {
			t.Errorf("%+v", got)
		}
		v.change(ask{Do: "make", Text: "All", Keys: k})
		if got := v.lists[0]; got.Title != "All" || !slices.Equal(got.Keys, k) || got.Since < v.list(id).Since {
			t.Errorf("%+v", got)
		}
		if len(d.w.asked) > 0 {
			t.Errorf("somebody was asked: %v", d.w.asked)
		}
	})
}

// The music goes on as it was, and only the name of what plays is the new one.
func TestTheQueueOutlivesAChangeOfItsList(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		d.has(places)
		v := d.window(nil, nil)
		id := v.change(ask{Do: "make", Text: "Road", Keys: k}).ID
		v.ask(ask{Do: "play", Keys: k, N: 1, List: id, Text: "Road"})
		v.change(ask{Do: "rename", List: id, Text: "Sea"})
		if v.queue.From != "Sea" {
			t.Errorf("from %q", v.queue.From)
		}
		v.change(ask{Do: "takeout", List: id, N: 1, Keys: k[1:2]})
		v.ask(ask{Do: "play", Keys: k[:1], Text: "Likes", List: "likes"})
		v.change(ask{Do: "rename", List: id, Text: "Hills"})
		if v.queue.Back == nil || *v.queue.Back != "Hills" {
			t.Errorf("back to %v", v.queue.Back)
		}
		v.change(ask{Do: "discard", List: id})
		v.ask(ask{Do: "back"})
		if !slices.Equal(v.queue.Keys, k) || v.queue.At != 1 || !v.now.Playing {
			t.Errorf("%+v", v.queue)
		}
	})
}

// A list from a file is the listener's own once they change it: the file given
// again goes beside it.
func TestAListFromAFileIsChanged(t *testing.T) {
	at(t, func(d *desk) {
		v := d.window(nil, nil)
		file := csv(t, "Road.csv", "Harbour,Ana,200000", "Lantern,Ben,180000", "Mill,Cem,190000")
		give := func() string {
			t.Helper()
			v.ask(ask{Do: "lists", Values: []string{file}})
			asked := v.offer.Text
			v.ask(ask{Do: "take", On: true})
			return asked
		}
		give()
		if asked := give(); len(v.lists) != 1 || !v.lists[0].Own || strings.Contains(asked, "Your own") {
			t.Fatalf("%+v, %q", v.lists, asked)
		}
		was := v.lists[0]
		v.change(ask{Do: "takeout", List: was.ID, N: 1, Keys: was.Keys[1:2]})
		mine := v.lists[0]
		if mine.ID == was.ID || mine.Was != was.ID || len(mine.Keys) != 2 {
			t.Fatalf("%+v", mine)
		}
		for range 2 { // the second time it is the one beside it that is brought up to date
			asked := give()
			if len(v.lists) != 2 || !slices.Equal(v.list(mine.ID).Keys, mine.Keys) {
				t.Fatalf("%+v", v.lists)
			}
			if first := !strings.Contains(asked, "here already"); first != strings.Contains(asked, "Your own playlist of that name stays as it is.") {
				t.Errorf("asked %q", asked)
			}
		}
	})
}

// A list from another file never takes the place of one that was changed since:
// not when the change is taken back, and not in a window that shows it.
func TestAnotherFileTakesNoListsPlace(t *testing.T) {
	at(t, func(d *desk) {
		v := d.window(nil, nil)
		give := func(name string, songs ...string) {
			t.Helper()
			v.ask(ask{Do: "lists", Values: []string{csv(t, name, songs...)}})
			v.ask(ask{Do: "take", On: true})
		}
		named := func(title string) toldList {
			t.Helper()
			i := slices.IndexFunc(v.lists, func(l toldList) bool { return l.Title == title })
			if i < 0 {
				t.Fatalf("no %s among %+v", title, v.lists)
			}
			return v.lists[i]
		}
		give("Road.csv", "Harbour,Ana,200000", "Lantern,Ben,180000", "Mill,Cem,190000")
		road := named("Road")
		v.change(ask{Do: "takeout", List: road.ID, N: 1, Keys: road.Keys[1:2]})
		give("Dinner.csv", "Kettle,Dan,200000")
		if named("Dinner").ID == road.ID {
			t.Error("the number of a list that was changed is given again")
		}
		v.change(ask{Do: "undo"})
		if got := named("Road"); len(v.lists) != 2 || !slices.Equal(got.Keys, road.Keys) {
			t.Fatalf("%+v", v.lists)
		}
		v.change(ask{Do: "discard", List: named("Dinner").ID})
		if len(named("Road").Keys) != 3 || len(v.lists) != 1 {
			t.Fatalf("%+v", v.lists)
		}
		v.change(ask{Do: "undo"})
		named("Road")
		named("Dinner")
	})
}

// Whoever lets a list go in the terminal can have it back, too.
func TestDropInTheTerminalIsTakenBack(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(2)
		d.has(places)
		v := d.window(nil, nil)
		id := v.change(ask{Do: "make", Text: "Road", Keys: k}).ID
		d.want("Road", "lists")
		d.want("Deleted: Road\nTo have it back: afloat undo", "drop 1")
		d.want("“Road” is back", "undo")
		v.ask(ask{Do: "keep", Text: id}) // not even then
		if len(v.list(id).Keys) != 2 {
			t.Errorf("%+v", v.lists)
		}
		d.want("Taken back", "undo")
		d.want("no: There is nothing to take back", "undo")
	})
}

// Nobody else has such a list: that it can't be saved is said, and it is tried
// again until it can.
func TestAPlaylistThatCantBeSaved(t *testing.T) {
	at(t, func(d *desk) {
		full := errors.New("full")
		d.Saved = func() error { return full }
		v := d.window(nil, nil)
		v.change(ask{Do: "make", Text: "Road"})
		v.change(ask{Do: "make", Text: "Sea"})
		if !slices.Equal(v.said, []string{errNotSaved.Error()}) {
			t.Errorf("said %q", v.said)
		}
		time.Sleep(3 * triesAgain)
		full = nil
		time.Sleep(triesAgain)
		synctest.Wait()
		if len(v.said) != 2 || v.said[1] != "Your playlists are saved now." {
			t.Errorf("said %q", v.said)
		}
	})
}

// A song that no source gives says why, wherever it lies.
func TestASongThatIsRefusedSaysWhy(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		places[0].Blocked = true
		d.has(places)
		d.on(func() (string, error) { d.Library.SetLocked(k[1], time.Now()); d.Changed(); return "", nil })
		v := d.window(nil, nil)
		v.change(ask{Do: "make", Text: "Road", Keys: k})
		for i, want := range []string{"blocked by SoundCloud", "only for SoundCloud's own player", ""} {
			if got := v.songs[k[i]].Lost; got != want {
				t.Errorf("song %d: %q, want %q", i, got, want)
			}
		}
	})
}
