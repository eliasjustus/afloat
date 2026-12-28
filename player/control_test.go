package player

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"afloat/engine"
	"afloat/files"
	"afloat/internal/paths"
	"afloat/internal/testpath"
	"afloat/library"
	"afloat/lyrics"
	"afloat/soundcloud"
	"afloat/source"
	"afloat/youtube"
)

// web stands in for both sources and the files.
type web struct {
	profile     int64 // whose every page is; 0: another for each
	mu          sync.Mutex
	asked       []string
	listQueries []string
	sc, yt      []library.Place
	down        bool
	list        library.List
	lists       []soundcloud.FoundList
	parts       []library.Part
	broken      error // with parts
	hold        chan struct{}
	words       lyrics.Found
	drawn       []float64
	early       func(first func(library.Part, []library.Place))
	people      []soundcloud.Person
	me          func(access string) (int64, string, error)
	signed      bool // the last reading was
}

func (w *web) ask(what string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, what)
	if w.down {
		return youtube.ErrNetwork
	}
	return nil
}

// sides are both as the player knows them.
func sides(w *web) []source.Source {
	return []source.Source{source.Switched(soundcloud.Source(scSide{w})), source.Switched(youtube.Source(ytSide{w}))}
}

func (w scSide) Stream(context.Context, string, string, func(string) bool) (soundcloud.Stream, error) {
	return soundcloud.Stream{}, w.ask("stream")
}

type scSide struct{ *web }
type ytSide struct{ *web }

func (w scSide) Search(_ context.Context, q string) ([]library.Place, error) {
	return w.sc, w.ask("sc " + q)
}
func (w scSide) Station(context.Context, library.Key, func(library.Key) bool) ([]library.Place, error) {
	return nil, w.ask("station")
}
func (w scSide) Open(_ context.Context, a string) (library.List, []library.Place, error) {
	if strings.Contains(a, "gone") {
		return library.List{}, nil, soundcloud.ErrNotFound
	}
	return w.list, w.sc, w.ask("open " + a)
}
func (w scSide) People(_ context.Context, text string) ([]soundcloud.Person, error) {
	return w.people, w.ask("people " + text)
}
func (w scSide) Profile(_ context.Context, page string) (int64, string, error) {
	return cmp.Or(w.profile, int64(len(page))), page[strings.LastIndex(page, "/")+1:], w.ask("profile")
}
func (w scSide) Drawn(_ context.Context, p library.Place) ([]float64, error) {
	return w.drawn, w.ask("drawn " + p.Key.ID())
}
func (w scSide) Me(_ context.Context, access string) (int64, string, error) {
	return w.me(access)
}
func (w scSide) ClientID(context.Context) (string, error) { return "client", nil }
func (w scSide) Library(_ context.Context, _ int64, signed bool, first func(library.Part, []library.Place), step func(string, int, int)) ([]library.Part, []library.Place, error) {
	err := w.ask("library")
	w.mu.Lock()
	w.signed = signed
	parts := slices.Clone(w.parts)
	w.mu.Unlock()
	if i := slices.IndexFunc(parts, func(p library.Part) bool { return p.Name == "likes" }); first != nil && err == nil && i >= 0 {
		early := parts[i]
		early.SignedIn = signed
		first(early, w.sc)
	}
	if w.early != nil {
		w.early(first)
	}
	step("playlists", 3, 12)
	if w.hold != nil {
		<-w.hold
	}
	if err != nil {
		return nil, nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	parts = slices.Clone(w.parts)
	for i := range parts {
		parts[i].Fetched, parts[i].SignedIn = time.Now(), signed
	}
	return parts, w.sc, w.broken
}
func (w scSide) Songs(_ context.Context, numbers []string) ([]library.Place, error) {
	return w.sc, w.ask("songs " + strings.Join(numbers, ","))
}
func (w scSide) SearchLists(_ context.Context, q string) ([]soundcloud.FoundList, error) {
	w.mu.Lock()
	w.listQueries = append(w.listQueries, "lists "+q)
	defer w.mu.Unlock()
	if w.down {
		return nil, youtube.ErrNetwork
	}
	return w.lists, nil
}
func (w ytSide) Search(_ context.Context, q string) ([]library.Place, error) {
	return w.yt, w.ask("yt " + q)
}
func (w ytSide) Radio(context.Context, string) ([]library.Place, error) { return nil, w.ask("radio") }
func (w ytSide) Further(context.Context, string) ([]library.Place, error) {
	return nil, w.ask("further")
}
func (w ytSide) Open(context.Context, string) (library.List, []library.Place, error) {
	return w.list, w.yt, w.ask("playlist")
}

type level struct {
	db   float64
	even bool
	eq   string
}

func (l *level) SetVolume(db float64) { l.db = db }
func (l *level) SetEven(on bool)      { l.even = on }
func (l *level) SetEQ(name string) bool {
	l.eq = name
	return true
}

type desk struct {
	outbound io.Writer
	*Control
	t     *testing.T
	s     *sound
	w     *web
	level *level
	slow  time.Duration // a turn takes to end
	saved map[string]string
	files func(path string) ([]library.Place, error)
	known map[string]string // what a reading was told of the files here
}

// at runs f at a player whose songs start at once.
func at(t *testing.T, f func(d *desk)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		log := slog.New(slog.DiscardHandler)
		d := &desk{t: t, s: &sound{}, w: &web{}, level: &level{}, saved: map[string]string{}}
		loop := NewLoop()
		from := Sources{All: append(sides(d.w), files.Source()), Files: files.Local{Read: func(_ context.Context, path string, known map[string]string) ([]library.Place, error) {
			if known != nil {
				d.known = known
			}
			if d.files != nil {
				return d.files(path)
			}
			if !strings.HasSuffix(path, ".mp3") {
				return nil, files.ErrNone
			}
			return []library.Place{place(library.KeyOf(library.File, path), filepath.Base(path))}, nil
		}}, Shelf: &lyrics.Shelf{Own: t.TempDir(), Found: t.TempDir(), Write: func(file string, data []byte) error { return os.WriteFile(file, data, 0o600) }}, Words: func(_ context.Context, s lyrics.Song) (lyrics.Found, error) {
			return d.w.words, d.w.ask(fmt.Sprint("words ", s.Title, "/", s.Artist, " ", s.Length))
		}}
		p := New(t.Context(), d.s, from, library.New(), library.NewQueue(), 0, loop.Post, func(part string, raw []byte) { d.saved[part] = string(raw) }, log)
		p.Queue.Autoplay = false
		d.Control = NewControl(p, loop, from, d.level, UsualSettings(), nil, log)
		stop, over := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(over)
			loop.Run(stop, p.Busy, p.Tick, func() { time.Sleep(d.slow); d.EndTurn() })
		}()
		d.s.loaded = func(gen uint64) {
			time.AfterFunc(50*time.Millisecond, func() {
				loop.Post(func() { p.Event(engine.Event{Kind: engine.Started, Gen: gen}) })
			})
		}
		defer func() {
			loop.Do(p.Close)
			close(stop)
			<-over
		}()
		f(d)
		loop.Do(p.Close)
		if _, err := d.Do(t.Context(), "/", []string{"status"}); err != ended {
			t.Errorf("after the end: %v", err)
		}
	})
}

