package player

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"afloat/engine"
	"afloat/feedback"
	"afloat/library"
	"afloat/lyrics"
	"afloat/source"
	"afloat/titles"
)

// A window has one open line to the player. Both sides write JSON, one object
// a line. The player tells what is there, once as a whole and then whatever
// changes (message); the window asks for what the listener does (ask). A song is
// told before anything that names it.

// WindowLine is the version of what is said on the line.
const WindowLine = "23"

// message is what a window hears: one of these at a time.
type message struct {
	Songs    []toldSong     `json:"songs,omitempty"` // new ones, and those that changed
	Queue    *toldQueue     `json:"queue,omitempty"`
	Now      *toldNow       `json:"now,omitempty"`
	Likes    *[]library.Key `json:"likes,omitempty"` // newest first
	Lists    *[]toldList    `json:"lists,omitempty"`
	Played   *[]library.Key `json:"played,omitempty"` // each song once, the last first
	Opened   *toldOpened    `json:"opened,omitempty"`
	Found    *toldFound     `json:"found,omitempty"`
	People   *toldPeople    `json:"people,omitempty"`
	Words    *toldWords     `json:"words,omitempty"`
	Wave     *toldWave      `json:"wave,omitempty"`
	Cover    *toldCover     `json:"cover,omitempty"`
	Account  *toldAccount   `json:"account,omitempty"`
	Reading  *toldReading   `json:"reading,omitempty"`
	Feedback *toldFeedback  `json:"feedback,omitempty"`
	Sources  *[]toldSource  `json:"sources,omitempty"` // where the music comes from
	More     *toldMore      `json:"more,omitempty"`    // adding any other source
	Sounds   []string       `json:"sounds,omitempty"`  // how songs can sound
	Self     *toldSelf      `json:"self,omitempty"`    // which Afloat this is, and whether a newer one is ready
	Said     string         `json:"said,omitempty"`    // what became of a request
	Changed  *toldChange    `json:"changed,omitempty"` // what became of a change to a list, after the lists
	Offer    *toldOffer     `json:"offer,omitempty"`   // playlists of a file; empty: none any more
	Read     *toldRead      `json:"read,omitempty"`    // the profile, or why it wasn't
	Levels   [][3]float64   `json:"levels,omitempty"`  // low, middle and high of 0 to 1, 30 a second, of what is heard now
	Strokes  [][2]float64   `json:"strokes,omitempty"` // what is struck: in how many seconds it is heard; how hard, more than 0 the bass, less than 0 what lies above it
	Drop     *[2]float64    `json:"drop,omitempty"`    // with levels, where one is near: seconds from the last of them, less than 0 when it was before; how much it is one
	Front    *toldFront     `json:"front,omitempty"`   // the listener opened Afloat again: come to where they are
	Hide     bool           `json:"hide,omitempty"`    // the last window stays available in the tray
	Ended    bool           `json:"ended,omitempty"`   // this window or Afloat was ended
	Stays    bool           `json:"stays,omitempty"`   // it was closed, and isn't yet: what is said tells why
}

type toldSong struct {
	Key    library.Key `json:"key"`
	Title  string      `json:"title"`
	Artist string      `json:"artist,omitempty"`
	Length float64     `json:"length,omitempty"` // seconds, 0 when unknown
	Liked  bool        `json:"liked,omitempty"`
	// What only says which version of the song it is, where titles are shown clean.
	Version string `json:"version,omitempty"`
	Preview bool   `json:"preview,omitempty"` // only an excerpt of it is known anywhere
	By      string `json:"by,omitempty"`      // the list of its artist's songs, where that can be opened
	Away    bool   `json:"away,omitempty"`    // no source that is on has it
	Lost    string `json:"lost,omitempty"`    // it is known by name only, and why it doesn't play
}

// toldOffer is the question whether to take in what files hold.
type toldOffer struct {
	Text string `json:"text,omitempty"`
	Busy bool   `json:"busy,omitempty"` // the answer was yes, and it isn't done yet
}

type toldFront struct {
	Token string `json:"token,omitempty"` // with which the desktop lets a window have the keyboard
}

type toldQueue struct {
	At   int           `json:"at"`             // the one that plays, -1 for none
	IDs  []uint64      `json:"ids"`            // the entries': a song can be there twice
	Keys []library.Key `json:"keys"`           // their songs
	Why  []library.Why `json:"why"`            // each is there: 0 out of the list, 1 added by the listener, 2 that and it was its turn, 3 by itself
	From string        `json:"from,omitempty"` // the list, by its name
	Like library.Key   `json:"like,omitempty"` // or the single song that was started
	Here bool          `json:"here,omitempty"` // those that came by themselves are the listener's own files
	Back *string       `json:"back,omitempty"` // the list that was left, by its name; none: nil
}

type toldNow struct {
	Playing    bool    `json:"playing"`
	Waiting    bool    `json:"waiting"` // it wants to play and nothing is heard yet
	Position   float64 `json:"position"`
	Length     float64 `json:"length"`
	Note       string  `json:"note,omitempty"`
	Volume     int     `json:"volume"`           // 0 to 100, more once the listener has allowed it
	Louder     bool    `json:"louder,omitempty"` // they have
	Even       bool    `json:"even"`
	Shuffle    bool    `json:"shuffle"`
	Repeat     string  `json:"repeat"`
	Autoplay   bool    `json:"autoplay"`
	Profile    string  `json:"profile,omitempty"` // whose likes and lists are read
	Titles     bool    `json:"titles"`            // they are shown clean
	Sound      string  `json:"sound"`
	Starts     string  `json:"starts,omitempty"` // at login: on or off; "" where it can't
	Sung       bool    `json:"sung"`             // the line that is sung is shown while a song plays
	Background bool    `json:"background,omitempty"`
	Guess      bool    `json:"guess,omitempty"` // it plays from a place that was found for its name: that can be another song
}

// toldFeedback is what a window needs for a message to Afloat's makers.
type toldFeedback struct {
	feedback.Told
	Failed int    `json:"failed,omitempty"` // how many songs couldn't be played
	Name   string `json:"name,omitempty"`   // of the last of them, where that may leave this computer
}

type toldList struct {
	ID    string        `json:"id"`
	Title string        `json:"title"`
	Keys  []library.Key `json:"keys"`
	Kept  bool          `json:"kept,omitempty"`  // here, and can be let go
	Own   bool          `json:"own,omitempty"`   // the listener can change it
	Since int64         `json:"since,omitempty"` // when they did, in seconds
	Was   string        `json:"was,omitempty"`   // the ID it had before they did
}

