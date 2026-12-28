package library

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// matchWithin is how far the lengths of one recording may lie apart in two
// places. Another version of a song is rarely as long to the second.
const matchWithin = 2500 * time.Millisecond

// SameRecording says whether two places hold the same recording, as far as
// names and lengths can tell. Where they can't it says no: two rows for one
// song are a smaller mistake than one row for two.
func SameRecording(a, b Place) bool {
	if a.Length <= 0 || b.Length <= 0 || (a.Length-b.Length).Abs() > matchWithin {
		return false
	}
	return sameNames(a, b)
}

// Those are songs that another can be compared with, however many they are.
type Those struct {
	near  map[int64][]Place
	named map[string][]Place
}

func (t *Those) Add(p Place) {
	if t.near == nil {
		t.near, t.named = map[int64][]Place{}, map[string][]Place{}
	}
	t.near[seconds(p)] = append(t.near[seconds(p)], p)
	t.named[plain(p.Title)] = append(t.named[plain(p.Title)], p)
}

// Again says that one of them is the same recording or has the same name and a similar length.
func (t *Those) Again(p Place) bool {
	for _, o := range t.named[plain(p.Title)] {
		if sameNamed(o, p) {
			return true
		}
	}
	for s := seconds(p) - 3; s <= seconds(p)+3; s++ {
		for _, o := range t.near[s] {
			if SameRecording(o, p) {
				return true
			}
		}
	}
	return false
}

// OtherVersion says that one of the two calls itself a version of a song that
// the other doesn't: its instrumental, a cover, a live or a faster one.
func OtherVersion(a, b Place) bool {
	return !maps.Equal(versions(a.Title, a.Artist, b.Artist), versions(b.Title, a.Artist, b.Artist))
}

// versions are those a title names. What stands there as a name, whole, is
// none: "Radio Someone" doesn't make it a radio version.
func versions(title string, names ...string) map[string]bool {
	text := " " + strings.Join(words(title), " ") + " "
	for _, name := range names {
		if one := words(name); len(one) > 1 { // a single word can be both
			text = strings.ReplaceAll(text, " "+strings.Join(one, " ")+" ", " | ")
		}
	}
	for _, p := range phrases {
		text = strings.ReplaceAll(text, p[0], p[1])
	}
	out, all := map[string]bool{}, strings.Fields(text)
	for i, w := range all {
		one, known := aVersion[w]
		switch {
		case known:
			out[one] = true
		case w == "version" && i > 0 && all[i-1] != "|" && aVersion[all[i-1]] == "":
			out["version "+all[i-1]] = true
		}
		for _, p := range joinedOn {
			if strings.Contains(w, p[0]) {
				out[p[1]] = true
			}
		}
	}
	return out
}

// aVersion are the words that name a version, and which one.
var aVersion = func() map[string]string {
	m := map[string]string{}
	for _, same := range []string{
		"instrumental instrumentale instrumentals inst karaoke backing beat beats minus playback offvocal novocals", "drumless",
		"acapella acappella cappella vocals", "cover covers covered tribute remake interpretation parody",
		"remix remixes remixed rmx mix flip bootleg mashup vip edit rework refix dub", "live concert session sessions unplugged vivo directo tour",
		"acoustic akustik acustico acoustique piano guitar orchestral orchestra strings stripped", "slowed reverb daycore", "sped spedup faster nightcore speedup", "8d boosted bass",
		"lofi", "8bit", "musicbox", "extended", "short", "clean censored", "demo", "reprise", "loop looped hour hours", "radio", "reaction", "tutorial lesson", "espanol",
	} {
		all := strings.Fields(same)
		for _, w := range all {
			m[w] = all[0]
		}
	}
	return m
}()

// phrases are versions named with more than a word, and what sounds like one
// and is none: the recording itself, perhaps cut.
var phrases = func() [][2]string {
	var out [][2]string
	for _, p := range [][2]string{
		{"ver", "version"}, {"original mix", ""}, {"original version", ""}, {"album version", ""}, {"full version", ""}, {"official version", ""}, {"radio edit", ""}, {"radio version", ""}, {"radio mix", ""},
		{"off vocal", "offvocal"}, {"off vocals", "offvocal"}, {"no vocal", "novocals"}, {"no vocals", "novocals"}, {"without vocals", "novocals"}, {"no drums", "drumless"}, {"without drums", "drumless"},
		{"tv size", "short"}, {"8 bit", "8bit"}, {"lo fi", "lofi"}, {"a capella", "acapella"}, {"a cappella", "acapella"}, {"music box", "musicbox"}, {"version espanol", "espanol"}, {"spanish version", "espanol"},
	} {
		out = append(out, [2]string{" " + p[0] + " ", strings.TrimRight(" "+p[1], " ") + " "})
	}
	return out
}()

// joinedOn are versions in writings that don't part their words.
var joinedOn = func() [][2]string {
	var out [][2]string
	for _, p := range [][2]string{
		{"インスト", "instrumental"}, {"カラオケ", "instrumental"}, {"オフボーカル", "instrumental"}, {"伴奏", "instrumental"}, {"纯音乐", "instrumental"}, {"반주", "instrumental"}, {"인스트", "instrumental"},
		{"歌ってみた", "cover"}, {"カバー", "cover"}, {"翻唱", "cover"}, {"커버", "cover"}, {"ライブ", "live"}, {"라이브", "live"},
	} {
		out = append(out, [2]string{strings.Join(words(p[0]), ""), p[1]})
	}
	return out
}()