// want gives a command and checks its answer.
func (d *desk) want(pattern string, command string) string {
	d.t.Helper()
	answer, err := d.Do(d.t.Context(), testpath.Of("/songs"), strings.Fields(command))
	synctest.Wait() // the windows know by now
	if err != nil {
		answer = "no: " + err.Error()
	}
	if !regexp.MustCompile(pattern).MatchString(answer) {
		d.t.Fatalf("%s: %s\nwant %s", command, answer, pattern)
	}
	return answer
}

func TestSearchAndPlay(t *testing.T) {
	at(t, func(d *desk) {
		cut := place(sc(1), "Blue")
		cut.Preview = true
		d.w.sc = []library.Place{cut, place(sc(2), "Blue song")}
		d.w.yt = []library.Place{place(yt(2), "Blue song"), place(yt(3), "Other")}
		d.want(`^no: The queue is empty`, "play")
		d.want(`^Nothing in the queue`, "status")
		// One song at two sources is one, and an excerpt comes last.
		d.want(`(?s)1  Blue song – Someone  3:20  · YouTube, SoundCloud.*2  Other.*3  Blue – .*excerpt`, "search blue")
		d.want(`▶ Other(?s).*song 1 of 1  · YouTube`, "play 2")
		d.want(`▶ Blue song`, "play the blue thing")
		d.want(`Added: Blue –`, "add 3")
		d.want(`(?s)    1  Other.*▸   2  Blue song.*    3  Blue –.*3 songs`, "queue")
		d.want(`Removed: Blue –`, "remove 3")
		d.want(`no: Remove which`, "remove 3")
		d.want(`no: There is no 7`, "play 7")
		d.want(`no: Unknown command: dance`, "dance")
		// The excerpt was looked for once it was in the queue: the whole song may be elsewhere.
		if slices.Sort(d.w.asked); !slices.Equal(d.w.asked, []string{"sc blue", "sc the blue thing", "yt Someone Blue", "yt blue", "yt the blue thing"}) {
			t.Fatalf("asked %v", d.w.asked)
		}
	})
}

// What the listener has is found here, and isn't asked for outside.
func TestOwnSongsComeFirst(t *testing.T) {
	at(t, func(d *desk) {
		d.want(`▶ a song.mp3 – Someone(?s).*file`, "play a song.mp3")
		d.want(`Liked`, "like")
		d.want(`▶ other.mp3`, "play /else/other.mp3")
		d.want(`▶ a song.mp3`, "play SONG some")
		d.want(`(?s)Likes.*1  a song.mp3.*♥`, "likes")
		d.want(`No longer liked`, "unlike 1")
		d.want(`nothing`, "likes zzz")
		d.want(`Likes: nothing`, "likes")
		d.want(`no: There is no song there`, "play ./nothing")
		d.want(`no: That address isn't one of`, "play https://example.invalid/a")
		d.want(`no: That looks like a path or an address`, "play example.invalid/a?token=b")
		d.want(`no: That looks like a path or an address`, "search someone/a-song/s-Invented")
		if len(d.w.asked) != 0 {
			t.Fatalf("asked %v", d.w.asked)
		}
		d.w.down = true
		d.want(`no: SoundCloud can't be reached.\nYouTube can't be reached.`, "search zzz")
		d.want(`no: SoundCloud has nothing there`, "play https://soundcloud.com/a/gone")
	})
}

func TestAddressOfAList(t *testing.T) {
	at(t, func(d *desk) {
		d.w.sc = []library.Place{place(sc(1), "One"), place(sc(2), "Two"), place(sc(3), "Three")}
		d.w.list = library.List{ID: "soundcloud:9", Title: "Evening", Songs: []library.Key{sc(1), sc(2), sc(3)}}
		d.want(`(?s)^Evening.*3  Three`, "search https://soundcloud.com/a/sets/b")
		d.want(`▶ Two(?s).*song 2 of 3`, "play 2")
		d.want(`▶ One(?s).*song 1 of 3`, "play https://soundcloud.com/a/sets/b")
		d.want(`Added 3 songs`, "add https://soundcloud.com/a/sets/b")
		d.want(`Added 3 songs`, "insert https://soundcloud.com/a/three.mp3") // not a file
	})
}

