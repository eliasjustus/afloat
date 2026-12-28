package player

import (
	"afloat/internal/paths"
	"afloat/internal/testpath"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"net"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"afloat/engine"
	"afloat/files"
	"afloat/library"
	"afloat/lyrics"
	"afloat/soundcloud"
)

// view is a window as the far side of the line sees it.
type view struct {
	updates sync.Mutex // sources and results can change again without another request
	d       *desk
	conn    net.Conn
	songs   map[library.Key]toldSong
	queue   toldQueue
	now     toldNow
	nows    int
	likes   []library.Key
	lists   []toldList
	played  []library.Key
	opened  *toldOpened
	found   *toldFound
	people  *toldPeople
	offer   toldOffer
	changed []toldChange
	words   *toldWords
	wave    *toldWave
	read    *toldRead
	account toldAccount
	reading []toldReading
	sources []toldSource
	back    toldFeedback
	more    toldMore
	self    toldSelf
	said    []string
	covers  []toldCover
	levels  int
	strokes int
	drop    *[2]float64
	drops   int
	over    bool // the player let go
	stays   int  // it was closed and told to stay
}

func (d *desk) window(cover func(context.Context, []library.Place) (string, error), levels func(uint64, uint32) engine.PrintLevels) *view {
	near, far := net.Pipe()
	v := &view{d: d, conn: near, songs: map[library.Key]toldSong{}}
	if levels == nil {
		levels = func(uint64, uint32) engine.PrintLevels { return engine.PrintLevels{} }
	}
	go d.windows.serve(d.t.Context(), far, cover, levels)
	go func() {
		defer func() { v.over = true }()
		var input io.Reader = near
		if d.outbound != nil {
			input = io.TeeReader(input, d.outbound)
		}
		in := json.NewDecoder(input)
		for {
			var m message
			if in.Decode(&m) != nil {
				return
			}
			for _, s := range m.Songs {
				v.songs[s.Key] = s
			}
			named := []library.Key{}
			if m.Queue != nil {
				v.queue = *m.Queue
				named = append(named, m.Queue.Keys...)
			}
			if m.Likes != nil {
				v.likes = *m.Likes
				named = append(named, v.likes...)
			}
			if m.Lists != nil {
				v.lists = *m.Lists
				for _, l := range v.lists {
					named = append(named, l.Keys...)
				}
			}
			if m.Found != nil {
				v.updates.Lock()
				v.found = m.Found
				v.updates.Unlock()
				for _, k := range v.found.Keys {
					if !slices.ContainsFunc(v.found.Lists, func(l toldSet) bool { return l.Key == k }) {
						named = append(named, k)
					}
				}
			}
			if m.Played != nil {
				v.played = *m.Played
				named = append(named, v.played...)
			}
			if m.Opened != nil {
				v.opened = m.Opened
				named = append(named, v.opened.Keys...)
			}
			for _, k := range named {
				if _, ok := v.songs[k]; !ok {
					d.t.Errorf("%s is named and was never told", k)
				}
			}
			if m.Now != nil {
				v.now = *m.Now
				v.nows++
			}
			if m.Account != nil {
				v.account = *m.Account
			}
			if m.Reading != nil {
				v.reading = append(v.reading, *m.Reading)
			}
			if m.Feedback != nil {
				v.back = *m.Feedback
			}
			if m.More != nil {
				v.more = *m.More
			}
			if m.Sources != nil {
				v.updates.Lock()
				v.sources = *m.Sources
				v.updates.Unlock()
			}
			if m.Self != nil {
				v.self = *m.Self
			}
			if m.People != nil {
				v.people = m.People
			}
			if m.Words != nil {
				v.words = m.Words
			}
			if m.Wave != nil {
				v.wave = m.Wave
			}
			if m.Read != nil {
				v.read = m.Read
			}
			if m.Cover != nil {
				v.covers = append(v.covers, *m.Cover)
			}
			v.levels += len(m.Levels)
			v.strokes += len(m.Strokes)
			if m.Drop != nil {
				v.drop, v.drops = m.Drop, v.drops+1
			}
			if m.Offer != nil {
				v.offer = *m.Offer
			}
			if m.Changed != nil {
				v.changed = append(v.changed, *m.Changed)
			}
			if m.Said != "" {
				v.said = append(v.said, m.Said)
			}
			if m.Stays {
				v.stays++
			}
		}
	}()
	synctest.Wait()
	return v
}

func (v *view) ask(a ask) {
	v.d.t.Helper()
	v.conn.SetWriteDeadline(time.Now().Add(time.Second))
	if err := json.NewEncoder(v.conn).Encode(a); err != nil {
		v.d.t.Fatalf("%+v: %v", a, err)
	}
	time.Sleep(100 * time.Millisecond)
	synctest.Wait()
}

func (v *view) title() string {
	if v.queue.At < 0 {
		return ""
	}
	return v.songs[v.queue.Keys[v.queue.At]].Title
}

func some(n int) (places []library.Place, keys []library.Key) {
	for i := range n {
		p := place(library.KeyOf(library.SoundCloud, string(rune('1'+i))), "Song "+string(rune('A'+i)))
		places, keys = append(places, p), append(keys, p.Key)
	}
	return
}

func (d *desk) has(places []library.Place) {
	d.on(func() (string, error) { d.Library.Put(places...); d.Changed(); return "", nil })
}