// Alike is how much of a's title stands in what b is called, from 0 to 1:
// enough of it to be worth comparing the two by their sound.
func Alike(a, b Place) float64 {
	there := map[string]bool{}
	for _, w := range append(words(b.Title), words(b.Artist)...) {
		there[w] = true
	}
	told, found := 0.0, 0.0
	for _, w := range words(a.Title) {
		if saysNothing[w] {
			continue
		}
		if told++; there[w] {
			found++
		}
	}
	return found / max(1, told)
}

func sameNames(a, b Place) bool {
	artists := a.Artist + "," + b.Artist
	title, title2 := spelled(words(unmastered(a.Title)), artists), spelled(words(unmastered(b.Title)), artists)
	return within(title, title2, words(b.Artist)) && within(title2, title, words(a.Artist)) &&
		(names(a.Title, a.Artist, b.Artist) || names(b.Title, b.Artist, a.Artist))
}

// needed are the words of a song's title that the same recording is called by
// everywhere, whatever else sameNames asks. They are quickly looked for, and
// nearly every other song of that length lacks one.
func needed(p Place) []string {
	return slices.DeleteFunc(words(unmastered(p.Title)), func(w string) bool {
		return saysNothing[w] || utf8.RuneCountInString(w) == 1 // spelled may leave out such a one
	})
}

// remastered is the note that a recording was mastered anew, and when. It is
// the same recording. A year without that word is part of the title.
var remastered = func() *regexp.Regexp {
	const note = `\s*(?:\d{4}\s+)?(?:digital(?:ly)?\s+)?remaster(?:ed)?(?:\s+version)?(?:\s+(?:in\s+)?\d{4})?\s*`
	return regexp.MustCompile(`(?i)\s*(?:\(` + note + `\)|\[` + note + `\])|\s+[-–—]\s` + note + `$`)
}()

func unmastered(title string) string {
	if !strings.Contains(strings.ToLower(title), "remaster") { // as nearly all: a large library is gone through often
		return title
	}
	return remastered.ReplaceAllString(title, "")
}

// spelled is a title without the initials of an artist's first names, where
// the rest of that name follows them: "J. S. Bach" by Johann Sebastian Bach.
func spelled(title []string, artists string) []string {
	for _, one := range strings.FieldsFunc(artists, func(r rune) bool { return r == ',' || r == '&' }) {
		name := words(one)
		for n := len(name) - 1; n > 0; n-- { // so many of them are first names
			for i := 0; i+n < len(title); i++ {
				if title[i+n] == name[n] && slices.EqualFunc(title[i:i+n], name[:n], func(t, w string) bool { return t == string([]rune(w)[:1]) }) {
					title = slices.Delete(title, i, i+n)
				}
			}
		}
	}
	return title
}

// within says that every word of a that tells something stands in one of the others.
func within(a []string, others ...[]string) bool {
	all := map[string]bool{}
	for _, o := range others {
		for _, w := range o {
			all[w] = true
		}
	}
	told := false
	for _, w := range a {
		if saysNothing[w] {
			continue
		}
		if !all[w] {
			return false
		}
		told = true
	}
	return told
}

// names says that one of the artists named there is named here too, in the
// song's title or as whose it is ("ladygaga" is Lady Gaga).
func names(title, artist, artist2 string) bool {
	here := strings.Join(words(artist), "") + " " + strings.Join(words(title), "")
	for _, one := range strings.FieldsFunc(artist2, func(r rune) bool { return r == ',' || r == '&' }) {
		if name := strings.Join(words(one), ""); len(name) > 1 && strings.Contains(here, name) {
			return true
		}
	}
	return false
}

// saysNothing are the words of a title that name neither a song nor a version of it.
var saysNothing = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("official video audio music lyric lyrics visualizer visualiser hd hq 4k mv free dl download " +
		"prod by feat ft featuring with and a the out now original mix") {
		m[w] = true
	}
	return m
}()

// words are a text's words in one form: small letters without accents, what
// is joined by an apostrophe as one, and the names of versions in one spelling.
func words(text string) []string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(text) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		case unicode.IsMark(r) && !accent(r): // a letter of its own, or a part of one: が is not か
			b.WriteRune(r)
		case unicode.IsMark(r) || r == '\'' || r == '’' || unicode.Is(unicode.Cf, r):
		default:
			b.WriteByte(' ')
		}
	}
	out := strings.Fields(norm.NFC.String(b.String()))
	for i, w := range out {
		if strings.ContainsFunc(w, func(r rune) bool { return unicode.Is(unicode.Hangul, r) }) { // 사랑 is found by 사라, too
			w = norm.NFD.String(w)
			out[i] = w
		}
		if one, ok := oneSpelling[w]; ok {
			out[i] = one
		}
	}
	return out
}

// accent says that a mark only colours a letter, or may as well be left out, as
// Hebrew and Arabic do with their vowels.
func accent(r rune) bool {
	const voiced, half = '\u3099', '\u309a' // of Japanese
	return r != voiced && r != half && unicode.In(r, unicode.Inherited, unicode.Hebrew, unicode.Arabic, unicode.Syriac)
}

var oneSpelling = map[string]string{"reverbed": "reverb", "slow": "slowed", "speed": "sped", "remastered": "remaster"}