func TestStepsAndPlaces(t *testing.T) {
	at(t, func(d *desk) {
		d.w.sc = []library.Place{place(sc(1), "One"), place(sc(2), "Two")}
		d.w.list = library.List{ID: "soundcloud:9", Title: "Evening", Songs: []library.Key{sc(1), sc(2)}}
		d.want(`▶ One`, "play https://soundcloud.com/a/sets/b")
		d.want(`1:30 / 3:20`, "seek 1:30")
		d.want(`1:20 /`, "seek -10")
		d.want(`3:20 /`, "seek +1:00:00")
		d.want(`0:00 /`, "seek -5000")
		for _, bad := range []string{"seek", "seek x", "seek 1:2:3:4", "seek -", "seek 99999999999999999999"} {
			d.want(`no: Seek where`, bad)
		}
		d.want(`▶ Two`, "next")
		d.want(`▶ One`, "play https://soundcloud.com/a/one")
		d.want(`❚❚ One`, "pause")
		d.want(`▶ One`, "toggle")
		d.want(`▶ Two`, "next")
		d.want(`(?s)❚❚ Two.*The queue has ended`, "next")
		d.want(`▶ One`, "play")
	})
}

func TestSettingsAreKept(t *testing.T) {
	at(t, func(d *desk) {
		if !d.level.even || d.level.db >= engine.GuardedVolume {
			t.Fatalf("%+v", d.level)
		}
		d.want(`Volume 75`, "volume +5")
		d.want(`Volume 100`, "volume +999999999999")
		if d.level.db != engine.GuardedVolume {
			t.Fatalf("the loudest is %v dB", d.level.db)
		}
		d.want(`Volume 0`, "volume -200")
		if d.level.db != engine.MinVolume {
			t.Fatalf("the quietest is %v dB", d.level.db)
		}
		d.want(`no: 0 to 100`, "volume loud")
		d.want(`Volume 40`, "volume 40")
		d.want(`off`, "even off")
		var set Settings
		if err := json.Unmarshal([]byte(d.saved["settings"]), &set); err != nil || !reflect.DeepEqual(set, Settings{Volume: 40, Titles: true, Sound: "Flat", Sung: true}) {
			t.Fatalf("%q, %v", d.saved["settings"], err)
		}
		d.want(`Shuffle is on`, "shuffle")
		d.want(`Repeat is one`, "repeat one")
		d.want(`Repeat is off`, "repeat")
		d.want(`no: off, all or one`, "repeat twice")
		d.want(`Autoplay is on`, "autoplay on")
		d.want(`no: on or off`, "autoplay maybe")
	})
}

// More than what is safe for ears has to be allowed, is never saved, and ends
// once it is turned down again.
func TestLouder(t *testing.T) {
	at(t, func(d *desk) {
		v := d.window(nil, nil)
		saved := func() (set Settings) {
			json.Unmarshal([]byte(d.saved["settings"]), &set)
			return
		}
		loud := func(what string, volume int, louder bool) {
			t.Helper()
			time.Sleep(100 * time.Millisecond) // a command's answer comes before the window hears of it
			synctest.Wait()
			if v.now.Volume != volume || v.now.Louder != louder || d.level.db != decibels(volume) || saved().Volume != min(100, volume) {
				t.Fatalf("%s: %d, %v, %v dB, saved %d", what, v.now.Volume, v.now.Louder, d.level.db, saved().Volume)
			}
		}
		v.ask(ask{Do: "volume", N: 60})
		v.ask(ask{Do: "louder"})
		loud("allowed too early", 60, false)
		v.ask(ask{Do: "volume", N: 110})
		loud("not allowed", 100, false)
		d.want(`Volume 100\. More can hurt`, "volume +10")
		loud("not allowed by a command", 100, false)
		v.ask(ask{Do: "louder"})
		loud("allowed", 100, true)
		v.ask(ask{Do: "volume", N: 110})
		loud("louder", 110, true)
		d.want(`Volume 115`, "volume +5")
		loud("louder by a command", 115, true)
		v.ask(ask{Do: "volume", N: 900})
		loud("the most", 127, true)
		if d.level.db > engine.MaxVolume {
			t.Fatalf("%v dB", d.level.db)
		}
		v.ask(ask{Do: "volume", N: 100})
		loud("back", 100, true)
		v.ask(ask{Do: "volume", N: 99})
		loud("turned down", 99, false)
		v.ask(ask{Do: "volume", N: 110})
		loud("again", 100, false)
	})
}

func TestVolumeFromAFileIsSafe(t *testing.T) {
	for _, v := range []int{-5, 101, math.MaxInt} {
		l := &level{}
		NewControl(&Player{}, NewLoop(), Sources{}, l, Settings{Volume: v}, nil, nil)
		if l.db < engine.MinVolume || l.db > engine.GuardedVolume {
			t.Errorf("%d gives %v dB", v, l.db)
		}
	}
}

func TestProfile(t *testing.T) {
	at(t, func(d *desk) {
		d.want(`no: No profile`, "sync")
		d.want(`no: That isn't the address`, "profile https://example.invalid/x")
		d.w.sc = []library.Place{place(sc(1), "One"), place(sc(2), "Two")}
		likes := library.Part{Name: "likes", Fetched: time.Now(), Likes: []library.Like{{Key: sc(1), At: time.Now()}, {Key: sc(2), At: time.Now()}}}
		lists := library.Part{Name: "playlists", Fetched: time.Now(), Lists: []library.List{{ID: "soundcloud:9", Title: "Evening", Songs: []library.Key{sc(2)}}}}
		d.w.parts = []library.Part{likes, lists}
		d.want(`somebody: 2 likes and 1 playlists`, "profile https://soundcloud.com/somebody")
		d.want(`(?s)1  Evening  · 1 songs`, "lists")
		d.want(`(?s)^Evening.*1  Two.*♥`, "lists 1")
		d.want(`Still liked in your SoundCloud profile`, "unlike 1")
		d.want(`▶ Two`, "play 1")
		d.want(`Liked`, "like")
		d.want(`gone from here`, "profile off")
		d.want(`(?s)1  Two.*♥`, "likes") // the listener's own
		d.want(`No profile`, "profile")
	})
}

