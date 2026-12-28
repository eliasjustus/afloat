package library

import (
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// shelf is a library that knows songs of every source.
func shelf(t *testing.T) (*Library, []Key) {
	t.Helper()
	l := New()
	var places []Place
	for i, title := range []string{"Lantern", "Harbour", "Mill", "Snow", "Ferry"} {
		k := KeyOf([]Source{SoundCloud, YouTube, File, Server, SoundCloud}[i], []string{"1", "abcdefghijk", "/m/mill.mp3", "0123456789ab/s4", "5"}[i])
		address := map[Source]string{SoundCloud: "https://soundcloud.com/a/" + title, YouTube: "https://www.youtube.com/watch?v=abcdefghijk", File: string(k), Server: "https://music.example/s4"}[k.Source()]
		places = append(places, Place{Key: k, Title: title, Artist: "Someone", Length: time.Duration(100+20*i) * time.Second, Address: address, Public: k.Source() != File})
	}
	keys := l.Put(places...)
	if len(keys) != 5 {
		t.Fatalf("only %v are taken", keys)
	}
	return l, keys
}

func songs(t *testing.T, l *Library, id string) []Key {
	t.Helper()
	li, ok := l.List(id)
	if !ok {
		t.Fatalf("no list %s", id)
	}
	return li.Songs
}

func TestAPlaylistIsMadeAndChanged(t *testing.T) {
	l, k := shelf(t)
	made := l.Make("  For the\nroad ", nil)
	if made.Title != "For the road" || !l.Own(made.ID) || len(l.Lists()) != 1 {
		t.Fatalf("%+v", made)
	}
	if li, ok := again(t, l, nil).List(made.ID); !ok || li.Title != "For the road" { // empty, too
		t.Errorf("after a restart: %+v", li)
	}
	if _, n := l.PutIn(made.ID, []Key{k[0], k[1], k[0], "soundcloud:99"}, false); n != 2 {
		t.Errorf("%d came in", n)
	}
	l.PutIn(made.ID, k[2:], false)
	if e, n := l.PutIn(made.ID, k[:1], false); n != 0 || e.ID != "" {
		t.Error("one goes in twice")
	}
	id := made.ID
	want := func(what string, keys ...Key) {
		t.Helper()
		if got := songs(t, l, id); !slices.Equal(got, keys) {
			t.Errorf("%s: %v, want %v", what, got, keys)
		}
		if got := songs(t, again(t, l, nil), id); !slices.Equal(got, keys) {
			t.Errorf("%s, after a restart: %v, want %v", what, got, keys)
		}
	}
	want("filled", k...)
	l.Shift(id, 0, k[0], 4)
	want("to the end", k[1], k[2], k[3], k[4], k[0])
	l.Shift(id, 4, k[0], 1)
	want("up", k[1], k[0], k[2], k[3], k[4])
	if _, ok := l.Shift(id, 1, k[0], 1); ok {
		t.Error("nothing moved")
	}
	l.Shift(id, 0, k[4], 99) // it has moved meanwhile, and the end isn't there
	want("the same", k[1], k[0], k[2], k[3], k[4])
	l.TakeOut(id, 3, k[1])
	want("taken out where it is by now", k[0], k[2], k[3], k[4])
	if _, ok := l.TakeOut(id, 0, k[1]); ok {
		t.Error("another one was taken out")
	}
	if _, ok := l.Rename(id, " \n"); ok {
		t.Error("it has no name")
	}
	for _, title := range []string{strings.Repeat("é", 400), "夜の歌", "Likes"} {
		if e, ok := l.Rename(id, title); !ok || e.Title != Short(title) {
			t.Errorf("%q: %+v", title, e)
		}
	}
	if a, b := l.Make("", nil), l.Make("", nil); a.Title != "New playlist" || b.Title != "New playlist 2" || a.ID == b.ID {
		t.Errorf("%q and %q", a.Title, b.Title)
	}
}

// The same recording from elsewhere is in the list already.
func TestASongFromElsewhereIsTheSameSong(t *testing.T) {
	l, k := shelf(t)
	l.Join(k[0], k[2])
	id := l.Make("One", k[:1]).ID
	if _, n := l.PutIn(id, []Key{k[2], k[1]}, false); n != 1 || !slices.Equal(songs(t, l, id), k[:2]) {
		t.Errorf("%d came in: %v", n, songs(t, l, id))
	}
}

// Of a song that is there twice the one that was meant goes.
func TestTheOneThatWasMeant(t *testing.T) {
	l, k := shelf(t)
	id := l.Make("Twice", []Key{k[0], k[1], k[0], k[2], k[0]}).ID
	l.TakeOut(id, 2, k[0])
	if got := songs(t, l, id); !slices.Equal(got, []Key{k[0], k[1], k[2], k[0]}) {
		t.Fatalf("%v", got)
	}
	l.Shift(id, 3, k[0], 1)
	if got := songs(t, l, id); !slices.Equal(got, []Key{k[0], k[0], k[1], k[2]}) {
		t.Errorf("%v", got)
	}
}

func TestEveryChangeIsTakenBack(t *testing.T) {
	l, k := shelf(t)
	l.KeepList(List{ID: FromFile + "1", Title: "Old", Kind: "playlist", Songs: []Key{k[3], k[0], k[3]}})
	type state struct {
		id, title string
		songs     []Key
	}
	all := func() (out []state) {
		for _, li := range l.Lists() {
			out = append(out, state{li.ID, li.Title, li.Songs})
		}
		return out
	}
	same := func(a, b state) bool { return a.id == b.id && a.title == b.title && slices.Equal(a.songs, b.songs) }
	was := [][]state{all()}
	id := ""
	changes := []func() bool{
		func() bool { id = l.Make("One", nil).ID; return true },
		func() bool { l.Make("Two", k[:2]); return true },
		func() bool { _, n := l.PutIn(id, k, false); return n == 5 },
		func() bool { _, ok := l.Shift(id, 4, k[4], 0); return ok },
		func() bool { _, ok := l.TakeOut(id, 1, k[0]); return ok },
		func() bool { _, ok := l.Rename(id, "Else"); return ok },
		func() bool { _, ok := l.Discard(id); return ok },
		func() bool { e, ok := l.TakeOut(FromFile+"1", 2, k[3]); return ok && e.ID != e.Was && l.Own(e.ID) },
	}
	for i, change := range changes {
		if !change() {
			t.Fatalf("change %d wasn't done", i)
		}
		was = append(was, all())
	}
	for i := len(changes) - 1; i >= 0; i-- {
		if _, ok := l.Undo(); !ok {
			t.Fatalf("change %d stays", i)
		}
		if got := all(); !slices.EqualFunc(got, was[i], same) {
			t.Errorf("without change %d: %v, want %v", i, got, was[i])
		}
	}
	if _, ok := l.Undo(); ok {
		t.Error("there was nothing left to take back")
	}
}

// What came since stays, and what is known by another name now comes back by that.
func TestTakingBackLosesNothing(t *testing.T) {
	l, k := shelf(t)
	id := l.Make("One", k[:2]).ID
	l.PutIn(id, k[2:3], false)
	li, _ := l.List(id)
	li.Songs = append(slices.Clone(li.Songs), k[3])
	l.KeepList(li) // by something else
	if _, ok := l.Undo(); ok || len(songs(t, l, id)) != 4 {
		t.Error("another change was wiped")
	}
	l.Discard(id)
	to := KeyOf(File, "/m/else/mill.mp3")
	if !l.Move(k[2], to) {
		t.Fatal("the file didn't move")
	}
	l.Undo()
	if got := songs(t, l, id); !slices.Equal(got, []Key{k[0], k[1], to, k[3]}) {
		t.Errorf("%v", got)
	}
	if _, n := l.PutIn(id, k[:1], true); n != 1 || len(songs(t, l, id)) != 5 { // it was asked for
		t.Error("it can't be there twice")
	}
	// Another file's list got the number of a deleted one.
	l.KeepList(List{ID: FromFile + "7", Title: "A", Songs: k[:1]})
	l.Discard(FromFile + "7")
	l.KeepList(List{ID: FromFile + "7", Title: "B", Songs: k[1:2]})
	n := len(l.Lists())
	if _, ok := l.Undo(); !ok || len(l.Lists()) != n+1 {
		t.Error("the deleted one is lost")
	}
	if b, _ := l.List(FromFile + "7"); b.Title != "B" {
		t.Errorf("the other one is %q", b.Title)
	}
	// And that of one that was changed.
	l.KeepList(List{ID: FromFile + "8", Title: "C", Songs: k[:2]})
	c, _ := l.TakeOut(FromFile+"8", 0, k[0])
	l.KeepList(List{ID: FromFile + "8", Title: "D", Songs: k[1:2]})
	n = len(l.Lists())
	back, ok := l.Undo()
	if !ok || back.ID != c.ID || len(back.Songs) != 2 || len(l.Lists()) != n {
		t.Errorf("%+v, %d lists of %d", back, len(l.Lists()), n)
	}
	l.Discard(FromFile + "8")
	if got := songs(t, l, c.ID); !slices.Equal(got, k[:2]) {
		t.Errorf("deleting the other one leaves %v", got)
	}
	raw, err := l.Encode(nil)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Decode(raw); err != nil || again.LastFromFile() != 8 { // it waits to be brought back
		t.Errorf("%v, a number that is taken", err)
	}
}

// Nothing but the listener's own can be changed.
func TestOtherListsStayAsTheyAre(t *testing.T) {
	l, k := shelf(t)
	l.KeepList(List{ID: "soundcloud:7", Title: "Kept", Address: "https://soundcloud.com/a/sets/b", Songs: k[:2]})
	l.Mirror(SoundCloud, 1, []Part{{Name: "playlists", Lists: []List{{ID: "soundcloud:8", Title: "Theirs", Songs: k[:2]}}}}, nil)
	for _, id := range []string{"soundcloud:7", "soundcloud:8", "own:none", ""} {
		_, a := l.Rename(id, "Else")
		_, b := l.TakeOut(id, 0, k[0])
		_, c := l.Shift(id, 0, k[0], 1)
		_, d := l.Discard(id)
		_, n := l.PutIn(id, k, true)
		if a || b || c || d || n > 0 || l.Own(id) {
			t.Errorf("%q was changed", id)
		}
	}
	if len(l.Lists()) != 2 {
		t.Errorf("%+v", l.Lists())
	}
	if Outside("own") {
		t.Error("a source can be called like the lists made here")
	}
	l.Make("Mine", k)
	l.Leave(SoundCloud, func(Part) bool { return true })
	l.SignedOut(SoundCloud, false)
	if li := l.Lists()[0]; li.Title != "Mine" || !slices.Equal(li.Songs, k) {
		t.Errorf("after signing out: %+v", li)
	}
}

// Closing the window can end Afloat: a list that was deleted comes back after
// that, too, with its songs. One deleted long ago is gone.
func TestADeletedListComesBackAfterARestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, k := shelf(t)
		l.Make("First", k[:1])
		id := l.Make("One", k[1:]).ID
		l.Make("Last", nil)
		l.Discard(id)
		l = again(t, again(t, l, nil), nil)
		if e, ok := l.Undo(); !ok || !e.Back || e.Title != "One" || !slices.Equal(songs(t, l, id), k[1:]) || l.Lists()[1].ID != id {
			t.Errorf("%+v", l.Lists())
		}
		l.Discard(id)
		time.Sleep(goneFor + time.Hour)
		if l = again(t, l, nil); len(l.steps) > 0 || l.Has(k[3]) {
			t.Error("it is still there")
		}
	})
}

