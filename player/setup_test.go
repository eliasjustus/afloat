package player

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"afloat/engine"
	"afloat/files"
	"afloat/internal/testpath"
	"afloat/library"
	"afloat/source"
)

// keeps has the desk's music folder hold what f gives.
func (d *desk) keeps(f func(folder string) ([]library.Place, error)) {
	d.from.Files.Music = func(_ context.Context, folder string, _ map[string]string) ([]library.Place, error) { return f(folder) }
	d.from.Files.Usual = func() string { return testpath.Of("/music") }
}

func (w *web) all() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Concat(w.asked, w.listQueries)
}
func (w *web) forget() { w.mu.Lock(); w.asked, w.listQueries = nil, nil; w.mu.Unlock() }

func (d *desk) settings() (s Settings) {
	synctest.Wait() // the turn is over
	if err := json.Unmarshal([]byte(d.saved["settings"]), &s); err != nil {
		d.t.Fatal(err)
	}
	return s
}

// Turned off, a source is asked nothing by any way. Nothing of it is lost, and
// on again all is as before.
func TestSourceThatIsOffIsAskedNothing(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		d.w.sc, d.w.yt = places, []library.Place{place(yt(1), "Elsewhere")}
		d.has(append(places, d.w.yt...))
		d.on(func() (string, error) { d.Queue.Autoplay = true; return "", nil })
		d.want("anna", "profile https://soundcloud.com/anna")
		v := d.window(nil, nil)
		defer reads(d)()
		d.want("SoundCloud is turned off. Its songs stay", "sources soundcloud off")
		if s := v.sources; len(s) != 3 || s[0].Name != "Your music" || !s[0].Fixed || s[1].On || s[1].Asked || s[1].Who != "anna" || !s[2].On || !s[2].Asked {
			t.Fatalf("sources %+v", s)
		}
		if got := d.settings().Off; !slices.Equal(got, []library.Source{library.SoundCloud}) {
			t.Fatalf("saved %v", got)
		}
		d.w.forget()
		only := func(what string) {
			t.Helper()
			time.Sleep(time.Second)
			synctest.Wait()
			for _, a := range d.w.all() {
				if !strings.HasPrefix(a, "yt ") && a != "radio" && a != "playlist" {
					t.Errorf("%s: SoundCloud was asked %q", what, a)
				}
			}
			d.w.forget()
		}
		d.want("Elsewhere", "search something")
		only("search")
		d.want("no: SoundCloud is turned off", "play https://soundcloud.com/a/one")
		only("an address")
		d.want("no: SoundCloud is turned off", "profile https://soundcloud.com/bert")
		only("a profile")
		d.want("no: SoundCloud is turned off", "sync")
		only("sync")
		v.ask(ask{Do: "play", Keys: k})
		only("play")
		v.ask(ask{Do: "search", Text: "https://soundcloud.com/a/one"})
		v.ask(ask{Do: "people", Text: "anna"})
		v.ask(ask{Do: "words", Keys: k[:1]})
		v.ask(ask{Do: "wave", Keys: k[:1]})
		for _, a := range d.w.all() {
			if !strings.HasPrefix(a, "words ") && !strings.HasPrefix(a, "yt ") {
				t.Errorf("window asked %q while disabled", a)
			}
		}
		d.w.forget()
		only("the window")
		time.Sleep(13 * time.Hour) // readings are due
		only("time")
		if len(d.Library.Parts()) != 0 && len(d.w.parts) == 0 {
			t.Error("parts from nowhere")
		}
		for _, one := range k {
			if !d.Library.Has(one) {
				t.Errorf("%s is gone", one)
			}
		}
		if !v.songs[k[0]].Away {
			t.Errorf("not marked: %+v", v.songs[k[0]])
		}
		d.want("SoundCloud is turned on", "sources SoundCloud on")
		if s := d.settings(); len(s.Off) != 0 || s.Profile.Name != "anna" {
			t.Errorf("settings %+v", s)
		}
		if v.songs[k[0]].Away {
			t.Error("still marked")
		}
		d.want("▶ Song A", "play Song A")
	})
}