// The songs of a large folder play at once and are read while they do: what
// plays next first. What holds no sound goes, what is out of reach stays.
// Named again, only what changed since is read again.
func TestUnchangedFilesAreNotReadAgain(t *testing.T) {
	at(t, func(d *desk) {
		dir := d.t.TempDir()
		file := func(i int) string { return filepath.Join(dir, fmt.Sprintf("%03d.mp3", i)) }
		for i := range 100 {
			os.WriteFile(file(i), nil, 0o600)
		}
		stamp := map[string]string{}
		var mu sync.Mutex
		var order []string
		d.files = func(path string) ([]library.Place, error) {
			if path == dir {
				var all []library.Place
				for i := range 100 {
					p := place(library.KeyOf(library.File, file(i)), fmt.Sprintf("%03d", i))
					p.Length, p.Unread, p.Stamp = 0, true, cmp.Or(stamp[file(i)], "old")
					all = append(all, p)
				}
				return all, nil
			}
			time.Sleep(20 * time.Millisecond)
			mu.Lock() // the readers are four
			defer mu.Unlock()
			order = append(order, path)
			if path == file(50) && stamp[path] == "" {
				return nil, files.ErrNone
			}
			p := place(library.KeyOf(library.File, path), "Song "+filepath.Base(path)+stamp[path])
			p.Stamp = cmp.Or(stamp[path], "old")
			return []library.Place{p}, nil
		}
		defer readingFiles(d)()
		d.want(`song 1 of 100`, "play "+dir)
		time.Sleep(time.Minute)
		d.want(`song 1 of 99`, "status")
		if len(order) != 100 {
			d.t.Fatalf("read %d", len(order))
		}
		order = nil
		stamp[file(7)] = "new"
		d.want(`song 1 of (99|100)`, "play "+dir)
		if len(d.known) != 99 || d.known[file(7)] != "old" {
			d.t.Errorf("told of %d files, %q", len(d.known), d.known[file(7)])
		}
		time.Sleep(time.Minute)
		slices.Sort(order)
		if !slices.Equal(order, []string{file(7), file(50)}) { // the one without sound may have some by now
			d.t.Errorf("read again: %d, %q", len(order), order[:min(4, len(order))])
		}
		d.on(func() (string, error) {
			if got := d.Library.Place(library.KeyOf(library.File, file(7))); got.Title != "Song 007.mp3new" || got.Unread {
				d.t.Errorf("%+v", got)
			}
			return "", nil
		})
		stamp[file(50)] = "mended"
		d.want(`song 1 of (99|100)`, "play "+dir)
		time.Sleep(time.Minute)
		d.want(`song 1 of 100`, "status")
	})
}

func TestFolderIsReadWhileItPlays(t *testing.T) {
	at(t, func(d *desk) {
		dir := d.t.TempDir()
		file := func(i int) string { return filepath.Join(dir, fmt.Sprintf("%03d.mp3", i)) }
		var all []library.Place
		for i := range 200 {
			if i != 150 { // this one can't be reached
				os.WriteFile(file(i), nil, 0o600)
			}
			p := place(library.KeyOf(library.File, file(i)), fmt.Sprintf("%03d", i))
			p.Length, p.Unread = 0, true
			all = append(all, p)
		}
		var mu sync.Mutex
		var order []string
		d.files = func(path string) ([]library.Place, error) {
			if path == dir {
				return all, nil
			}
			time.Sleep(20 * time.Millisecond)
			mu.Lock()
			order = append(order, path)
			mu.Unlock()
			if path == file(100) || path == file(150) {
				return nil, files.ErrNone
			}
			return []library.Place{place(library.KeyOf(library.File, path), "Song "+filepath.Base(path))}, nil
		}
		defer readingFiles(d)()
		begun := time.Now()
		d.want(`song 1 of 200`, "play "+dir)
		if took := time.Since(begun); took > time.Second {
			d.t.Errorf("played after %v", took)
		}
		time.Sleep(time.Minute)
		mu.Lock()
		each := map[string]bool{}
		for _, path := range order {
			each[path] = true
		}
		if len(each) != 200 || len(order) > 201 || !slices.Contains(order[:4], file(0)) || !slices.Contains(order[60:68], file(64)) {
			d.t.Errorf("read %d: %q", len(order), order[:min(8, len(order))])
		}
		mu.Unlock()
		d.want(`Song 000\.mp3(?s).*song 1 of 199`, "status")
		d.on(func() (string, error) {
			for i := range all {
				if d.Library.Place(all[i].Key).Unread != (i == 150) {
					d.t.Errorf("%d: unread %t", i, i != 150)
				}
			}
			return "", nil
		})
		// Named once more, all of it is looked at again: one that is back, one
		// that was mended, and one that lost its sound.
		os.WriteFile(file(150), nil, 0o600)
		d.files = func(path string) ([]library.Place, error) {
			switch path {
			case dir:
				return all, nil
			case file(7):
				return nil, files.ErrNone
			case file(100), file(150):
				return []library.Place{place(library.KeyOf(library.File, path), "Back")}, nil
			}
			time.Sleep(20 * time.Millisecond)
			return []library.Place{place(library.KeyOf(library.File, path), "Song "+filepath.Base(path))}, nil
		}
		d.want(`Song 000\.mp3(?s).*song 1 of 200`, "play "+dir) // what is known keeps its name
		time.Sleep(time.Minute)
		d.want(`song 1 of 199`, "status")
		d.on(func() (string, error) {
			for _, i := range []int{100, 150} {
				if got := d.Library.Place(all[i].Key); got.Title != "Back" || got.Unread || got.Length == 0 {
					d.t.Errorf("%+v", got)
				}
			}
			return "", nil
		})
	})
}