// Whatever is done one after the other, no list goes that wasn't deleted, no two go
// by one ID, and taking everything back leads through the same lists again.
func TestNoOrderOfChangesLosesAList(t *testing.T) {
	for seed := range uint64(100) {
		l, k := shelf(t)
		r := rand.New(rand.NewPCG(seed, 1))
		some := func() []Key { return slices.Repeat(k, 2)[:1+r.IntN(len(k)*2-1)] }
		type state map[string][]Key // by title, which none share here
		now := func() state {
			s, ids := state{}, map[string]bool{}
			for _, li := range l.Lists() {
				if ids[li.ID] || s[li.Title] != nil {
					t.Fatalf("seed %d: twice there: %+v", seed, l.Lists())
				}
				ids[li.ID], s[li.Title] = true, append([]Key{}, li.Songs...)
			}
			if len(s) != len(l.own.Lists) {
				t.Fatalf("seed %d: %d lists are kept, %d shown", seed, len(l.own.Lists), len(s))
			}
			return s
		}
		var before []state // of each change that can be taken back
		names := 0
		name := func() string { names++; return "List " + strconv.Itoa(names) }
		for range 60 {
			was := now()
			var id string
			if all := l.Lists(); len(all) > 0 {
				id = all[r.IntN(len(all))].ID
			}
			ok := true
			switch r.IntN(8) {
			case 0:
				l.Make(name(), some())
			case 1: // a file is given: it isn't taken back, and stays through all that is
				li := List{ID: FromFile + strconv.Itoa(l.LastFromFile()+1), Title: name(), Songs: some()}
				l.KeepList(li)
				for _, s := range before {
					s[li.Title] = li.Songs
				}
				ok = false
			case 2:
				_, ok = l.Rename(id, name())
			case 3:
				_, n := l.PutIn(id, some(), r.IntN(2) == 0)
				ok = n > 0
			case 4:
				li, _ := l.List(id)
				if ok = len(li.Songs) > 0; ok {
					_, ok = l.TakeOut(id, 0, li.Songs[0])
				}
			case 5:
				li, _ := l.List(id)
				if ok = len(li.Songs) > 0; ok {
					_, ok = l.Shift(id, 0, li.Songs[0], r.IntN(5))
				}
			case 6:
				_, ok = l.Discard(id)
			case 7:
				if _, ok = l.Undo(); ok != (len(before) > 0) {
					t.Fatalf("seed %d: taken back %v, with %d changes", seed, ok, len(before))
				} else if ok {
					if !maps.EqualFunc(now(), before[len(before)-1], slices.Equal) {
						t.Fatalf("seed %d: %v, before the change %v", seed, now(), before[len(before)-1])
					}
					before = before[:len(before)-1]
				}
				ok = false
			}
			if ok {
				before = append(before, was)
			}
			now()
		}
	}
}
