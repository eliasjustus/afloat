package player

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"afloat/internal/testpath"
	"afloat/library"
	"afloat/soundcloud"
)

func file(name, title string) library.Place {
	p := place(library.KeyOf(library.File, testpath.Of("/music/"+name)), title)
	p.Stamp = "1 " + name
	return p
}

// The music folder's songs are a list. One that was downloaded from SoundCloud
// is that song, and plays from its file.
func TestMusicFolderIsAList(t *testing.T) {
	at(t, func(d *desk) {
		one, two, three, short := file("Lantern [1000001].mp3", "Lantern"), file("b.mp3", "Mine"), file("Else [1000002].mp3", "Else"), file("ping.wav", "Ping")
		short.Length = 2 * time.Second
		there := []library.Place{one, two, three, short}
		d.keeps(func(string) ([]library.Place, error) { return there, nil })
		known, asked := place(sc(1000001), "Lantern (Official)"), place(sc(1000002), "Else")
		d.has([]library.Place{known})
		d.w.sc = []library.Place{asked}
		d.music.look(d.t.Context())
		synctest.Wait()
		v := d.window(nil, nil)
		if len(v.lists) != 1 || v.lists[0].Title != "Downloads" || v.lists[0].Kept || !slices.Equal(v.lists[0].Keys, []library.Key{one.Key, two.Key, three.Key}) {
			t.Fatalf("lists %+v", v.lists)
		}
		if !slices.Equal(d.w.asked, []string{"songs 1000002"}) {
			t.Errorf("asked %v", d.w.asked)
		}
		if !d.Library.Same(one.Key, known.Key) || !d.Library.Same(three.Key, asked.Key) || len(d.Library.Places(two.Key)) != 1 {
			t.Error("a download isn't the song it was downloaded from")
		}
		d.w.asked = nil
		d.music.look(d.t.Context())
		synctest.Wait()
		if len(d.w.asked) != 0 {
			t.Errorf("asked again: %v", d.w.asked)
		}
		v.ask(ask{Do: "play", Keys: []library.Key{known.Key}, Text: "Likes"})
		if at := d.s.loads[len(d.s.loads)-1].at; at != testpath.Of("/music/Lantern [1000001].mp3") {
			t.Errorf("it plays from %q", at)
		}
		// It goes on being two songs once the listener said so.
		d.on(func() (string, error) { d.Library.Split(one.Key); return "", nil })
		d.music.look(d.t.Context())
		synctest.Wait()
		if d.Library.Same(one.Key, known.Key) {
			t.Error("a split is undone")
		}
		// Suddenly empty, it may be a drive that isn't there: the list goes once
		// the listener says that this is the folder.
		there = nil
		d.music.look(d.t.Context())
		synctest.Wait()
		if len(v.lists) != 1 || len(v.lists[0].Keys) != 3 || !strings.Contains(v.sources[0].Trouble, "no songs in it now") {
			t.Errorf("lists %+v, sources %+v", v.lists, v.sources)
		}
		d.want("Your music is now", "sources music "+t.TempDir())
		d.music.look(d.t.Context())
		synctest.Wait()
		if len(v.lists) != 0 || v.sources[0].Trouble != "There are no songs in it." {
			t.Errorf("lists %+v, sources %+v", v.lists, v.sources)
		}
	})
}

// Whose number stands in a file's name but whose names or lengths don't fit is another song.
func TestDownloadThatIsAnotherSong(t *testing.T) {
	at(t, func(d *desk) {
		one, two := file("x [1000001].mp3", "Lantern"), file("y [1000002].mp3", "Else")
		two.Length += 9 * time.Second
		d.keeps(func(string) ([]library.Place, error) { return []library.Place{one, two}, nil })
		d.has([]library.Place{place(sc(1000001), "Harbour"), place(sc(1000002), "Else")})
		d.music.look(d.t.Context())
		synctest.Wait()
		if len(d.Library.Places(one.Key)) != 1 || len(d.Library.Places(two.Key)) != 1 {
			t.Error("another song is taken for it")
		}
	})
}

func TestWindowHearsWhatWasPlayed(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		d.has(places)
		d.on(func() (string, error) {
			for _, i := range []int{0, 1, 0, 2} {
				d.Library.Played(k[i], time.Now())
			}
			return "", nil
		})
		v := d.window(nil, nil)
		if want := []library.Key{k[2], k[0], k[1]}; !slices.Equal(v.played, want) {
			t.Fatalf("played %v, want %v", v.played, want)
		}
		d.on(func() (string, error) { d.Library.Played(k[1], time.Now()); d.Changed(); return "", nil })
		synctest.Wait()
		if len(v.played) != 3 || v.played[0] != k[1] {
			t.Errorf("played %v", v.played)
		}
	})
}

