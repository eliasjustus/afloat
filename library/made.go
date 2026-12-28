package library

import (
	"cmp"
	"crypto/rand"
	"slices"
	"strconv"
	"strings"
	"time"
)

// --- playlists the listener makes ---

// One made here is kept like any other list of the listener's own (see
// KeepList), so an Afloat from before lists could be made reads it, plays it
// and saves it again. Only its ID says what it is. That is never used twice: a
// queue may still name a list that is gone.
const (
	madeHere = "own:"
	FromFile = "from-file:" // the IDs of lists that came from one

	unnamedList = "New playlist"
	stepsKept   = 100
	goneKept    = 20 // deleted lists that a restart doesn't let go
	goneFor     = 30 * 24 * time.Hour
)

// change is one change of the listener's own lists, to be taken back.
type change struct {
	is    string // the ID of the list as the change left it, "" where it went
	title string // and what it was then
	songs []Key
	was   *List // before; nil: there was none
	at    int   // its place among the others
	when  time.Time
}

// gone is a deleted list as it is saved: closing the window can end Afloat, and
// nobody else has it.
type gone struct {
	List List      `json:"list"`
	At   int       `json:"at,omitempty"`
	When time.Time `json:"when"`
}

func (l *Library) gone() (out []gone) {
	for _, s := range l.steps {
		if s.is == "" && time.Since(s.when) < goneFor {
			out = append(out, gone{l.knownList(*s.was), s.at, date(s.when)})
		}
	}
	return out[max(0, len(out)-goneKept):]
}

// Edited is what became of a list the listener changed.
type Edited struct {
	List        // as it is now
	Was  string // the ID it had; "" for a new one
	Gone bool   // there is no such list any more
	Back bool   // it was deleted, and is there again
}

// Own reports whether the listener can change a list. One an account or an
// address holds is read again from there, and a change would be lost with that.
// One from a file is only read again when the listener gives that file again.
func (l *Library) Own(id string) bool {
	return (strings.HasPrefix(id, madeHere) || strings.HasPrefix(id, FromFile)) && l.Kept(id)
}

// LastFromFile is the highest number that a list from a file had since Afloat
// was started. None gets it again: what can be taken back, a queue or a window
// may still name the list that had it.
func (l *Library) LastFromFile() int { return l.fromFile }

func (l *Library) numbered(id string) {
	if n, ok := strings.CutPrefix(id, FromFile); ok {
		if i, err := strconv.Atoi(n); err == nil {
			l.fromFile = max(l.fromFile, i)
		}
	}
}

// Make makes a playlist of keys as they are, the first of all; without a title
// it gets one.
func (l *Library) Make(title string, keys []Key) Edited {
	if title = Short(title); title == "" {
		title = unnamedList
		for n := 2; slices.ContainsFunc(l.own.Lists, func(o List) bool { return o.Title == title }); n++ {
			title = unnamedList + " " + strconv.Itoa(n)
		}
	}
	li := l.knownList(List{ID: madeHere + rand.Text(), Title: title, Kind: "playlist", Fetched: time.Now(), Songs: keys})
	l.own.Lists = append([]List{li}, l.own.Lists...)
	l.did(change{is: li.ID, title: li.Title, songs: li.Songs})
	return Edited{List: li}
}

// once are those of keys that aren't among songs yet, wherever they are from.
func (l *Library) once(songs, keys []Key) (out []Key) {
	seen := map[Key]bool{}
	for _, k := range songs {
		l.repeated(seen, k)
	}
	for _, k := range keys {
		if l.Has(k) && !l.repeated(seen, k) {
			out = append(out, k)
		}
	}
	return out
}

func (l *Library) did(s change) {
	s.when = time.Now()
	l.steps = append(l.steps, s)
	if over := len(l.steps) - stepsKept; over > 0 {
		l.steps = slices.Delete(l.steps, 0, over)
	}
}

// edit changes a list of the listener's own in its place. One that came from a
// file is theirs from then on: the file given again doesn't change it back.
func (l *Library) edit(id string, how func(li *List) bool) (Edited, bool) {
	at := slices.IndexFunc(l.own.Lists, func(o List) bool { return o.ID == id })
	if at < 0 || !l.Own(id) {
		return Edited{}, false
	}
	was := l.own.Lists[at]
	li := was
	li.Songs = slices.Clone(was.Songs)
	if !how(&li) {
		return Edited{}, false
	}
	if strings.HasPrefix(id, FromFile) {
		li.ID = madeHere + rand.Text()
	}
	li.Fetched = time.Now() // the one changed last is the likeliest to be filled further
	li = l.knownList(li)
	l.own.Lists = slices.Clone(l.own.Lists)
	l.own.Lists[at] = li
	l.did(change{is: li.ID, title: li.Title, songs: li.Songs, was: &was, at: at})
	return Edited{List: li, Was: id}, true
}