type toldFound struct {
	For     string        `json:"for"`
	Keys    []library.Key `json:"keys"`
	Lists   []toldSet     `json:"lists,omitempty"`   // those keys that are lists
	Done    bool          `json:"done"`              // the sources have answered too; one that may be late can add to it
	Whole   bool          `json:"whole,omitempty"`   // an address or a folder: all of it, in its order
	Note    string        `json:"note,omitempty"`    // what could not be asked
	Profile string        `json:"profile,omitempty"` // it is somebody's page, whose likes and lists could be read
}

// toldPeople are those at SoundCloud who may be the listener. They have
// pictures, like songs.
type toldPeople struct {
	For    string       `json:"for"`
	People []toldPerson `json:"people"`
	Note   string       `json:"note,omitempty"` // why nobody is there
}

type toldPerson struct {
	Key   library.Key `json:"key"`
	Name  string      `json:"name"`
	Likes int         `json:"likes"`
	Lists int         `json:"lists"`
}

type toldWords struct {
	Key   library.Key `json:"key"`
	Lines []toldLine  `json:"lines"`
	Note  string      `json:"note,omitempty"`
	From  string      `json:"from,omitempty"` // whose words they are, where they aren't the listener's own
}

type toldLine struct {
	At   float64 `json:"at"` // seconds, -1 when it isn't known
	Text string  `json:"text"`
}

// toldWave is how loud a song is along its way, from 0 to 1, as SoundCloud
// draws it; none where nobody has drawn it.
type toldWave struct {
	Key    library.Key `json:"key"`
	Levels []float64   `json:"levels"`
}

type toldCover struct {
	Key  library.Key `json:"key"`
	Path string      `json:"path"` // "" for none
}

type toldRead struct {
	Text string `json:"text"`
	OK   bool   `json:"ok"`
}

// ask is what a window wants.
type ask struct {
	Do     string        `json:"do"`
	Keys   []library.Key `json:"keys"`
	ID     uint64        `json:"id"` // an entry of the queue
	N      float64       `json:"n"`
	On     bool          `json:"on"`
	Text   string        `json:"text"`
	List   string        `json:"list"`   // the ID of the list that keys are, if it has one, or of the one to change
	To     int           `json:"to"`     // a place in it
	Screen []string      `json:"screen"` // the variables that name the window's screen
	Values []string      `json:"values"` // of a sign-in, pasted; or what is written, and what that was before
}

const (
	windowFound = 60      // songs shown for words
	windowOwn   = 12      // of them from the library, before the sources'; the others come behind those
	windowBack  = 2048    // what may wait for a window that doesn't listen
	windowAsk   = 8 << 20 // bytes of one ask: every song of a large folder, by its path

	frontWait = 2 * time.Second // for a window that draws slowly; one that hangs doesn't come at all
)

// window is one that watches. All but the line belongs to the loop.
type window struct {
	out    chan message
	gone   context.CancelFunc
	here   context.Context // until it is gone
	gen    atomic.Uint64   // what the levels are of
	levels atomic.Bool     // it shows them
	calls  []chan struct{} // closed once it has come to the front
	hidden bool            // put away by the listener, still reachable by front
	nth    int             // it was opened as
	screen []string        // where it is; none: not known yet

	songs   map[library.Key]toldSong // as it knows them
	queue   uint64                   // the version it knows
	at      int
	changes uint64
	likes   []library.Key
	lists   []toldList
	played  []library.Key
	sets    map[string]set // lists it was told of that aren't the listener's, by ID
	now     toldNow
	account toldAccount
	reading toldReading
	back    toldFeedback
	sources []toldSource
	more    toldMore
	self    toldSelf
	then    time.Time                     // when that was so
	people  map[library.Key]library.Place // told last, with their pages and pictures
	offer   *offer                        // it was asked about
}

// A close supersedes pending requests to bring this window forward. The
// launcher must not open another one when the listener just closed it.
func (w *window) finishCalls() {
	for _, came := range w.calls {
		close(came)
	}
	w.calls = nil
}

func (w *window) say(t message) {
	select {
	case w.out <- t:
	default: // it doesn't listen any more
		w.gone()
	}
}

// sayAll is say to every window.
func (ws *windows) sayAll(t message) {
	for w := range ws.open {
		w.say(t)
	}
}

// tell is say with the songs that it names.
func (ws *windows) tell(w *window, t message, keys []library.Key) {
	ws.tellSongs(w, keys)
	w.say(t)
}

func (ws *windows) tellSongs(w *window, keys []library.Key) {
	if len(keys) > 20 {
		defer ws.holdHearts()()
	}
	var fresh []toldSong
	for _, k := range keys {
		if s := ws.toldSong(k); w.songs[k] != s {
			w.songs[k] = s
			fresh = append(fresh, s)
		}
	}
	for some := range slices.Chunk(fresh, 200) {
		w.say(message{Songs: some})
	}
}

// windows are those that are open, and what they are told.
type windows struct {
	*Control
	open     map[*window]bool
	opened   int                     // so many were
	titles   map[library.Key]cleaned // as they are shown
	bottled  *window                 // the one that shows the next bottle
	was      map[string]string       // the IDs that changed lists had
	unsaving bool                    // a change can't be saved, and is tried again
	hearts   map[library.Key]bool    // only while many songs are told, see holdHearts
	saving   bool                    // it is tried once more before Afloat ends
	warned   bool                    // the listener knows that ending now loses something
}

type cleaned struct{ from, artist, title, version string }

// clean is a title as it is shown, worked out once.
func (ws *windows) clean(p library.Place) (title, version string) {
	was, ok := ws.titles[p.Key]
	if !ok || was.from != p.Title || was.artist != p.Artist {
		was = cleaned{from: p.Title, artist: p.Artist}
		was.title, was.version = titles.Clean(p.Title, p.Artist)
		if ws.titles == nil {
			ws.titles = map[library.Key]cleaned{}
		}
		ws.titles[p.Key] = was
	}
	return was.title, was.version
}

// holdHearts has many songs told without looking through the likes for each,
// until what it returns is called. Meanwhile the library must not change.
func (ws *windows) holdHearts() (let func()) {
	if ws.hearts != nil { // somebody holds them already
		return func() {}
	}
	ws.hearts = ws.Library.Hearts()
	return func() { ws.hearts = nil }
}

func (ws *windows) liked(k library.Key) bool {
	if ws.hearts != nil {
		return ws.hearts[k]
	}
	here, at := ws.Library.Liked(k)
	return here || len(at) > 0
}