// A song chosen in a window plays, whatever the queue was doing.
func TestWindowPlaysTheChosenSong(t *testing.T) {
	for name, before := range map[string]func(d *desk, v *view, k []library.Key){
		"nothing in the queue": func(*desk, *view, []library.Key) {},
		"in the middle":        func(_ *desk, v *view, k []library.Key) { v.ask(ask{Do: "play", Keys: k[:2]}) },
		"paused": func(_ *desk, v *view, k []library.Key) {
			v.ask(ask{Do: "play", Keys: k[:2]})
			v.ask(ask{Do: "toggle"})
		},
		"on the last song": func(_ *desk, v *view, k []library.Key) { v.ask(ask{Do: "play", Keys: k[:2], N: 1}) },
		"after the end": func(_ *desk, v *view, k []library.Key) {
			v.ask(ask{Do: "play", Keys: k[:2], N: 1})
			v.ask(ask{Do: "next"})
		},
		"shuffled": func(_ *desk, v *view, k []library.Key) {
			v.ask(ask{Do: "shuffle", On: true})
			v.ask(ask{Do: "play", Keys: k[:2]})
		},
	} {
		for _, on := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, autoplay %v", name, on), func(t *testing.T) {
				at(t, func(d *desk) {
					places, k := some(4)
					d.has(places)
					v := d.window(nil, nil)
					v.ask(ask{Do: "autoplay", On: on})
					before(d, v, k)
					had := slices.Clone(v.queue.Keys[:v.queue.At+1])
					v.ask(ask{Do: "playnow", Keys: k[3:]})
					if v.title() != "Song D" || !v.now.Playing {
						t.Fatalf("%q plays: %+v", v.title(), v.queue)
					}
					if !slices.Equal(v.queue.Keys, append(had, k[3])) {
						t.Errorf("what was before is gone, or something else follows: %+v", v.queue)
					}
					left := v.queue.Back != nil
					if left != (len(had) > 0 && !strings.HasPrefix(name, "after")) {
						t.Errorf("back %v", left)
					}
				})
			})
		}
	}
}

func TestWindowPlaysAndHears(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(4)
		d.has(places)
		v := d.window(nil, nil)
		if v.queue.At != -1 || v.likes == nil || v.lists == nil || v.nows != 1 || v.now.Volume != 70 {
			t.Fatalf("at first: %+v", v)
		}
		v.ask(ask{Do: "toggle"}) // nothing there
		v.ask(ask{Do: "play", Keys: k[:3], N: 1})
		if v.title() != "Song B" || !v.now.Playing || v.now.Waiting || len(v.queue.IDs) != 3 {
			t.Fatalf("play: %+v", v)
		}
		v.ask(ask{Do: "next"})
		if v.title() != "Song C" {
			t.Fatalf("next: %s", v.title())
		}
		v.ask(ask{Do: "previous"})
		v.ask(ask{Do: "playnow", Keys: k[3:]})
		if v.title() != "Song D" || !slices.Equal(v.queue.Keys, []library.Key{k[0], k[1], k[3]}) {
			t.Fatalf("another one: %s %+v", v.title(), v.queue)
		}
		// By the entry, wherever it stands by now, and also when it is there twice.
		v.ask(ask{Do: "add", Keys: k[:1]})
		first, second := v.queue.IDs[0], v.queue.IDs[3]
		if v.queue.Keys[0] != k[0] || v.queue.Keys[3] != k[0] {
			t.Fatalf("twice: %+v", v.queue)
		}
		v.ask(ask{Do: "remove", ID: first})
		v.ask(ask{Do: "remove", ID: first}) // gone already
		v.ask(ask{Do: "jump", ID: second})
		if v.title() != "Song A" || len(v.queue.IDs) != 3 || v.queue.IDs[v.queue.At] != second {
			t.Fatalf("jump: %+v", v.queue)
		}
		v.ask(ask{Do: "toggle"})
		if v.now.Playing {
			t.Error("still plays")
		}
		v.ask(ask{Do: "back"})
		if v.title() != "Song B" || !v.now.Playing || !slices.Equal(v.queue.Keys, k[:3]) || v.queue.Back != nil {
			t.Fatalf("back: %+v", v.queue)
		}
		// What another one does shows too.
		d.want("", "next")
		time.Sleep(time.Second)
		synctest.Wait()
		if v.title() != "Song C" {
			t.Errorf("a command from elsewhere: %s", v.title())
		}
		v.ask(ask{Do: "volume", N: 140})
		v.ask(ask{Do: "even", On: false})
		v.ask(ask{Do: "shuffle", On: true})
		v.ask(ask{Do: "autoplay", On: true})
		v.ask(ask{Do: "repeat", Text: "one"})
		v.ask(ask{Do: "repeat", Text: "sometimes"})
		if n := v.now; n.Volume != 100 || n.Even || !n.Shuffle || !n.Autoplay || n.Repeat != "one" || d.level.even {
			t.Errorf("settings: %+v", n)
		}
		v.ask(ask{Do: "volume", N: 30})
		if v.now.Volume != 30 || !strings.Contains(d.saved["settings"], "30") {
			t.Errorf("volume %d, saved %s", v.now.Volume, d.saved["settings"])
		}
	})
}

func TestWindowIsToldOnlyWhatChanged(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		d.has(places)
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: k})
		// Where the song is it hears once, as long as that goes on evenly.
		plays := func(tenths int) int {
			synctest.Wait()
			n := v.nows
			for range tenths {
				time.Sleep(100 * time.Millisecond)
				d.on(func() (string, error) { d.s.pos += 100 * time.Millisecond; return "", nil })
			}
			synctest.Wait()
			return v.nows - n
		}
		plays(10)
		if n := plays(50); n != 0 {
			t.Errorf("told %d times where the song is", n)
		}
		n := v.nows
		d.on(func() (string, error) { d.s.pos = 30 * time.Second; return "", nil })
		if plays(10); v.nows != n+1 || v.now.Position != 30 {
			t.Errorf("after a jump: told %d times, %v", v.nows-n, v.now.Position)
		}
		v.ask(ask{Do: "like", Keys: k[1:2], On: true})
		if !slices.Equal(v.likes, k[1:2]) || !v.songs[k[1]].Liked || v.songs[k[0]].Liked {
			t.Errorf("likes: %+v %+v", v.likes, v.songs)
		}
		v.ask(ask{Do: "like", Keys: []library.Key{"soundcloud:404"}, On: true})
		v.ask(ask{Do: "like", Keys: k[1:2]})
		if len(v.likes) != 0 || v.songs[k[1]].Liked {
			t.Errorf("not liked any more: %+v", v.likes)
		}
		// A title that becomes known later.
		p := places[0]
		p.Title = "Better name"
		d.has([]library.Place{p})
		synctest.Wait()
		if v.title() != "Better name" {
			t.Errorf("the title is still %q", v.title())
		}
	})
}

