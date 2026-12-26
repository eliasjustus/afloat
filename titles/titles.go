// Package titles says how a song's title is shown: without what isn't its
// name. Searching, matching and saving keep the title as it was written.
package titles

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Clean gives a song's name, as it was written but without tags,
// advertisement and ornaments, and by itself what says only which version of
// it this is ("slowed · reverb"). by are the names shown beside it: in front
// of the title they are left out. What has nothing else stays as it is.
func Clean(title string, by ...string) (name, version string) {
	s := plain(title)
	s = handles.ReplaceAllString(s, " ")
	var found []string
	for brackets.MatchString(s) {
		s = brackets.ReplaceAllStringFunc(s, func(match string) string {
			in := strings.TrimSpace(match[1 : len(match)-1])
			if v := versions(in); v != nil {
				found = add(found, v...)
				return " "
			}
			if in == "" || noise.MatchString(in) {
				return " "
			}
			return open + in + shut
		})
	}
	s = bracket.Replace(s)
	s = loose.ReplaceAllString(handles.ReplaceAllString(s, " "), " ")
	// After the artist alone comes the song's name, whatever it says.
	artist := func(s string) bool {
		return slices.ContainsFunc(by, func(who string) bool { return same(s, who) })
	}
	if m := both.FindStringSubmatchIndex(s); m != nil && !artist(s[:m[0]]) {
		found, s = add(found, versions(s[m[2]:m[3]])...), s[:m[0]]
	}
	for {
		m := last.FindStringSubmatchIndex(s)
		if m == nil || artist(s[:m[0]]) {
			break
		}
		in := s[m[2]:m[3]]
		v := versions(in)
		if v == nil && !noise.MatchString(in) {
			break
		}
		found, s = add(found, v...), s[:m[0]]
	}
	s = tidy(s)
	for _, who := range by {
		if m := first.FindStringSubmatchIndex(s); m != nil && who != "" && same(s[:m[0]], who) {
			s = tidy(s[m[1]:])
			break
		}
	}
	if !strings.ContainsFunc(s, named) || (artist(s) && !artist(title)) {
		if s = strings.Join(strings.Fields(plain(title)), " "); s == "" {
			s = title
		}
		return s, ""
	}
	return s, strings.Join(found, " · ")
}

// Brackets that stay are set aside so that they aren't looked at again.
const open, shut = "\ue000", "\ue001"

// The ways a version is written. Longer ones come before those they contain.
var terms = []struct {
	pattern *regexp.Regexp
	shown   string // none: as written
}{
	{term(`(?:super|ultra|extreme(?:ly)?|extra|slightly|very)[ -]+slowed(?:[ -]+down)?`), ""},
	{term(`slowed(?:[ -]+down)?`), "slowed"},
	{term(`(?:super|ultra|extra)[ -]+(?:sped|speed)[ -]*up`), ""},
	{term(`(?:sped|speed)[ -]*up`), "sped up"},
	{term(`nightcore`), "nightcore"},
	{term(`(?:(?:with[ -]+|w/ ?)?reverb(?:ed)?)`), "reverb"},
	{term(`bass[ -]*boost(?:ed)?`), "bass boosted"},
	{term(`8d(?:[ -]+audio)?`), "8d"},
	{term(`instrumental`), "instrumental"},
	{term(`acoustic`), "acoustic"},
	{term(`mashup`), "mashup"},
	{term(`bootleg`), "bootleg"},
	{term(`extended(?:[ -]+mix)?`), "extended"},
	{term(`remix`), "remix"},
	{term(`flip`), "flip"},
	{term(`live`), "live"},
}

func term(pattern string) *regexp.Regexp { return regexp.MustCompile(`(?i)^(?:` + pattern + `)\b`) }