func TestWindowQueueSaysWhereItIsFrom(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		d.has(places)
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: k[:1], Text: " Evening\n"})
		if v.queue.From != "Evening" || !slices.Equal(v.queue.Why, []library.Why{library.Chosen}) {
			t.Errorf("%+v", v.queue)
		}
		d.on(func() (string, error) {
			d.Queue.AddSimilar(k[1])
			return "", nil
		})
		synctest.Wait()
		if v.queue.From != "Evening" || !slices.Equal(v.queue.Why, []library.Why{library.Chosen, library.Similar}) {
			t.Errorf("%+v", v.queue)
		}
		v.ask(ask{Do: "add", Keys: k[2:]})
		if !slices.Equal(v.queue.Why, []library.Why{library.Chosen, library.Added, library.Similar}) {
			t.Error("one that was added by hand is taken for one that wasn't", v.queue.Why)
		}
		d.w.sc = places[:1]
		d.want("▶", "play https://soundcloud.com/a/one")
		synctest.Wait()
		if v.queue.From != "" || v.queue.Like == "" || v.queue.Back == nil || *v.queue.Back != "Evening" {
			t.Errorf("%+v", v.queue)
		}
	})
}

func TestPreviewIsMarked(t *testing.T) {
	at(t, func(d *desk) {
		p := place(sc(1), "Lantern")
		p.Preview = true
		d.has([]library.Place{p})
		d.on(func() (string, error) { d.Library.SetLiked(p.Key, true, time.Now()); return "", nil })
		v := d.window(nil, nil)
		if !v.songs[p.Key].Preview {
			t.Error("a preview isn't marked")
		}
		d.on(func() (string, error) {
			d.Library.Put(place(yt(1), "Lantern"))
			d.Library.Join(p.Key, yt(1))
			d.Changed()
			return "", nil
		})
		synctest.Wait()
		if v.songs[p.Key].Preview {
			t.Error("a song that plays whole elsewhere is called a preview")
		}
	})
}

func TestWindowFindsLists(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(6)
		d.has(places)
		own := library.List{ID: "youtube:PLown", Title: "Evening songs", Address: "https://www.youtube.com/playlist?list=PLown", Songs: k[:2], Fetched: time.Now()}
		d.on(func() (string, error) {
			d.Library.KeepList(own)
			d.Library.SetLiked(k[5], true, time.Now())
			d.Changed()
			return "", nil
		})
		d.w.sc = places[:5]
		d.w.lists = []soundcloud.FoundList{{List: library.List{ID: "soundcloud:7", Title: "Songs at night", Address: "https://soundcloud.com/a/sets/night"}, By: "Ana", Songs: 40, Cover: "https://i1.sndcdn.com/n.jpg"},
			{List: library.List{ID: own.ID, Title: "again"}}, {List: library.List{ID: "soundcloud:8", Address: "https://soundcloud.com/a/sets/other"}}, {List: library.List{ID: "soundcloud:9"}}, {List: library.List{ID: "soundcloud:10"}}}
		var pictures []library.Place
		v := d.window(func(_ context.Context, p []library.Place) (string, error) {
			pictures = append(pictures, p...)
			return "/c.jpg", nil
		}, nil)
		v.ask(ask{Do: "find", Text: "song evening"})
		if !slices.Equal(v.found.Keys, []library.Key{"list:youtube:PLown"}) || len(v.found.Lists) != 1 || v.found.Lists[0].Count != 2 || v.found.Done {
			t.Fatalf("here: %+v", v.found)
		}
		v.ask(ask{Do: "search", Text: "song"})
		time.Sleep(time.Second)
		want := []library.Key{"list:youtube:PLown", k[5], k[0], k[1], k[2], k[3], k[4], "list:soundcloud:7", "list:soundcloud:8", "list:soundcloud:9"}
		if !slices.Equal(v.found.Keys, want) || len(v.found.Lists) != 4 || v.found.Lists[1] != (toldSet{"list:soundcloud:7", "soundcloud:7", "Songs at night", "Ana", 40, false}) {
			t.Fatalf("%v\n%+v", v.found.Keys, v.found.Lists)
		}
		v.ask(ask{Do: "cover", Keys: []library.Key{"list:soundcloud:7", "list:youtube:PLown", "list:nobody"}})
		time.Sleep(time.Second)
		if len(pictures) != 1 || pictures[0].Cover != "https://i1.sndcdn.com/n.jpg" || len(v.covers) != 3 {
			t.Errorf("pictures %+v, %v", pictures, v.covers)
		}

		// Opened it is read, kept it is among the lists, and let go it is still shown.
		d.w.list = library.List{ID: "soundcloud:7", Title: "Songs at night", Address: "https://soundcloud.com/a/sets/night", Songs: k[2:4], Fetched: time.Now()}
		d.w.asked = nil
		v.ask(ask{Do: "keep", Text: "soundcloud:7", On: true})
		if len(v.lists) != 1 {
			t.Error("a list is kept before it was read")
		}
		v.ask(ask{Do: "open", Text: "soundcloud:7"})
		if v.opened == nil || v.opened.ID != "soundcloud:7" || !v.opened.Done || !slices.Equal(v.opened.Keys, k[2:4]) || len(d.w.asked) != 1 {
			t.Fatalf("opened %+v, asked %v", v.opened, d.w.asked)
		}
		v.ask(ask{Do: "keep", Text: "soundcloud:7", On: true})
		if len(v.lists) != 2 || !v.lists[0].Kept || v.lists[0].Title != "Songs at night" {
			t.Errorf("lists %+v", v.lists)
		}
		v.opened = nil
		v.ask(ask{Do: "keep", Text: "soundcloud:7"})
		if len(v.lists) != 1 || v.opened == nil || !slices.Equal(v.opened.Keys, k[2:4]) {
			t.Errorf("lists %+v, opened %+v", v.lists, v.opened)
		}
		v.ask(ask{Do: "open", Text: "soundcloud:7"})
		if len(d.w.asked) != 1 {
			t.Errorf("read again: %v", d.w.asked)
		}
		d.w.list.ID = "soundcloud:77"
		v.ask(ask{Do: "open", Text: "soundcloud:8"})
		if v.opened.ID != "soundcloud:8" || v.opened.Note == "" || len(v.opened.Keys) != 0 {
			t.Errorf("another list stands for it: %+v", v.opened)
		}
		v.ask(ask{Do: "open", Text: "soundcloud:99"})
		if v.opened.ID != "soundcloud:99" || v.opened.Note == "" {
			t.Errorf("nothing is said of a list nobody knows: %+v", v.opened)
		}
	})
}