// A heart that stays lit says why.
func TestWindowTellsWhyALikeStays(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		d.has(places)
		d.on(func() (string, error) {
			likes := []library.Like{{Key: k[0], At: time.Now()}, {Key: k[1], At: time.Now()}}
			d.Library.Mirror(library.SoundCloud, 5, []library.Part{{Name: "likes", Fetched: time.Now(), Likes: likes}}, places)
			return "", nil
		})
		v := d.window(nil, nil)
		for _, c := range []struct {
			what       string
			key        library.Key
			on         bool
			liked, why bool
		}{
			{"SoundCloud's", k[0], false, true, true},
			{"SoundCloud's, liked here too", k[1], true, true, false},
			{"both taken back", k[1], false, true, true},
			{"one liked here", k[2], true, true, false},
			{"that taken back", k[2], false, false, false},
			{"never liked", k[2], false, false, false},
			{"unknown", "soundcloud:404", false, false, false},
		} {
			v.said = nil
			v.ask(ask{Do: "like", Keys: []library.Key{c.key}, On: c.on})
			if v.songs[c.key].Liked != c.liked || (len(v.said) == 1) != c.why || len(v.said) > 1 {
				t.Errorf("%s: liked %v, said %q", c.what, v.songs[c.key].Liked, v.said)
			}
			if c.why && len(v.said) == 1 && len(v.said[0]) > 46 {
				t.Errorf("%q is cut in the smallest window", v.said[0])
			}
		}
	})
}

func TestWindowSearches(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		d.has(places[:1])
		d.on(func() (string, error) {
			d.Library.SetLiked(k[0], true, time.Now())
			d.Asked()
			return "", nil
		})
		d.w.sc = places[1:]
		v := d.window(nil, nil)
		v.ask(ask{Do: "find", Text: "song"})
		if v.found == nil || v.found.Done || !slices.Equal(v.found.Keys, k[:1]) || len(d.w.asked) != 0 {
			t.Fatalf("find: %+v, asked %v", v.found, d.w.asked)
		}
		v.ask(ask{Do: "search", Text: "song"})
		if !v.found.Done || v.found.Whole || !slices.Equal(v.found.Keys, k) {
			t.Fatalf("search: %+v", v.found)
		}
		d.w.asked = nil
		// None of these may go out as words.
		for _, text := range []string{"/home/someone/secret", "~/secret", "listen soundcloud.com/someone/song/s-abc", "https://example.com/x",
			"see https://soundcloud.com/someone/song/s-abc", "http:soundcloud", "'/home/someone/secret song.wav'", `"/home/someone/secret song.wav"`,
			"file:/home/someone/secret.wav", "file:///home/someone/secret.wav", "./secret/song.mp3", "../secret", "~someone/secret", "Music/my secret/song.mp3", "play /home/someone/secret",
			"secret song.mp3", `C:\Users\someone\secret`, "example.com/private?token=abc", "www.example.com", "drive.google.com/file/d/secret", "soundcloud.app.goo.gl/abc",
			"192.168.1.2/share/secret", "localhost:8080/x", "someone/secret-song/s-AbCdEf12345", "secret-song/s-AbCdEf12345", "example.com?token=abc", "$HOME/secret", "someone@example.com", "  /home/someone/x"} {
			v.found = nil
			v.ask(ask{Do: "search", Text: text})
			if v.found == nil || v.found.Note == "" || len(v.found.Keys) != 0 {
				t.Errorf("%s: %+v", text, v.found)
			}
		}
		if len(d.w.asked) != 0 {
			t.Errorf("asked for %v", d.w.asked)
		}
		for _, text := range []string{"QR/ST back in blue", "One / Two / Three", "24/7", "s-bahn", "mr. x feat. y", "St.Amber", "what? why?", "c: the song", "B$BP", "Me$ka / live", "p@nda", "Vol.2 / live"} {
			d.w.asked = nil
			if v.ask(ask{Do: "search", Text: text}); len(d.w.asked) != 2 {
				t.Errorf("%s: asked %v", text, d.w.asked)
			}
		}
		d.w.asked = nil
		// A path in quotes, or as an address, as a file manager copies it.
		song := testpath.Of("/songs/a b.mp3")
		for _, text := range []string{"'" + song + "'", "file://" + strings.ReplaceAll(paths.ToAddress(song), " ", "%20"), " " + song + " "} {
			if v.ask(ask{Do: "search", Text: text}); !v.found.Whole || len(v.found.Keys) != 1 || v.found.Keys[0].ID() != song {
				t.Errorf("%s: %+v", text, v.found)
			}
		}
		// What "share" gives can be a song, a list or a page.
		if v.ask(ask{Do: "search", Text: "https://on.soundcloud.com/AbCdEf123"}); v.found.Profile != "" || !v.found.Whole || !slices.Equal(d.w.asked, []string{"open https://on.soundcloud.com/AbCdEf123"}) {
			t.Errorf("a shared address: %+v, asked %v", v.found, d.w.asked)
		}
		d.w.asked = nil
		v.ask(ask{Do: "search", Text: "https://soundcloud.com/someone"})
		if v.found.Profile != "someone" || len(d.w.asked) != 0 {
			t.Errorf("somebody's page: %+v, asked %v", v.found, d.w.asked)
		}
		v.ask(ask{Do: "search", Text: "soundcloud.com/someone/sets/one"})
		if !v.found.Whole || len(v.found.Keys) != 2 || !slices.Equal(d.w.asked, []string{"open https://soundcloud.com/someone/sets/one"}) {
			t.Errorf("a list: %+v, asked %v", v.found, d.w.asked)
		}
		d.w.down, d.w.sc = true, nil
		v.ask(ask{Do: "search", Text: "song"})
		if v.found.Note == "" || !slices.Equal(v.found.Keys, k[:1]) {
			t.Errorf("without a connection: %+v", v.found)
		}
	})
}

