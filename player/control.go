package player

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"afloat/engine"
	"afloat/feedback"
	"afloat/files"
	"afloat/internal/paths"
	"afloat/internal/version"
	"afloat/library"
	"afloat/lyrics"
	"afloat/source"
)

// Settings are what the listener sets once.
type Settings struct {
	Volume     int     `json:"volume"`               // 0 to 100
	Even       bool    `json:"even"`                 // every song equally loud
	Titles     bool    `json:"titles"`               // shown clean
	Sound      string  `json:"sound"`                // one of engine.Presets
	Sung       bool    `json:"sung"`                 // words are looked for at lrclib.net, and the line that is sung is shown while a song plays
	Background bool    `json:"background,omitempty"` // keep playing when the last window closes
	Profile    Profile `json:"profile,omitzero"`

	Folder    string           `json:"folder,omitempty"`    // of music; "": the desktop's
	Off       []library.Source `json:"off,omitempty"`       // sources that are turned off
	LeaveTool bool             `json:"leaveTool,omitempty"` // yt-dlp isn't kept up to date
	LeaveSelf bool             `json:"leaveSelf,omitempty"` // Afloat isn't, either
}

// Profile is the public SoundCloud profile whose likes and lists are read.
type Profile struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// UsualSettings are those of a first start.
func UsualSettings() Settings {
	return Settings{Volume: 70, Even: true, Titles: true, Sound: "Flat", Sung: true}
}

const (
	readEvery  = 6 * time.Hour // the profile
	readAgain  = 10 * time.Minute
	shownRows  = 30
	settleWait = 12 * time.Second // how long an answer waits for the song to start
)

// Number choices before starting any work. A late answer may not
// undo a newer choice, even from another window or the command line.
type choices struct {
	asked  atomic.Uint64
	chosen uint64 // last one accepted, on the loop
}

// Control does what the listener asks, in words. Its methods may be called
// from any goroutine: what belongs to the loop runs there.
type Control struct {
	*Player
	loop    *Loop
	from    Sources
	set     Settings
	log     *slog.Logger
	trouble func() error // why the last save failed

	Given
	Note string // something the listener should hear once

	shown   shown
	words   words
	looking map[*context.Context]context.CancelFunc // lookups of words under way
	lacks   map[string]bool                         // programs that sources need, by whether they are missing
	starts  string                                  // when the listener logs in: on, off or, without that, ""
	taking  bool                                    // playlists from a file are taken in
	last    sync.WaitGroup                          // what may not be cut off by the end

	folders, profiles choices

	// Features, each with its own state in its own file.
	loud    loudness
	music   music
	reader  reader
	door    door
	shelf   shelf
	home    home
	windows windows
}

// Given is what Control works with where it is there; without it, that can't be
// done here.
type Given struct {
	Quit func() // request a graceful shutdown from the player loop
	// Login says whether it starts when the listener logs in, and changes that.
	Login interface {
		On() bool
		Set(on bool) error
	}
	Feedback *feedback.Box // to Afloat's makers
	SignIn   SignIn        // at SoundCloud; without a Browser two values can be pasted
	Tool     interface {   // that sources need, and that is kept up to date
		State() source.Tool
		Let(on bool)
	}
	Newer interface { // looks for newer versions of Afloat
		State() version.Updates
		Let(on bool)
	}
	Goes   bool   // it was downloaded ready-made, and can take itself off this computer
	AddOns AddOns // other sources
	Server Server // at home

	Saved  func() error                              // waits until what was changed is on disk
	Copies func(change func(*library.Library)) error // changes the copies for older versions likewise
	// OnDisk answers for a cover that needs nothing from outside; false: it does.
	OnDisk func([]library.Place) (path string, ok bool)
}

// nudge has a loop that waits for it go on now. Several before it does are one.
type nudge chan struct{}

func (n nudge) now() {
	select {
	case n <- struct{}{}:
	default:
	}
}

// words are the last song's that were looked for.
type words struct {
	of    library.Key
	found lyrics.Found
}

// shown is what the last answer listed: numbers refer to it.
type shown struct {
	keys  []library.Key
	whole bool // playing one goes on with those after it
	of    library.Origin
	lists []library.List
	queue []uint64 // the queue's entries
}

// NewControl returns the control of p, which belongs to loop.
func NewControl(p *Player, loop *Loop, from Sources, level Level, set Settings, trouble func() error, log *slog.Logger) *Control {
	c := &Control{Player: p, loop: loop, from: from, set: set, trouble: trouble, log: log, looking: map[*context.Context]context.CancelFunc{}}
	c.music.begin(c)
	c.reader.begin(c)
	c.door.Control, c.shelf.Control, c.windows.Control = c, c, c
	c.home.begin(c)
	for _, id := range set.Off {
		if o, ok := from.Source(id); ok && o.Switch != nil {
			o.Switch.Set(false)
		}
	}
	p.silent = c.music.silent
	p.kit = func() (t source.Tool) {
		if c.Tool != nil {
			t = c.Tool.State()
		}
		return t
	}
	p.settings = func() ([]byte, error) {
		raw, err := json.MarshalIndent(c.set, "", "  ")
		return append(raw, '\n'), err
	}
	c.seekPrograms()
	c.loud.begin(c, level)
	return c
}