// The address of a playlist shows it and its songs; kept, it is read again when it is opened later.
func TestWindowKeepsAPlaylist(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		const address = "https://www.youtube.com/playlist?list=PLabcdefghij0123"
		d.w.yt, d.w.list = places[:2], library.List{ID: "youtube:PLabcdefghij0123", Title: "Trains", Address: address, Songs: k[:2], Fetched: time.Now()}
		v := d.window(nil, nil)
		v.ask(ask{Do: "search", Text: address})
		time.Sleep(time.Second)
		if !v.found.Whole || !slices.Equal(v.found.Keys, []library.Key{"list:youtube:PLabcdefghij0123", k[0], k[1]}) || v.found.Lists[0].Title != "Trains" {
			t.Fatalf("%+v", v.found)
		}
		v.ask(ask{Do: "keep", Text: "youtube:PLabcdefghij0123", On: true})
		if len(v.lists) != 1 || !slices.Equal(v.lists[0].Keys, k[:2]) || !strings.Contains(d.saved["library"], "Trains") {
			t.Fatalf("lists %+v", v.lists)
		}
		d.w.asked = nil
		v.ask(ask{Do: "open", Text: "youtube:PLabcdefghij0123"})
		if len(d.w.asked) != 0 {
			t.Errorf("read again at once: %v", d.w.asked)
		}
		time.Sleep(2 * time.Hour)
		d.w.yt, d.w.list.Songs, d.w.list.Fetched = places, k, time.Now()
		v.ask(ask{Do: "open", Text: "youtube:PLabcdefghij0123"})
		if !slices.Equal(v.lists[0].Keys, k) {
			t.Errorf("it isn't read again: %+v", v.lists)
		}
		time.Sleep(2 * time.Hour)
		d.w.down = true
		v.ask(ask{Do: "open", Text: "youtube:PLabcdefghij0123"})
		if len(v.lists) != 1 || len(v.lists[0].Keys) != 3 {
			t.Error("a kept list is lost where its source can't be reached")
		}
		d.w.down = false
		d.want("^Kept: Trains", "keep "+address)
		d.want("no: Keep which", "keep trains")
		d.want("Trains", "lists")
		d.want("^No longer kept: Trains", "drop 1")
		synctest.Wait()
		if len(v.lists) != 0 {
			t.Errorf("lists %+v", v.lists)
		}
	})
}

