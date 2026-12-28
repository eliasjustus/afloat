package library

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
)

// HistoryLimit is how many plays history keeps.
const HistoryLimit = 2000

// An older library can mark a place private without naming it again
// in the list of private keys. Both forms block a public search result.
type privacy uint8

const (
	unmarked privacy = iota
	privatePlace
	privateNotice
)

// Library is what the listener has, from every source. A song is the places
// known to hold the same recording. Everything else names a song by the place
// it came by, so joining and splitting songs changes no like and no list.
type Library struct {
	queueRestricted bool // a privacy restriction known only to the saved queue

	places map[Key]Place
	songs  map[Key][]Key    // the places of a song, for each of them; only where there are several
	apart  map[[2]Key]bool  // split by hand, never joined again by itself
	near   map[int64][]Key  // places by their length in whole seconds
	names  map[string][]Key // names without a length, by their titles; nil if some came since
	folded map[Key][]string // words to search in, made when first needed

	own      Part     // likes and lists kept here only
	steps    []change // of the listener's own lists, to be taken back, the last one last
	fromFile int      // see LastFromFile
	parts    []Part
	history  []Heard         // newest first
	late     map[Key]bool    // and since when the reading under way began: it can be older
	private  map[Key]privacy // called so by SoundCloud, also songs that aren't known here: a search doesn't know better
}

// Part is one piece of the library: the listener's own, or a copy of what an
// account holds at a source, which is replaced as a whole when read again.
type Part struct {
	Name     string    `json:"name,omitempty"`
	From     Source    `json:"from,omitempty"`
	Account  int64     `json:"account,omitempty"`
	SignedIn bool      `json:"signed_in,omitempty"` // seen only with a sign-in
	Fetched  time.Time `json:"fetched,omitzero"`
	Likes    []Like    `json:"likes,omitempty"` // newest first
	Lists    []List    `json:"lists,omitempty"`
}

// Like is a liked song.
type Like struct {
	Key Key       `json:"key"`
	At  time.Time `json:"at"`
}

// List is a playlist, or songs a source has put together.
type List struct {
	ID      string    `json:"id"` // the source and its own number, or a name given here
	Title   string    `json:"title"`
	Kind    string    `json:"kind,omitempty"`
	Address string    `json:"address,omitempty"`
	Private bool      `json:"private,omitempty"`
	Fetched time.Time `json:"fetched,omitzero"`
	Songs   []Key     `json:"songs"`
}

// Heard is one play in history.
type Heard struct {
	Key Key       `json:"key"`
	At  time.Time `json:"at"`
}

// New returns an empty library.
func New() *Library {
	return &Library{places: map[Key]Place{}, songs: map[Key][]Key{}, apart: map[[2]Key]bool{},
		near: map[int64][]Key{}, folded: map[Key][]string{}, private: map[Key]privacy{}, late: map[Key]bool{}}
}

// Put takes in what a source says of places, from a search or a station say,
// and returns the keys of those that can be used, in order. A place that isn't
// public stays as it is, whatever a search says of it: only a reading of the
// account changes that (Mirror), and none that began before it was said. A file
// that is to be read keeps what is known of it until then, and needs no reading
// if it is as it was.
func (l *Library) Put(places ...Place) []Key {
	keys := make([]Key, 0, len(places))
	for _, p := range places {
		p, ok := p.checked()
		if !ok {
			continue
		}
		if p.Public = p.Public && l.private[p.Key] == unmarked; !p.Public && !p.Unsure && !p.Key.Source().silent() && p.Key.Source() != Name {
			l.private[p.Key], l.late[p.Key] = privateNotice, true
		}
		switch old, known := l.places[p.Key]; {
		case known && p.Unread:
			old.Unread = old.Unread || p.Stamp == "" || p.Stamp != old.Stamp
			l.places[p.Key] = old
		case !known || old.Public || old.Unsure || !p.Public:
			l.put(p)
		}
		keys = append(keys, p.Key)
	}
	return keys
}