func (ws *windows) toldSong(k library.Key) toldSong {
	p := ws.Library.Place(k)
	title, version := p.Title, ""
	if ws.set.Titles {
		title, version = ws.clean(p)
	}
	t := toldSong{k, title, p.Artist, math.Round(p.Length.Seconds()), ws.liked(k), version, p.Preview && !ws.Library.Place(ws.Library.PlayAt(k)).Whole(), ws.from.artistOf(p).ID,
		!slices.ContainsFunc(ws.Library.Places(k), ws.here), ""}
	if name, ok := ws.nameOnly(k); ok && t.Away && k.Source() == library.Name && len(ws.Library.Places(k)) == 1 {
		switch t.Away = false; {
		case !name.Public:
			t.Lost = "a file that isn't here"
		case !name.Sought.IsZero():
			t.Lost = "not found"
		}
	} else if !t.Away {
		t.Lost = ws.refused(k)
	}
	return t
}

// refused says why no source that is on plays a song it has.
func (ws *windows) refused(k library.Key) (why string) {
	for _, o := range ws.Library.Places(k) {
		switch p := ws.Library.Place(o); {
		case o.Source() == library.Name || !ws.here(o):
		case p.Blocked:
			why = "blocked by " + ws.from.name(o.Source())
		case !p.Locked.IsZero():
			why = cmp.Or(why, "only for "+ws.from.name(o.Source())+"'s own player")
		default:
			return ""
		}
	}
	return why
}

// EndTurn is the player's, and tells every window what has changed.
func (c *Control) EndTurn() {
	c.Player.EndTurn()
	c.windows.watchAll()
}

func (ws *windows) watchAll() {
	for w := range ws.open {
		ws.watch(w, false)
	}
}

func (ws *windows) watch(w *window, all bool) {
	if v := ws.Queue.Version(); all || v != w.queue || ws.Queue.Pos() != w.at {
		w.queue, w.at = v, ws.Queue.Pos()
		q := toldQueue{At: w.at, IDs: []uint64{}, Keys: []library.Key{}, Why: []library.Why{}, From: ws.Queue.Origin().Name}
		for _, e := range ws.Queue.Entries() {
			q.IDs, q.Keys, q.Why = append(q.IDs, e.ID), append(q.Keys, e.Key), append(q.Why, e.Why)
		}
		if one := ws.Queue.Since(library.Chosen); ws.Queue.Origin().One && len(one) > 0 {
			q.Like = one[0]
		}
		if came := ws.Queue.Since(library.Similar); len(came) > 0 {
			q.Here = came[len(came)-1].Source() == library.File
		}
		if left := ws.Queue.Away(); left != nil {
			q.Back = &left.Name
		}
		ws.tell(w, message{Queue: &q}, q.Keys)
	}
	if all || ws.changes != w.changes {
		w.changes = ws.changes
		ws.watchLibrary(w, all)
	}
	if all {
		var sounds []string
		for _, p := range engine.Presets() {
			sounds = append(sounds, p.Name)
		}
		w.say(message{Sounds: sounds})
	}
	if t := ws.door.told(); all || t != w.account {
		w.account = t
		w.say(message{Account: &t})
	}
	if t := ws.reader.told(); all || t != w.reading {
		w.reading = t
		w.say(message{Reading: &t})
	}
	if t := ws.toldSources(); all || !slices.Equal(t, w.sources) {
		w.sources = t
		w.say(message{Sources: &t})
	}
	if t := ws.toldFeedback(w); ws.Feedback != nil && (all || t != w.back) {
		w.back = t
		w.say(message{Feedback: &t})
	}
	if t := ws.shelf.told(); all || t != w.more {
		w.more = t
		w.say(message{More: &t})
	}
	if t := ws.toldSelf(); all || t != w.self {
		w.self = t
		w.say(message{Self: &t})
	}
	if ws.Note != "" { // of the start: that something was set aside, say
		w.say(message{Said: ws.Note})
		ws.Note = ""
	}
	s := ws.Now()
	if !ws.unkept() {
		ws.warned = false
	} else if s.Note == "" {
		s.Note = cantSave
	}
	w.gen.Store(ws.gen)
	of, _ := ws.account()
	if tool, ok := ws.waitsForTool(); ok && s.Waiting && s.Note == "" {
		s.Note = "Fetching " + tool + ", which this song needs…"
	}
	volume, louder := ws.loud.now()
	now := toldNow{s.Playing, s.Waiting, s.Position.Seconds(), s.Length.Seconds(), s.Note, volume, louder, ws.set.Even, ws.Queue.Shuffled(), ws.Queue.Repeat.String(), ws.Queue.Autoplay, of.Name, ws.set.Titles, ws.set.Sound, ws.starts, ws.set.Sung, ws.set.Background, s.At != s.Song.Key && ws.Library.FoundFor(s.At)}
	// Where the song is it knows by itself, as long as that goes on evenly.
	expected := w.now
	if expected.Playing {
		expected.Position += time.Since(w.then).Seconds()
	}
	if math.Abs(now.Position-expected.Position) < .15 {
		expected.Position = now.Position
	}
	if all || now != expected {
		w.now, w.then = now, time.Now()
		w.say(message{Now: &now})
	}
}

func (ws *windows) toldFeedback(w *window) (t toldFeedback) {
	if ws.Feedback == nil {
		return t
	}
	t = toldFeedback{Told: ws.Feedback.Told(), Failed: ws.unplayable.n}
	if !ws.open[ws.bottled] {
		ws.bottled = w
	}
	if ws.bottled != w { // one bottle, however many windows
		t.Due = ""
	}
	if p, ok := ws.Library.Name(ws.unplayable.k); ok && t.Failed > 0 && !ws.unplayable.denied && p.Key.Source() != library.Name { // a name out of a file may only be looked for
		t.Name = "\u201c" + library.Short(p.Title) + "\u201d"
		if p.Artist != "" {
			t.Name += " by " + library.Short(p.Artist)
		}
	}
	return t
}

// windowFeedback does what a window asks of it.
func (ws *windows) windowFeedback(ctx context.Context, a ask) {
	switch b := ws.Feedback; {
	case b == nil:
	case a.Do == "send":
		b.Send(ctx, a.Text)
	case a.Do == "floated":
		b.Floated(a.Text)
	case a.Do == "clicked":
		b.Clicked(a.Text)
	}
}