// Rename gives a list another title.
func (l *Library) Rename(id, title string) (Edited, bool) {
	title = Short(title)
	return l.edit(id, func(li *List) bool {
		if title == "" || title == li.Title {
			return false
		}
		li.Title = title
		return true
	})
}

// PutIn puts songs behind those of a list, each that isn't in it yet, wherever
// it is from; twice: those too. It says how many came in.
func (l *Library) PutIn(id string, keys []Key, twice bool) (e Edited, n int) {
	e, _ = l.edit(id, func(li *List) bool {
		fresh := slices.DeleteFunc(slices.Clone(keys), func(k Key) bool { return !l.Has(k) })
		if !twice {
			fresh = l.once(li.Songs, keys)
		}
		n = len(fresh)
		li.Songs = append(li.Songs, fresh...)
		return n > 0
	})
	return e, n
}

// place is where k is in a list: at, or, if the list was changed meanwhile, the
// nearest place; -1 for nowhere.
func (li *List) place(at int, k Key) int {
	best := -1
	for i, o := range li.Songs {
		if o == k && (best < 0 || abs(i-at) < abs(best-at)) {
			best = i
		}
	}
	return best
}

func abs(n int) int { return max(n, -n) }

// TakeOut takes the song k, at that place, out of a list.
func (l *Library) TakeOut(id string, at int, k Key) (Edited, bool) {
	return l.edit(id, func(li *List) bool {
		if at = li.place(at, k); at < 0 {
			return false
		}
		li.Songs = slices.Delete(li.Songs, at, at+1)
		return true
	})
}

// Shift moves the song k from one place in a list to another.
func (l *Library) Shift(id string, from int, k Key, to int) (Edited, bool) {
	return l.edit(id, func(li *List) bool {
		from = li.place(from, k)
		to = max(0, min(to, len(li.Songs)-1))
		if from < 0 || from == to {
			return false
		}
		li.Songs = slices.Insert(slices.Delete(li.Songs, from, from+1), to, k)
		return true
	})
}

// Discard deletes a list of the listener's own.
func (l *Library) Discard(id string) (Edited, bool) {
	at := slices.IndexFunc(l.own.Lists, func(o List) bool { return o.ID == id })
	if at < 0 || !l.Own(id) {
		return Edited{}, false
	}
	was := l.own.Lists[at]
	l.DropList(id)
	l.did(change{was: &was, at: at})
	return Edited{List: was, Was: id, Gone: true}, true
}

// Undo takes the last change of the listener's own lists back, and gives the
// list as it is again. It reports false if there is none, or if the list was
// changed since by something else: then that stays.
func (l *Library) Undo() (Edited, bool) {
	if len(l.steps) == 0 {
		return Edited{}, false
	}
	s := l.steps[len(l.steps)-1]
	l.steps = l.steps[:len(l.steps)-1]
	lists := slices.Clone(l.own.Lists)
	i := slices.IndexFunc(lists, func(o List) bool { return o.ID == cmp.Or(s.is, s.was.id()) })
	if s.is == "" { // it was deleted
		li := l.knownList(*s.was)
		if i >= 0 { // another file's list has got its number since
			li.ID = madeHere + rand.Text()
		}
		l.own.Lists = slices.Insert(lists, max(0, min(s.at, len(lists))), li)
		return Edited{List: li, Was: s.was.ID, Back: true}, true
	}
	if i < 0 || lists[i].Title != s.title || !slices.Equal(lists[i].Songs, s.songs) {
		return Edited{}, false
	}
	if s.was == nil { // it was made
		now := lists[i]
		l.own.Lists = slices.Delete(lists, i, i+1)
		return Edited{List: now, Was: s.is, Gone: true}, true
	}
	li := l.knownList(*s.was)
	if slices.ContainsFunc(lists, func(o List) bool { return o.ID == li.ID }) { // as above; one that has its own ID keeps it anyway
		li.ID = s.is
	}
	lists[i] = li
	l.own.Lists = lists
	return Edited{List: lists[i], Was: s.is}, true
}

func (li *List) id() string {
	if li == nil {
		return ""
	}
	return li.ID
}

// movedSteps has what can be taken back name a file where it is now.
func (l *Library) movedSteps(from, to Key) {
	for i, s := range l.steps {
		if slices.Contains(s.songs, from) {
			l.steps[i].songs = replaced(s.songs, from, to)
		}
		if s.was != nil && slices.Contains(s.was.Songs, from) {
			was := *s.was
			was.Songs = replaced(was.Songs, from, to)
			l.steps[i].was = &was
		}
	}
}