func (l *Library) put(p Place) {
	before := l.places[p.Key]
	if l.store(p) {
		p = l.places[p.Key]
		if p.Key.Source() == File && l.fits(before) && !l.fits(p) { // another song lies at that path now, or its names were put right
			l.leave(p.Key)
		}
		l.settle(p)
	}
}

// fits says that what a place is called makes it the song it is joined to.
func (l *Library) fits(p Place) bool {
	return slices.ContainsFunc(l.songs[p.Key], func(k Key) bool {
		if k == p.Key {
			return false
		}
		q := l.places[k]
		if k.Source() == Name {
			if _, ok := fits(q, p); ok {
				return true
			}
			if q.Length == 0 && p.Artist == "" {
				_, ok := fits(q, fileName(p))
				return ok
			}
		}
		return SameRecording(p, q)
	})
}

// store keeps a place, and says whether it goes by another name now.
func (l *Library) store(p Place) bool {
	if p.Unsure && l.private[p.Key] != unmarked {
		p.Unsure = false
	}
	old, known := l.places[p.Key]
	if known {
		p.Locked = old.Locked
		if p.Sought.IsZero() {
			p.Sought = old.Sought
		}
		if p.Recorded == "" && p.Title == old.Title { // not every answer has it
			p.Recorded = old.Recorded
		}
		p = p.after(old)
	}
	l.places[p.Key] = p
	if known && old.Title == p.Title && old.Artist == p.Artist && old.Length == p.Length {
		return false
	}
	delete(l.folded, p.Key)
	if p.Key.Source() == Name {
		l.names = nil
	}
	if known {
		s := seconds(old)
		l.near[s] = slices.DeleteFunc(l.near[s], func(k Key) bool { return k == p.Key })
	}
	l.near[seconds(p)] = append(l.near[seconds(p)], p.Key)
	return true
}

func seconds(p Place) int64 { return int64(p.Length / time.Second) }

// settle joins a place to the song elsewhere that is the same recording, if
// there is one: the nearest in length. By itself a song gets one place per
// source, since two uploads at one source are two as their source has them.
func (l *Library) settle(p Place) {
	if p.Length <= 0 {
		return
	}
	if p.Key.Source().silent() {
		defer l.meetNames(p)
	}
	var best Place
	title := needed(p)
	for s := seconds(p) - 3; s <= seconds(p)+3; s++ {
		for _, k := range l.near[s] {
			if from := k.Source(); from == p.Key.Source() && from != Name {
				continue // as mayJoin has it, and most of a large profile
			}
			q := l.places[k]
			if !l.named(k, title) || !l.mayJoin(p.Key, k) || !SameRecording(p, q) {
				continue
			}
			d, off := (q.Length - p.Length).Abs(), (best.Length - p.Length).Abs()
			if best.Key == "" || d < off || d == off && k < best.Key {
				best = q
			}
		}
	}
	if best.Key != "" {
		l.join(p.Key, best.Key)
	}
}

func (l *Library) mayJoin(a, b Key) bool { return l.mayJoinBut(a, b, "") }

// mayJoinBut says whether they might if the place but weren't there.
func (l *Library) mayJoinBut(a, b, but Key) bool {
	for _, x := range l.Places(a) {
		for _, y := range l.Places(b) {
			if x == but || y == but {
				continue
			}
			if x == y || x.Source() == y.Source() && x.Source() != Name || l.apart[pair(x, y)] {
				return false
			}
		}
	}
	return true
}

func (l *Library) join(a, b Key) {
	all := append(l.Places(a), l.Places(b)...)
	slices.Sort(all)
	all = slices.Compact(all)
	for _, k := range all {
		l.songs[k] = all
	}
}

func pair(a, b Key) [2]Key { return [2]Key{min(a, b), max(a, b)} }