// What plays from a source that is turned off goes on elsewhere at the same
// place, or the next song plays.
func TestTurnedOffWhileItPlays(t *testing.T) {
	at(t, func(d *desk) {
		both, there := place(sc(1), "Lantern"), place(yt(1), "Lantern")
		only, other := place(sc(2), "Harbour"), place(yt(3), "Field")
		d.has([]library.Place{both, there, only, other})
		d.on(func() (string, error) { d.Library.Join(both.Key, there.Key); return "", nil })
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: []library.Key{both.Key, only.Key, other.Key}})
		from := d.at.Source()
		d.on(func() (string, error) { d.s.pos = 70 * time.Second; return "", nil })
		time.Sleep(time.Second)
		if _, err := d.turn(from, false); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		last := d.s.loads[len(d.s.loads)-1]
		if d.at.Source() == from || last.from != 70*time.Second || v.title() != "Lantern" || d.paused {
			t.Fatalf("%v of %v, %+v, paused %v", d.at, v.title(), last, d.paused)
		}
		if _, err := d.turn(from, true); err != nil {
			t.Fatal(err)
		}
		d.want("▶ Harbour", "next")
		d.want("SoundCloud is turned off", "sources soundcloud off")
		time.Sleep(time.Second)
		synctest.Wait()
		if v.title() != "Field" || d.paused || !strings.Contains(v.now.Note, "SoundCloud is turned off") {
			t.Fatalf("%q, paused %v, %q", v.title(), d.paused, v.now.Note)
		}
		// Prepared songs are of what is on.
		if d.s.plan != nil && strings.Contains(d.s.plan.Src.Location, "soundcloud") || strings.Contains(d.s.ahead, "soundcloud") {
			t.Errorf("ahead %q, %+v", d.s.ahead, d.s.plan)
		}
	})
}

// A paused song keeps its place, and goes on from there once it is on again.
func TestTurnedOffWhilePaused(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(2)
		d.has(places)
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: k})
		d.on(func() (string, error) { d.s.pos = 50 * time.Second; return "", nil })
		time.Sleep(time.Second)
		d.want("❚❚", "pause")
		n := len(d.s.loads)
		d.want("off", "sources soundcloud off")
		if v.title() != "Song A" || !d.paused || len(d.s.loads) != n {
			t.Fatalf("%q, paused %v, loads %v", v.title(), d.paused, d.s.loads)
		}
		d.want("on", "sources soundcloud on")
		d.want("▶ Song A", "play")
		if last := d.s.loads[len(d.s.loads)-1]; last.from != 50*time.Second {
			t.Errorf("%+v", last)
		}
	})
}

// What follows was let go with its source: it is looked up again.
func TestTurnedOffAndOnWhatFollows(t *testing.T) {
	at(t, func(d *desk) {
		first, next := place(yt(1), "First"), place(sc(9), "Next")
		d.has([]library.Place{first, next})
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: []library.Key{first.Key, next.Key}})
		time.Sleep(time.Second)
		ahead := d.s.ahead
		if ahead == "" {
			t.Fatal("nothing is looked up ahead")
		}
		d.want("❚❚", "pause")
		d.want("off", "sources soundcloud off")
		d.on(func() (string, error) { d.s.ahead = "let go"; return "", nil })
		d.want("on", "sources soundcloud on")
		d.want("▶ First", "play")
		time.Sleep(time.Second)
		if d.s.ahead != ahead {
			t.Errorf("%q is looked up ahead, not %q", d.s.ahead, ahead)
		}
	})
}

// A reading under way ends, changes nothing any more, and is made up for.
func TestTurnedOffWhileItReads(t *testing.T) {
	at(t, func(d *desk) {
		places, _ := some(3)
		d.w.sc = places
		d.w.parts = []library.Part{{Name: "likes", Likes: []library.Like{{Key: places[0].Key}}}, {Name: "playlists"}}
		d.w.hold = make(chan struct{})
		d.w.early = func(first func(library.Part, []library.Place)) {
			<-d.w.hold
			first(library.Part{Name: "likes", Account: 28, Likes: []library.Like{{Key: sc(9)}}}, []library.Place{place(sc(9), "Late")})
		}
		defer reads(d)()
		over := make(chan error)
		go func() {
			_, err := d.Do(d.t.Context(), "/", []string{"profile", "https://soundcloud.com/anna"})
			over <- err
		}()
		time.Sleep(time.Second)
		d.want("off", "sources soundcloud off")
		before := d.see()
		close(d.w.hold)
		if err := <-over; err == nil || !strings.Contains(err.Error(), "SoundCloud is turned off") {
			t.Errorf("the one who waits hears %v", err)
		}
		if d.Library.Has(sc(9)) {
			t.Error("a late song counts")
		}
		time.Sleep(time.Minute)
		synctest.Wait()
		if after := d.see(); after.likes != before.likes || d.reader.now != nil {
			t.Errorf("late: %+v, then %+v", before, after)
		}
		d.w.forget()
		d.want("on", "sources soundcloud on")
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		if !slices.Contains(d.w.all(), "library") || d.see().likes != 1 {
			t.Errorf("asked %v, %+v", d.w.all(), d.see())
		}
	})
}