// An artist's page is a list of their songs. Only a public song leads there.
func TestWindowOpensAnArtist(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(4)
		for i := range places {
			places[i].Address, places[i].Artist, places[i].Public = "https://soundcloud.com/Night-Bus/"+string(rune('a'+i)), "Night Bus", true
		}
		hidden := places[3]
		hidden.Address, hidden.Public = hidden.Address+"/s-Invented", false
		video := place(library.KeyOf(library.YouTube, "abcdefghijk"), "A video")
		video.Public = true
		d.has([]library.Place{places[0], places[1], hidden, video})
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: []library.Key{k[0], hidden.Key, video.Key}})
		const id = "soundcloud:@night-bus"
		if v.songs[k[0]].By != id || v.songs[hidden.Key].By != "" || v.songs[video.Key].By != "" {
			t.Fatalf("by: %q, a private one %q, a video %q", v.songs[k[0]].By, v.songs[hidden.Key].By, v.songs[video.Key].By)
		}
		d.w.asked, d.w.sc = nil, places[:3]
		d.w.list = library.List{ID: id, Title: "Night Bus", Kind: "artist", Address: "https://soundcloud.com/night-bus", Songs: k[:2], Fetched: time.Now()}
		v.ask(ask{Do: "open", Text: id})
		if v.opened == nil || v.opened.ID != id || v.opened.Title != "Night Bus" || !v.opened.Done || v.opened.Note != "" || !slices.Equal(v.opened.Keys, k[:2]) || !slices.Equal(d.w.asked, []string{"open https://soundcloud.com/night-bus"}) {
			t.Fatalf("%+v, asked %v", v.opened, d.w.asked)
		}
		v.ask(ask{Do: "open", Text: id})
		if len(d.w.asked) != 1 {
			t.Errorf("read again at once: %v", d.w.asked)
		}
		for _, no := range []string{"soundcloud:@", "soundcloud:@a/b", "soundcloud:@../you", "soundcloud:77"} {
			if v.ask(ask{Do: "open", Text: no}); v.opened.ID != no || v.opened.Note == "" || len(d.w.asked) != 1 {
				t.Errorf("%s: %+v, asked %v", no, v.opened, d.w.asked)
			}
		}
		// Kept, it is read again later and has what is new.
		v.ask(ask{Do: "open", Text: id})
		v.ask(ask{Do: "keep", Text: id, On: true})
		if len(v.lists) != 1 || v.lists[0].Title != "Night Bus" || !v.lists[0].Kept {
			t.Fatalf("lists %+v", v.lists)
		}
		time.Sleep(2 * time.Hour)
		d.w.list.Songs, d.w.list.Fetched = k[:3], time.Now()
		v.ask(ask{Do: "open", Text: id})
		if !slices.Equal(v.lists[0].Keys, k[:3]) {
			t.Errorf("nothing new: %+v", v.lists)
		}
	})
}

func TestWindowArtistThatCantBeRead(t *testing.T) {
	at(t, func(d *desk) {
		v := d.window(nil, nil)
		for id, note := range map[string]string{"soundcloud:@gone": "nothing there", "soundcloud:@away": "can't be reached"} {
			d.w.down = strings.HasSuffix(id, "away")
			if v.ask(ask{Do: "open", Text: id}); v.opened == nil || v.opened.ID != id || !v.opened.Done || !strings.Contains(v.opened.Note, note) || len(v.opened.Keys) != 0 {
				t.Errorf("%s: %+v", id, v.opened)
			}
		}
	})
}

// Who is called what is looked for is among what was found if a song is
// theirs, and nothing more is asked for that.
func TestWindowFindsAnArtist(t *testing.T) {
	at(t, func(d *desk) {
		places, _ := some(3)
		for i := range places {
			places[i].Address, places[i].Artist, places[i].Public = "https://soundcloud.com/other/"+string(rune('a'+i)), "Other", true
		}
		places[2].Address, places[2].Artist = "https://soundcloud.com/night-bus/a", "Night Bus"
		d.w.sc = places
		v := d.window(nil, nil)
		v.ask(ask{Do: "search", Text: " night BUS"})
		if len(v.found.Lists) != 1 || !v.found.Lists[0].Artist || v.found.Lists[0].ID != "soundcloud:@night-bus" || v.found.Lists[0].Title != "Night Bus" || !slices.Contains(v.found.Keys, v.found.Lists[0].Key) || len(d.w.asked) != 2 {
			t.Fatalf("%+v, asked %v", v.found, d.w.asked)
		}
		v.ask(ask{Do: "search", Text: "night"})
		if len(v.found.Lists) != 0 {
			t.Errorf("by half a name: %+v", v.found.Lists)
		}
		places[2].Public = false
		places[2].Key = library.KeyOf(library.SoundCloud, "99")
		v.ask(ask{Do: "search", Text: "Night Bus"})
		if len(v.found.Lists) != 0 {
			t.Errorf("by a private song: %+v", v.found.Lists)
		}
	})
}