// watchLibrary tells what is new in the library.
func (ws *windows) watchLibrary(w *window, all bool) {
	defer ws.holdHearts()()
	var known []library.Key // what it knows may have another name now
	for k, s := range w.songs {
		if ws.toldSong(k) != s {
			known = append(known, k)
		}
	}
	slices.Sort(known)
	ws.tellSongs(w, known)
	likes := []library.Key{}
	for _, l := range ws.Library.Likes() {
		likes = append(likes, l.Key)
	}
	if all || !slices.Equal(likes, w.likes) {
		w.likes = likes
		ws.tell(w, message{Likes: &likes}, likes)
	}
	lists := []toldList{}
	var keys []library.Key
	for _, l := range ws.playlists() {
		t := toldList{ID: l.ID, Title: l.Title, Keys: append([]library.Key{}, l.Songs...), Kept: ws.Library.Kept(l.ID), Own: ws.Library.Own(l.ID)}
		if t.Own {
			t.Since, t.Was = l.Fetched.Unix(), ws.was[l.ID]
		}
		lists = append(lists, t)
		keys = append(keys, l.Songs...)
	}
	if all || !slices.EqualFunc(lists, w.lists, func(a, b toldList) bool {
		return a.ID == b.ID && a.Title == b.Title && a.Kept == b.Kept && a.Own == b.Own && a.Since == b.Since && a.Was == b.Was && slices.Equal(a.Keys, b.Keys)
	}) {
		w.lists = lists
		ws.tell(w, message{Lists: &lists}, keys)
	}
	if played := ws.Library.Recent(recentSongs); all || !slices.Equal(played, w.played) {
		w.played = played
		ws.tell(w, message{Played: &played}, played)
	}
}

// heard is what a window sends. What it said before it went, that it was closed
// say, is still read where the player was held up meanwhile and only learned
// by its own answer that the window is gone.
type heard struct {
	net.Conn
	afloat context.Context
	last   bool
}

func (h *heard) Read(b []byte) (int, error) {
	n, err := h.Conn.Read(b)
	if n > 0 || h.last || h.afloat.Err() != nil || !errors.Is(err, os.ErrDeadlineExceeded) {
		return n, err
	}
	h.last = true
	h.Conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
	return h.Conn.Read(b)
}

// serve serves a window until it leaves or ctx ends. cover finds a song's
// picture, levels are the engine's.
func (ws *windows) serve(ctx context.Context, conn net.Conn, cover func(context.Context, []library.Place) (string, error), levels func(gen uint64, after uint32) engine.PrintLevels) {
	afloat := ctx
	ctx, gone := context.WithCancel(ctx)
	defer conn.Close() // after the last line
	var all sync.WaitGroup
	defer all.Wait()
	defer gone()
	w := &window{out: make(chan message, windowBack), gone: gone, here: ctx, songs: map[library.Key]toldSong{}}
	if _, err := ws.on(func() (string, error) {
		if ws.open == nil {
			ws.open = map[*window]bool{}
		}
		ws.open[w] = true
		ws.opened++
		w.nth = ws.opened
		ws.startsNow()
		ws.seekPrograms()
		ws.watch(w, true)
		return "", nil
	}); err != nil {
		return
	}
	defer ws.on(func() (string, error) {
		delete(ws.open, w)
		return "", nil
	})
	defer context.AfterFunc(ctx, func() {
		conn.SetReadDeadline(time.Now())
		conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
	})()
	all.Go(func() { defer gone(); w.write(ctx, afloat, conn, levels) })
	wanted := &stack{latest: new(sync.Map), more: make(chan struct{}, 1)}
	fetch := wanted
	if ws.OnDisk != nil { // what is here doesn't wait behind what has to come
		fetch = &stack{latest: wanted.latest, more: make(chan struct{}, 1)}
		for range 4 { // a folder that no longer answers holds one up, not all
			all.Go(func() { ws.coversHere(ctx, w, wanted, fetch) })
		}
	}
	for range 4 {
		all.Go(func() { ws.covers(ctx, w, fetch, cover) })
	}
	// Of these only the last one asked for is wanted.
	latest := func() func(func(context.Context)) {
		stop := func() {}
		return func(f func(context.Context)) {
			stop()
			var its context.Context
			its, stop = context.WithCancel(ctx)
			all.Go(func() { f(its) })
		}
	}
	search, words, wave, people, profile, open, choose := latest(), latest(), latest(), latest(), latest(), latest(), latest()
	in := bufio.NewScanner(&heard{Conn: conn, afloat: afloat})
	in.Buffer(nil, windowAsk)
	for in.Scan() {
		if len(bytes.TrimSpace(in.Bytes())) == 0 { // so the end of the line that opened it comes too
			continue
		}
		var a ask
		if json.Unmarshal(in.Bytes(), &a) != nil {
			return
		}
		switch a.Do {
		case "cover":
			wanted.put(a.Keys)
		case "search":
			search(func(ctx context.Context) { ws.windowSearch(ctx, w, a.Text) })
		case "open": // a list, by its ID
			open(func(ctx context.Context) { ws.windowOpen(ctx, w, a.Text) })
		case "words":
			words(func(ctx context.Context) { ws.windowWords(ctx, w) })
		case "sung":
			if _, err := ws.on(func() (string, error) { ws.windowDo(w, a); return "", nil }); err != nil {
				return
			}
			if a.On { // the song that plays was told to have none
				words(func(ctx context.Context) { ws.windowWords(ctx, w) })
			}
		case "file": // text is one with the words of the song that plays; none: the listener chooses one
			choose(func(ctx context.Context) { ws.windowFile(ctx, w, a.Text) })
		case "lists": // values are files with playlists; none: the listener chooses one
			choose(func(ctx context.Context) { ws.windowLists(ctx, w, a.Values) })
		case "take": // what was offered, or not
			all.Go(func() { ws.windowTake(ctx, w, a.On) })
		case "wave":
			if len(a.Keys) == 1 {
				wave(func(ctx context.Context) { ws.windowWave(ctx, w, a.Keys[0]) })
			}
		case "people":
			people(func(ctx context.Context) { ws.windowPeople(ctx, w, a.Text) })
		case "folder": // a path, or the listener chooses one
			n := ws.folders.asked.Add(1)
			choose(func(ctx context.Context) { ws.music.windowFolder(ctx, w, a, n) })
		case "usualfolder": // no picker, so don't cancel a file or playlist dialog
			n := ws.folders.asked.Add(1)
			all.Go(func() { ws.music.windowFolder(ctx, w, a, n) })
		case "source", "tool":
			all.Go(func() {
				var note string
				var err error
				switch a.Do {
				case "source":
					note, err = ws.turn(library.Source(a.Text), a.On)
				case "tool":
					note, err = ws.keepTool(a.On)
				}
				if err != nil {
					note = err.Error()
				}
				ws.on(func() (string, error) { w.say(message{Said: note}); return "", nil })
			})
		case "send", "floated", "clicked": // text is what is written, or which bottle it was
			if _, err := ws.on(func() (string, error) { ws.windowFeedback(afloat, a); return "", nil }); err != nil { // it is sent without the window, too
				return
			}
		case "addsource": // the source text, that Afloat knows by name
			ws.shelf.startAdding(library.Source(a.Text))
		case "removesource":
			ws.shelf.startRemoving(library.Source(a.Text))
		case "another": // any other one, from the address or the file text; none: the listener chooses a file
			choose(func(ctx context.Context) { ws.shelf.windowAdd(ctx, a.Text) })
		case "anotheryes": // whether that is meant, once it is said whose it is
			ws.shelf.windowAnswer(a.On)
		case "make", "putin", "rename", "takeout", "shift", "discard", "undo": // a list of the listener's own
			if err := ws.windowChange(ctx, w, a, all.Go); err != nil {
				return
			}
		case "server": // values are its address, a name and the password; on: also without encryption
			if len(a.Values) == 3 {
				ws.home.connect(ctx, a.Values[0], a.Values[1], a.Values[2], a.On, all.Go)
			}
		case "serverstop":
			ws.home.stop()
		case "serveroff":
			note, err := ws.home.leave()
			if err != nil {
				note = err.Error()
			}
			ws.on(func() (string, error) { w.say(message{Said: note}); return "", nil })
		case "signin", "signinyes", "signinstop", "signout":
			all.Go(func() { ws.door.windowSign(w, a) })
		case "profile": // somebody's of those told, or an address
			n := ws.profiles.asked.Add(1)
			profile(func(ctx context.Context) {
				if len(a.Keys) == 1 {
					ws.on(func() (string, error) { a.Text = w.people[a.Keys[0]].Address; return "", nil })
				}
				text, err := ws.reader.chooseProfile(ctx, cmp.Or(a.Text, "/"), n)
				if err != nil {
					text = err.Error()
				}
				ws.on(func() (string, error) {
					if ctx.Err() != nil {
						return "", nil
					}
					// If another client changed the profile, this window
					// still needs the reply that ends its wait.
					reply := toldRead{text, err == nil}
					if n < ws.profiles.chosen {
						reply = toldRead{}
					}
					w.say(message{Read: &reply})
					return "", nil
				})
			})
		default:
			if _, err := ws.on(func() (string, error) { ws.windowDo(w, a); return "", nil }); err != nil {
				return
			}
		}
	}
}