// All works with any of the sources, and with none.
func TestAnySources(t *testing.T) {
	commands := []string{"sources", "status", "queue", "search something", "play something", "play https://soundcloud.com/a/one", "play https://www.youtube.com/watch?v=aaaaaaaaaaa",
		"add something", "like", "lists", "sync", "profile", "profile https://soundcloud.com/anna", "profile off", "signin", "signout", "next", "previous", "autoplay", "sources youtube on",
		"sources youtube off", "sources soundcloud on", "sources soundcloud off", "sources file off", "sources music usual", "sources music /nowhere/at/all", "sources music", "sources nobody on", "help"}
	for set := range 1 << 4 {
		at(t, func(d *desk) {
			all := d.from.All
			d.on(func() (string, error) {
				d.from.All = nil
				for i, o := range all {
					if set&(1<<i) != 0 {
						d.from.All = append(d.from.All, o)
					}
				}
				d.out = d.from
				if set&8 != 0 {
					for _, o := range d.from.All {
						if o.Switch != nil {
							o.Switch.Set(false)
						}
					}
				}
				return "", nil
			})
			d.w.sc, d.w.yt = []library.Place{place(sc(1), "Something")}, []library.Place{place(yt(1), "Something")}
			v := d.window(nil, nil)
			defer reads(d)()
			for _, c := range commands {
				if answer, err := d.Do(d.t.Context(), testpath.Of("/songs"), strings.Fields(c)); err == nil && answer == "" {
					t.Errorf("sources %b: %q answers nothing", set, c)
				}
				synctest.Wait()
			}
			v.ask(ask{Do: "search", Text: "something"})
			v.ask(ask{Do: "people", Text: "anna"})
			v.ask(ask{Do: "source", Text: "youtube", On: true})
			v.ask(ask{Do: "source", Text: "nobody", On: true})
			v.ask(ask{Do: "usualfolder"})
			v.ask(ask{Do: "folder"})
			v.ask(ask{Do: "folder", Text: "/nowhere/at/all"})
			v.ask(ask{Do: "signin"})
			v.ask(ask{Do: "signinstop"})
			time.Sleep(time.Hour)
			if v.over {
				t.Errorf("sources %b: the window was let go", set)
			}
		})
	}
}

func TestAllOffIsSaidOfASearch(t *testing.T) {
	at(t, func(d *desk) {
		d.want("off", "sources soundcloud off")
		d.want("off", "sources youtube off")
		d.want("no: Only what is in your library was searched: every other source is turned off", "search blue")
		if len(d.w.all()) != 0 {
			t.Errorf("asked %v", d.w.all())
		}
	})
}

// Off is remembered: a player made with the same settings starts so.
func TestOffIsRemembered(t *testing.T) {
	at(t, func(d *desk) {
		d.want("off", "sources youtube off")
		dir := t.TempDir()
		d.keeps(func(string) ([]library.Place, error) { return nil, files.ErrNone })
		d.want("Your music is now", "sources music "+dir)
		from := Sources{All: append(sides(&web{}), d.from.All[2])}
		other := *d.Player
		c := NewControl(&other, d.loop, from, d.level, d.settings(), nil, d.log)
		if from.All[1].On() || !from.All[0].On() || c.music.folder() != dir {
			t.Errorf("youtube on %v, soundcloud on %v, %q", from.All[1].On(), from.All[0].On(), c.music.folder())
		}
		d.want("Your music is now what is in "+regexp.QuoteMeta(testpath.Of("/music")), "sources music usual")
		if s := d.settings(); s.Folder != "" {
			t.Errorf("%+v", s)
		}
	})
}