// The sources' answer takes nothing away that was found here before: somebody
// may just be at it.
func TestWindowSearchKeepsWhatIsHere(t *testing.T) {
	at(t, func(d *desk) {
		var places []library.Place
		var k []library.Key
		for i := range 50 {
			places, k = append(places, place(sc(i+1), "Song "+strconv.Itoa(i+1))), append(k, sc(i+1))
		}
		d.has(places[:40])
		d.on(func() (string, error) {
			for i := range 40 {
				d.Library.SetLiked(k[39-i], true, time.Now().Add(time.Duration(i)*time.Second))
			}
			d.Asked()
			return "", nil
		})
		d.w.sc = append(slices.Clone(places[38:39]), places[40:]...) // one is known here too
		v := d.window(nil, nil)
		v.ask(ask{Do: "find", Text: "song"})
		if !slices.Equal(v.found.Keys, k[:40]) {
			t.Fatalf("%v", v.found.Keys)
		}
		v.ask(ask{Do: "search", Text: "song"})
		want := slices.Concat(k[:12], k[38:39], k[40:], k[12:38], k[39:40])
		if !v.found.Done || !slices.Equal(v.found.Keys, want) {
			t.Errorf("%d songs: %v", len(v.found.Keys), v.found.Keys)
		}
	})
}

func TestWindowWords(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(2)
		places[0].Public, places[1].Public = true, false
		d.has(places)
		d.w.words = lyrics.Found{Kind: lyrics.Timed, Text: "[00:01.00]one\n[00:02.50]two"}
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: k})
		v.ask(ask{Do: "words"})
		if v.words == nil || v.words.Key != k[0] || len(v.words.Lines) != 2 || v.words.Lines[1] != (toldLine{2.5, "two"}) || v.words.From != "lrclib.net" {
			t.Fatalf("words: %+v", v.words)
		}
		n := len(d.w.asked)
		v.ask(ask{Do: "next"})
		v.ask(ask{Do: "words"})
		if v.words.Key != k[1] || len(v.words.Lines) != 0 || v.words.Note == "" || v.words.From != "" || len(d.w.asked) != n {
			t.Errorf("a private song: %+v, asked %v", v.words, d.w.asked[n:])
		}
	})
}

// Turned off means that nothing about a song goes out for its words, however they are wanted.
func TestWindowWordsTurnedOff(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		for i := range places {
			places[i].Public, places[i].Unsure = i < 2, i == 2
		}
		d.has(places)
		d.w.words = lyrics.Found{Kind: lyrics.Timed, Text: "[00:01.00]one\n[00:02.50]two"}
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: k})
		v.ask(ask{Do: "words"})
		v.ask(ask{Do: "sung", On: false})
		n := len(d.w.asked)
		v.ask(ask{Do: "words"})
		if v.words.Key != k[0] || len(v.words.Lines) != 2 || len(d.w.asked) != n {
			t.Errorf("words found before: %+v", v.words)
		}
		for range 2 {
			v.ask(ask{Do: "next"})
			n = len(d.w.asked)
			v.ask(ask{Do: "words"})
			d.want("no: .*turned off", "lyrics")
			if len(v.words.Lines) != 0 || !strings.Contains(v.words.Note, "turned off") || len(d.w.asked) != n {
				t.Errorf("turned off: %+v, asked %v", v.words, d.w.asked[n:])
			}
		}
		v.ask(ask{Do: "previous"})
		v.ask(ask{Do: "sung", On: true})
		if v.words.Key != k[1] || len(v.words.Lines) != 2 || v.words.Note != "" {
			t.Errorf("and on: %+v", v.words)
		}
		v.ask(ask{Do: "sung", On: false})
		v.ask(ask{Do: "play", Keys: k[:1]})
		n = len(d.w.asked)
		v.ask(ask{Do: "words"})
		if v.words.Key != k[0] || len(v.words.Lines) != 2 || len(d.w.asked) != n {
			t.Errorf("kept from before: %+v, asked %v", v.words, d.w.asked[n:])
		}
	})
}

// Turned off while a song's words are looked for: nothing more goes out.
func TestWindowWordsTurnedOffMeanwhile(t *testing.T) {
	at(t, func(d *desk) { // while it is asked whether the song is public
		d.w.sc = []library.Place{place(sc(1), "One")}
		d.on(func() (string, error) {
			d.Library.MirrorSoFar(library.SoundCloud, 7, nil, d.w.sc)
			d.PlayAll([]library.Key{sc(1)}, 0, library.Origin{})
			return "", nil
		})
		d.w.sc[0].Public = true
		all, was := d.from.All, 0
		for i := range all {
			if ask := all[i].Ask; ask != nil {
				all[i].Ask = func(ctx context.Context, k library.Place) ([]library.Place, error) {
					was++
					time.Sleep(2 * time.Second) // and the answer comes all the same
					return ask(context.WithoutCancel(ctx), k)
				}
			}
		}
		v := d.window(nil, nil)
		v.ask(ask{Do: "words"})
		v.ask(ask{Do: "sung", On: false})
		time.Sleep(10 * time.Second)
		synctest.Wait()
		for _, a := range d.w.all() {
			if strings.HasPrefix(a, "words") {
				t.Errorf("asked after all: %q", a)
			}
		}
		if was != 1 || v.words == nil || !strings.Contains(v.words.Note, "turned off") {
			t.Errorf("asked %d times, told %+v", was, v.words)
		}
	})
	at(t, func(d *desk) { // while it is asked for its words, under one name after another
		places, k := some(1)
		places[0].Public = true
		d.has(places)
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
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: k})
		v.ask(ask{Do: "words"})
		v.ask(ask{Do: "sung", On: false})
		if !ended || v.words == nil || !strings.Contains(v.words.Note, "turned off") {
			t.Errorf("ended %v, told %+v", ended, v.words)
		}
	})
}