// front has the window that was opened last on that screen come to where the
// listener is, and says whether one did.
func (ws *windows) front(ctx context.Context, screen []string, token string) bool {
	var last *window
	came := make(chan struct{})
	ws.on(func() (string, error) {
		for w := range ws.open {
			if sameScreen(w.screen, screen) && (last == nil || w.nth > last.nth) {
				last = w
			}
		}
		if last != nil {
			last.calls = append(last.calls, came)
			last.say(message{Front: &toldFront{token}})
		}
		return "", nil
	})
	if last == nil {
		return false
	}
	ctx, stop := context.WithTimeout(ctx, frontWait)
	defer stop()
	select {
	case <-came:
		return true
	case <-ctx.Done():
		ws.on(func() (string, error) { // what it says later is no answer to the next call
			last.calls = slices.DeleteFunc(last.calls, func(o chan struct{}) bool { return o == came })
			return "", nil
		})
		return false
	}
}

// sameScreen compares what a window and whoever asks for one say of theirs.
func sameScreen(a, b []string) bool {
	of := func(screen []string, name string) string {
		for _, v := range screen {
			if n, value, _ := strings.Cut(v, "="); n == name {
				return value
			}
		}
		return ""
	}
	for _, name := range []string{"WAYLAND_DISPLAY", "DISPLAY"} { // a program under Wayland may know only the second
		if x, y := of(a, name), of(b, name); x != "" && y != "" {
			return x == y
		}
	}
	return runtime.GOOS == "windows" // where whoever is signed in has one
}

// write writes what is said to the window, and the levels while it plays. The
// last line is that Afloat ends.
func (w *window) write(ctx, afloat context.Context, conn net.Conn, levels func(uint64, uint32) engine.PrintLevels) {
	out := bufio.NewWriter(conn)
	enc := json.NewEncoder(out)
	beat := time.NewTicker(time.Second / 30)
	beat.Stop()
	defer beat.Stop()
	var last uint32
	var struck int64 // where the last stroke was that it was told
	for {
		var t message
		select {
		case <-ctx.Done():
			conn.SetWriteDeadline(time.Now().Add(200 * time.Millisecond)) // the last one may be long over
			if afloat.Err() != nil && enc.Encode(message{Ended: true}) == nil {
				out.Flush()
			}
			return
		case t = <-w.out:
			if t.Now != nil && t.Now.Playing {
				beat.Reset(time.Second / 30)
			} else if t.Now != nil {
				beat.Stop()
			}
		case <-beat.C:
			if !w.levels.Load() {
				continue
			}
			l := levels(w.gen.Load(), last)
			if l.Count > 0 && uint32(l.Frames[0]>>32) <= last { // another song, or a jump back
				struck = 0
			}
			for _, f := range l.Frames[:l.Count] {
				last = uint32(f >> 32)
				t.Levels = append(t.Levels, [3]float64{part(f >> 16), part(f >> 8), part(f)})
			}
			newest := struck
			for _, s := range l.Strokes[:l.Struck] {
				if s.At > struck {
					t.Strokes = append(t.Strokes, [2]float64{math.Round(s.In*1000) / 1000, math.Round(s.Hard*100) / 100})
					newest = max(newest, s.At)
				}
			}
			struck = newest
			if t.Levels == nil && t.Strokes == nil {
				continue
			}
			if t.Levels != nil && l.Hard > 0 {
				t.Drop = &[2]float64{math.Round(l.ToDrop*1000) / 1000, l.Hard}
			}
		}
		if ctx.Err() == nil {
			conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		}
		err := enc.Encode(t)
		if err == nil && len(w.out) == 0 {
			err = out.Flush()
		}
		if err != nil {
			return
		}
	}
}

func part(level uint64) float64 { return math.Round(float64(level&255)/255*1000) / 1000 }