// Join makes two places one song because the listener, or their sound, says
// so. It reports false if one of them isn't known.
func (l *Library) Join(a, b Key) bool {
	if !l.Has(a) || !l.Has(b) {
		return false
	}
	if l.Same(a, b) {
		return true
	}
	for _, x := range l.Places(a) {
		for _, y := range l.Places(b) {
			delete(l.apart, pair(x, y))
		}
	}
	l.join(a, b)
	return true
}

// Meet joins two places that are the same song by what their source says of
// them, if nothing speaks against it: the listener split them, or one of them
// has another place there already.
func (l *Library) Meet(a, b Key) bool {
	if a == b || !l.Has(a) || !l.Has(b) || l.Same(a, b) || !l.mayJoin(a, b) {
		return false
	}
	l.join(a, b)
	return true
}

// Split makes a place a song of its own again. It stays one: names alone
// don't join it to those places any more.
func (l *Library) Split(k Key) {
	for _, o := range l.leave(k) {
		l.apart[pair(k, o)] = true
	}
}

// leave takes a place out of its song, and says which it leaves there.
func (l *Library) leave(k Key) []Key {
	rest := l.Places(k)[1:]
	delete(l.songs, k)
	for _, o := range rest {
		if len(rest) == 1 {
			delete(l.songs, o)
		} else {
			l.songs[o] = rest
		}
	}
	return rest
}

// Move has all that is kept of a file go on at another path: it was moved, or a
// folder it lies in. It reports false if there is nothing to move, or something
// is known there already.
func (l *Library) Move(from, to Key) bool {
	p, ok := l.places[from]
	if !ok || l.Has(to) || from.Source() != File || to.Source() != File {
		return false
	}
	song := l.Places(from)
	for _, k := range song {
		delete(l.songs, k)
	}
	delete(l.places, from)
	delete(l.folded, from)
	s := seconds(p)
	l.near[s] = append(slices.DeleteFunc(l.near[s], func(k Key) bool { return k == from }), to)
	p.Key, p.Address = to, string(to)
	l.places[to] = p
	if len(song) > 1 {
		song[0] = to
		slices.Sort(song)
		for _, k := range song {
			l.songs[k] = song
		}
	}
	for two := range maps.Clone(l.apart) {
		if two[0] == from || two[1] == from {
			delete(l.apart, two)
			other := two[0]
			if other == from {
				other = two[1]
			}
			l.apart[pair(to, other)] = true
		}
	}
	moved := func(p Part) Part {
		p.Likes, p.Lists = slices.Clone(p.Likes), slices.Clone(p.Lists)
		for i := range p.Likes {
			if p.Likes[i].Key == from {
				p.Likes[i].Key = to
			}
		}
		for i, li := range p.Lists {
			if slices.Contains(li.Songs, from) {
				p.Lists[i].Songs = replaced(li.Songs, from, to)
			}
		}
		return p
	}
	l.own = moved(l.own)
	l.movedSteps(from, to)
	l.parts = slices.Clone(l.parts)
	for i := range l.parts {
		l.parts[i] = moved(l.parts[i])
	}
	l.history = slices.Clone(l.history)
	for i := range l.history {
		if l.history[i].Key == from {
			l.history[i].Key = to
		}
	}
	return true
}

func replaced(keys []Key, from, to Key) []Key {
	keys = slices.Clone(keys)
	for i, k := range keys {
		if k == from {
			keys[i] = to
		}
	}
	return keys
}

// Has reports whether a place is known.
func (l *Library) Has(k Key) bool { _, ok := l.places[k]; return ok }