// Keep does what goes on by itself until ctx ends: it reads the profile, the
// listener's files and the home server again and again.
func (c *Control) Keep(ctx context.Context) {
	var all sync.WaitGroup
	for _, keep := range []func(context.Context){c.reader.keep, c.music.keepFiles, c.music.keep, c.home.keep} {
		all.Go(func() { keep(ctx) })
	}
	all.Wait()
}

// Window serves a window until it leaves or ctx ends. cover finds a song's
// picture, levels are the engine's.
func (c *Control) Window(ctx context.Context, conn net.Conn, cover func(context.Context, []library.Place) (string, error), levels func(gen uint64, after uint32) engine.PrintLevels) {
	c.windows.serve(ctx, conn, cover, levels)
}

// Front has the window on that screen come to where the listener is, and says
// whether there was one.
func (c *Control) Front(ctx context.Context, screen []string, token string) bool {
	return c.windows.front(ctx, screen, token)
}

// SignInHere is the command: it waits until the listener has signed in.
func (c *Control) SignInHere(ctx context.Context, screen []string) (string, error) {
	return c.door.here(ctx, screen)
}

// Reshelve is said, off the loop, when a source came or went or may have.
func (c *Control) Reshelve() { c.shelf.again() }

// problem is an answer that says why something wasn't done.
type problem string

func (p problem) Error() string { return string(p) }

const ended = problem("Afloat is ending.")

// on runs f on the loop.
func (c *Control) on(f func() (string, error)) (answer string, err error) {
	if !c.loop.Do(func() {
		if c.closed {
			err = ended
			return
		}
		answer, err = f()
	}) {
		return "", ended
	}
	return answer, err
}

type command struct {
	names string // the first is its name
	args  string
	help  string
	run   func(c *Control, ctx context.Context, folder, rest string) (string, error)
}

// on1 is a command that needs nothing from outside.
func on1(f func(c *Control, rest string) (string, error)) func(*Control, context.Context, string, string) (string, error) {
	return func(c *Control, _ context.Context, _, rest string) (string, error) {
		return c.on(func() (string, error) { return f(c, rest) })
	}
}

var commands []command

func init() {
	commands = []command{
		{"play", "[words, address, file, folder or number]", "play something, or go on", (*Control).play},
		{"pause", "", "stand still", on1(func(c *Control, _ string) (string, error) { c.Pause(); return c.status(), nil })},
		{"toggle", "", "pause or go on", on1(func(c *Control, _ string) (string, error) { c.Toggle(); return c.status(), nil })},
		{"next skip", "", "the next song", func(c *Control, ctx context.Context, _, _ string) (string, error) { return c.step(ctx, c.Next) }},
		{"previous back", "", "the song before, or this one from its start", func(c *Control, ctx context.Context, _, _ string) (string, error) { return c.step(ctx, c.Previous) }},
		{"return", "", "go back to the list you left", func(c *Control, ctx context.Context, _, _ string) (string, error) {
			if _, err := c.on(func() (string, error) {
				if !c.Back() {
					return "", problem("There is no list to go back to.")
				}
				return "", nil
			}); err != nil {
				return "", err
			}
			return c.settled(ctx)
		}},
		{"seek", "<1:30, +10 or -10>", "go to a place in the song", on1((*Control).seek)},
		{"add", "<words, address, file, folder or number>", "put behind the list, before songs like it", (*Control).addLast},
		{"insert", "<words, address, file, folder or number>", "play next, behind those put there before", (*Control).addNext},
		{"remove", "<number>", "take out of the queue shown", on1((*Control).remove)},
		{"queue", "", "show the queue", on1((*Control).queue)},
		{"search", "<words or address>", "look in your library and at every source", (*Control).search},
		{"likes", "[words]", "show liked songs", on1((*Control).likes)},
		{"lists", "[number]", "show the playlists, or one's songs", on1((*Control).lists)},
		{"keep", "<address, or file with playlists>", "keep a playlist of SoundCloud or YouTube, or those of a CSV or of Spotify's zip", (*Control).keepAt},
		{"drop", "<number>", "no longer keep a playlist shown by lists; one of your own is deleted", on1((*Control).drop)},
		{"undo", "", "take back what you changed last in a playlist of your own", on1(func(c *Control, _ string) (string, error) { return c.undo() })},
		{"history", "", "show what was played", on1((*Control).history)},
		{"like", "[number]", "like this song, here only", on1(func(c *Control, rest string) (string, error) { return c.like(rest, true) })},
		{"unlike", "[number]", "take that back", on1(func(c *Control, rest string) (string, error) { return c.like(rest, false) })},
		{"lyrics", "[file.lrc]", "this song's words, marked where it is; a file's become its own", (*Control).lyrics},
		{"split", "", "this song's places aren't the same recording", on1((*Control).split)},
		{"shuffle", "[on or off]", "", on1((*Control).shuffle)},
		{"repeat", "[off, all or one]", "", on1((*Control).repeat)},
		{"autoplay", "[on or off]", "Keep playing similar songs", on1((*Control).autoplayOn)},
		{"volume", "[0 to 100, +5 or -5]", "", on1(func(c *Control, rest string) (string, error) { return c.loud.volume(rest) })},
		{"even", "[on or off]", "Equal loudness", on1(func(c *Control, rest string) (string, error) { return c.loud.even(rest) })},
		{"sound equaliser equalizer eq", "[flat, bass boost, ...]", "how songs sound; without a name: which there are", on1(func(c *Control, rest string) (string, error) { return c.loud.sound(rest) })},
		{"signin", "", "sign in at SoundCloud, in a window of your browser", nil},
		{"signout", "", "take the sign-in away here", func(c *Control, _ context.Context, _, _ string) (string, error) { return c.door.signOut() }},
		{"profile", "[address or off]", "whose public SoundCloud likes and playlists are read", func(c *Control, ctx context.Context, _, rest string) (string, error) {
			return c.reader.profile(ctx, rest)
		}},
		{"sync", "", "read them now", func(c *Control, ctx context.Context, _, _ string) (string, error) { return c.reader.sync(ctx) }},
		{"sources", "[name on or off, or music and a folder]", "where your music comes from", (*Control).sources},
		{"status", "", "what plays", on1(func(c *Control, _ string) (string, error) { return c.status(), nil })},
		{"window", "", "open the window, or bring the open one here", nil},
		{"version", "", "which Afloat this is", nil},
		{"updates", "[on or off]", "whether it looks for newer versions, and what came of it", (*Control).updates},
		{"quit", "", "end Afloat", nil},
	}
}