// Titles are shown without what isn't the song's name. What is kept, looked
// for and asked for stays as it was written.
func TestWindowShowsCleanTitles(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(2)
		places[0].Title, places[0].Artist = "Someone - Lantern (Slowed + Reverb) [Free Download]", "Someone"
		d.has(places)
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: k})
		if s := v.songs[k[0]]; s.Title != "Lantern" || s.Version == "" || s.Artist != "Someone" || !v.now.Titles {
			t.Fatalf("%+v, %+v", s, v.now)
		}
		v.ask(ask{Do: "find", Text: "free download"})
		if !slices.Equal(v.found.Keys, k[:1]) || d.Library.Place(k[0]).Title != places[0].Title {
			t.Errorf("found %v, kept %q", v.found.Keys, d.Library.Place(k[0]).Title)
		}
		v.ask(ask{Do: "titles", On: false})
		if s := v.songs[k[0]]; s.Title != places[0].Title || s.Version != "" || v.now.Titles || !strings.Contains(d.saved["settings"], `"titles": false`) {
			t.Errorf("turned off: %+v, %+v, %s", s, v.now, d.saved["settings"])
		}
		v.ask(ask{Do: "titles", On: true})
		if s := v.songs[k[0]]; s.Title != "Lantern" {
			t.Errorf("and on: %+v", s)
		}
		d.on(func() (string, error) {
			p := places[0]
			p.Title = "Paper Moon (Official Video)"
			d.Library.Put(p)
			d.Changed()
			return "", nil
		})
		time.Sleep(time.Second)
		synctest.Wait()
		if s := v.songs[k[0]]; s.Title != "Paper Moon" {
			t.Errorf("renamed at its source: %+v", s)
		}
	})
}

func TestWindowWave(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(2)
		places[0].Waveform = "https://wave.sndcdn.com/x.json"
		d.has(places)
		d.w.drawn = make([]float64, 1800)
		for i := range d.w.drawn {
			d.w.drawn[i] = float64(i % 1800 / 900 * 70)
		}
		v := d.window(nil, nil)
		v.ask(ask{Do: "wave", Keys: k[:1]})
		if v.wave == nil || v.wave.Key != k[0] || len(v.wave.Levels) != waveColumns || v.wave.Levels[0] != 0 || v.wave.Levels[waveColumns-1] != 1 {
			t.Fatalf("%+v", v.wave)
		}
		for _, keys := range [][]library.Key{k[1:], {"soundcloud:unknown"}} {
			v.ask(ask{Do: "wave", Keys: keys})
			if v.wave.Key != keys[0] || v.wave.Levels == nil || len(v.wave.Levels) != 0 {
				t.Errorf("one nobody has drawn: %+v", v.wave)
			}
		}
		v.wave = nil
		v.ask(ask{Do: "wave"})
		v.ask(ask{Do: "wave", Keys: k})
		if v.wave != nil || v.over {
			t.Errorf("not one song: %+v, over %v", v.wave, v.over)
		}
	})
}

func TestColumns(t *testing.T) {
	for _, c := range []struct{ drawn, want []float64 }{
		{nil, []float64{}}, {[]float64{0, 0}, []float64{}}, {[]float64{-1, math.NaN(), math.Inf(1), 5}, []float64{0, 0, 0, 1}},
		{[]float64{2, 4}, []float64{.5, 1}}, {[]float64{1, 1, 2, 2, 4, 4, 8, 8}, []float64{.125, .25, .5, 1}},
	} {
		if got := columns(c.drawn, 4); got == nil || !slices.Equal(got, c.want) {
			t.Errorf("%v: %v, want %v", c.drawn, got, c.want)
		}
	}
}

func TestWindowProfile(t *testing.T) {
	at(t, func(d *desk) {
		v := d.window(nil, nil)
		v.ask(ask{Do: "profile", Text: "no such/thing/at all"})
		if v.read == nil || v.read.OK || v.read.Text == "" {
			t.Fatalf("a wrong one: %+v", v.read)
		}
		places, k := some(2)
		d.w.sc, d.w.parts = places, []library.Part{{Likes: []library.Like{{Key: k[1]}, {Key: k[0]}}}}
		v.ask(ask{Do: "profile", Text: "someone"})
		if !v.read.OK || len(v.likes) != 2 {
			t.Errorf("read: %+v, likes %v", v.read, v.likes)
		}
	})
}

// The listener is found by name, picks themselves by the picture, and can let go again.
func TestWindowPeople(t *testing.T) {
	at(t, func(d *desk) {
		var pictures []string
		v := d.window(func(_ context.Context, p []library.Place) (string, error) {
			pictures = append(pictures, p[0].Cover)
			return "/covers/one", nil
		}, nil)
		d.w.people = []soundcloud.Person{
			{ID: 7, Name: "Ana", Address: "https://soundcloud.com/ana-7", Picture: "https://i1.sndcdn.com/a-large.jpg", Likes: 12, Lists: 3},
			{ID: 8, Name: "Ana", Address: "https://soundcloud.com/ana-8"},
		}
		v.ask(ask{Do: "people", Text: "ana"})
		if v.people == nil || v.people.For != "ana" || v.people.Note != "" || len(v.people.People) != 2 || v.people.People[0] != (toldPerson{"person:7", "Ana", 12, 3}) {
			t.Fatalf("people: %+v", v.people)
		}
		v.ask(ask{Do: "cover", Keys: []library.Key{"person:7"}})
		if len(v.covers) != 1 || v.covers[0].Path != "/covers/one" || !slices.Equal(pictures, []string{"https://i1.sndcdn.com/a-t500x500.jpg"}) {
			t.Errorf("their picture: %v from %v", v.covers, pictures)
		}
		places, k := some(2)
		d.w.sc, d.w.parts = places, []library.Part{{Likes: []library.Like{{Key: k[1]}, {Key: k[0]}}}}
		v.ask(ask{Do: "profile", Keys: []library.Key{"person:8"}})
		if v.read == nil || !v.read.OK || len(v.likes) != 2 || v.now.Profile != "ana-8" {
			t.Errorf("read: %+v, likes %v, of %q", v.read, v.likes, v.now.Profile)
		}
		if w := d.window(nil, nil); w.now.Profile != "ana-8" {
			t.Errorf("another window hears of %q", w.now.Profile)
		}
		v.ask(ask{Do: "profile", Text: "off"})
		if !v.read.OK || len(v.likes) != 0 || v.now.Profile != "" {
			t.Errorf("let go: %+v, likes %v, of %q", v.read, v.likes, v.now.Profile)
		}
		v.ask(ask{Do: "profile", Keys: []library.Key{"person:9"}})
		if v.read.OK {
			t.Errorf("nobody: %+v", v.read)
		}
		n := len(d.w.asked)
		for _, text := range []string{"/home/someone/Music", "  ", "https://example.com/ana"} {
			if v.ask(ask{Do: "people", Text: text}); v.people.For != text || v.people.Note == "" {
				t.Errorf("%q: %+v", text, v.people)
			}
		}
		if len(d.w.asked) != n {
			t.Errorf("SoundCloud is asked %v", d.w.asked[n:])
		}
		d.w.down = true
		if v.ask(ask{Do: "people", Text: "ana"}); v.people.Note == "" {
			t.Errorf("without a connection: %+v", v.people)
		}
	})
}