func TestMusicFolderIsChosen(t *testing.T) {
	at(t, func(d *desk) {
		first, second := t.TempDir(), t.TempDir()
		old, new := place(library.KeyOf(library.File, first+"/a.mp3"), "Old"), place(library.KeyOf(library.File, second+"/b.mp3"), "New")
		slow := make(chan struct{})
		looks := 0
		d.keeps(func(folder string) ([]library.Place, error) {
			switch looks++; folder {
			case first:
				return []library.Place{old}, nil
			case second:
				return []library.Place{new}, nil
			case testpath.Of("/music"):
				<-slow // a disk that doesn't answer
				return []library.Place{place(library.KeyOf(library.File, testpath.Of("/music/late.mp3")), "Late")}, nil
			}
			return nil, files.ErrAway
		})
		v := d.window(nil, nil)
		ctx, stop := context.WithCancel(d.t.Context())
		over := make(chan struct{})
		go func() { d.music.keep(ctx); close(over) }()
		time.Sleep(time.Minute)
		synctest.Wait()
		if s := v.sources[0]; s.Folder != testpath.Of("/music") || s.Trouble != "It is still being read." {
			t.Errorf("slow: %+v", s)
		}
		v.ask(ask{Do: "folder", Text: first})
		if len(v.lists) != 1 || !slices.Equal(v.lists[0].Keys, []library.Key{old.Key}) || v.sources[0].Songs != 1 || v.sources[0].Folder != first || v.sources[0].Trouble != "" {
			t.Fatalf("lists %+v, %+v", v.lists, v.sources[0])
		}
		id := v.lists[0].ID
		close(slow)
		synctest.Wait()
		if len(v.lists) != 1 || !slices.Equal(v.lists[0].Keys, []library.Key{old.Key}) {
			t.Errorf("a late answer counts: %+v", v.lists)
		}
		v.ask(ask{Do: "like", Keys: []library.Key{old.Key}, On: true})
		// The desktop's chooser.
		d.from.Folder = func(context.Context) (string, error) { return second, nil }
		v.ask(ask{Do: "folder"})
		if len(v.lists) != 1 || v.lists[0].ID != id || !slices.Equal(v.lists[0].Keys, []library.Key{new.Key}) {
			t.Errorf("lists %+v", v.lists)
		}
		if !d.Library.Has(old.Key) || !slices.Contains(v.likes, old.Key) {
			t.Errorf("a liked song of the folder before is gone: %v", v.likes)
		}
		// Nothing chosen, no chooser, no folder: all stays.
		for _, f := range []func(context.Context) (string, error){func(context.Context) (string, error) { return "", nil }, func(context.Context) (string, error) { return "", errors.New("no portal") }, nil} {
			d.from.Folder = f
			v.ask(ask{Do: "folder"})
		}
		if !slices.ContainsFunc(v.said, func(s string) bool { return strings.Contains(s, "Type its path instead") }) {
			t.Errorf("said %q", v.said)
		}
		file := filepath.Join(first, "file")
		os.WriteFile(file, nil, 0o600)
		for _, no := range []string{"/nowhere/at/all", file, "relative"} {
			v.ask(ask{Do: "folder", Text: no})
			if s := d.settings(); s.Folder != second || !strings.Contains(v.said[len(v.said)-1], "There is no folder") {
				t.Errorf("%q: %+v, %q", no, s, v.said[len(v.said)-1])
			}
		}
		stop()
		<-over
		if looks < 3 {
			t.Errorf("%d looks", looks)
		}
	})
}

// A drive that isn't there takes nothing away.
func TestMusicFolderThatIsAway(t *testing.T) {
	at(t, func(d *desk) {
		one := file("a.mp3", "Mine")
		answer := error(nil)
		d.keeps(func(string) ([]library.Place, error) {
			if answer != nil {
				return nil, answer
			}
			return []library.Place{one}, nil
		})
		v := d.window(nil, nil)
		d.music.look(d.t.Context())
		for err, words := range map[error]string{files.ErrAway: "The folder isn't there", files.ErrNone: "no songs in it now", files.ErrTooMany: "too much in that folder"} {
			answer = err
			d.music.look(d.t.Context())
			synctest.Wait()
			if len(v.lists) != 1 || !strings.Contains(v.sources[0].Trouble, words) {
				t.Errorf("%v: lists %+v, %+v", err, v.lists, v.sources[0])
			}
		}
		answer = nil
		d.music.look(d.t.Context())
		synctest.Wait()
		if len(v.lists) != 1 || v.sources[0].Trouble != "" {
			t.Errorf("back: %+v %+v", v.lists, v.sources[0])
		}
	})
}