// stack is what is wanted, the last first: it is the one being looked at. Of
// those asked for at once the first is the first.
type stack struct {
	latest *sync.Map // key to ask number, shared by this window's disk and fetch workers
	mu     sync.Mutex
	items  []wantedCover // by when they were asked for, the next one last
	asks   int
	more   chan struct{}
}

type wantedCover struct {
	key library.Key
	ask int // the higher, the sooner it is wanted
}

const mostWanted = 10000

func (s *stack) put(keys []library.Key) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range slices.Backward(keys) {
		s.asks++
		s.latest.Store(k, s.asks)
		s.items = append(s.items, wantedCover{key: k, ask: s.asks})
	}
	s.added()
}

// pass takes on what another stack gave out, where it lay in that one.
func (s *stack) pass(c wantedCover) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, _ := slices.BinarySearchFunc(s.items, c.ask, func(o wantedCover, ask int) int { return o.ask - ask })
	s.items = slices.Insert(s.items, i, c)
	s.added()
}

func (s *stack) added() {
	if over := len(s.items) - mostWanted; over > 0 {
		for _, c := range s.items[:over] {
			s.latest.CompareAndDelete(c.key, c.ask)
		}
		s.items = slices.Delete(s.items, 0, over)
	}
	s.wake()
}

func (s *stack) wake() {
	if len(s.items) > 0 {
		select {
		case s.more <- struct{}{}:
		default:
		}
	}
}

func (s *stack) take(ctx context.Context) (wantedCover, bool) {
	for {
		select {
		case <-ctx.Done():
			return wantedCover{}, false
		case <-s.more:
		}
		s.mu.Lock()
		n := len(s.items)
		if n == 0 {
			s.mu.Unlock()
			continue
		}
		c := s.items[n-1]
		s.items = slices.Delete(s.items, n-1, n)
		s.wake()
		s.mu.Unlock()
		return c, true
	}
}

type coverAt struct {
	path string
	here bool // or it has to come from outside
}

// A drive that doesn't answer holds up a song's cover for so long.
const (
	coverSeen = 5 * time.Second
	coverMade = 2 * time.Minute // longer than fetching one takes, also where it waits for others
)

// coversHere answers what needs nothing fetched and passes the rest on.
func (ws *windows) coversHere(ctx context.Context, w *window, wanted, fetch *stack) {
	for {
		c, ok := wanted.take(ctx)
		if !ok {
			return
		}
		places, err := ws.placesOf(w, c.key)
		if err != nil {
			return
		}
		at := coverAt{"", true}
		if len(places) > 0 {
			got, ok := soon(ctx, coverSeen, func() coverAt {
				path, here := ws.OnDisk(places)
				return coverAt{path, here}
			})
			if ok {
				at = got
			}
		}
		if ctx.Err() != nil {
			return
		}
		if !at.here {
			fetch.pass(c)
			continue
		}
		ws.tellCover(w, wanted, c, at.path)
	}
}

func (ws *windows) covers(ctx context.Context, w *window, wanted *stack, cover func(context.Context, []library.Place) (string, error)) {
	for {
		c, ok := wanted.take(ctx)
		if !ok {
			return
		}
		places, err := ws.placesOf(w, c.key)
		if err != nil {
			return
		}
		path := ""
		if len(places) > 0 {
			path, _ = soon(ctx, coverMade, func() string {
				path, _ := cover(ctx, places)
				return path
			})
		}
		if ctx.Err() != nil {
			return
		}
		ws.tellCover(w, wanted, c, path)
	}
}

// A second request can finish first, even on a different stack.
func (ws *windows) tellCover(w *window, wanted *stack, c wantedCover, path string) {
	ws.on(func() (string, error) {
		if wanted.latest.CompareAndDelete(c.key, c.ask) {
			w.say(message{Cover: &toldCover{c.key, path}})
		}
		return "", nil
	})
}

// placesOf finds where what is wanted lies now: it may have changed while it waited.
func (ws *windows) placesOf(w *window, k library.Key) (places []library.Place, err error) {
	_, err = ws.on(func() (string, error) {
		if p, ok := w.people[k]; ok {
			places = append(places, p)
		} else if id, ok := strings.CutPrefix(string(k), listKey); ok {
			places = ws.pictured(w, id)
		} else if ws.Library.Has(k) {
			for _, o := range ws.Library.Places(k) {
				places = append(places, ws.Library.Place(o))
			}
		}
		return "", nil
	})
	return places, err
}

const lastSave = 2 * time.Second // the window waits five for its answer

// holds keeps Afloat from ending with its last window while nothing can be
// saved: what was changed would be lost. It is tried once more, and then the
// listener is told. Whoever closes it again means it, and one that is gone
// by then can't be told: nobody could end the music otherwise.
func (ws *windows) holds(w *window) bool {
	if ws.saving {
		return true
	}
	if ws.warned || ws.Saved == nil || !ws.unkept() || w.here.Err() != nil {
		return false
	}
	ws.saving = true
	go func() {
		err, ok := soon(ws.ctx, lastSave, ws.Saved)
		ws.on(func() (string, error) {
			ws.saving = false
			if ok && err == nil || w.here.Err() != nil {
				if ws.Quit != nil {
					ws.Quit()
				}
				return "", nil
			}
			ws.warned = true
			w.hidden = false
			w.say(message{Stays: true, Said: "Your last changes can't be saved: the disk may be full or read-only. Close Afloat again to end it without them."})
			return "", nil
		})
	}()
	return true
}