func TestWindowCovers(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(9)
		d.has(places)
		var order []string
		hold := make(chan struct{})
		v := d.window(func(ctx context.Context, p []library.Place) (string, error) {
			<-hold
			order = append(order, p[0].Title)
			if p[0].Key == k[8] {
				return "", errors.New("none")
			}
			return "/covers/" + p[0].Title, nil
		}, nil)
		v.ask(ask{Do: "cover", Keys: k[:6]})
		v.ask(ask{Do: "cover", Keys: k[6:]})
		v.ask(ask{Do: "cover", Keys: []library.Key{"soundcloud:404"}})
		for range 9 {
			hold <- struct{}{}
			synctest.Wait()
		}
		// Four were under way, then the newest ask, from its first one on.
		if want := []string{"Song G", "Song H", "Song I", "Song E", "Song F"}; !slices.Equal(order[4:], want) {
			t.Errorf("order %v, want %v at the end", order, want)
		}
		got := map[library.Key]string{}
		for _, c := range v.covers {
			got[c.Key] = c.Path
		}
		if len(got) != 10 || got[k[0]] != "/covers/Song A" || got[k[8]] != "" || got["soundcloud:404"] != "" {
			t.Errorf("covers %v", slices.Collect(maps.Values(got)))
		}
	})
}

// A cover whose address changes while it waits for its turn is fetched from
// the new one.
func TestWindowCoverMovesWhileItWaits(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(5)
		d.has(places)
		d.OnDisk = func([]library.Place) (string, bool) { return "", false }
		hold := make(chan struct{})
		var asked []string
		v := d.window(func(ctx context.Context, p []library.Place) (string, error) {
			<-hold
			asked = append(asked, p[0].Cover)
			return "/covers/" + p[0].Title, nil
		}, nil)
		v.ask(ask{Do: "cover", Keys: k[1:]}) // all four hang
		v.ask(ask{Do: "cover", Keys: k[:1]})
		places[0].Cover = "https://i1.sndcdn.com/new-large.jpg"
		d.has(places[:1])
		for range k {
			hold <- struct{}{}
			synctest.Wait()
		}
		if len(asked) != 5 || asked[4] != places[0].Cover {
			t.Errorf("asked for %q", asked)
		}
	})
}

// What lies on disk comes at once, however many downloads hang, and what has
// to be fetched is asked for in the same order as ever.
func TestWindowCoversOnDiskDontWait(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(9)
		d.has(places)
		d.OnDisk = func(p []library.Place) (string, bool) {
			if p[0].Key == k[0] || p[0].Key == k[1] {
				return "/covers/" + p[0].Title, true
			}
			return "", false
		}
		var order []string
		hold := make(chan struct{})
		v := d.window(func(ctx context.Context, p []library.Place) (string, error) {
			<-hold
			order = append(order, p[0].Title)
			return "/covers/" + p[0].Title, nil
		}, nil)
		v.ask(ask{Do: "cover", Keys: k[2:7]}) // four hang, one waits
		v.ask(ask{Do: "cover", Keys: []library.Key{k[7], k[0], k[8], k[1], "soundcloud:404"}})
		got := map[library.Key]string{}
		for _, c := range v.covers {
			got[c.Key] = c.Path
		}
		if len(v.covers) != 3 || got[k[0]] != "/covers/Song A" || got[k[1]] != "/covers/Song B" || got["soundcloud:404"] != "" {
			t.Errorf("at once: %v", v.covers)
		}
		for range 7 {
			hold <- struct{}{}
			synctest.Wait()
		}
		// Whichever of the first five waited comes after what was asked for later.
		if want := []string{"Song H", "Song I"}; len(order) != 7 || !slices.Equal(order[4:6], want) {
			t.Errorf("order %v, want %v after the first four", order, want)
		}
		if len(v.covers) != 10 {
			t.Errorf("%d answers: %v", len(v.covers), v.covers)
		}
	})
}