// Who has no music folder is told just that, and nothing of a folder before
// stays once they go back to it.
func TestNoUsualMusicFolder(t *testing.T) {
	at(t, func(d *desk) {
		why := errors.Join(files.ErrAway, os.ErrNotExist)
		dir := t.TempDir()
		d.keeps(func(folder string) ([]library.Place, error) {
			if folder == dir {
				return []library.Place{place(library.KeyOf(library.File, dir+"/a.mp3"), "Mine")}, nil
			}
			return nil, why
		})
		v := d.window(nil, nil)
		d.music.look(d.t.Context())
		synctest.Wait()
		if s := v.sources[0]; s.Trouble != "" || s.Folder != testpath.Of("/music") { // somebody new needn't have one
			t.Errorf("%+v", s)
		}
		none := func() {
			t.Helper()
			d.music.look(d.t.Context())
			synctest.Wait()
			if s := v.sources[0]; len(v.lists) != 0 || s.Songs != 0 || s.Folder != testpath.Of("/music") || s.Trouble != "The folder isn't there, or can't be opened." {
				t.Errorf("lists %+v, %+v", v.lists, s)
			}
		}
		why = files.ErrAway
		none()
		d.want("Your music is now", "sources music "+dir)
		d.music.look(d.t.Context())
		synctest.Wait()
		if len(v.lists) != 1 {
			t.Fatalf("lists %+v", v.lists)
		}
		d.want("Your music is now", "sources music usual")
		none()
	})
}

// What is wrong is known by the last use, without asking for it.
func TestSourceSaysWhatIsWrong(t *testing.T) {
	at(t, func(d *desk) {
		v := d.window(nil, nil)
		n := len(d.w.all())
		if n != 0 || v.sources[2].Trouble != "" && !strings.Contains(v.sources[2].Trouble, "yt-dlp") {
			t.Fatalf("asked %d, %+v", n, v.sources)
		}
		d.on(func() (string, error) { d.lacks = map[string]bool{}; return "", nil })
		d.w.down = true
		v.ask(ask{Do: "search", Text: "blue"})
		if v.sources[2].Trouble != "YouTube can't be reached." || v.sources[1].Trouble != "SoundCloud can't be reached." {
			t.Errorf("%+v", v.sources)
		}
		d.w.down = false
		v.ask(ask{Do: "search", Text: "blue"})
		if v.sources[1].Trouble != "" || v.sources[2].Trouble != "" {
			t.Errorf("%+v", v.sources)
		}
		d.on(func() (string, error) { d.lacks = map[string]bool{"yt-dlp": true}; d.changed(); return "", nil })
		synctest.Wait()
		if !strings.Contains(v.sources[2].Trouble, "yt-dlp, which isn't installed") {
			t.Errorf("%+v", v.sources[2])
		}
	})
}

func TestPicturesOfASourceThatIsOff(t *testing.T) {
	s := Sources{All: sides(&web{})}
	s.All[0].Switch.Set(false)
	for site, may := range map[string]bool{"i1.sndcdn.com": false, "sndcdn.com": false, "notsndcdn.com": true, "i.ytimg.com": true, "elsewhere.example": true} {
		if s.Pictures(site) != may {
			t.Errorf("%s: %v", site, !may)
		}
	}
}

// A song found nowhere while a source was off is looked for there at once when
// it is on.
func TestTurnedOnItIsLookedForAgain(t *testing.T) {
	at(t, func(d *desk) {
		gone, there := place(sc(1), "Lantern"), place(yt(1), "Lantern")
		gone.Blocked = true
		d.has([]library.Place{gone})
		d.w.yt = []library.Place{there}
		d.want("off", "sources youtube off")
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: []library.Key{gone.Key}})
		if len(d.s.loads) != 0 || slices.ContainsFunc(d.w.all(), func(a string) bool { return strings.HasPrefix(a, "yt ") }) {
			t.Fatalf("loads %v, asked %v", d.s.loads, d.w.all())
		}
		d.on(func() (string, error) {
			if len(d.found) == 0 {
				t.Error("nothing was looked for")
			}
			return "", nil
		})
		d.want("on", "sources youtube on")
		d.on(func() (string, error) {
			if len(d.found) != 0 {
				t.Errorf("not looked for again before %v", d.found)
			}
			return "", nil
		})
		v.ask(ask{Do: "play", Keys: []library.Key{gone.Key}})
		if d.at != there.Key {
			t.Errorf("it plays at %v", d.at)
		}
	})
}

