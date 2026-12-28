package player

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"afloat/internal/listfile"
	"afloat/library"
)

// --- playlists kept here ---

const keptFresh = time.Hour // how long one is shown as it was read last

func (c *Control) keepAt(ctx context.Context, folder, what string) (string, error) {
	file, yes := strings.CutSuffix(what, " yes")
	if file, _ = named(strings.TrimSpace(file)); listfile.Is(file) && !strings.Contains(file, "://") {
		if !filepath.IsAbs(file) {
			file = filepath.Join(folder, file)
		}
		return c.keepFile(ctx, file, yes)
	}
	what, _ = named(what)
	if opensAccount(what) {
		return "", errKey
	}
	if _, ok := c.from.takes(what); !ok {
		return "", problem("Keep which playlist? Give its address at " + cmp.Or(c.from.open(), "its source") + ", or a file with playlists.")
	}
	l, places, err := c.from.Open(ctx, what)
	if err != nil {
		return "", err
	}
	if l.ID == "" {
		return "", problem("That is a song, not a playlist.")
	}
	return c.on(func() (string, error) { return c.keepList(l, places), nil })
}

func (c *Control) keepList(l library.List, places []library.Place) string {
	c.Library.Put(places...)
	c.Library.KeepList(l)
	c.Asked()
	return "Kept: " + library.Short(l.Title)
}

func (c *Control) drop(what string) (string, error) {
	n, ok := number(what)
	if !ok || n > len(c.shown.lists) {
		return "", problem("Which one? Show the playlists first and give a number of them.")
	}
	l := c.shown.lists[n-1]
	if !c.Library.Kept(l.ID) {
		return "", problem("That one isn't kept here, it is read from elsewhere.")
	}
	if c.Library.Own(l.ID) { // nobody else has it
		said, _, err := c.change(func() (library.Edited, string) {
			e, _ := c.Library.Discard(l.ID)
			return e, "Deleted: " + l.Title + "\nTo have it back: afloat undo"
		})
		return said, err
	}
	c.Library.DropList(l.ID)
	c.Asked()
	return "No longer kept: " + l.Title, nil
}

// --- lists in the window ---

// A list among songs goes by a key of its own.
const listKey = "list:"

const (
	listsOwn    = 4 // shown before the songs
	listsFound  = 3 // after so many songs that were found, as many lists
	recentSongs = 300
)

// toldSet is a list among what was found.
type toldSet struct {
	Key   library.Key `json:"key"`
	ID    string      `json:"id"`
	Title string      `json:"title"`
	By    string      `json:"by,omitempty"`
	Count int         `json:"count,omitempty"` // its songs, 0 when that isn't known
	// Artist says that it is everything by the one it is named after.
	Artist bool `json:"artist,omitempty"`
}

// toldOpened is a list that isn't the listener's, with its songs.
type toldOpened struct {
	ID    string        `json:"id"`
	Title string        `json:"title,omitempty"`
	Keys  []library.Key `json:"keys"`
	Done  bool          `json:"done"`           // that is all of it
	Note  string        `json:"note,omitempty"` // why there is nothing
}

// set is a list as a window was told of it.
type set struct {
	library.List
	by, cover string
	count     int
	read      bool // with its songs
}

func (w *window) put(s set) {
	if w.sets == nil {
		w.sets = map[string]set{}
	}
	w.sets[s.ID] = s
}

func (s set) told() toldSet {
	return toldSet{library.Key(listKey + s.ID), s.ID, library.Short(s.Title), s.by, max(s.count, len(s.Songs)), s.Kind == "artist"}
}

// artistOf is the list of its artist's songs, without them; none where only
// this computer may know whose song it is, or there is no such list.
func (s Sources) artistOf(p library.Place) library.List {
	o, _ := s.Source(p.Key.Source())
	if !p.Public || o.Artist == nil {
		return library.List{}
	}
	l, _ := o.Artist(p.Address)
	return l
}

// listsNamed are the listener's own whose names have these words.
func (c *Control) listsNamed(text string) (out []set) {
	words := strings.Fields(strings.ToLower(text))
	for _, l := range c.Library.Lists() {
		name := strings.ToLower(l.Title)
		if len(out) < listsOwn && len(words) > 0 && !slices.ContainsFunc(words, func(q string) bool { return !strings.Contains(name, q) }) {
			out = append(out, set{List: l, read: true})
		}
	}
	return out
}

