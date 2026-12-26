package library

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// NameOnly is a song that is known by name only: a list from elsewhere holds
// it, and where it plays is still to be found. told says that the listener lets
// it be looked for; the name of any other stays on this computer.
//
// It has an address that leads nowhere, so that an Afloat from before takes it
// for a song of a source that isn't there.
func NameOnly(title, artist string, length time.Duration, told bool) Place {
	title, artist, length = Short(title), Short(artist), length.Round(time.Millisecond)
	if length < 0 || length > 1000*time.Hour {
		length = 0
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%d %s %d %s %d %t", len(title), title, len(artist), artist, length.Milliseconds(), told))
	id := hex.EncodeToString(sum[:12])
	return Place{Key: KeyOf(Name, id), Address: nowhere + id, Title: title, Artist: artist, Length: length, Public: told, Blocked: true}
}

const nowhere = "https://name.invalid/"

var nameID = regexp.MustCompile(`^[0-9a-f]{24}$`)

// NameOf is the place that is only the song's name, if it has one.
func (l *Library) NameOf(k Key) (Place, bool) {
	for _, o := range l.Places(k) {
		if o.Source() == Name {
			return l.places[o], true
		}
	}
	return Place{}, false
}

// SoughtAt notes when a song that is known by name only was looked for in
// vain; the zero time takes that back.
func (l *Library) SoughtAt(k Key, at time.Time) {
	for _, o := range l.Places(k) {
		if p, ok := l.places[o]; ok && o.Source() == Name {
			p.Sought = date(at)
			l.places[o] = p
		}
	}
}

// SoughtAgain forgets that songs were looked for in vain: there is a new place
// to look.
func (l *Library) SoughtAgain() {
	for k, p := range l.places {
		if k.Source() == Name && !p.Sought.IsZero() {
			p.Sought = time.Time{}
			l.places[k] = p
		}
	}
}

// Without are the places that the song at k may not have, by the listener's
// word or because they were gone.
func (l *Library) Without(k Key) map[Key]bool {
	out := map[Key]bool{}
	for _, o := range l.Places(k) {
		for two := range l.apart {
			if two[0] == o {
				out[two[1]] = true
			} else if two[1] == o {
				out[two[0]] = true
			}
		}
	}
	return out
}

// MeetFound joins the song at k, known by name, to the first of the places
// that were found for it that it may have and that can play the whole of it,
// and gives that. None of them is one that the listener took from it. One that
// was found before at the same source, and can't play it, makes room.
func (l *Library) MeetFound(k Key, places []Key) (Key, bool) {
	for _, o := range places {
		if !l.places[o].Whole() {
			continue
		}
		if l.Same(k, o) || l.Meet(k, o) {
			return o, true
		}
		if l.Without(k)[o] {
			continue
		}
		for _, old := range l.Places(k) {
			if old.Source() == o.Source() && !l.places[old].Whole() && l.mayJoinBut(k, o, old) && l.Lose(old) && l.Meet(k, o) {
				return o, true
			}
		}
	}
	return "", false
}

// FoundFor says that the place was found for a song that is known by name:
// nothing that the listener has holds it itself.
func (l *Library) FoundFor(k Key) bool {
	_, named := l.NameOf(k)
	return named && k.Source() != Name && k.Source() != File && !l.pointed(k)
}

// Lose takes a place from its song, if it was found for a name: it is gone, or
// the listener says that it is another song. It isn't found for it again, nor
// for the same song that another list names a little otherwise.
func (l *Library) Lose(k Key) bool {
	if !l.FoundFor(k) {
		return false
	}
	var names []Place
	for _, o := range l.Places(k) {
		if o.Source() == Name {
			names = append(names, l.places[o])
		}
	}
	l.Split(k)
	for o, p := range l.places {
		if o.Source() == Name && slices.ContainsFunc(names, func(n Place) bool { return sameNamed(n, p) }) {
			l.apart[pair(o, k)] = true
		}
	}
	return true
}

// pointed says that a like, a list or the history holds a place itself.
func (l *Library) pointed(k Key) bool {
	is := func(o Key) bool { return o == k }
	for _, p := range append([]Part{l.own}, l.parts...) {
		if slices.ContainsFunc(p.Likes, func(o Like) bool { return o.Key == k }) || slices.ContainsFunc(p.Lists, func(o List) bool { return slices.ContainsFunc(o.Songs, is) }) {
			return true
		}
	}
	return slices.ContainsFunc(l.history, func(o Heard) bool { return o.Key == k })
}

// --- which place is a song that is known by name ---

// additions are what stands behind a title and names no other recording. A
// list and a source seldom agree on them.
var additions = func() *regexp.Regexp {
	const what = `(?:(?:feat|ft|featuring|with)\b\.?\s[^()\[\]]+|(?:original\s+)?(?:radio|single|album|mono|stereo|original)(?:\s+(?:edit|mix|version))?|(?:\d{4}\s+)?(?:mono|stereo)(?:\s+(?:mix|version))?|bonus(?:\s+track)?|explicit(?:\s+version)?|from\s+(?:the\s+)?["“'‘«][^()\[\]]+|from\s+the\s+(?:motion\s+picture|film|movie|musical|series)[^()\[\]]*|(?:\d{4}\s+)?(?:digital(?:ly)?\s+)?remaster(?:ed)?(?:\s+version)?(?:\s+(?:in\s+)?\d{4})?)`
	return regexp.MustCompile(`(?i)\s*(?:\(\s*` + what + `\s*\)|\[\s*` + what + `\s*\]|\s[-–—]\s+` + what + `$)`)
}()

// bare is a title without them.
func bare(title string) string {
	for {
		short := strings.TrimSpace(additions.ReplaceAllString(title, ""))
		if short == "" || short == title {
			return title
		}
		title = short
	}
}

// Words are what to search for to find a song that is known by the name of p.
func Words(p Place) string {
	first, _, _ := strings.Cut(p.Artist, ",")
	return strings.TrimSpace(strings.TrimSpace(first) + " " + bare(p.Title))
}

var uploader = regexp.MustCompile(`(?i)\s+-\s+topic$|\s*\bofficial\b|\s*vevo$`)

// whose says how surely a song by the artists of a is by whom b names: 2 where
// its artist is one of them, 1 where only its title names one.
func whose(a, b Place) int {
	close := func(name string) string { return strings.ReplaceAll(said(name), " ", "") } // "Ana Lind" is "analind"
	hers := close(uploader.ReplaceAllString(b.Artist, ""))
	all := []string{hers, close(b.Recorded)}
	for _, one := range parted(b.Artist + "," + b.Recorded) {
		all = append(all, close(one))
	}
	for _, one := range append(parted(a.Artist), a.Artist) {
		if name := close(one); name != "" && slices.Contains(all, name) {
			return 2
		}
	}
	if names(b.Title, b.Artist, a.Artist) {
		return 1
	}
	return 0
}

func parted(artists string) []string {
	return strings.FieldsFunc(artists, func(r rune) bool { return r == ',' || r == '&' || r == ';' || r == '/' })
}

const (
	shortest = 45 * time.Second // of what is taken for a song whose length isn't known
	longest  = 20 * time.Minute
	alike    = 7 * time.Second // apart at most, where artist and title are the same
)

var aside = regexp.MustCompile(`\s*(?:\([^()\[\]]*\)|\[[^()\[\]]*\])`)

// fits says whether q can be the song that is known by the name of p, and how
// well: the artist is right, and the length.
func fits(p, q Place) (grade int, ok bool) {
	p.Title, q.Title = bare(p.Title), bare(q.Title)
	who := whose(p, q)
	title, title2 := words(p.Title), words(q.Title)
	same := within(title, title2) && within(title2, title, words(p.Artist), words(q.Artist))
	if !slices.ContainsFunc(title, func(w string) bool { return !saysNothing[w] }) { // "Now", "!!!"
		_, after, _ := strings.Cut(q.Title, " - ")
		alike := func(t string) bool {
			t = aside.ReplaceAllStringFunc(t, func(in string) string { // "(Official Video)"
				if slices.ContainsFunc(words(in), func(w string) bool { return !saysNothing[w] }) {
					return in
				}
				return ""
			})
			return strings.EqualFold(p.Title, strings.TrimSpace(t)) || len(title) > 0 && slices.Equal(title, words(t))
		}
		same = alike(q.Title) || alike(after)
	}
	if who == 0 || !same || OtherVersion(p, q) {
		return 0, false
	}
	switch off := (p.Length - q.Length).Abs(); {
	case p.Length > 0 && off <= matchWithin:
		return who + 2, true
	case who < 2:
		return 0, false
	case p.Length > 0:
		return who, off <= alike
	}
	return who, q.Length >= shortest && q.Length <= longest
}

// Fitting are the places, of those found, that are the song which is known by
// the name of p, the likeliest first.
func Fitting(p Place, found []Place) []Place {
	type fit struct {
		Place
		grade int
		off   int // seconds, or how few agree on its length
	}
	var all []fit
	for i, q := range found {
		if g, ok := fits(p, q); ok && q.Whole() && !slices.ContainsFunc(found[:i], func(o Place) bool { return o.Key == q.Key }) {
			all = append(all, fit{q, g, int((p.Length - q.Length).Abs() / time.Second)})
		}
	}
	if p.Length == 0 { // what most agree on is the usual recording
		for i := range all {
			all[i].off = len(all)
			for _, o := range all {
				if (o.Length - all[i].Length).Abs() <= matchWithin {
					all[i].off--
				}
			}
		}
	}
	// Else the source's order knows best what is meant.
	slices.SortStableFunc(all, func(a, b fit) int { return cmp.Or(b.grade-a.grade, a.off-b.off) })
	out := make([]Place, len(all))
	for i, f := range all {
		out[i] = f.Place
	}
	return out
}

// --- names among what is known ---

// Names finds songs by name in a library while a list is taken in.
type Names struct {
	l    *Library
	same map[string][]Key // songs known by name, by title and artist
	word map[string][]Key // the others, by the words of their titles

	wrong map[string][]wrong // by the title of the name
}

// wrong is a place that a song which is known by name may not have.
type wrong struct {
	name Place
	is   Key
}

// plain is a title as it is compared.
func plain(title string) string { return said(bare(title)) }

// said is a name's words, or its signs where it has none: "!!!" isn't "???".
func said(name string) string {
	if w := words(name); len(w) > 0 {
		return strings.Join(w, " ")
	}
	return strings.TrimSpace(name)
}

// sameNamed says that two names are one song, named a little otherwise.
func sameNamed(o, p Place) bool {
	return plain(o.Title) == plain(p.Title) && whose(o, p) == 2 && !OtherVersion(o, p) && (o.Length == 0 || p.Length == 0 || (o.Length-p.Length).Abs() <= alike)
}

// Names readies it. The library may change meanwhile, by what is told to it.
func (l *Library) Names() *Names {
	n := &Names{l: l, same: map[string][]Key{}, word: map[string][]Key{}, wrong: map[string][]wrong{}}
	for two := range l.apart {
		for i, k := range two {
			if p, ok := l.places[k]; ok && k.Source() == Name && two[1-i].Source() != Name {
				n.wrong[plain(p.Title)] = append(n.wrong[plain(p.Title)], wrong{p, two[1-i]})
			}
		}
	}
	keys := make([]Key, 0, len(l.places))
	for k := range l.places {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		n.add(k)
	}
	return n
}

func (n *Names) add(k Key) {
	p := n.l.places[k]
	if k.Source() == Name {
		n.same[called(p)] = append(n.same[called(p)], k)
		return
	}
	seen := map[string]bool{}
	for _, w := range words(p.Title) {
		if !seen[w] {
			seen[w] = true
			n.word[w] = append(n.word[w], k)
		}
	}
}

func called(p Place) string { return Called(p.Title, p.Artist) }

// Called is the same for names that differ only in how they are written.
func Called(title, artist string) string {
	return said(title) + "\n" + said(artist)
}

// Put takes in a song by name and gives its key: that of the same name if there
// is one. Where the song is in the library already it is that song.
func (n *Names) Put(p Place) (Key, bool) {
	for _, k := range n.same[called(p)] {
		o := n.l.places[k]
		if o.Public == p.Public && (o.Length == 0 || p.Length == 0 || (o.Length-p.Length).Abs() <= matchWithin) {
			return k, true
		}
	}
	p, ok := p.checked()
	if !ok || p.Title == "" {
		return "", false
	}
	var maybe []Place
	for _, k := range n.near(p.Title) {
		if q := n.l.places[k]; n.l.Has(k) {
			if _, ok := fits(p, q); ok {
				maybe = append(maybe, q)
			}
		}
	}
	first := func(q Place) int {
		switch {
		case !q.Public && !q.Key.Source().silent(): // then the name isn't told either
			return 0
		case q.Key.Source() == File:
			return 1
		case q.Key.Source() == Server:
			return 2
		}
		return 3
	}
	slices.SortStableFunc(maybe, func(a, b Place) int {
		return cmp.Or(first(a)-first(b), cmp.Compare((a.Length-p.Length).Abs(), (b.Length-p.Length).Abs()))
	})
	n.l.store(p)
	for _, w := range n.wrong[plain(p.Title)] { // the same song, named a little otherwise
		if sameNamed(w.name, p) {
			n.l.apart[pair(p.Key, w.is)] = true
		}
	}
	for _, q := range maybe {
		if n.l.Meet(p.Key, q.Key) { // the first that may be it
			break
		}
	}
	n.add(p.Key)
	return p.Key, true
}

// near are the songs that have the rarest word of a title in theirs.
func (n *Names) near(title string) (few []Key) {
	all := words(bare(title))
	if telling := slices.DeleteFunc(slices.Clone(all), func(w string) bool { return saysNothing[w] }); len(telling) > 0 {
		all = telling
	}
	for i, w := range all {
		if i == 0 || len(n.word[w]) < len(few) {
			few = n.word[w]
		}
	}
	return few
}

// meetNames joins a file of the listener's to the names without a length that
// it is. Names with one meet it as every place does.
func (l *Library) meetNames(p Place) {
	if l.names == nil {
		l.names = map[string][]Key{}
		for _, k := range l.near[0] {
			if l.Has(k) && k.Source() == Name {
				t := plain(l.places[k].Title)
				l.names[t] = append(l.names[t], k)
			}
		}
	}
	if before, after, ok := strings.Cut(p.Title, " - "); ok && p.Artist == "" { // one that is known by its file's name
		p.Artist, p.Title = before, after
	}
	for _, k := range slices.Clone(l.names[plain(p.Title)]) {
		if _, ok := fits(l.places[k], p); ok {
			l.Meet(k, p.Key)
		}
	}
}