// windowDo does what needs nothing from outside.
func (ws *windows) windowDo(w *window, a ask) {
	if math.IsNaN(a.N) || math.Abs(a.N) > 1e6 {
		return
	}
	entry := func() int { return ws.Queue.Index(a.ID) }
	switch a.Do {
	case "background":
		ws.set.Background = a.On
		ws.keep()
	case "shown":
		w.hidden = false
	case "close":
		w.finishCalls()
		// Decide in the same order as setting changes, even for two closes
		// before either socket disconnects. Losing a socket never quits.
		for other := range ws.open {
			if other != w && !other.hidden {
				delete(ws.open, w)
				w.say(message{Ended: true})
				return
			}
		}
		if ws.set.Background {
			w.hidden = true
			w.levels.Store(false)
			w.say(message{Hide: true})
			return
		}
		fallthrough
	case "quit":
		for other := range ws.open {
			other.finishCalls()
		}
		if !ws.holds(w) && ws.Quit != nil {
			ws.Quit()
		}
	case "here":
		w.screen = Screen(a.Screen)
	case "front":
		w.finishCalls()
	case "levels": // only while something moves with them
		w.levels.Store(a.On && !w.hidden) // the initial levels request may arrive after close
	case "toggle":
		if ws.Queue.Len() > 0 {
			ws.Toggle()
		}
	case "next":
		if ws.Queue.Len() > 0 {
			ws.Next()
		}
	case "previous":
		if ws.Queue.Len() > 0 {
			ws.Previous()
		}
	case "seek": // n seconds from the start
		ws.Seek(time.Duration(a.N * float64(time.Second)))
	case "volume":
		ws.loud.setVolume(int(min(1000, max(0, a.N))))
	case "louder": // than what is safe for ears
		ws.loud.allow()
	case "even":
		ws.loud.setEven(a.On)
	case "titles":
		ws.set.Titles = a.On
		ws.changes++ // every song may have another name now
		ws.keep()
	case "sound":
		ws.loud.sound(a.Text)
	case "starts":
		if ws.Login != nil {
			if err := ws.Login.Set(a.On); err != nil {
				ws.log.Error("start at login was not changed", "err", err)
				w.say(message{Said: "That couldn't be changed: the folder for it can't be written."})
			}
			ws.startsNow()
		}
	case "updates":
		ws.keepUpToDate(a.On)
	case "sung":
		ws.findLyrics(a.On)
		ws.keep()
	case "shuffle":
		ws.SetShuffle(a.On)
	case "autoplay":
		ws.SetAutoplay(a.On)
	case "repeat": // off, all or one
		var r library.Repeat
		if r.UnmarshalText([]byte(a.Text)) == nil {
			ws.SetRepeat(r)
		}
	case "play": // these, from the one at n, out of what text says
		ws.PlayAll(a.Keys, int(a.N), library.Origin{ID: library.Short(a.List), Name: library.Short(a.Text)})
	case "back": // to the list that was left
		ws.Back()
	case "playnow": // this one, and then what was added and songs like it
		if len(a.Keys) == 1 {
			ws.PlayNow(a.Keys[0])
		}
	case "point": // the hand rests on the first, and the others are near it
		if len(a.Keys) > 0 && !w.hidden {
			ws.Point(a.Keys[0], a.Keys[1:]...)
		}
	case "add": // ahead of all others, behind those added before
		ws.Add(a.Keys, true)
	case "jump":
		if i := entry(); i >= 0 {
			ws.Jump(i)
		}
	case "remove":
		if i := entry(); i >= 0 {
			ws.Remove(i)
		}
	case "wrong": // it isn't the song of that name
		if s := ws.Now(); s.At != s.Song.Key && ws.Library.FoundFor(s.At) {
			ws.split("")
		}
	case "keep": // the list with the ID text
		ws.windowKeep(w, a.Text, a.On)
	case "like":
		var account library.Source // that holds the like, which is its own
		for _, k := range a.Keys {
			if ws.Library.Has(k) {
				ws.Library.SetLiked(k, a.On, time.Now())
				if _, at := ws.Library.Liked(k); !a.On && len(at) > 0 {
					account = at[0]
				}
			}
		}
		if account != "" {
			w.say(message{Said: ws.from.likeStays(account)})
		}
		ws.Asked()
	case "find": // in the library and the queue only: nothing goes out
		keys := ws.windowFind(a.Text)
		f := toldFound{For: a.Text, Keys: keys[:min(windowFound, len(keys))]}
		w.among(&f, 0, ws.listsNamed(a.Text), nil)
		ws.windowFound(w, f)
	}
}

func (ws *windows) windowFound(w *window, f toldFound) {
	if f.Keys == nil {
		f.Keys = []library.Key{}
	}
	ws.tell(w, message{Found: &f}, slices.DeleteFunc(slices.Clone(f.Keys), func(k library.Key) bool { return !ws.Library.Has(k) }))
}

// windowFind looks in the library and in the queue.
func (ws *windows) windowFind(text string) []library.Key {
	keys := ws.Library.Find(text)
	words := strings.Fields(strings.ToLower(text))
	if len(words) == 0 {
		return keys
	}
	have := map[library.Key]bool{}
	for _, k := range keys {
		have[k] = true
	}
	for _, e := range ws.Queue.Entries() {
		p := ws.Library.Place(e.Key)
		name := strings.ToLower(p.Title + " " + p.Artist)
		if !have[e.Key] && !slices.ContainsFunc(words, func(q string) bool { return !strings.Contains(name, q) }) {
			have[e.Key] = true
			keys = append(keys, e.Key)
		}
	}
	return keys
}

// windowSearch asks the sources too, or opens what the text names.
func (ws *windows) windowSearch(ctx context.Context, w *window, text string) {
	what, words := named(text)
	_, address := ws.from.takes(what)
	page, profile := ws.from.account().Account.Page(what)
	f := toldFound{For: text, Done: true}
	var got found
	var err error
	switch {
	case words:
		var lists []source.FoundList
		var both sync.WaitGroup
		both.Go(func() { lists = ws.from.lists(ctx, what) }) // the songs matter more: their error is told
		got.places, err = ws.from.Search(ctx, what, func(places []library.Place) {
			both.Wait()
			ws.windowGot(ctx, w, f, found{places: places}, lists, nil)
		})
		both.Wait()
		ws.windowGot(ctx, w, f, got, lists, err)
		return
	case profile && address:
		f.Profile = page[strings.LastIndex(page, "/")+1:]
	case filepath.IsAbs(what) || strings.Contains(what, "://"): // a window has no folder of its own
		f.Whole = true
		got, err = ws.look(ctx, "/", what)
	default:
		err = notWords(text)
	}
	ws.windowGot(ctx, w, f, got, nil, err)
}