// playlists are all lists, with the listener's own files first.
func (c *Control) playlists() []library.List {
	all := c.Library.Lists()
	slices.SortStableFunc(all, func(a, b library.List) int {
		return rank(a.ID == musicList) - rank(b.ID == musicList)
	})
	return all
}

// among puts lists between the songs that were found: the listener's own
// first, those of others after the best of the songs.
func (w *window) among(f *toldFound, own int, mine, others []set) {
	var first, then []library.Key
	add := func(to *[]library.Key, s set) {
		k := library.Key(listKey + s.ID)
		if !slices.ContainsFunc(f.Lists, func(o toldSet) bool { return o.Key == k }) {
			w.put(s)
			f.Lists, *to = append(f.Lists, s.told()), append(*to, k)
		}
	}
	for _, s := range mine {
		add(&first, s)
	}
	for _, s := range others[:min(listsFound, len(others))] {
		add(&then, s)
	}
	at := min(own+listsFound, len(f.Keys))
	f.Keys = slices.Concat(first, f.Keys[:at], then, f.Keys[at:])
}

// windowOpen shows a list. One of others is read from its source, and so is
// one kept here that was read long ago.
func (ws *windows) windowOpen(ctx context.Context, w *window, id string) {
	var s set
	var mine, known bool
	ws.on(func() (string, error) {
		if l, ok := ws.Library.List(id); ok {
			s, mine, known = set{List: l, read: true}, true, true
			if !ws.Library.Kept(id) || l.Address == "" || time.Since(l.Fetched).Abs() < keptFresh {
				s.Address = ""
			}
		} else if s, known = w.sets[id]; known && s.read {
			ws.windowOpened(w, s, "")
			s.Address = ""
		} else if !known {
			s.List, known = ws.from.artistList(id)
		}
		return "", nil
	})
	if !known || s.Address == "" {
		if !known {
			ws.on(func() (string, error) {
				ws.windowOpened(w, set{List: library.List{ID: id}}, "That list isn't there any more.")
				return "", nil
			})
		}
		return
	}
	l, places, err := ws.from.Open(ctx, s.Address)
	if err == nil && l.ID != id {
		err = problem("That list isn't there any more.")
	}
	if ctx.Err() != nil || mine && err != nil {
		return
	}
	ws.on(func() (string, error) {
		if err != nil {
			ws.windowOpened(w, s, err.Error())
			return "", nil
		}
		if mine {
			if ws.Library.Kept(id) { // still
				ws.keepList(l, places)
			}
			return "", nil
		}
		ws.Library.Put(places...)
		ws.Changed()
		s.List, s.read = l, true
		w.put(s)
		ws.windowOpened(w, s, "")
		return "", nil
	})
}

func (ws *windows) windowOpened(w *window, s set, note string) {
	o := toldOpened{ID: s.ID, Title: library.Short(s.Title), Keys: slices.DeleteFunc(append([]library.Key{}, s.Songs...), func(k library.Key) bool { return !ws.Library.Has(k) }), Done: true, Note: note}
	ws.tell(w, message{Opened: &o}, o.Keys)
}

// windowKeep keeps a list here that was opened, or lets it go. The window goes
// on showing it.
func (ws *windows) windowKeep(w *window, id string, on bool) {
	if s, ok := w.sets[id]; on && ok && s.read {
		ws.keepList(s.List, nil)
		return
	}
	if l, ok := ws.Library.List(id); !on && ok && ws.Library.Kept(id) && !ws.Library.Own(id) { // of the listener's own the window has the only other copy
		s := set{List: l, read: true}
		w.put(s)
		ws.windowOpened(w, s, "")
		ws.Library.DropList(id)
		ws.Asked()
	}
}

// pictured is what a list's picture is taken from: its own, or its first song's.
func (ws *windows) pictured(w *window, id string) []library.Place {
	s, ok := w.sets[id]
	if l, mine := ws.Library.List(id); mine && !ok {
		s.List = l
	}
	if s.cover != "" {
		return []library.Place{{Key: library.Key(listKey + id), Address: s.Address, Cover: s.cover}}
	}
	for _, k := range s.Songs {
		var places []library.Place
		for _, o := range ws.Library.Places(k) {
			if p := ws.Library.Place(o); p.Cover != "" {
				places = append(places, p)
			}
		}
		if len(places) > 0 {
			return places
		}
	}
	return nil
}