// A song that was gone to while paused shows its length once it is read.
func TestAPausedSongGetsItsLength(t *testing.T) {
	at(t, func(d *desk) {
		var all []library.Place
		for i := range 3 {
			p := place(library.KeyOf(library.File, testpath.Of(fmt.Sprintf("/m/%d.mp3", i))), fmt.Sprint("Name ", i))
			p.Length, p.Unread = 0, true
			all = append(all, p)
		}
		d.files = func(path string) ([]library.Place, error) {
			if path == testpath.Of("/m") {
				return all, nil
			}
			time.Sleep(20 * time.Second)
			return []library.Place{place(library.KeyOf(library.File, path), "Song "+path)}, nil
		}
		defer readingFiles(d)()
		d.want(`Name 0`, "play "+testpath.Of("/m"))
		d.Do(d.t.Context(), "/", []string{"pause"})
		d.want(`Name 1`, "next")
		d.Do(d.t.Context(), "/", []string{"pause"})
		d.Do(d.t.Context(), "/", []string{"next"})
		time.Sleep(time.Minute)
		d.want(`Song .*2\.mp3(?s).*0:00 / 3:20`, "status")
	})
}

// A folder named while another is read goes first, and one no longer wanted
// isn't read to its end.
func TestTheNewFolderIsReadFirst(t *testing.T) {
	at(t, func(d *desk) {
		folder := func(name string) (all []library.Place) {
			for i := range 300 {
				p := place(library.KeyOf(library.File, testpath.Of(fmt.Sprintf("/%s/%03d.mp3", name, i))), "x")
				p.Length, p.Unread = 0, true
				all = append(all, p)
			}
			return all
		}
		var mu sync.Mutex
		read := map[string]int{}
		d.files = func(path string) ([]library.Place, error) {
			if filepath.Dir(path) == testpath.Of("/") {
				return folder(filepath.Base(path)), nil
			}
			time.Sleep(5 * time.Second) // a slow drive
			mu.Lock()
			read[filepath.Dir(path)]++
			mu.Unlock()
			return []library.Place{place(library.KeyOf(library.File, path), "Song "+path)}, nil
		}
		defer readingFiles(d)()
		d.want(`song 1 of 300`, "play "+testpath.Of("/one"))
		time.Sleep(time.Second)
		d.want(`song 1 of 300`, "play "+testpath.Of("/two"))
		time.Sleep(15 * time.Second)
		mu.Lock()
		if read[testpath.Of("/one")] > 8 || read[testpath.Of("/two")] < 4 {
			d.t.Errorf("read %v", read)
		}
		mu.Unlock()
		time.Sleep(time.Hour)
		mu.Lock()
		if read[testpath.Of("/one")] > 8 || read[testpath.Of("/two")] != 300 {
			d.t.Errorf("read %v", read)
		}
		mu.Unlock()
	})
}

// A profile is read by itself, and what fails leaves what was there.
func TestProfileIsReadAgain(t *testing.T) {
	at(t, func(d *desk) {
		d.w.sc = []library.Place{place(sc(1), "One")}
		part := func(name string) library.Part {
			return library.Part{Name: name, Fetched: time.Now(), Likes: []library.Like{{Key: sc(1), At: time.Now()}}}
		}
		d.w.parts = []library.Part{part("likes"), part("playlists")}
		defer reads(d)()
		times := func() (n int) {
			synctest.Wait()
			d.w.mu.Lock()
			defer d.w.mu.Unlock()
			for _, a := range d.w.asked {
				if a == "library" {
					n++
				}
			}
			return n
		}
		time.Sleep(24 * time.Hour)
		if times() != 0 {
			d.t.Fatal("read without a profile")
		}
		d.want(`2 likes`, "profile somebody")
		time.Sleep(25 * time.Hour)
		if n := times(); n != 5 {
			d.t.Fatalf("read %d times in a day", n)
		}
		// Broken: nothing goes.
		d.w.down = true
		d.want(`no: SoundCloud can't be reached`, "sync")
		d.want(`1  One`, "likes")
		// Half of it: the other half stays.
		d.w.down, d.w.broken, d.w.parts = false, youtube.ErrNetwork, []library.Part{{Name: "likes", Fetched: time.Now()}}
		d.want(`Only a part could be read`, "sync")
		if parts := d.Library.Parts(); len(parts) != 2 {
			d.t.Fatalf("%+v", parts)
		}
		// Asked for once more while it is read: both have the answer of the one
		// reading. Another profile chosen meanwhile: what comes isn't taken.
		d.w.broken, d.w.hold, d.w.parts = nil, make(chan struct{}), []library.Part{part("likes")}
		got := make(chan error)
		go func() { _, err := d.reader.sync(d.t.Context()); got <- err }()
		synctest.Wait()
		before := times()
		go func() { _, err := d.reader.sync(d.t.Context()); got <- err }()
		if n := times(); n != before {
			d.t.Fatalf("read %d times at once", n-before+1)
		}
		d.want(`gone from here`, "profile off")
		close(d.w.hold)
		for range 2 {
			if err := <-got; err == nil {
				d.t.Error("a canceled profile read succeeded")
			}
		}
		if len(d.Library.Parts()) != 0 {
			d.t.Fatal(d.Library.Parts())
		}
	})
}

// The first reading shows the likes before the playlists are read, but names
// none of them outside before all is.
func TestLikesComeFirst(t *testing.T) {
	at(t, func(d *desk) {
		d.w.sc = []library.Place{place(sc(1), "One")}
		d.w.parts = []library.Part{{Name: "likes", Fetched: time.Now(), Likes: []library.Like{{Key: sc(1), At: time.Now()}}}, {Name: "playlists", Fetched: time.Now()}}
		d.w.hold = make(chan struct{})
		got := make(chan error)
		go func() { _, err := d.reader.profile(d.t.Context(), "somebody"); got <- err }()
		synctest.Wait()
		d.want(`1  One`, "likes")
		if p, ok := d.Library.Name(sc(1)); ok {
			d.t.Fatalf("named before all was read: %+v", p)
		}
		close(d.w.hold)
		if err := <-got; err != nil {
			d.t.Fatal(err)
		}
		if _, ok := d.Library.Name(sc(1)); !ok {
			d.t.Fatal("not named after")
		}
		// Read again it stays named all along.
		d.w.hold = make(chan struct{})
		go func() { _, err := d.reader.sync(d.t.Context()); got <- err }()
		synctest.Wait()
		if _, ok := d.Library.Name(sc(1)); !ok {
			d.t.Fatal("not named while it is read again")
		}
		close(d.w.hold)
		<-got
	})
}