// Numbers in names of files, and a profile that is due, wait until it is on.
func TestWhatIsDueWaits(t *testing.T) {
	at(t, func(d *desk) {
		d.keeps(func(string) ([]library.Place, error) { return []library.Place{file("Else [1000002].mp3", "Else")}, nil })
		d.w.sc = []library.Place{place(sc(1000002), "Else")}
		d.want("off", "sources soundcloud off")
		d.on(func() (string, error) { d.set.Profile = Profile{ID: 7, Name: "anna"}; return "", nil })
		if due := d.reader.due(); due != readEvery {
			t.Errorf("a source that is off is read in %v", due)
		}
		ctx, stop := context.WithCancel(d.t.Context())
		over := make(chan struct{})
		go func() { d.music.keep(ctx); close(over) }()
		time.Sleep(time.Second)
		synctest.Wait()
		if d.music.numbers["1000002"] {
			t.Error("a number counts as asked for")
		}
		d.want("on", "sources soundcloud on")
		time.Sleep(time.Second)
		synctest.Wait()
		if !slices.Contains(d.w.all(), "songs 1000002") {
			t.Errorf("asked %v", d.w.all())
		}
		if d.reader.due() != 0 {
			t.Errorf("the profile is read in %v", d.reader.due())
		}
		stop()
		<-over
	})
}

func TestTurnedOffWhileSigningIn(t *testing.T) {
	at(t, func(d *desk) {
		signs(d)
		v := d.window(nil, nil)
		v.ask(ask{Do: "signin"})
		d.rest(2 * time.Second)
		if v.account.Step != stepWaiting {
			t.Fatalf("%+v", v.account)
		}
		v.ask(ask{Do: "source", Text: "soundcloud"})
		if v.account.Step != "" || d.door.now != nil {
			t.Errorf("%+v", v.account)
		}
		v.ask(ask{Do: "signin"})
		d.rest(2 * time.Second)
		if v.account.Step != "" || !strings.Contains(v.account.Note+strings.Join(v.said, " "), "SoundCloud is turned off") {
			t.Errorf("%+v, said %q", v.account, v.said)
		}
	})
}

// An answer about the folder before changes nothing, also when it comes just
// as another is chosen.
func TestFolderChosenWhileItLooks(t *testing.T) {
	at(t, func(d *desk) {
		other := t.TempDir()
		d.keeps(func(folder string) ([]library.Place, error) {
			if folder != other {
				if _, err := d.music.choose(d.t.Context(), other); err != nil {
					t.Error(err)
				}
			}
			return []library.Place{file("a.mp3", "Mine")}, nil
		})
		d.music.look(d.t.Context())
		if l, ok := d.Library.List(musicList); ok {
			t.Errorf("%+v", l)
		}
	})
}

// Where only a source that is turned off knew how to go on, nothing is waited
// for any more.
func TestTurnedOffWhileMoreIsWaitedFor(t *testing.T) {
	at(t, func(d *desk) {
		one := place(sc(1), "Lantern")
		d.has([]library.Place{one})
		d.on(func() (string, error) { d.Queue.Autoplay = true; return "", nil })
		d.w.down = true
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: []library.Key{one.Key}})
		d.on(func() (string, error) { d.Event(engine.Event{Kind: engine.Ended, Gen: d.gen}); return "", nil })
		synctest.Wait()
		if !d.waiting || d.refill == nil {
			t.Fatalf("waiting %v, %+v", d.waiting, v.now)
		}
		d.want("off", "sources soundcloud off")
		if d.waiting || d.refill != nil || !strings.Contains(v.now.Note, "The queue has ended") {
			t.Errorf("waiting %v, %+v", d.waiting, v.now)
		}
	})
}

// A folder on a disk that doesn't answer is given up, or let go with whoever
// asked for it.
func TestFolderThatDoesNotAnswer(t *testing.T) {
	was := opens
	defer func() { opens = was }()
	at(t, func(d *desk) {
		over := make(chan struct{})
		opens = func(string) error { <-over; return nil }
		defer close(over)
		d.want("no: That folder doesn't answer", "sources music /hangs")
		ctx, stop := context.WithTimeout(d.t.Context(), time.Second)
		defer stop()
		begun := time.Now()
		if _, err := d.music.choose(ctx, "/hangs"); err == nil || time.Since(begun) > time.Second {
			t.Errorf("%v after %v", err, time.Since(begun))
		}
		if d.set.Folder != "" {
			t.Errorf("%+v", d.set)
		}
	})
}

// A mere sound that is left in the folder is no song: the list stays.
func TestOnlyASoundIsLeft(t *testing.T) {
	at(t, func(d *desk) {
		there := []library.Place{file("a.mp3", "Mine")}
		d.keeps(func(string) ([]library.Place, error) { return there, nil })
		v := d.window(nil, nil)
		d.music.look(d.t.Context())
		ping := file("ping.wav", "Ping")
		ping.Length = 2 * time.Second
		there = []library.Place{ping}
		d.music.look(d.t.Context())
		synctest.Wait()
		if len(v.lists) != 1 || len(v.lists[0].Keys) != 1 || !strings.Contains(v.sources[0].Trouble, "no songs in it now") {
			t.Errorf("lists %+v, %+v", v.lists, v.sources[0])
		}
	})
}