// Help lists the commands.
func Help() string {
	var b strings.Builder
	b.WriteString("afloat <command>\n\n")
	for _, c := range commands {
		name, _, _ := strings.Cut(c.names, " ")
		b.WriteString(strings.TrimRight(fmt.Sprintf("  %-9s %-41s %s", name, c.args, c.help), " ") + "\n")
	}
	b.WriteString("\nNumbers are those of the last list shown.")
	return b.String()
}

// Known says that word is a command.
func Known(word string) bool { _, ok := find(word); return ok }

func find(word string) (command, bool) {
	for _, c := range commands {
		if slices.Contains(strings.Fields(c.names), word) {
			return c, true
		}
	}
	return command{}, false
}

// Do runs one command, given in folder.
func (c *Control) Do(ctx context.Context, folder string, words []string) (string, error) {
	if len(words) == 0 {
		words = []string{"status"}
	}
	what, ok := find(words[0])
	if !ok || what.run == nil {
		return "", problem("Unknown command: " + words[0] + "\n\n" + Help())
	}
	answer, err := what.run(c, ctx, folder, strings.TrimSpace(strings.Join(words[1:], " ")))
	var plain problem
	var t *trouble
	if err != nil && !errors.As(err, &plain) && !errors.As(err, &t) {
		c.log.Info("a command failed", "command", words[0], "err", err)
	}
	return answer, err
}

// --- playing ---

func (c *Control) play(ctx context.Context, folder, what string) (string, error) {
	if what == "" {
		return c.step(ctx, c.Player.Play)
	}
	if n, ok := number(what); ok {
		if _, err := c.on(func() (string, error) {
			s := c.shown
			if len(s.queue) > 0 {
				if n > len(s.queue) || !c.Jump(c.Queue.Index(s.queue[n-1])) {
					return "", noNumber(n)
				}
				return "", nil
			}
			keys, i, of, err := c.numbered(n)
			if err == nil {
				c.PlayAll(keys, i, of)
			}
			return "", err
		}); err != nil {
			return "", err
		}
		return c.settled(ctx)
	}
	got, err := c.look(ctx, folder, what)
	if err != nil {
		return "", err
	}
	if _, err := c.on(func() (string, error) {
		keys := c.take(got)
		if len(keys) == 0 {
			return "", problem("Nothing found.")
		}
		if !got.whole {
			keys = keys[:1]
		}
		c.PlayAll(keys, 0, library.Origin{ID: got.list.ID, Name: library.Short(got.list.Title)})
		return "", nil
	}); err != nil {
		return "", err
	}
	return c.settled(ctx)
}

func (c *Control) step(ctx context.Context, f func()) (string, error) {
	if _, err := c.on(func() (string, error) {
		if c.Queue.Len() == 0 {
			return "", problem("The queue is empty.")
		}
		f()
		return "", nil
	}); err != nil {
		return "", err
	}
	return c.settled(ctx)
}