// The window that asked for a profile is closed while it is read: the reading
// goes on.
func TestReadingGoesOnWithoutItsWindow(t *testing.T) {
	at(t, func(d *desk) {
		d.w.sc = []library.Place{place(sc(1), "One")}
		d.w.parts = []library.Part{{Name: "likes", Fetched: time.Now(), Likes: []library.Like{{Key: sc(1), At: time.Now()}}}, {Name: "playlists", Fetched: time.Now()}}
		its, closed := context.WithCancel(d.t.Context())
		d.w.hold = make(chan struct{})
		got := make(chan error)
		go func() { _, err := d.reader.profile(its, "somebody"); got <- err }()
		synctest.Wait()
		closed()
		if err := <-got; err == nil {
			d.t.Fatal("who went away still waits")
		}
		close(d.w.hold)
		synctest.Wait()
		if parts := d.Library.Parts(); len(parts) != 2 || parts[1].Fetched.IsZero() {
			d.t.Fatalf("%+v", parts)
		}
	})
}

// A second reading, after one that was broken off, shows more as it comes and
// never less.
func TestSecondReadingShowsMore(t *testing.T) {
	at(t, func(d *desk) {
		d.w.sc = []library.Place{place(sc(1), "One")}
		lists := func(n int) library.Part {
			p := library.Part{Name: "playlists"}
			for i := range n {
				p.Lists = append(p.Lists, library.List{ID: fmt.Sprint("soundcloud:", i), Title: fmt.Sprint("List ", i), Kind: "playlist", Songs: []library.Key{sc(1)}})
			}
			return p
		}
		d.set.Profile = Profile{ID: 5, Name: "somebody"}
		d.Library.Mirror(library.SoundCloud, 5, []library.Part{lists(3)}, d.w.sc)
		var seen []int
		d.w.early = func(first func(library.Part, []library.Place)) {
			for n := 1; n <= 5; n++ {
				first(lists(n), d.w.sc)
				d.on(func() (string, error) { seen = append(seen, len(d.Library.Lists())); return "", nil })
			}
		}
		whole := lists(5)
		whole.Fetched = time.Now()
		d.w.parts = []library.Part{{Name: "likes"}, whole}
		d.want(`5 playlists`, "sync")
		if !slices.Equal(seen, []int{3, 3, 3, 4, 5}) {
			d.t.Fatalf("%v", seen)
		}
	})
}

// A song that the profile's reading calls private isn't named any more.
func TestSongTurnsPrivate(t *testing.T) {
	at(t, func(d *desk) {
		d.w.sc = []library.Place{place(sc(1), "One")}
		d.want(`▶ One`, "play https://soundcloud.com/a/one")
		if _, ok := d.Library.Name(sc(1)); !ok {
			d.t.Fatal("not named to begin with")
		}
		d.w.sc = nil
		d.w.early = func(func(library.Part, []library.Place)) { d.Private(sc(1)); d.Private(sc(77)) }
		d.w.parts = []library.Part{{Name: "likes"}}
		d.want(`0 likes`, "profile somebody")
		if p, ok := d.Library.Name(sc(1)); ok || d.Library.Has(sc(77)) {
			d.t.Fatalf("%+v", p)
		}
	})
}

func TestSplit(t *testing.T) {
	at(t, func(d *desk) {
		d.w.sc, d.w.yt = []library.Place{place(sc(1), "One")}, []library.Place{place(yt(1), "One")}
		d.want(`SoundCloud, YouTube`, "search one")
		d.want(`▶ One`, "play 1")
		d.want(`Kept apart`, "split")
		if d.Library.Same(sc(1), yt(1)) {
			t.Fatal("still one song")
		}
		d.want(`no: This song has only one place`, "split")
		d.want(`(?s)1  One.*2  One`, "search one")
	})
}

func TestLyrics(t *testing.T) {
	at(t, func(d *desk) {
		d.want(`no: Nothing in the queue`, "lyrics")
		d.want(`▶`, "play mine.mp3")
		d.want(`no: .*stays on this computer`, "lyrics")
		secret := place(sc(2), "Unreleased")
		secret.Public = false
		d.w.sc = []library.Place{secret}
		d.want(`▶ Unreleased`, "play https://soundcloud.com/a/b/s-Invented")
		d.want(`no: .*stays on this computer`, "lyrics")
		if len(d.w.asked) != 1 {
			d.t.Fatalf("asked %v", d.w.asked)
		}
		d.w.asked = nil
		d.w.sc = []library.Place{place(sc(1), "One")}
		d.w.words = lyrics.Found{Kind: lyrics.Timed, Text: "[00:00.00] Hello\n[01:00.00] Again\n[02:00.00] Goodbye"}
		d.want(`▶ One`, "play https://soundcloud.com/a/one")
		d.want(`(?s)One – Someone.*▸ Hello.*  Again.*  Goodbye`, "lyrics")
		d.want(`1:30`, "seek 90")
		d.want(`(?s)  Hello.*▸ Again\n  Goodbye`, "lyrics")
		// What was looked up once isn't asked for again, also after another song.
		d.want(`▶`, "play mine.mp3")
		d.want(`▶ One`, "play https://soundcloud.com/a/one")
		d.want(`Hello`, "lyrics")
		if slices.Contains(d.w.asked[2:], "words One/Someone 3m20s") || d.w.asked[1] != "words One/Someone 3m20s" {
			d.t.Fatalf("asked %v", d.w.asked)
		}
	})
}