func TestWindowLevels(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(1)
		d.has(places)
		var last uint32
		v := d.window(nil, func(gen uint64, after uint32) (l engine.PrintLevels) {
			if after != last {
				t.Errorf("asked after %d, want %d", after, last)
			}
			last++
			l.Frames[0], l.Count = uint64(last)<<32|1<<24|255<<16|51<<8, 1
			// Struck every sixth look, and each is told as long as it is near.
			for at := int64(last) / 6 * 6; at <= int64(last)+4; at += 6 {
				if at > 0 {
					l.Strokes[l.Struck] = engine.Stroke{At: at, In: float64(at-int64(last)) / 30, Hard: -.5}
					l.Struck++
				}
			}
			if last > 10 {
				l.ToDrop, l.Hard = 2.12345, .8
			}
			return l
		})
		v.ask(ask{Do: "play", Keys: k})
		time.Sleep(time.Second)
		synctest.Wait()
		if v.levels != 0 {
			t.Errorf("%d levels nobody asked for", v.levels)
		}
		v.ask(ask{Do: "levels", On: true})
		time.Sleep(time.Second)
		synctest.Wait()
		if v.levels < 25 || v.levels > 36 {
			t.Errorf("%d levels in a second", v.levels)
		}
		if v.drop == nil || *v.drop != [2]float64{2.123, .8} || v.drops != v.levels-10 {
			t.Errorf("drop %v, with %d of %d levels", v.drop, v.drops, v.levels)
		}
		if v.strokes < 4 || v.strokes > 6 {
			t.Errorf("%d strokes in a second, want 5", v.strokes)
		}
		v.ask(ask{Do: "toggle"})
		n := v.levels
		time.Sleep(10 * time.Second)
		synctest.Wait()
		if v.levels != n {
			t.Errorf("%d more while it was paused", v.levels-n)
		}
	})
}

// A window that hangs, talks nonsense or leaves troubles nobody.
// The player says goodbye when it is ended, and doesn't wait for a window that hangs.
func TestWindowIsToldOfTheEnd(t *testing.T) {
	at(t, func(d *desk) {
		ctx, end := context.WithCancel(d.t.Context())
		near, far := net.Pipe()
		deaf, other := net.Pipe()
		var both sync.WaitGroup
		both.Go(func() { d.windows.serve(ctx, far, nil, nil) })
		both.Go(func() { d.windows.serve(ctx, other, nil, nil) })
		last := ""
		read := make(chan struct{})
		go func() {
			defer close(read)
			for lines := bufio.NewScanner(near); lines.Scan(); {
				last = lines.Text()
			}
		}()
		synctest.Wait()
		start := time.Now()
		end()
		both.Wait()
		<-read
		if waited := time.Since(start); last != `{"ended":true}` || waited > time.Second {
			t.Errorf("last it was told %q, after %v", last, waited)
		}
		deaf.Close()
	})
}

func TestWindowsComeAndGo(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		d.has(places)
		near, far := net.Pipe()
		gone := make(chan struct{})
		go func() {
			d.windows.serve(d.t.Context(), far, nil, nil)
			close(gone)
		}()
		start := time.Now()
		d.want("", "volume 40") // nobody reads there
		if waited := time.Since(start); waited > 0 {
			t.Errorf("a command waited %v for a window", waited)
		}
		<-gone
		near.Close()

		a, b := d.window(nil, nil), d.window(nil, nil)
		a.ask(ask{Do: "play", Keys: k})
		if a.title() != "Song A" || b.title() != "Song A" {
			t.Errorf("two windows: %q and %q", a.title(), b.title())
		}
		b.ask(ask{Do: "dance"})
		b.ask(ask{Do: "play"})
		b.ask(ask{Do: "play", Keys: k, N: 1e9})
		b.ask(ask{Do: "seek", N: -5})
		b.ask(ask{Do: "jump", ID: 1 << 60})
		b.ask(ask{Do: "cover"})
		b.conn.Write([]byte("nonsense\n"))
		synctest.Wait()
		if !b.over || a.over || a.title() != "Song A" {
			t.Errorf("after nonsense: %v %v %q", b.over, a.over, a.title())
		}
		d.on(func() (string, error) {
			if len(d.windows.open) != 1 {
				t.Errorf("%d windows are left", len(d.windows.open))
			}
			return "", nil
		})
		// One whose line has no end.
		b = d.window(nil, nil)
		go func() {
			b.conn.Write([]byte(`{"text":"`))
			for piece := []byte(strings.Repeat("x", 1<<20)); ; {
				if _, err := b.conn.Write(piece); err != nil {
					return
				}
			}
		}()
		time.Sleep(time.Second)
		synctest.Wait()
		if !b.over {
			t.Error("it is still listened to")
			b.conn.Close()
		}
		// One that asks and leaves at once.
		d.w.hold = make(chan struct{})
		c := d.window(nil, nil)
		c.ask(ask{Do: "profile", Text: "someone"})
		c.conn.Close()
		synctest.Wait()
		close(d.w.hold)
		a.conn.Close()
	})
}

// Also a window that wasn't told anything for long hears that Afloat ends,
// though the time for the line before is over by then.
func TestWindowGoodbyeAfterQuiet(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		near, far := net.Pipe()
		ctx, end := context.WithCancel(t.Context())
		w := &window{out: make(chan message, 1)}
		go func() {
			w.write(ctx, ctx, far, nil)
			far.Close()
		}()
		w.out <- message{Read: &toldRead{"one", true}}
		in := json.NewDecoder(near)
		var m message
		if err := in.Decode(&m); err != nil || m.Read == nil {
			t.Fatalf("%+v, %v", m, err)
		}
		time.Sleep(time.Minute)
		end()
		if err := in.Decode(&m); err != nil || !m.Ended {
			t.Errorf("the last it hears is %+v, %v", m, err)
		}
	})
}

// A window that was closed while the player was held up is gone before that is
// read. It counts all the same: nobody could end the music otherwise.
func TestCloseIsReadAfterTheWindowWent(t *testing.T) {
	c, end := outsideABubble(t)
	defer end()
	quit := make(chan struct{}, 1)
	c.Quit = func() { quit <- struct{}{} }
	near, far := pair(t)
	n := uint32(0)
	served := make(chan struct{})
	go func() {
		defer close(served)
		c.windows.serve(t.Context(), far, nil, func(uint64, uint32) (l engine.PrintLevels) { // what it is told most often
			n++
			l.Frames[0], l.Count = uint64(n)<<32, 1
			return l
		})
	}()
	go io.Copy(io.Discard, near)
	_, k := some(1)
	fmt.Fprintf(near, "{\"do\":\"play\",\"keys\":[%q]}\n{\"do\":\"levels\",\"on\":true}\n", k[0])
	time.Sleep(300 * time.Millisecond)
	held := make(chan struct{})
	c.loop.Post(func() { <-held })
	fmt.Fprintln(near, `{"do":"volume","n":40}`)
	time.Sleep(100 * time.Millisecond)
	fmt.Fprintln(near, `{"do":"close"}`)
	near.Close()
	time.Sleep(300 * time.Millisecond)
	close(held)
	select {
	case <-served:
	case <-time.After(10 * time.Second):
		t.Fatal("it is still served")
	}
	select {
	case <-quit:
	case <-time.After(time.Second):
		t.Error("the close was never read: the music plays on without a window")
	}
}