// settled answers with what plays, once it does.
func (c *Control) settled(ctx context.Context) (string, error) {
	ctx, stop := context.WithTimeout(ctx, settleWait)
	defer stop()
	for {
		waiting := false
		answer, err := c.on(func() (string, error) {
			waiting = c.Now().Waiting && ctx.Err() == nil
			if waiting {
				return "", nil
			}
			return c.status(), nil
		})
		if err != nil || !waiting {
			return answer, err
		}
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (c *Control) addLast(ctx context.Context, folder, what string) (string, error) {
	return c.add(ctx, folder, what, false)
}

func (c *Control) addNext(ctx context.Context, folder, what string) (string, error) {
	return c.add(ctx, folder, what, true)
}

func (c *Control) add(ctx context.Context, folder, what string, next bool) (string, error) {
	if what == "" {
		return "", problem("Add what? Words, an address, a file, a folder or a number.")
	}
	n, numbered := number(what)
	var got found
	if !numbered {
		var err error
		if got, err = c.look(ctx, folder, what); err != nil {
			return "", err
		}
	}
	return c.on(func() (string, error) {
		var keys []library.Key
		if numbered {
			if s := c.shown.queue; n <= len(s) {
				if i := c.Queue.Index(s[n-1]); i >= 0 {
					keys = []library.Key{c.Queue.At(i).Key}
				}
			} else if all, i, _, err := c.numbered(n); err == nil {
				keys = all[i : i+1]
			}
			if len(keys) == 0 {
				return "", noNumber(n)
			}
		} else if keys = c.take(got); !got.whole {
			keys = keys[:min(1, len(keys))]
		}
		if len(keys) == 0 {
			return "", problem("Nothing found.")
		}
		c.Player.Add(keys, next)
		if len(keys) > 1 {
			return fmt.Sprintf("Added %d songs.", len(keys)), nil
		}
		return "Added: " + name(c.Library.Place(keys[0])), nil
	})
}

// found is what words, an address or a path led to.
type found struct {
	list   library.List
	places []library.Place
	whole  bool // all of it was meant, not the best of it
	own    []library.Key
}

// look finds what the listener names. A song of the library that the words
// fit goes before what the sources find, and then they aren't asked.
func (c *Control) look(ctx context.Context, folder, what string) (found, error) {
	path, ok := asPath(folder, what)
	words := false
	if !ok {
		what, words = named(what)
		path, ok = what, filepath.IsAbs(what)
	}
	if ok {
		var known map[string]string
		if _, err := c.on(func() (string, error) { known = c.Library.Stamps(); return "", nil }); err != nil {
			return found{}, err
		}
		places, err := c.from.Files.Read(ctx, path, known)
		return found{places: places, whole: true}, told(err)
	}
	if _, ok := c.from.takes(what); ok {
		if opensAccount(what) {
			return found{}, errKey
		}
		l, places, err := c.from.Open(ctx, what)
		return found{list: l, places: places, whole: true}, err
	}
	if strings.Contains(what, "://") {
		if of := c.from.open(); of != "" {
			return found{}, problem("That address isn't one of " + of + ".")
		}
		return found{}, problem("No source that opens addresses is there and turned on.")
	}
	var own []library.Key
	if _, err := c.on(func() (string, error) { own = c.Library.Find(what); return "", nil }); err != nil {
		return found{}, err
	}
	if len(own) > 0 {
		return found{own: own}, nil
	}
	if !words {
		return found{}, notWords(what)
	}
	places, err := c.from.Search(ctx, what, nil)
	if len(places) > 0 {
		err = nil
	}
	return found{places: places}, err
}

// told has an error of reading files shown as it is.
func told(err error) error {
	if err == nil || errors.Is(err, context.Canceled) {
		return err
	}
	return problem(err.Error())
}

// asPath says that what names a file or a folder: it begins like a path, is a
// song's file by its name, or it is there.
func asPath(folder, what string) (string, bool) {
	if strings.Contains(what, "://") {
		return "", false
	}
	path := what
	if !filepath.IsAbs(path) {
		path = filepath.Join(folder, path)
	}
	first, _, _ := strings.Cut(filepath.ToSlash(what), "/")
	if first == "" || filepath.VolumeName(path) != "" && filepath.IsAbs(what) || first == "." || first == ".." || files.Song(what) {
		return path, what != ""
	}
	_, err := os.Stat(path)
	return path, what != "" && err == nil
}

// take puts what was found into the library: those that play whole first
// where the best is wanted.
func (c *Control) take(f found) []library.Key {
	keys := f.own
	if len(f.places) > 0 {
		keys = append(keys, c.Library.Put(f.places...)...)
		c.Changed()
		if slices.ContainsFunc(f.places, func(p library.Place) bool { return p.Unread }) {
			c.music.unread.now()
		}
	}
	if f.whole {
		return keys
	}
	var out []library.Key
	for _, k := range keys {
		if !slices.ContainsFunc(out, func(o library.Key) bool { return c.Library.Same(o, k) }) {
			out = append(out, k)
		}
	}
	slices.SortStableFunc(out, func(a, b library.Key) int {
		return cmp.Compare(rank(len(c.places(a, false)) > 0), rank(len(c.places(b, false)) > 0))
	})
	return out
}

func rank(first bool) int {
	if first {
		return 0
	}
	return 1
}

func (c *Control) seek(to string) (string, error) {
	now := c.Now()
	at, err := place3(to)
	if err != nil || c.Queue.Len() == 0 {
		return "", problem("Seek where? For example 1:30, +10 or -10.")
	}
	switch to[0] {
	case '+':
		at = now.Position + at
	case '-':
		at = now.Position - at
	}
	c.Player.Seek(at)
	return c.status(), nil
}

// place3 reads 90, 1:30 or 1:02:03, with a sign or without.
func place3(text string) (time.Duration, error) {
	text = strings.TrimLeft(text, "+-")
	var sum time.Duration
	parts := strings.Split(text, ":")
	for _, p := range parts {
		n, err := strconv.ParseUint(p, 10, 20)
		if err != nil || len(parts) > 3 {
			return 0, problem("no place")
		}
		sum = sum*60 + time.Duration(n)*time.Second
	}
	return sum, nil
}

// --- lists ---

func number(what string) (int, bool) {
	n, err := strconv.Atoi(what)
	return n, err == nil && n > 0 && len(what) < 6
}

func noNumber(n int) error {
	return problem(fmt.Sprintf("There is no %d in the last list.", n))
}

// numbered is the song with a number in the last list, among those that go
// on after it, and what they are.
func (c *Control) numbered(n int) ([]library.Key, int, library.Origin, error) {
	s := c.shown
	switch {
	case n <= len(s.lists):
		l, ok := c.Library.List(s.lists[n-1].ID)
		if !ok || len(l.Songs) == 0 {
			return nil, 0, library.Origin{}, problem("There is no song in that list.")
		}
		return l.Songs, 0, library.Origin{ID: l.ID, Name: library.Short(l.Title)}, nil
	case n > len(s.keys):
		return nil, 0, library.Origin{}, noNumber(n)
	case s.whole:
		return s.keys, n - 1, s.of, nil
	}
	return s.keys[n-1 : n], 0, library.Origin{}, nil
}

func (c *Control) queue(string) (string, error) {
	entries := c.Queue.Entries()
	c.shown = shown{}
	if len(entries) == 0 {
		return "The queue is empty.", nil
	}
	pos := max(0, c.Queue.Pos())
	var rows []string
	for i, e := range entries {
		c.shown.queue = append(c.shown.queue, e.ID)
		if i < pos-3 || i >= pos-3+shownRows {
			continue
		}
		mark := " "
		if i == pos {
			mark = "▸"
		}
		rows = append(rows, mark+c.row(i+1, e.Key))
	}
	return strings.Join(rows, "\n") + fmt.Sprintf("\n%d songs.", len(entries)), nil
}

func (c *Control) remove(what string) (string, error) {
	n, ok := number(what)
	if s := c.shown.queue; ok && n <= len(s) {
		if i := c.Queue.Index(s[n-1]); i >= 0 {
			k := c.Queue.At(i).Key
			if !c.Player.Remove(i) {
				return "", problem("The song that plays stays in the queue.")
			}
			return "Removed: " + name(c.Library.Place(k)), nil
		}
	}
	return "", problem("Remove which? Show the queue first and give a number of it.")
}

// show lists songs.
func (c *Control) show(title string, keys []library.Key, whole bool) string {
	c.shown = shown{keys: keys, whole: whole, of: library.Origin{Name: library.Short(title)}}
	if len(keys) == 0 {
		return title + ": nothing."
	}
	rows := []string{title}
	for i, k := range keys[:min(shownRows, len(keys))] {
		rows = append(rows, " "+c.row(i+1, k))
	}
	if n := len(keys) - shownRows; n > 0 {
		rows = append(rows, fmt.Sprintf(" and %d more.", n))
	}
	return strings.Join(rows, "\n")
}

func (c *Control) row(n int, k library.Key) string {
	p := c.Library.Place(k)
	row := fmt.Sprintf("%4d  %s", n, name(p))
	if p.Length > 0 {
		row += "  " + clock(p.Length)
	}
	if here, at := c.Library.Liked(k); here || len(at) > 0 {
		row += "  ♥"
	}
	return row + "  · " + c.whence(k)
}

// whence are a song's sources, and why it may not play.
func (c *Control) whence(k library.Key) string {
	var out []string
	if t := c.windows.toldSong(k); t.Lost != "" {
		return t.Lost
	}
	for _, o := range c.Library.Places(k) {
		if o.Source() == library.Name {
			continue
		}
		s := c.from.name(o.Source())
		switch p, from := c.Library.Place(o), c.source(o); {
		case from.Empty():
			s += " (not added)"
		case !from.On():
			s += " (off)"
		case p.Blocked:
			s += " (blocked)"
		case !p.Locked.IsZero():
			s += " (encrypted)"
		case p.Preview:
			s += " (excerpt)"
		}
		out = append(out, s)
	}
	if len(out) == 0 {
		return "not looked for yet"
	}
	return strings.Join(out, ", ")
}

func name(p library.Place) string {
	if p.Artist == "" {
		return p.Title
	}
	return p.Title + " – " + p.Artist
}

func clock(d time.Duration) string {
	s := int(math.Round(d.Seconds()))
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func (c *Control) search(ctx context.Context, folder, what string) (string, error) {
	if what == "" {
		return "", problem("Search for what?")
	}
	_, path := asPath(folder, what)
	to, words := named(what)
	if path || !words && (filepath.IsAbs(to) || strings.Contains(to, "://")) {
		got, err := c.look(ctx, folder, what)
		if err != nil {
			return "", err
		}
		return c.on(func() (string, error) {
			return c.show(cmp.Or(library.Short(got.list.Title), "Found"), c.take(got), true), nil
		})
	}
	var places []library.Place
	failed := notWords(what)
	if words {
		places, failed = c.from.Search(ctx, what, nil)
	}
	return c.on(func() (string, error) {
		own := c.Library.Find(what)
		if len(places) == 0 && len(own) == 0 && failed != nil {
			return "", failed
		}
		answer := c.show("Found", c.take(found{own: own[:min(10, len(own))], places: places}), false)
		if words && failed != nil {
			answer += "\n" + failed.Error()
		}
		return answer, nil
	})
}

func (c *Control) likes(what string) (string, error) {
	var keys []library.Key
	within := map[library.Key]bool{}
	for _, k := range c.Library.Find(what) {
		within[k] = true
	}
	for _, l := range c.Library.Likes() {
		if what == "" || slices.ContainsFunc(c.Library.Places(l.Key), func(o library.Key) bool { return within[o] }) {
			keys = append(keys, l.Key)
		}
	}
	answer := c.show("Likes", keys, true)
	if what == "" {
		c.shown.of.ID = "likes" // as the window calls them
	}
	return answer, nil
}

func (c *Control) lists(what string) (string, error) {
	if n, ok := number(what); ok {
		if n > len(c.shown.lists) {
			return "", noNumber(n)
		}
		l, _ := c.Library.List(c.shown.lists[n-1].ID)
		answer := c.show(l.Title, l.Songs, true)
		c.shown.of.ID = l.ID
		return answer, nil
	}
	lists := c.playlists()
	c.shown = shown{lists: lists}
	if len(lists) == 0 {
		return "No playlists yet.", nil
	}
	rows := []string{"Playlists"}
	for i, l := range lists {
		rows = append(rows, fmt.Sprintf(" %4d  %s  · %d songs", i+1, l.Title, len(l.Songs)))
	}
	return strings.Join(rows, "\n"), nil
}

func (c *Control) history(string) (string, error) {
	var keys []library.Key
	for _, h := range c.Library.History() {
		keys = append(keys, h.Key)
	}
	return c.show("Played", keys, false), nil
}

func (c *Control) like(what string, liked bool) (string, error) {
	var k library.Key
	if n, ok := number(what); ok {
		if s := c.shown.queue; n <= len(s) && c.Queue.Index(s[n-1]) >= 0 {
			k = c.Queue.At(c.Queue.Index(s[n-1])).Key
		} else if n <= len(c.shown.keys) {
			k = c.shown.keys[n-1]
		} else {
			return "", noNumber(n)
		}
	} else if e, ok := c.Queue.Current(); ok && what == "" {
		k = e.Key
	} else {
		return "", problem("Like which song? Give a number of the last list.")
	}
	c.Library.SetLiked(k, liked, time.Now())
	c.Asked()
	here, at := c.Library.Liked(k)
	switch {
	case liked:
		return "Liked: " + name(c.Library.Place(k)), nil
	case !here && len(at) > 0:
		return "Still liked in your " + c.from.account().Name + " profile: " + name(c.Library.Place(k)), nil
	}
	return "No longer liked: " + name(c.Library.Place(k)), nil
}

const noLooking = problem("Finding lyrics is turned off in the settings.")

// lyrics looks for the words of the song that plays, if its name may leave
// this computer. Turned off meanwhile, it asks nothing more.
func (c *Control) lyrics(ctx context.Context, folder, from string) (string, error) {
	its, stop := context.WithCancel(ctx)
	defer stop()
	c.on(func() (string, error) { c.looking[&its] = stop; return "", nil })
	defer c.on(func() (string, error) { delete(c.looking, &its); return "", nil })
	text, err := c.lookForWords(its, folder, from)
	if err != nil && its.Err() != nil && ctx.Err() == nil {
		return "", noLooking
	}
	return text, err
}

// findLyrics turns that on or off.
func (c *Control) findLyrics(on bool) {
	c.set.Sung = on
	if !on {
		for _, stop := range c.looking {
			stop()
		}
	}
}

func (c *Control) lookForWords(ctx context.Context, folder, from string) (string, error) {
	if from != "" {
		if !strings.Contains(from, "://") && !filepath.IsAbs(from) {
			from = filepath.Join(folder, from)
		}
		if err := c.takeWords(library.Key(""), from); err != nil {
			return "", err
		}
	}
	const stays = problem("This song's words aren't looked for: its name stays on this computer.")
	var song library.Place
	var known bool
	its, done := ctx, func() {}
	// What was kept of it needs no asking.
	var names []string
	var current library.Key
	c.on(func() (string, error) {
		if e, ok := c.Queue.Current(); ok && c.words.of != e.Key {
			current = e.Key
			for _, k := range c.Library.Places(e.Key) {
				names = append(names, string(k))
			}
		}
		return "", nil
	})
	if f, ok := c.from.Shelf.Get(names...); ok {
		c.on(func() (string, error) { c.foundWords(current, f); return "", nil })
	}
	// Turned off means that nothing about the song is asked, however its words are wanted.
	if _, err := c.on(func() (string, error) {
		if e, ok := c.Queue.Current(); ok && c.words.of != e.Key && !c.set.Sung {
			return "", noLooking
		}
		return "", nil
	}); err != nil {
		return "", err
	}
	asked := false
	for last := library.Key(""); ; { // its places that aren't sure to be public yet, one after another
		var at library.Place
		var unsure bool
		c.on(func() (string, error) {
			if e, ok := c.Queue.Current(); ok && c.words.of != e.Key {
				at, unsure = c.Library.Unsure(e.Key)
			}
			return "", nil
		})
		if !unsure || at.Key == last {
			break
		}
		last = at.Key
		got, err := c.from.Ask(ctx, at)
		if err != nil && source.KindOf(err) != source.Missing {
			return "", say(c.from.name(at.Key.Source()), err)
		}
		c.on(func() (string, error) { c.Library.Answered(at.Key, got); c.Changed(); return "", nil })
		asked = true
	}
	// One of SoundCloud's that is being opened just now may turn out to be
	// private by that: what was known of it can be old.
	for !asked {
		opens := false
		c.on(func() (string, error) {
			e, ok := c.Queue.Current()
			opens = ok && c.words.of != e.Key && c.opening() && slices.ContainsFunc(c.Library.Places(e.Key), func(k library.Key) bool { return k.Source() == library.SoundCloud })
			return "", nil
		})
		if !opens {
			break
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	if _, err := c.on(func() (string, error) {
		e, ok := c.Queue.Current()
		if !ok {
			return "", problem("Nothing in the queue.")
		}
		if known = c.words.of == e.Key; known {
			return "", nil
		}
		if !c.set.Sung {
			return "", noLooking
		}
		if song, ok = c.Library.Name(e.Key); !ok {
			return "", stays
		}
		song.Key = e.Key
		if song.Length <= 0 {
			song.Length = c.length
		}
		its, done = c.tells(ctx, e.Key)
		return "", nil
	}); err != nil {
		return "", err
	}
	defer c.on(func() (string, error) { done(); return "", nil })
	if !known && song.Length <= 0 {
		return "", problem("This song's length isn't known yet. Try again in a moment.")
	}
	if !known {
		found, err := c.from.Words(its, lyrics.Song{Title: song.Title, Artist: song.Artist, Recorded: song.Recorded, Length: song.Length})
		if err != nil && its.Err() != nil && ctx.Err() == nil {
			return "", stays
		} else if errors.Is(err, lyrics.ErrBusy) {
			return "", &trouble{"The lyrics' source asks us to wait. Try again later.", err}
		} else if err != nil {
			return "", &trouble{"The lyrics' source can't be reached.", err}
		}
		if err := c.from.Shelf.Keep(string(song.Key), found); err != nil {
			c.log.Info("words were not kept", "err", err)
		}
		if _, err := c.on(func() (string, error) { c.foundWords(song.Key, found); return "", nil }); err != nil {
			return "", err
		}
	}
	return c.on(func() (string, error) {
		now := c.Now()
		switch found := c.words.found; {
		case c.words.of != now.Song.Key:
			return "", problem("Another song plays by now.")
		case found.Kind == lyrics.None:
			return "No words found.", nil
		case found.Kind == lyrics.Instrumental:
			return "It has no words.", nil
		case found.Kind == lyrics.Plain:
			return name(now.Song) + "\n\n" + strings.TrimSpace(found.Text), nil
		default:
			lines, rows := lyrics.Lines(found.Text), []string{name(now.Song), ""}
			for i, l := range lines {
				mark := "  "
				if l.At <= now.Position && (i+1 == len(lines) || lines[i+1].At > now.Position) {
					mark = "▸ "
				}
				rows = append(rows, strings.TrimRight(mark+l.Text, " "))
			}
			return strings.Join(rows, "\n"), nil
		}
	})
}

// foundWords are a song's from here on, unless the listener gave it others
// while these were looked for.
func (c *Control) foundWords(song library.Key, found lyrics.Found) {
	if c.words.of != song {
		c.words = words{song, found}
	}
}

// takeWords makes the words in a file those of the song, or of the one that
// plays.
func (c *Control) takeWords(song library.Key, from string) error {
	if u, err := url.Parse(from); err == nil && u.Scheme == "file" {
		from = paths.FromAddress(u.Path)
	}
	if _, err := c.on(func() (string, error) {
		if e, ok := c.Queue.Current(); song == "" && ok {
			song = e.Key
		}
		return "", nil
	}); err != nil {
		return err
	}
	if song == "" {
		return problem("No song plays that these could be the words of.")
	}
	found, err := c.from.Shelf.Take(string(song), from)
	switch {
	case errors.Is(err, lyrics.ErrNotTimed):
		return problem("No words with times are in this file.")
	case errors.Is(err, lyrics.ErrWriting):
		return problem("The letters in this file can't be read. Save it as UTF-8 first.")
	case errors.Is(err, os.ErrNotExist):
		return problem("There is no such file.")
	case err != nil:
		return &trouble{"This file can't be taken over.", err}
	}
	c.on(func() (string, error) {
		c.words = words{song, found}
		if e, ok := c.Queue.Current(); ok && e.Key == song {
			c.windows.tellAllWords(song)
		}
		return "", nil
	})
	return nil
}

func (c *Control) split(string) (string, error) {
	now := c.Now()
	places := c.Library.Places(now.At)
	if len(places) < 2 {
		return "", problem("This song has only one place.")
	}
	// The place the listener chose keeps the others that aren't heard now.
	apart := now.At
	if apart == now.Song.Key {
		for _, k := range places {
			if k != now.Song.Key {
				c.Library.Split(k)
			}
		}
	} else {
		c.Library.Split(apart)
	}
	c.Asked()
	if apart != now.Song.Key { // what plays isn't the song that was chosen
		c.begin(0, c.paused, true, false)
	}
	return "Kept apart from now on.\n" + c.status(), nil
}

// --- settings ---

func (c *Control) keep() { c.unsaved.settings = true }

// on2 reads on, off or nothing, which turns it over.
func on2(what string, now bool) (bool, error) {
	switch what {
	case "on":
		return true, nil
	case "off":
		return false, nil
	case "":
		return !now, nil
	}
	return now, problem("on or off?")
}

func word(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

func (c *Control) shuffle(what string) (string, error) {
	on, err := on2(what, c.Queue.Shuffled())
	if err != nil {
		return "", err
	}
	c.SetShuffle(on)
	return "Shuffle is " + word(on) + ".", nil
}

func (c *Control) repeat(what string) (string, error) {
	r := (c.Queue.Repeat + 1) % 3
	if what != "" && r.UnmarshalText([]byte(what)) != nil {
		return "", problem("off, all or one?")
	}
	c.SetRepeat(r)
	return "Repeat is " + r.String() + ".", nil
}

func (c *Control) autoplayOn(what string) (string, error) {
	on, err := on2(what, c.Queue.Autoplay)
	if err != nil {
		return "", err
	}
	c.SetAutoplay(on)
	return "Autoplay is " + word(on) + ".", nil
}

// startsNow looks whether it starts at login: the desktop can change that too.
func (c *Control) startsNow() {
	if c.starts = ""; c.Login != nil {
		c.starts = word(c.Login.On())
	}
}

// --- the profile ---

// Private is told by SoundCloud's client of a song that any answer calls so.
// It counts before that answer is used, and is saved in a moment.
func (c *Control) Private(k library.Key) {
	c.on(func() (string, error) {
		if c.Library.Hide([]library.Key{k}) {
			c.hidden()
		}
		return "", nil
	})
}

const cantSave = "Your changes can't be saved right now: the disk may be full or read-only."

// unkept says that what was changed last couldn't be saved.
func (c *Control) unkept() bool { return c.trouble != nil && c.trouble() != nil }

// --- what plays ---

func (c *Control) status() string {
	s := c.Now()
	var rows []string
	if s.Song.Key == "" {
		rows = append(rows, "Nothing in the queue.")
	} else {
		sign := "❚❚"
		if s.Playing {
			sign = "▶"
		} else if s.Waiting {
			sign = "…"
		}
		length := ""
		if s.Length > 0 {
			length = " / " + clock(s.Length)
		}
		rows = append(rows, sign+" "+name(s.Song), fmt.Sprintf("  %s%s  · song %d of %d  · %s", clock(s.Position), length, c.Queue.Pos()+1, c.Queue.Len(), c.from.name(cmp.Or(s.At.Source(), library.File))))
	}
	if s.Note != "" {
		rows = append(rows, "  "+s.Note)
	}
	if why := c.signedIn().Why; why != "" {
		rows = append(rows, "  You are signed out: "+why+".")
	}
	if c.Note != "" {
		rows = append(rows, "  "+c.Note)
		c.Note = ""
	}
	if c.unkept() {
		rows = append(rows, "  "+cantSave)
	}
	return strings.Join(rows, "\n")
}