// Unread are the files in likes, lists and history that are still to be read.
func (l *Library) Unread() []Key {
	var out []Key
	used, _ := l.used(nil)
	for k := range used {
		if l.places[k].Unread {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// Stamps are how the files that were read were then, by their paths.
func (l *Library) Stamps() map[string]string {
	out := map[string]string{}
	for k, p := range l.places {
		if p.Stamp != "" && !p.Unread {
			out[k.ID()] = p.Stamp
		}
	}
	return out
}

// Place is what is known of a place; the zero Place if nothing is.
func (l *Library) Place(k Key) Place { return l.places[k] }

// At are the places at a source, by their keys.
func (l *Library) At(s Source) []Place {
	var out []Place
	for k, p := range l.places {
		if k.Source() == s {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, byKey)
	return out
}

// Places are the places of the song at k, that one first.
func (l *Library) Places(k Key) []Key {
	out := []Key{k}
	for _, o := range l.songs[k] {
		if o != k {
			out = append(out, o)
		}
	}
	return out
}

// Same reports whether two places are of one song.
func (l *Library) Same(a, b Key) bool { return a == b || slices.Contains(l.songs[a], b) }

// PlayAt is where to play the song chosen at k: there, or, where that place
// can't play the whole of it, at the first of its others that can.
func (l *Library) PlayAt(k Key) Key {
	for _, o := range l.Places(k) {
		if p, ok := l.places[o]; ok && p.Whole() {
			return o
		}
	}
	return k
}

// SetLocked notes when a place was found to be offered only encrypted; the
// zero time takes that back.
func (l *Library) SetLocked(k Key, at time.Time) {
	if p, ok := l.places[k]; ok {
		p.Locked = at
		l.places[k] = p
	}
}

// SetPreview notes whether only an excerpt plays at a place now.
func (l *Library) SetPreview(k Key, only bool) {
	if p, ok := l.places[k]; ok {
		p.Preview = only
		l.places[k] = p
	}
}

// Unlock forgets what was found locked before then: it is tried once more,
// so that a song that is offered again comes back by itself.
func (l *Library) Unlock(before time.Time) {
	for k, p := range l.places {
		if !p.Locked.IsZero() && p.Locked.Before(before) {
			p.Locked = time.Time{}
			l.places[k] = p
		}
	}
}

// Name is what may be said of a song outside this computer, to look up its
// lyrics or another place: the title, artist and length at one of its public
// places. ok is false for a song that has none, and for one that any source
// doesn't call public, wherever else its names stand. An excerpt may only be
// known by its own length, a minute at most: then it says nothing. A file says nothing of it,
// and neither does the listener's own server.
func (l *Library) Name(k Key) (p Place, ok bool) {
	places := l.Places(k)
	if slices.ContainsFunc(places, func(o Key) bool { return !o.Source().silent() && !l.places[o].Public }) {
		return Place{}, false
	}
	for _, o := range places {
		if p := l.places[o]; p.Public && !(p.Preview && p.Length <= time.Minute) && p.Title != "" {
			return p, true
		}
	}
	return Place{}, false
}

// Unsure is a place of the song that stands between it and a name, if all that
// do are ones that may be public yet: the source can be asked.
func (l *Library) Unsure(k Key) (p Place, ok bool) {
	for _, o := range l.Places(k) {
		switch at := l.places[o]; {
		case o.Source().silent() || at.Public:
		case !at.Unsure:
			return Place{}, false
		case !ok:
			p, ok = at, true
		}
	}
	return p, ok
}

// Hide marks places as not public, also ones that aren't known yet: their
// source says so. It reports whether that is new of one of them.
func (l *Library) Hide(keys []Key) (news bool) {
	for _, k := range keys {
		news = news || l.private[k] != privateNotice
		l.private[k], l.late[k] = privateNotice, true
		if p, ok := l.places[k]; ok && (p.Public || p.Unsure) {
			p.Public, p.Unsure, news = false, false, true
			l.places[k] = p
		}
	}
	return news
}

// Doubt has nothing named by a public place until its source says once more
// that it is public. It reports whether it was.
func (l *Library) Doubt(k Key) bool {
	p := l.places[k]
	if !p.Public {
		return false
	}
	p.Public, p.Unsure = false, true
	l.places[k] = p
	return true
}

// Answered takes in what a source said when it was asked about the place k
// alone. Where that isn't that it is public, it is private from then on.
func (l *Library) Answered(k Key, said []Place) {
	i := slices.IndexFunc(said, func(p Place) bool { return p.Key == k })
	if i < 0 || !said[i].Public {
		l.Hide([]Key{k})
	}
	l.Put(said...)
}

// ReadingBegins is said before an account is read. What is called private from
// here on stays it when that reading ends.
func (l *Library) ReadingBegins() { clear(l.late) }

// MirrorSoFar is Mirror for a reading that isn't whole. What was public
// before and is called so again stays it; nothing becomes public by it.
func (l *Library) MirrorSoFar(from Source, account int64, parts []Part, places []Place) {
	places = slices.Clone(places)
	for i, p := range places {
		if old, known := l.places[p.Key]; p.Public && !old.Public {
			places[i].Public, places[i].Unsure = false, l.private[p.Key] == unmarked && (!known || old.Unsure)
		}
	}
	l.Mirror(from, account, parts, places)
}

// Mirror takes in what an account holds at a source. Parts replace the ones
// of the same name; the account's other parts stay as they were read before;
// those of another account at that source go. places are all that the parts
// name. Where one spot says that a place is public and another that it isn't,
// it isn't.
func (l *Library) Mirror(from Source, account int64, parts []Part, places []Place) {
	said := map[Key]Place{}
	for _, p := range places {
		p, ok := p.checked()
		if !ok || p.Key.Source() != from {
			continue
		}
		p.Public = p.Public && !l.late[p.Key]
		if before, ok := said[p.Key]; ok {
			if p.Public && !before.Public {
				continue
			}
			p = p.after(before)
		}
		said[p.Key] = p
	}
	for _, k := range slices.Sorted(maps.Keys(said)) {
		if said[k].Public {
			delete(l.private, k)
		} else if from == SoundCloud && !said[k].Unsure {
			l.private[k] = privateNotice
		}
		l.put(said[k])
	}
	kept := slices.DeleteFunc(slices.Clone(l.parts), func(p Part) bool {
		return p.From == from && (p.Account != account ||
			slices.ContainsFunc(parts, func(n Part) bool { return n.Name == p.Name }))
	})
	for _, p := range parts {
		p.From, p.Account = from, account
		kept = append(kept, l.known(p))
	}
	l.parts = kept
}

// known is p without the songs that aren't known.
func (l *Library) known(p Part) Part {
	p.Fetched = date(p.Fetched)
	p.Likes = slices.DeleteFunc(slices.Clone(p.Likes), func(k Like) bool { return !l.Has(k.Key) })
	for i := range p.Likes {
		p.Likes[i].At = date(p.Likes[i].At)
	}
	p.Lists = slices.Clone(p.Lists)
	for i, li := range p.Lists {
		p.Lists[i] = l.knownList(li)
	}
	return p
}

func (l *Library) knownList(li List) List {
	li.ID, li.Title, li.Kind, li.Fetched = Short(li.ID), Short(li.Title), Short(li.Kind), date(li.Fetched)
	if !page(li.Address) {
		li.Address = ""
	}
	li.Songs = slices.DeleteFunc(slices.Clone(li.Songs), func(k Key) bool { return !l.Has(k) })
	return li
}

// Leave drops the parts of the accounts at a source that gone names, after a
// sign-out say.
func (l *Library) Leave(from Source, gone func(Part) bool) {
	l.parts = slices.DeleteFunc(slices.Clone(l.parts), func(p Part) bool { return p.From == from && gone(p) })
}

// SignedOut takes away what only a sign-in showed at a source: all of it, or,
// where the public profile stays, what isn't public of the likes and playlists.
// These are to be read anew. What the listener keeps here stays.
func (l *Library) SignedOut(from Source, stays bool) {
	l.Leave(from, func(p Part) bool { return !stays || p.SignedIn && p.Name != "likes" && p.Name != "playlists" })
	hidden := func(k Key) bool { return !l.places[k].Public }
	for i, p := range l.parts {
		if p.From != from || !p.SignedIn {
			continue
		}
		p.SignedIn, p.Fetched = false, time.Time{}
		p.Likes = slices.DeleteFunc(slices.Clone(p.Likes), func(k Like) bool { return hidden(k.Key) })
		p.Lists = slices.DeleteFunc(slices.Clone(p.Lists), func(li List) bool { return li.Private })
		for j, li := range p.Lists {
			p.Lists[j].Songs = slices.DeleteFunc(slices.Clone(li.Songs), hidden)
		}
		l.parts[i] = p
	}
}

// Parts are the accounts' parts as they were last read.
func (l *Library) Parts() []Part { return slices.Clone(l.parts) }

// Likes are the liked songs of every source and those liked here, the newest
// first, each song once.
func (l *Library) Likes() []Like {
	all := slices.Clone(l.own.Likes)
	for _, p := range l.parts {
		all = append(all, p.Likes...)
	}
	slices.SortStableFunc(all, func(a, b Like) int { return b.At.Compare(a.At) })
	seen := map[Key]bool{}
	return slices.DeleteFunc(all, func(k Like) bool { return l.repeated(seen, k.Key) })
}

// repeated reports whether the song at k was seen before, and marks it seen.
func (l *Library) repeated(seen map[Key]bool, k Key) bool {
	if seen[k] {
		return true
	}
	for _, o := range l.Places(k) {
		seen[o] = true
	}
	return false
}

// Liked reports whether the song at k is liked here, and where else.
func (l *Library) Liked(k Key) (here bool, at []Source) {
	in := func(likes []Like) bool {
		return slices.ContainsFunc(likes, func(o Like) bool { return l.Same(k, o.Key) })
	}
	for _, p := range l.parts {
		if in(p.Likes) && !slices.Contains(at, p.From) {
			at = append(at, p.From)
		}
	}
	return in(l.own.Likes), at
}

// Hearts are all places of all liked songs, here or in an account: for whoever
// asks about many at once, as Liked looks through every like for each.
func (l *Library) Hearts() map[Key]bool {
	out := make(map[Key]bool, len(l.own.Likes))
	mark := func(likes []Like) {
		for _, k := range likes {
			out[k.Key] = true
			for _, o := range l.songs[k.Key] {
				out[o] = true
			}
		}
	}
	mark(l.own.Likes)
	for _, p := range l.parts {
		mark(p.Likes)
	}
	return out
}

// SetLiked likes the song at k here, or takes that back. A like held by an
// account is that account's and stays.
func (l *Library) SetLiked(k Key, liked bool, at time.Time) {
	here, _ := l.Liked(k)
	switch {
	case !l.Has(k) || liked == here:
	case liked:
		l.own.Likes = append([]Like{{k, date(at)}}, l.own.Likes...)
	default:
		l.own.Likes = slices.DeleteFunc(slices.Clone(l.own.Likes), func(o Like) bool { return l.Same(k, o.Key) })
	}
}

// Lists are all lists: the ones kept here first, then the accounts'.
func (l *Library) Lists() []List {
	all := slices.Clone(l.own.Lists)
	for _, p := range l.parts {
		all = append(all, p.Lists...)
	}
	seen := map[string]bool{} // one kept here can be the account's by now
	return slices.DeleteFunc(all, func(o List) bool { was := seen[o.ID]; seen[o.ID] = true; return was })
}

// Kept reports whether a list is kept here, and not only an account's.
func (l *Library) Kept(id string) bool {
	return slices.ContainsFunc(l.own.Lists, func(o List) bool { return o.ID == id })
}

// List is the list with this ID.
func (l *Library) List(id string) (List, bool) {
	for _, li := range l.Lists() {
		if li.ID == id {
			return li, true
		}
	}
	return List{}, false
}

// KeepList keeps a list here, or the newer reading of one kept already.
func (l *Library) KeepList(li List) {
	if li = l.knownList(li); li.ID == "" {
		return
	}
	l.numbered(li.ID)
	lists := slices.Clone(l.own.Lists)
	if i := slices.IndexFunc(lists, func(o List) bool { return o.ID == li.ID }); i >= 0 {
		lists[i] = li
	} else {
		lists = append([]List{li}, lists...)
	}
	l.own.Lists = lists
}

// DropList stops keeping a list here. An account's list is the account's.
func (l *Library) DropList(id string) {
	l.own.Lists = slices.DeleteFunc(slices.Clone(l.own.Lists), func(o List) bool { return o.ID == id })
}

// Played puts a play first in history.
func (l *Library) Played(k Key, at time.Time) {
	if l.Has(k) {
		l.history = append([]Heard{{k, date(at)}}, l.history[:min(len(l.history), HistoryLimit-1)]...)
	}
}

// Remember puts plays from elsewhere among those here, by their time. It
// reports how many of them are new.
func (l *Library) Remember(plays []Heard) (added int) {
	there, was := map[Heard]bool{}, map[Heard]bool{}
	for _, h := range l.history {
		there[h], was[h] = true, true
	}
	all := slices.Clone(l.history)
	for _, h := range plays {
		if h.At = date(h.At); l.Has(h.Key) && !there[h] {
			there[h] = true
			all = append(all, h)
		}
	}
	slices.SortStableFunc(all, func(a, b Heard) int { return b.At.Compare(a.At) })
	l.history = all[:min(len(all), HistoryLimit)]
	for _, h := range l.history { // more than these isn't kept
		if !was[h] {
			added++
		}
	}
	return added
}

// Recent are the songs played last, each once, at most n.
func (l *Library) Recent(n int) []Key {
	out, seen := []Key{}, map[Key]bool{}
	for _, h := range l.history {
		if len(out) == n {
			break
		}
		if !l.repeated(seen, h.Key) {
			out = append(out, h.Key)
		}
	}
	return out
}

// History is every play, the newest first.
func (l *Library) History() []Heard { return slices.Clone(l.history) }

// Find searches the likes, the lists and the history for songs in whose
// title or artist every word of text begins a word, each song once.
func (l *Library) Find(text string) []Key {
	want := words(text)
	if len(want) == 0 {
		return nil
	}
	var out []Key
	seen := map[Key]bool{}
	look := func(k Key) {
		if seen[k] || !slices.ContainsFunc(l.Places(k), func(o Key) bool { return l.says(o, want) }) {
			return
		}
		if !l.repeated(seen, k) {
			out = append(out, k)
		}
	}
	for _, k := range l.Likes() {
		look(k.Key)
	}
	for _, li := range l.Lists() {
		for _, k := range li.Songs {
			look(k)
		}
	}
	for _, p := range l.history {
		look(p.Key)
	}
	return out
}

func (l *Library) says(k Key, want []string) bool {
	have := l.words(k)
	for _, w := range want {
		if !slices.ContainsFunc(have, func(h string) bool { return strings.HasPrefix(h, w) }) {
			return false
		}
	}
	return true
}

// words are those of a place's title and artist.
func (l *Library) words(k Key) []string {
	have, ok := l.folded[k]
	if !ok {
		p := l.places[k]
		have = append(words(p.Title), words(p.Artist)...)
		l.folded[k] = have
	}
	return have
}

// named says that all those words are in what a place is called.
func (l *Library) named(k Key, title []string) bool {
	have := l.words(k)
	for _, w := range title {
		if !slices.Contains(have, w) {
			return false
		}
	}
	return true
}

// Shared puts several stations together: first the songs that more than one
// has, then the others, those first that lie far ahead in theirs.
func (l *Library) Shared(stations [][]Key) []Key {
	if len(stations) == 1 {
		return stations[0]
	}
	type offered struct {
		key       Key
		in, ahead int
	}
	var all []*offered
	of := map[Key]*offered{}
	for _, station := range stations {
		had := map[*offered]bool{}
		for i, k := range station {
			song := slices.Min(l.Places(k))
			o := of[song]
			if o == nil {
				o = &offered{key: k, ahead: i}
				of[song] = o
				all = append(all, o)
			}
			if !had[o] {
				had[o] = true
				o.in++
				o.ahead = min(o.ahead, i)
			}
		}
	}
	slices.SortStableFunc(all, func(a, b *offered) int { return cmp.Or(cmp.Compare(b.in, a.in), cmp.Compare(a.ahead, b.ahead)) })
	var keys []Key
	for _, o := range all {
		keys = append(keys, o.key)
	}
	return keys
}

// Pick chooses what one autoplay refill appends, in the station's order: at
// most Nearby, each song once, never the one it started from, one that
// skip names, or one that no known place plays whole.
func (l *Library) Pick(station []Key, seed Key, skip func(Key) bool) []Key {
	var out []Key
	var taken Those
	seen := map[Key]bool{}
	l.repeated(seen, seed)
	for _, k := range station {
		if len(out) == Nearby {
			break
		}
		if !l.places[l.PlayAt(k)].Whole() || !l.Has(k) || skip != nil && skip(k) || l.repeated(seen, k) || taken.Again(l.places[k]) {
			continue
		}
		out = append(out, k)
		taken.Add(l.places[k])
	}
	return out
}

// Listened decides when a play enters history: once the song was listened to
// for half its length or four minutes, whichever comes first; four minutes
// when the length is unknown.
func Listened(listened, length time.Duration) bool {
	need := 4 * time.Minute
	if length > 0 {
		need = min(need, length/2)
	}
	return listened >= need
}

// QueueRestricted reports whether the library needs saving before the
// restored queue can safely be replaced.
func (l *Library) QueueRestricted() bool { return l.queueRestricted }

// Adopt adds the missing places saved beside the queue only if they
// account for every required key. A rejected queue leaves no new joins.
func (l *Library) Adopt(places []Place, keys []Key) bool {
	missing := make(map[Key]bool)
	for _, k := range keys {
		if !l.Has(k) {
			missing[k] = true
		}
	}
	var valid []Place
	for _, p := range places {
		if checked, ok := p.checked(); ok {
			delete(missing, p.Key)
			valid = append(valid, checked)
		}
	}
	if len(missing) != 0 {
		return false
	}
	for _, p := range valid {
		if l.Has(p.Key) {
			continue
		}
		if l.private[p.Key] != unmarked {
			p.Public, p.Unsure = false, false
		} else if p.Key.Source() == SoundCloud && p.Public {
			p.Public, p.Unsure = false, true
		}
		l.put(p)
	}
	// A private notice for a known song counts even if the address in
	// this copy is damaged. Only a full account reading can reverse it.
	for _, p := range places {
		if p.Key.Source() != SoundCloud || p.Public || !l.Has(p.Key) {
			continue
		}
		if p.Unsure {
			l.queueRestricted = l.Doubt(p.Key) || l.queueRestricted
		} else {
			l.queueRestricted = l.Hide([]Key{p.Key}) || l.queueRestricted
		}
	}
	return true
}

// used are the places that something points at, and those of the same songs.
// apart are the splits that one of these takes part in: the other place is
// kept with it, or it would be joined again when it is next found.
func (l *Library) used(queued []Key) (used map[Key]bool, apart [][2]Key) {
	used = map[Key]bool{}
	use := func(k Key) {
		if !used[k] {
			for _, o := range l.Places(k) {
				used[o] = true
			}
		}
	}
	for _, g := range l.gone() {
		for _, k := range g.List.Songs {
			use(k)
		}
	}
	for _, p := range append([]Part{l.own}, l.parts...) {
		for _, k := range p.Likes {
			use(k.Key)
		}
		for _, li := range p.Lists {
			for _, k := range li.Songs {
				use(k)
			}
		}
	}
	for _, p := range l.history {
		use(p.Key)
	}
	for _, k := range queued {
		use(k)
	}
	for two := range l.apart {
		if used[two[0]] || used[two[1]] {
			apart = append(apart, two)
		}
	}
	for _, two := range apart {
		use(two[0])
		use(two[1])
	}
	return used, apart
}

func byKey(a, b Place) int { return cmp.Compare(a.Key, b.Key) }