// A listener's own words for a song, also for one nobody is asked about.
func TestOwnWords(t *testing.T) {
	at(t, func(d *desk) {
		const text = "[00:00.00] My own\n[01:00.00] Words"
		folder := t.TempDir()
		for name, text := range map[string]string{"mine.lrc": text, "other words.lrc": "[00:01.00] Others", "none.lrc": "nothing\n"} {
			os.WriteFile(filepath.Join(folder, name), []byte(text), 0o600)
		}
		chosen, wrong := "", error(nil)
		d.from.Choose = func(ctx context.Context) (string, error) { return chosen, wrong }
		v := d.window(nil, nil)
		v.ask(ask{Do: "file", Text: filepath.Join(folder, "mine.lrc")})
		d.want(`▶`, "play mine.mp3")
		d.want(`no: There is no such file`, "lyrics "+folder+"/missing.lrc")
		d.want(`no: No words with times`, "lyrics "+folder+"/none.lrc")
		v.ask(ask{Do: "file"}) // and none is chosen
		if v.words != nil {
			t.Fatalf("%+v", v.words)
		}
		wrong = errors.New("no dialog")
		v.ask(ask{Do: "file"})
		chosen, wrong = filepath.Join(folder, "mine.lrc"), nil
		v.ask(ask{Do: "file"})
		if v.words == nil || len(v.words.Lines) != 2 || v.words.Lines[0].Text != "My own" || v.words.From != "" {
			t.Fatalf("%+v", v.words)
		}
		d.want(`(?s)▸ My own.*  Words`, "lyrics")
		v.ask(ask{Do: "file", Text: "file://" + paths.ToAddress(folder) + "/other%20words.lrc"})
		if len(v.words.Lines) != 1 || v.words.Lines[0].Text != "Others" {
			t.Fatalf("%+v", v.words)
		}
		if want := []string{"No song plays that these could be the words of.", "The desktop shows no files to choose from. Drag one onto the window instead.", "These are its words now", "These are its words now"}; !slices.Equal(v.said, want) {
			t.Fatalf("%q", v.said)
		}
		d.want(`(?s)▸ My own`, "lyrics "+folder+"/mine.lrc") // by a command, which the window hears of
		time.Sleep(100 * time.Millisecond)
		synctest.Wait()
		if len(v.words.Lines) != 2 {
			t.Fatalf("the window shows %+v", v.words)
		}
		if slices.ContainsFunc(d.w.asked, func(s string) bool { return strings.HasPrefix(s, "words") }) {
			t.Fatalf("asked %v", d.w.asked)
		}
	})
}

// The listener's own words stay when a search for others ends after them.
func TestOwnWordsDuringALookup(t *testing.T) {
	for _, fails := range []error{nil, errors.New("no network")} {
		at(t, func(d *desk) {
			file := filepath.Join(t.TempDir(), "mine.lrc")
			os.WriteFile(file, []byte("[00:00.00] My own"), 0o600)
			d.from.Words = func(context.Context, lyrics.Song) (lyrics.Found, error) {
				time.Sleep(5 * time.Second)
				return lyrics.Found{Kind: lyrics.Timed, Text: "[00:00.00] Another's"}, fails
			}
			v := d.window(nil, nil)
			d.w.sc = []library.Place{place(sc(1), "One")}
			d.want("▶", "play one")
			v.ask(ask{Do: "words"})
			v.ask(ask{Do: "file", Text: file})
			time.Sleep(10 * time.Second)
			synctest.Wait()
			if v.words == nil || len(v.words.Lines) != 1 || v.words.Lines[0].Text != "My own" || v.words.From != "" {
				t.Fatalf("the window shows %+v", v.words)
			}
			d.want("My own", "lyrics")
		})
	}
}

// The words of a song that isn't known to be public yet: SoundCloud is asked
// about it first, and once.
func TestLyricsOfUnsureSong(t *testing.T) {
	for _, public := range []bool{true, false} {
		at(t, func(d *desk) {
			p := place(sc(1), "One")
			d.w.sc = []library.Place{p}
			d.on(func() (string, error) {
				d.Library.MirrorSoFar(library.SoundCloud, 7, nil, d.w.sc)
				d.PlayAll([]library.Key{sc(1)}, 0, library.Origin{})
				return "", nil
			})
			d.w.sc[0].Public = public
			d.w.words = lyrics.Found{Kind: lyrics.Plain, Text: "Hello"}
			want, asked := "Hello", []string{"open " + p.Address, "words One/Someone 3m20s"}
			if !public {
				want, asked = "no: .*stays on this computer", asked[:1]
			}
			d.want(want, "lyrics")
			d.want(want, "lyrics")
			if !slices.Equal(d.w.asked, asked) {
				d.t.Errorf("asked %v", d.w.asked)
			}
		})
	}
}

// The library still calls the song public, and its page is private by now: its
// name waits for that answer, and then stays here. One that plays is named.
func TestLyricsOfSongThatIsOpened(t *testing.T) {
	for _, public := range []bool{true, false} {
		at(t, func(d *desk) {
			d.w.words = lyrics.Found{Kind: lyrics.Plain, Text: "Hello"}
			d.s.loaded = func(gen uint64) {
				time.AfterFunc(500*time.Millisecond, func() {
					ev := engine.Event{Kind: engine.Started, Gen: gen}
					if !public {
						ev = engine.Event{Kind: engine.Failed, Gen: gen, Err: gone}
					}
					d.loop.Post(func() { d.Event(ev) })
				})
			}
			d.on(func() (string, error) {
				d.Library.Put(place(sc(1), "One"))
				d.PlayAll([]library.Key{sc(1)}, 0, library.Origin{})
				return "", nil
			})
			d.Do(d.t.Context(), "/", []string{"lyrics"})
			if named := slices.Contains(d.w.asked, "words One/Someone 3m20s"); named != public {
				d.t.Errorf("public %v: asked %q", public, d.w.asked)
			}
		})
	}
}

func TestLoopAfterItsEnd(t *testing.T) {
	l, stop := NewLoop(), make(chan struct{})
	close(stop)
	l.Run(stop, func() bool { return false }, nil, func() {})
	if l.Do(func() {}) {
		t.Error("ran after the end")
	}
	l.Post(func() {})
}