// outsideABubble is a player in real time, as sockets need it, with a song that plays once it is asked for.
func outsideABubble(t *testing.T) (c *Control, end func()) {
	log := slog.New(slog.DiscardHandler)
	loop, s := NewLoop(), &sound{}
	from := Sources{All: append(sides(&web{}), files.Source())}
	p := New(t.Context(), s, from, library.New(), library.NewQueue(), 0, loop.Post, func(string, []byte) {}, log)
	c = NewControl(p, loop, from, &level{}, UsualSettings(), nil, log)
	stop, over := make(chan struct{}), make(chan struct{})
	go func() { defer close(over); loop.Run(stop, p.Busy, p.Tick, c.EndTurn) }()
	s.loaded = func(gen uint64) {
		time.AfterFunc(20*time.Millisecond, func() { loop.Post(func() { p.Event(engine.Event{Kind: engine.Started, Gen: gen}) }) })
	}
	places, _ := some(1)
	c.on(func() (string, error) { c.Library.Put(places...); c.Changed(); return "", nil })
	return c, func() { loop.Do(p.Close); close(stop); <-over }
}

// pair is a line as a window has it.
func pair(t *testing.T) (near, far net.Conn) {
	at, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer at.Close()
	if near, err = net.Dial("tcp", at.Addr().String()); err != nil {
		t.Fatal(err)
	}
	if far, err = at.Accept(); err != nil {
		t.Fatal(err)
	}
	return near, far
}

// A window that is gone before it can be told that nothing is saved ends
// Afloat all the same: the music would play on without one.
func TestCloseOfAGoneWindowWhileNothingCanBeSaved(t *testing.T) {
	at(t, func(d *desk) {
		quit := 0
		d.trouble = func() error { return errors.New("no space left") }
		d.Saved = func() error { time.Sleep(time.Second); return d.trouble() }
		d.Quit = func() { quit++ }
		v := d.window(nil, nil)
		v.ask(ask{Do: "close"})
		v.conn.Close()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if quit != 1 {
			t.Errorf("ended %d times", quit)
		}
	})
}

// While nothing can be saved a window says so, and closing the last one, or
// Quit, ends Afloat only at the second time: what was changed would be lost.
func TestCloseWhileNothingCanBeSaved(t *testing.T) {
	for _, do := range []string{"close", "quit"} {
		at(t, func(d *desk) {
			var full error
			quit, tries := 0, 0
			d.trouble = func() error { return full }
			d.Saved = func() error { tries++; return full }
			d.Quit = func() { quit++ }
			d.on(func() (string, error) { d.Note = "Your library was set aside."; return "", nil })
			v := d.window(nil, nil)
			if len(v.said) != 1 || v.said[0] != "Your library was set aside." {
				t.Errorf("at the start it was told %q", v.said)
			}
			full = errors.New("no space left")
			d.on(func() (string, error) { return "", nil }) // as the writer has it
			synctest.Wait()
			if v.now.Note != cantSave {
				t.Errorf("it isn't told that nothing is saved: %q", v.now.Note)
			}
			v.ask(ask{Do: do})
			if quit != 0 || v.stays != 1 || len(v.said) != 2 || tries != 1 {
				t.Errorf("%s: ended %d times, stays %d, tried %d, said %q", do, quit, v.stays, tries, v.said)
			}
			v.ask(ask{Do: do})
			if quit != 1 {
				t.Errorf("%s again: ended %d times", do, quit)
			}
			full = nil // there is room, which is learned by the next try
			d.on(func() (string, error) { return "", nil })
			synctest.Wait()
			if v.now.Note != "" {
				t.Errorf("it still says %q", v.now.Note)
			}
			d.trouble = func() error { return errors.New("of the last try") }
			v.ask(ask{Do: do})
			if quit != 2 || v.stays != 1 {
				t.Errorf("%s with room again: ended %d times, stays %d", do, quit, v.stays)
			}
		})
	}
}

func TestSameScreen(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"DISPLAY=:0", "DISPLAY=:0", true}, {"DISPLAY=:0", "DISPLAY=:1", false}, {"WAYLAND_DISPLAY=a", "DISPLAY=:0", runtime.GOOS == "windows"},
		{"", "", runtime.GOOS == "windows"}, // Windows names none, and there is only one
	} {
		if got := sameScreen([]string{c.a}, []string{c.b}); got != c.want {
			t.Errorf("%q and %q: %v", c.a, c.b, got)
		}
	}
}

// The liked songs are one list, whether the window or a command started them:
// there is no way back to what plays.
func TestLikesAreOneList(t *testing.T) {
	at(t, func(d *desk) {
		places, k := some(3)
		d.has(places)
		d.on(func() (string, error) {
			for _, one := range k {
				d.Library.SetLiked(one, true, time.Now())
			}
			return "", nil
		})
		v := d.window(nil, nil)
		v.ask(ask{Do: "play", Keys: k, N: 1, Text: "Likes", List: "likes"})
		d.want(`Likes`, "likes")
		d.want(`^▶`, "play 1")
		d.on(func() (string, error) {
			if d.Queue.Pos() != 0 || d.Queue.Origin().Name != "Likes" || d.Queue.Len() != 3 || d.Queue.Away() != nil {
				t.Errorf("%+v, away %+v", d.Queue.Origin(), d.Queue.Away())
			}
			return "", nil
		})
	})
}