// kit is a yt-dlp that is kept up to date.
type kit struct {
	mu  sync.Mutex
	now source.Tool
}

func (k *kit) State() source.Tool { k.mu.Lock(); defer k.mu.Unlock(); return k.now }
func (k *kit) Let(on bool)        { k.mu.Lock(); defer k.mu.Unlock(); k.now.Kept = on }

// What is known of the program that YouTube's songs need stands with YouTube,
// and whether Afloat keeps it is the listener's to say, for good.
func TestToolIsKept(t *testing.T) {
	at(t, func(d *desk) {
		v := d.window(nil, nil)
		k := &kit{now: source.Tool{Program: "yt-dlp", Kept: true}}
		youTube := func() toldSource {
			d.on(func() (string, error) { d.lacks = map[string]bool{"yt-dlp": true}; d.changed(); return "", nil })
			synctest.Wait()
			return v.sources[slices.IndexFunc(v.sources, func(s toldSource) bool { return s.ID == library.YouTube })]
		}
		d.want("^no: Which one", "sources yt-dlp off")
		if s := youTube(); s.Tool != (toldTool{}) || !strings.Contains(s.Trouble, "isn't installed") {
			t.Errorf("without one: %+v", s)
		}
		d.on(func() (string, error) { d.Tool = k; return "", nil })
		if s := youTube(); s.Trouble != "" || s.Tool != (toldTool{Name: "yt-dlp", Kept: true}) {
			t.Errorf("before the first song: %+v", s)
		}
		k.now.Fetched = true
		if s := youTube(); s.Trouble != "Fetching yt-dlp, which its songs need…" {
			t.Errorf("meanwhile: %+v", s)
		}
		k.now = source.Tool{Program: "yt-dlp", Kept: true, Here: true, Ours: true, Version: "2027.01.05"}
		if s := youTube(); s.Trouble != "" || s.Tool != (toldTool{"yt-dlp", "2027.01.05", true, true}) {
			t.Errorf("then: %+v", s)
		}
		d.want(`(?s)YouTube +on\n    with yt-dlp 2027.01.05, kept up to date by Afloat`, "sources")
		k.now.Ours = false
		d.want("    with your own yt-dlp 2027.01.05, until Afloat has a newer one", "sources")
		v.ask(ask{Do: "tool"})
		synctest.Wait()
		if k.State().Kept || !d.settings().LeaveTool || !slices.Contains(v.said, "Afloat leaves yt-dlp to you.") {
			t.Errorf("%+v, %+v, %v", k.State(), d.settings(), v.said)
		}
		k.now = source.Tool{Program: "yt-dlp", Trouble: "x"}
		if s := youTube(); !strings.Contains(s.Trouble, "isn't installed") {
			t.Errorf("left alone, with none here: %+v", s)
		}
		d.want("keeps yt-dlp up to date", "sources yt-dlp on")
		if s := youTube(); s.Trouble != "x" || !k.State().Kept || d.settings().LeaveTool {
			t.Errorf("%+v", s)
		}
		for _, s := range v.sources {
			if s.ID != library.YouTube && s.Tool != (toldTool{}) {
				t.Errorf("%s has it too", s.ID)
			}
		}
	})
}