func TestPaths(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(dir+"/more/songs", 0o700)
	os.WriteFile(dir+"/notes.txt", nil, 0o600)
	for what, want := range map[string]string{
		testpath.Of("/a/b"): testpath.Of("/a/b"), "./x": dir + "/x", ".": dir, "..": filepath.Dir(dir), "a b.FLAC": dir + "/a b.FLAC", "more/": dir + "/more", "more/songs": dir + "/more/songs",
		"more": dir + "/more", "notes.txt": dir + "/notes.txt", "QR/ST": "", "https://soundcloud.com/a/b.mp3": "", "what is this": "", "...and harbours": "",
	} {
		if got, ok := asPath(dir, what); ok != (want != "") || ok && got != filepath.FromSlash(want) {
			t.Errorf("%q: %q, %v", what, got, ok)
		}
	}
}

// What is asked of others about a song ends with the word that it is private,
// and many such words are saved together.
func TestPrivateEndsWhatNamesTheSong(t *testing.T) {
	at(t, func(d *desk) {
		d.w.sc = []library.Place{place(sc(1), "One")}
		d.want(`▶ One`, "play https://soundcloud.com/a/one")
		ended := false
		d.from.Words = func(ctx context.Context, _ lyrics.Song) (lyrics.Found, error) {
			select {
			case <-ctx.Done():
				ended = true
				return lyrics.Found{}, ctx.Err()
			case <-time.After(time.Minute):
				return lyrics.Found{Kind: lyrics.Plain, Text: "Hello"}, nil
			}
		}
		time.AfterFunc(time.Second, func() { d.Private(sc(1)) })
		d.want(`its name stays on this computer`, "lyrics")
		if !ended {
			t.Error("the search for its words went on")
		}
		saves, save := 0, d.Player.save
		d.on(func() (string, error) {
			d.Player.save = func(part string, raw []byte) {
				if save(part, raw); part == "library" {
					saves++
				}
			}
			return "", nil
		})
		for n := range 500 {
			d.Private(sc(100 + n))
		}
		time.Sleep(300 * time.Millisecond)
		d.on(func() (string, error) {
			if l, err := library.Decode([]byte(d.saved["library"])); err != nil || saves > 2 {
				t.Errorf("%d saves, %v", saves, err)
			} else {
				l.Put(place(sc(599), "Last"))
				if _, ok := l.Name(sc(599)); ok {
					t.Error("the last word isn't saved")
				}
			}
			return "", nil
		})
	})
}

// The same, whichever way the library learns it: here the song that plays from
// YouTube turns out to be one that SoundCloud doesn't call public.
func TestJoinedPlaceEndsWhatNamesTheSong(t *testing.T) {
	at(t, func(d *desk) {
		d.has([]library.Place{place(yt(1), "One")})
		d.on(func() (string, error) { d.PlayAll([]library.Key{yt(1)}, 0, library.Origin{}); return "", nil })
		ended := false
		d.from.Words = func(ctx context.Context, _ lyrics.Song) (lyrics.Found, error) {
			select {
			case <-ctx.Done():
				ended = true
				return lyrics.Found{}, ctx.Err()
			case <-time.After(time.Minute):
				return lyrics.Found{}, nil
			}
		}
		time.AfterFunc(time.Second, func() {
			d.on(func() (string, error) {
				twin := place(sc(1), "One")
				twin.Public, twin.Unsure = false, true
				d.Library.Put(twin)
				return "", nil
			})
		})
		d.want(`its name stays on this computer`, "lyrics")
		if !ended {
			t.Error("the search for its words went on")
		}
	})
}

func TestSound(t *testing.T) {
	at(t, func(d *desk) {
		if d.level.eq != "Flat" {
			t.Errorf("begins with %q", d.level.eq)
		}
		d.want(`^Sound: Bass Boost\.$`, "sound bass boost")
		if d.level.eq != "Bass Boost" || !strings.Contains(d.saved["settings"], `"sound": "Bass Boost"`) {
			t.Errorf("plays %q, kept %s", d.level.eq, d.saved["settings"])
		}
		d.want(`^no: There is no sound`, "eq nothing")
		d.want(`(?s)  Flat.*▸ Bass Boost`, "sound")
		set := UsualSettings()
		set.Sound = "from another version"
		if c := NewControl(d.Player, nil, d.from, d.level, set, nil, d.log); c.set.Sound != "Flat" || d.level.eq != "Flat" {
			t.Errorf("an unknown sound: %q, plays %q", c.set.Sound, d.level.eq)
		}
	})
}

// However many songs turn out to be private together, a window's are looked
// through a few times and not once for each.
func TestManyPrivateSongsTogether(t *testing.T) {
	at(t, func(d *desk) {
		places, keys := some(300)
		d.has(places)
		d.window(nil, nil)
		d.rest(time.Second)
		before := uint64(0)
		d.on(func() (string, error) { before = d.changes; return "", nil })
		for _, k := range keys {
			d.Private(k)
			if d.on(func() (string, error) {
				if _, ok := d.Library.Name(k); ok {
					t.Error("it may still be named")
				}
				return "", nil
			}); t.Failed() {
				return
			}
		}
		d.rest(time.Second)
		d.on(func() (string, error) {
			if n := d.changes - before; n == 0 || n > 3 {
				t.Errorf("all songs are looked through %d times", n)
			}
			return "", nil
		})
	})
}

func TestStartupNoteSurvivesWaitingForPlayback(t *testing.T) {
	at(t, func(d *desk) {
		d.w.sc = []library.Place{place(sc(1), "Lake")}
		d.on(func() (string, error) { d.Note = "Saved queue damaged"; return "", nil })
		d.want("(?s)^▶ Lake.*Saved queue damaged", "play Lake")
		if strings.Contains(d.want("^▶ Lake", "status"), "Saved queue damaged") {
			t.Error("warning repeated")
		}
	})
}

func readingFiles(d *desk) func() {
	ctx, stop := context.WithCancel(d.t.Context())
	over := make(chan struct{})
	go func() { defer close(over); d.music.keepFiles(ctx) }()
	return func() { stop(); <-over }
}