// windowGot tells what was found for f.For at the sources, with what is here.
func (ws *windows) windowGot(ctx context.Context, w *window, f toldFound, got found, lists []source.FoundList, err error) {
	if ctx.Err() != nil {
		return
	}
	text := f.For
	what, words := named(text)
	if err != nil {
		f.Note = err.Error()
	}
	ws.on(func() (string, error) {
		var rest []library.Key // of what is here: somebody may just be at one of them
		if !f.Whole && f.Profile == "" {
			own := ws.windowFind(text)
			got.own = slices.Clip(own[:min(windowOwn, len(own))])
			if rest = own[len(got.own):min(windowFound, len(own))]; len(own) > 0 && !words {
				f.Note = ""
			}
		}
		f.Keys = ws.take(got)
		mine, others, own := ws.listsNamed(text), []set{}, 0
		if f.Whole {
			mine = nil
			if got.list.ID != "" { // the list itself, and what is in it
				mine = []set{{List: got.list, read: true}}
			}
		}
		for own < len(f.Keys) && slices.Contains(got.own, f.Keys[own]) {
			own++
		}
		if words { // whoever is called that, if a song that was found is theirs
			for _, p := range got.places {
				if l := ws.from.artistOf(p); l.ID != "" && strings.EqualFold(p.Artist, strings.TrimSpace(what)) {
					if _, have := ws.Library.List(l.ID); !have {
						l.Title = p.Artist
						others = append(others, set{List: l, cover: p.Cover})
					}
					break
				}
			}
		}
		for _, l := range lists {
			if _, have := ws.Library.List(l.ID); !have {
				others = append(others, set{List: l.List, by: l.By, count: l.Songs, cover: l.Cover})
			}
		}
		for _, k := range rest {
			if !slices.ContainsFunc(f.Keys, func(o library.Key) bool { return ws.Library.Same(o, k) }) {
				f.Keys = append(f.Keys, k)
			}
		}
		w.among(&f, own, mine, others)
		ws.windowFound(w, f)
		return "", nil
	})
}

const waveColumns = 400 // more can't be seen

// windowWave tells how loud a song is along its way.
func (ws *windows) windowWave(ctx context.Context, w *window, k library.Key) {
	var places []library.Place
	ws.on(func() (string, error) {
		if ws.Library.Has(k) {
			for _, o := range ws.Library.Places(k) {
				if p := ws.Library.Place(o); p.Waveform != "" {
					places = append(places, p)
				}
			}
		}
		return "", nil
	})
	t := toldWave{Key: k, Levels: []float64{}}
	for _, p := range places {
		o, _ := ws.from.Source(p.Key.Source())
		if o.Drawn == nil {
			continue
		}
		if drawn, err := o.Drawn(ctx, p); err == nil {
			t.Levels = columns(drawn, waveColumns)
			break
		}
	}
	if ctx.Err() == nil {
		ws.on(func() (string, error) { w.say(message{Wave: &t}); return "", nil })
	}
}

// columns draws what was drawn in at most n columns, the highest one being 1.
func columns(drawn []float64, n int) []float64 {
	n = min(n, len(drawn))
	out, top := make([]float64, n), 0.
	for i := range out {
		part := drawn[i*len(drawn)/n : (i+1)*len(drawn)/n]
		for _, v := range part {
			if v > 0 && v < 1e9 {
				out[i] += v / float64(len(part))
			}
		}
		top = max(top, out[i])
	}
	if top == 0 {
		return []float64{}
	}
	for i, v := range out {
		out[i] = math.Round(v/top*1000) / 1000
	}
	return out
}

// windowPeople looks for the listener at SoundCloud, by a name or an address.
func (ws *windows) windowPeople(ctx context.Context, w *window, text string) {
	t := toldPeople{For: text, People: []toldPerson{}}
	from := ws.from.account()
	var who []source.Person
	what, words := named(text)
	_, page := from.Account.Page(what)
	var err error = problem("That isn't the address of a " + from.Name + " profile.")
	if opensAccount(text) {
		err = errKey
	} else if what != "" && words || page && from.Takes(what) {
		who, err = from.Account.People(ctx, what)
		err = say(from.Name, err)
	}
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		t.Note = err.Error()
	}
	ws.on(func() (string, error) {
		w.people = map[library.Key]library.Place{}
		for _, p := range who {
			k := library.Key(fmt.Sprint("person:", p.ID))
			w.people[k] = library.Place{Key: k, Address: p.Address, Cover: strings.Replace(p.Picture, "-large.", "-t500x500.", 1)}
			t.People = append(t.People, toldPerson{k, p.Name, p.Likes, p.Lists})
		}
		w.say(message{People: &t})
		return "", nil
	})
}

// windowFile makes a file's words those of the song that plays now, whatever
// plays once the listener has chosen it.
func (ws *windows) windowFile(ctx context.Context, w *window, path string) {
	var song library.Entry
	ws.on(func() (string, error) { song, _ = ws.Queue.Current(); return "", nil })
	note := ""
	if path == "" && song.Key != "" && ws.from.Choose != nil {
		var err error
		if path, err = ws.from.Choose(ctx); err != nil && ctx.Err() == nil {
			ws.log.Info("no file was chosen", "err", err)
			note = "The desktop shows no files to choose from. Drag one onto the window instead."
		}
		if path == "" && note == "" || ctx.Err() != nil {
			return
		}
	}
	if note == "" {
		note = "These are its words now"
		if err := ws.takeWords(song.Key, path); err != nil {
			note = err.Error()
		}
	}
	ws.on(func() (string, error) { w.say(message{Said: note}); return "", nil })
}

// windowWords tells the words of the song that plays.
func (ws *windows) windowWords(ctx context.Context, w *window) {
	var song library.Entry
	ws.on(func() (string, error) { song, _ = ws.Queue.Current(); return "", nil })
	_, err := ws.lyrics(ctx, "", "")
	if ctx.Err() != nil {
		return
	}
	ws.on(func() (string, error) {
		e, ok := ws.Queue.Current()
		if !ok || e.Key != song.Key || err == nil && ws.words.of != e.Key { // another one plays by now, and is asked for by itself
			return "", nil
		}
		if ws.words.of == e.Key {
			err = nil // the listener gave it some meanwhile
		}
		ws.tellWords(w, e.Key, err)
		return "", nil
	})
}

// tellAllWords has every window show those that were found.
func (ws *windows) tellAllWords(song library.Key) {
	for w := range ws.open {
		ws.tellWords(w, song, nil)
	}
}

// tellWords says those of a song that were found, or why there are none.
func (ws *windows) tellWords(w *window, song library.Key, err error) {
	t := toldWords{Key: song, Lines: []toldLine{}}
	switch found := ws.words.found; {
	case err != nil:
		t.Note = err.Error()
	case found.Kind == lyrics.Timed:
		for _, l := range lyrics.Lines(found.Text) {
			t.Lines = append(t.Lines, toldLine{l.At.Seconds(), l.Text})
		}
	case found.Kind == lyrics.Plain:
		for l := range strings.Lines(strings.TrimSpace(found.Text)) {
			t.Lines = append(t.Lines, toldLine{-1, strings.TrimSpace(l)})
		}
	case found.Kind == lyrics.Instrumental:
		t.Note = "It has no words."
	}
	if len(t.Lines) == 0 {
		t.Note = cmp.Or(t.Note, "No words found at lrclib.net.")
	} else if !ws.words.found.Own {
		t.From = "lrclib.net"
	}
	w.say(message{Words: &t})
}
