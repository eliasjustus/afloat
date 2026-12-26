package player

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"afloat/files"
	"afloat/internal/paths"
)

// errNamed answers a text that names a place which can't be opened.
var errNamed = problem("That looks like a path or an address. A whole path opens, and so does an address of SoundCloud or YouTube.")

// sites are those whose addresses are known without https:// before them.
var sites = []string{"soundcloud.com/", "www.soundcloud.com/", "m.soundcloud.com/", "on.soundcloud.com/", "youtube.com/", "www.youtube.com/", "music.youtube.com/", "m.youtube.com/", "youtu.be/"}

// marks are what paths and addresses have and names of songs hardly ever:
// "12/05/2023", "House/Techno/Trance" and "AC/DC w/you" are names.
var marks = regexp.MustCompile(strings.Join([]string{
	`://`,
	`^(?i:https?):\S`,
	`^file:\S`,
	`(?i)%2F|%3A`,
	begins + `(?i:www)\.\S`,
	begins + `([\p{L}\p{N}_-]+\.)+\p{L}{2,}\.?(:\d+)?([/\\]\S|[?#]\S*=)`, // example.com/x, example.com?a=b
	`\d+\.\d+\.\d+\.\d+(:\d+)?[/?#]\S`,                                   // 192.168.1.2/x
	`\[[0-9a-fA-F:.]+\](:\d+)?/`,                                         // [::1]/x
	`(?i:localhost)[:/]\S`,
	`[\p{L}\p{N}]:\d{2,5}/[^\d\s]`,           // nas:8080/x
	`\S@\S+\.\p{L}{2,}`,                      // a mail address
	`\S:\S+@\S|\S@\S+/\S`,                    // user:password@nas/x
	`\S/\S+/s-[A-Za-z0-9]{5,}`,               // someone/a-song/s-abcde
	`secret_token|[?&]\w+=`,                  // what is asked of an address
	`(^|[\p{Ps}\p{Pi}'"=])/\S|\s/[^\s/]+/\S`, // /x, "/x", play /x/y
	`(^|[\s\p{Ps}\p{Pi}'"=])(\.\.?|~[^\s/]*|\.\p{L}[^\s/]*|\$\w+|\$\{\w+\})/\S`, // ./x, ../x, ~/x, .config/x, $HOME/x
	`[\p{L}\p{N}]:/\S|\p{L}:\\\S|\\\\\S|%\w+%\\`,                                // C:/x, C:\x, \\nas\x
}, "|"))

const begins = `(^|[^\p{L}\p{N}_.-])`

// token is what opens a private song, as it stands at the end of its address.
var token = regexp.MustCompile(begins + `s-([A-Za-z0-9]{10,})|/s-([A-Za-z0-9]{5,})`)

// opensPrivate says that there is such a token: letters and digits by chance,
// and not a word like "s-bahnstrecke".
func opensPrivate(text string) bool {
	for _, t := range token.FindAllStringSubmatch(text, -1) {
		t := t[2] + t[3]
		if strings.ContainsAny(t, "0123456789") || strings.ToLower(t[1:]) != t[1:] {
			return true
		}
	}
	return false
}

// named takes what a listener typed or pasted: words to search for, a whole
// path or address, or what looks like one of these and is none (not words, and
// neither a path from / on nor an Address). Only words may be asked for
// elsewhere.
func named(text string) (what string, words bool) {
	what = strings.TrimSpace(text)
	if n := len(what); n > 2 && (what[0] == '\'' || what[0] == '"') && what[n-1] == what[0] {
		if in := strings.TrimSpace(what[1 : n-1]); !isWords(in) {
			what = in // as a file manager or a terminal copies it
		}
	}
	low := strings.ToLower(what)
	if strings.HasPrefix(low, "file:/") {
		if u, err := url.Parse(what); err == nil && strings.HasPrefix(u.Path, "/") && (u.Host == "" || u.Host == "localhost") {
			return paths.FromAddress(u.Path), false
		}
		return what, false
	}
	if whole := paths.Whole(what); what != "~" && whole != what {
		return whole, false
	}
	if onSite(what) && !strings.Contains(what, "://") {
		return "https://" + what, false
	}
	return what, isWords(what)
}

// onSite says that text begins like an address of a source, with or without
// https:// before it.
func onSite(text string) bool {
	low := strings.ToLower(text)
	low = strings.TrimPrefix(strings.TrimPrefix(low, "https://"), "http://")
	return slices.ContainsFunc(sites, func(site string) bool { return strings.HasPrefix(low, site) })
}

func isWords(what string) bool {
	return !marks.MatchString(what) && !opensPrivate(what) && !opensAccount(what) && !files.Song(what)
}