// A folder in the music folder gets another name: what was liked in it stays
// liked, and the queue, the listener's lists and the history go on with it.
func TestRenamedFolderKeepsLikes(t *testing.T) {
	at(t, func(d *desk) {
		was, is, other := file("Rock/a.mp3", "Lantern"), file("Rock old/a.mp3", "Lantern"), file("b.mp3", "Harbour")
		was.Stamp, is.Stamp, other.Stamp = "7 100.5 200.1", "7 100.5 300.9", "7 100.6 200.1" // the file is the same, its name was changed later
		there := []library.Place{was, other}
		d.keeps(func(string) ([]library.Place, error) { return there, nil })
		d.music.look(d.t.Context())
		v := d.window(nil, nil)
		v.ask(ask{Do: "like", Keys: []library.Key{was.Key}, On: true})
		v.ask(ask{Do: "play", Keys: []library.Key{was.Key, other.Key}})
		d.Library.Played(was.Key, time.Now())
		lines := filepath.Join(t.TempDir(), "my.lrc")
		os.WriteFile(lines, []byte("[00:01.00]my own words\n[00:02.00]and more"), 0o600)
		if _, err := d.from.Shelf.Take(string(was.Key), lines); err != nil {
			t.Fatal(err)
		}
		there = []library.Place{is, other}
		d.music.look(d.t.Context())
		synctest.Wait()
		if len(v.lists) != 1 || !slices.Equal(v.lists[0].Keys, []library.Key{is.Key, other.Key}) {
			t.Fatalf("%+v", v.lists)
		}
		if !v.songs[is.Key].Liked || !slices.Equal(v.likes, []library.Key{is.Key}) {
			t.Errorf("in its new place liked: %v; the likes hold %v", v.songs[is.Key].Liked, v.likes)
		}
		if e, _ := d.Queue.Current(); e.Key != is.Key || d.at != is.Key || !slices.Equal(d.Library.Recent(5), []library.Key{is.Key}) {
			t.Errorf("the queue is at %q, it plays at %q, heard were %q", e.Key, d.at, d.Library.Recent(5))
		}
		if f, ok := d.from.Shelf.Get(string(is.Key)); !ok || !f.Own || !strings.Contains(f.Text, "my own words") {
			t.Errorf("the listener's own words stayed behind: %+v", f)
		}
	})
}

// Which file went where is only said when there is no doubt.
func TestMovedFiles(t *testing.T) {
	here := t.TempDir()
	p := func(name, stamp string, length time.Duration) library.Place {
		return library.Place{Key: library.KeyOf(library.File, filepath.Join(here, name)), Stamp: stamp, Length: length}
	}
	os.WriteFile(filepath.Join(here, "copied.mp3"), nil, 0o600)
	were := []library.Place{p("one.mp3", "1 1.0 5", 60), p("copied.mp3", "2 2.0 5", 60), p("twin.mp3", "3 3.0 5", 60), p("twin2.mp3", "3 3.0 5", 60),
		p("three.mp3", "4 4.0 5", 60), p("longer.mp3", "5 5.0 5", 60), p("nothing.mp3", "", 60), p("stays.mp3", "6 6.0 5", 60)}
	are := []library.Place{p("a/one.mp3", "1 1.0 9", 60), p("a/copied.mp3", "2 2.0 9", 60), p("a/twin.mp3", "3 3.0 9", 60),
		p("a/three.mp3", "4 4.0 9", 60), p("b/three.mp3", "4 4.0 9", 60), p("a/longer.mp3", "5 5.0 9", 90), p("a/nothing.mp3", "", 60), p("stays.mp3", "6 6.0 5", 60)}
	if got := moved(were, are); len(got) != 1 || got[were[0].Key] != are[0].Key {
		t.Errorf("%v", got)
	}
}

// What lies on a drive that isn't there stays in the list where it was, and a
// folder with more songs than are taken says so.
func TestPartOfTheMusicFolder(t *testing.T) {
	at(t, func(d *desk) {
		a, b, c, e := file("a.mp3", "A"), file("usb/b.mp3", "B"), file("c.mp3", "C"), file("usb/e.mp3", "E")
		there, answer := []library.Place{b, a, e, c}, error(nil)
		d.keeps(func(string) ([]library.Place, error) { return there, answer })
		v := d.window(nil, nil)
		looks := func(what, trouble string, want ...library.Place) {
			t.Helper()
			d.music.look(d.t.Context())
			synctest.Wait()
			var keys []library.Key
			for _, p := range want {
				keys = append(keys, p.Key)
			}
			if len(v.lists) != 1 || !slices.Equal(v.lists[0].Keys, keys) || !strings.Contains(v.sources[0].Trouble, trouble) || trouble == "" && v.sources[0].Trouble != "" {
				t.Errorf("%s: %+v, %q", what, v.lists, v.sources[0].Trouble)
			}
		}
		looks("whole", "", b, a, e, c)
		there, answer = []library.Place{c}, &files.Some{Away: []string{testpath.Of("/music/usb")}} // and a was deleted
		looks("without the drive", "Its songs stay", b, e, c)
		there, answer = nil, &files.Some{Away: []string{testpath.Of("/music/usb")}}
		looks("nothing else", "no songs in it now", b, e, c)
		there, answer = []library.Place{c}, &files.Some{Away: []string{testpath.Of("/music/us")}}
		looks("something that never was there", "", c)
		there, answer = []library.Place{b, a, e, c}, &files.Some{Of: 12000}
		looks("too many", "newest 10000 of its 12000", b, a, e, c)
		answer = nil
		looks("whole again", "", b, a, e, c)
	})
}