var (
	handles  = regexp.MustCompile(`(^|\s)@[\w.]+`)
	brackets = regexp.MustCompile(`\([^()\[\]]*\)|\[[^()\[\]]*\]`)
	bracket  = strings.NewReplacer("(", " ", ")", " ", "[", " ", "]", " ", open, " (", shut, ") ")
	noise    = regexp.MustCompile(`(?i)^\s*(?:` + strings.Join([]string{
		`out now.*`, `out (?:now )?on (?:all|spotify|soundcloud|youtube|apple|itunes|beatport|bandcamp|deezer|tidal|streaming|every)\b.*`, `free(?:[ -]*(?:dl|download|release|track))?`, `(?:dl|download)(?: link)?(?: in desc.*)?`, `buy ?= ?free.*`,
		`prod\b.*`, `produced by .*`, `\d{2,3} ?bpm`,
		`(?:official )?(?:music |lyrics? |hd |4k )?(?:video|audio|visuali[sz]er|clip|mv|m/v)`, `(?:with )?lyrics?`, `official`, `hd|hq|4k|uhd|1080p`,
		`tik ?tok(?: (?:loop|version|song))?`, `old song`, `premiere`, `explicit`, `clip`,
		`frenchcore|uptempo|hardstyle|hardtekk|hardcore|techno|tekk`,
	}, `|`) + `)[\s!.]*$`)
	loose  = regexp.MustCompile(`(?i)\b\d{2,3} ?bpm\b|\bout now\b!*|\bfree (?:dl|download)\b!*`)
	last   = regexp.MustCompile(`\s+[-–—|~]+\s*([^-–—|~()]+?)\s*$`)
	both   = regexp.MustCompile(`(?i)\s[-+\s]*((?:(?:super|ultra|slightly) )?(?:slowed|(?:sped|speed)[ -]*up)\s*(?:[+&x,]|and|\s)\s*reverb(?:ed)?)[\s*]*$`) // also without brackets
	first  = regexp.MustCompile(`\s+[-–—|~]+\s+|:\s+`)
	joins  = regexp.MustCompile(`(?i)^(?:[\s+&,/|~·]|and\b|x\b|version\b|ver\b\.?|audio\b)+`)
	closes = regexp.MustCompile(`\s+([,.!?:;)])`)
)

// versions are those a text names, or nil when it says anything else too.
func versions(text string) (found []string) {
	for text = strings.TrimSpace(text); text != ""; text = joins.ReplaceAllString(text, "") {
		at := -1
		for _, t := range terms {
			if m := t.pattern.FindString(text); m != "" {
				shown := t.shown
				if shown == "" {
					shown = strings.ToLower(strings.Join(strings.FieldsFunc(m, func(r rune) bool { return r == ' ' || r == '-' }), " "))
				}
				found, at = add(found, shown), len(m)
				break
			}
		}
		if at < 0 {
			return nil
		}
		text = text[at:]
	}
	return found
}

func add(list []string, words ...string) []string {
	for _, w := range words {
		have := false
		for _, l := range list {
			have = have || l == w
		}
		if !have {
			list = append(list, w)
		}
	}
	return list
}

// plain has usual letters instead of decorated ones, and no signs that only
// decorate.
func plain(s string) string {
	all := []rune(norm.NFKC.String(s))
	// beside says what stands next to a sign, over more of the same.
	beside := func(i, way int, gaps bool) (r rune, gap bool) {
		sign, from := all[i], i
		for i += way; i >= 0 && i < len(all) && (i-from)*way < 12; i += way {
			switch {
			case all[i] == sign, unicode.Is(unicode.Variation_Selector, all[i]):
			case gaps && all[i] == ' ':
				gap = true
			default:
				return all[i], gap
			}
		}
		return 0, gap
	}
	at := -1
	return strings.Map(func(r rune) rune {
		at++
		switch {
		case r == '°':
			return r
		case r == '*' || r == '♥' || r == '❤' || r == '♡': // F**k, 4 * 4, I ♥ U; around a word it only decorates
			before, a := beside(at, -1, true)
			after, b := beside(at, 1, true)
			if named(before) && named(after) && a == b {
				return r
			}
			return ' '
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r) && r != '\u200c' && r != '\u200d', unicode.Is(unicode.Co, r), unicode.Is(unicode.Variation_Selector, r):
			return -1
		case unicode.Is(unicode.So, r), unicode.Is(unicode.Sk, r) && r > 127, unicode.Is(unicode.Me, r):
			return ' ' // emoji and ornaments
		}
		return r
	}, string(all))
}

func named(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// tidy closes the gaps that were left.
func tidy(s string) string {
	s = closes.ReplaceAllString(strings.Join(strings.Fields(s), " "), "$1")
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("-–—|~_*•·,:;/\\", r) })
}

func same(a, b string) bool {
	bare := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsNumber(r) {
				return unicode.ToLower(r)
			}
			return -1
		}, norm.NFKC.String(s))
	}
	x := bare(a)
	return x != "" && x == bare(b)
}
