// Package lyrics looks a song's words up at LRCLIB, a free public collection.
// A request holds the song's title, a name it goes by there and nothing else;
// the length is compared here.
package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"afloat/titles"
)

// Kind is what was found: the better ones are the greater.
type Kind int

const (
	None Kind = iota
	Instrumental
	Plain // words without times
	Timed // .lrc
)

type Found struct {
	Kind Kind
	Text string
	Own  bool // the listener's, from a file; else from LRCLIB
}

// ErrBusy is the service asking to be left alone for a while.
var ErrBusy = errors.New("lyrics: the service asks to wait")

const (
	// agent names the client without naming its user.
	agent     = "lyrics-client/0.1"
	tolerance = 2.5 // seconds; a song's other versions differ by more
	apart     = 300 * time.Millisecond
	mostBytes = 8 << 20
	mostText  = 256 << 10
)

// Song is what its words are looked for by.
type Song struct {
	Title    string
	Artist   string // often only whose upload it is
	Recorded string // who is named with the recording, if anybody is
	Length   time.Duration
}

type Client struct {
	API  string
	HTTP *http.Client

	mu    sync.Mutex // one request at a time
	last  time.Time
	until time.Time // asked to wait
}

func New() *Client {
	c := &Client{API: "https://lrclib.net"}
	c.HTTP = &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, previous []*http.Request) error {
			if len(previous) >= 3 || req.URL.Scheme != "https" || req.URL.Host != previous[0].URL.Host {
				return errors.New("lyrics: redirected elsewhere")
			}
			return nil
		},
	}
	return c
}

type record struct {
	Track        string  `json:"trackName"`
	Artist       string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	Plain        string  `json:"plainLyrics"`
	Synced       string  `json:"syncedLyrics"`
}

// Find returns the words of the song with this title, by this artist, of this
// length. All three have to fit: no words are better than another song's. Only
// one that says that it was slowed down or sped up has the words of the song
// it was made from, without their times, which aren't its own.
func (c *Client) Find(ctx context.Context, s Song) (Found, error) {
	if s.Length <= 0 {
		return Found{}, nil
	}
	name, _ := titles.Clean(s.Title, s.Artist, s.Recorded)
	if (reading{name, s.Artist + " " + s.Recorded}).lacks(another, s.Title) {
		name = s.Title
	}
	all := readings(s.Title, s.Artist)
	if s.Recorded != "" {
		all = append(all, readings(name, s.Recorded)...)
	}
	all = append(all, readings(name, s.Artist)...)
	asked := map[string]bool{}
	for _, q := range all {
		if q.lacks(another, s.Title) {
			continue
		}
		if k := key(q.title) + "/" + key(q.artist); asked[k] || len(asked) == mostAsked {
			continue
		} else {
			asked[k] = true
		}
		records, err := c.search(ctx, q)
		if err != nil {
			return Found{}, err
		}
		if found := choose(records, q, s.Length.Seconds()); found.Kind != None {
			return found, nil
		}
		if longer := q.lacks(slowed, s.Title); longer != q.lacks(sped, s.Title) {
			if found := original(records, q, s.Length.Seconds(), longer); found.Kind != None {
				return found, nil
			}
		}
	}
	return Found{}, nil
}

var (
	// another says that it isn't the song as one knows it: its words may be others, or none, or come at other times.
	another = regexp.MustCompile(`(?i)\b(remix\w*|instrumental|acoustic|live|mash ?up|bootleg|flip|extended|cover|edit|karaoke|frenchcore|uptempo|hardstyle|hardtekk|hardcore|techno|tekk)\b`)

	slowed = regexp.MustCompile(`(?i)slowed`)
	sped   = regexp.MustCompile(`(?i)(sped|speed)[ -]*up|nightcore`)
)

// mostAsked is how often a song is asked for, under its different names.
const mostAsked = 6

// original has the words of a song that this one was made from by playing it
// slower, or faster.
func original(records []record, q reading, seconds float64, slower bool) Found {
	best := Found{}
	for _, r := range records {
		far := seconds / r.Duration
		if !q.is(r) || !shared(q.artist, r.Artist) || slower && !(far > 1 && far < 1.7) || !slower && !(far > .55 && far < 1) {
			continue
		}
		switch {
		case fits(r.Plain):
			return Found{Kind: Plain, Text: r.Plain}
		case fits(r.Synced):
			var words []string
			for _, l := range Lines(r.Synced) {
				words = append(words, l.Text)
			}
			if text := strings.Join(words, "\n"); fits(text) {
				best = Found{Kind: Plain, Text: text}
			}
		case r.Instrumental && best.Kind == None:
			best = Found{Kind: Instrumental}
		}
	}
	return best
}

// joined stands between the names of those who made a song together.
var joined = regexp.MustCompile(`(?i)\s*(?:[,;/]|\b(?:x|feat|ft|vs)\b\.?)\s*`)

// shared says that somebody is named in both, by the whole name.
func shared(a, b string) bool {
	names := func(s string) map[string]bool {
		all := map[string]bool{}
		for _, n := range append(joined.Split(s, -1), s) {
			if n = strings.ReplaceAll(key(n), " ", ""); n != "" {
				all[n] = true
			}
		}
		return all
	}
	others := names(b)
	for n := range names(a) {
		if others[n] {
			return true
		}
	}
	return false
}

type reading struct{ title, artist string }

// credits name others who had to do with it, or say where to get it: no version of it.
var credits = regexp.MustCompile(`(?i)[(\[{]\s*(?:prod|produced|ft|feat|free|out now|dl|download|buy)\b[^()\[\]{}]*[)\]}]|\s(?:prod\.|ft\.?|feat\.?)\s[^()\[\]{}]*`)

// lacks says that the title it was read from says more often what mark finds.
func (q reading) lacks(mark *regexp.Regexp, title string) bool {
	n := func(s string) int { return len(mark.FindAllString(s, -1)) }
	title = credits.ReplaceAllString(norm.NFKC.String(title), " ")
	kept := n(credits.ReplaceAllString(norm.NFKC.String(q.title), " "))
	if within(key(q.artist), key(title)) { // it was read from there too
		kept += n(q.artist)
	}
	return n(title) > kept
}

var (
	extra = regexp.MustCompile(`(?i)[(\[{][^()\[\]{}]*\b(out now|out on|free|download|dl|official|video|audio|lyrics?|prod|tiktok|premiere|release|buy|spotify|ft|feat)\b[^()\[\]{}]*[)\]}]`)
	tail  = regexp.MustCompile(`(?i)\s(out now|free (dl|download)|prod\.? .*|ft\.? .*|feat\.? .*)$`)
	dash  = regexp.MustCompile(`\s+[-–—|]\s+`)
)

func clean(s string) string {
	s = extra.ReplaceAllString(norm.NFKC.String(s), " ")
	s = tail.ReplaceAllString(strings.Join(strings.Fields(s), " "), "")
	return strings.Trim(s, " -–—|*")
}

// readings are the ways a SoundCloud title may name a song: often the artist
// is in it, before or after a dash, and the account is someone else's.
func readings(title, artist string) []reading {
	whole, by := clean(title), clean(artist)
	var all []reading
	if at := dash.FindStringIndex(whole); at != nil {
		left, right := whole[:at[0]], whole[at[1]:]
		all = append(all, reading{right, left}, reading{left, right})
	}
	all = append(all, reading{whole, by})
	kept := all[:0]
	for _, r := range all {
		if _, version := titles.Clean(r.artist); key(r.title) != "" && key(r.artist) != "" && version == "" { // nobody is called "Name (slowed)"
			kept = append(kept, r)
		}
	}
	return kept
}

// key is a name without its case, signs and spacing.
func key(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(norm.NFKC.String(s)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	}), " ")
}

// is says that a record is of the song it was asked for by.
func (q reading) is(r record) bool {
	title, artist := key(q.title), key(q.artist)
	theirs, by := key(clean(r.Track)), key(r.Artist)
	return (theirs == title || theirs == artist+" "+title) &&
		(within(artist, by) || within(by, artist) || strings.ReplaceAll(artist, " ", "") == strings.ReplaceAll(by, " ", ""))
}

func within(part, whole string) bool {
	return part != "" && strings.Contains(" "+whole+" ", " "+part+" ")
}

func choose(records []record, q reading, seconds float64) Found {
	best, off := Found{}, math.Inf(1)
	for _, r := range records {
		d := math.Abs(r.Duration - seconds)
		if !(d <= tolerance) || !q.is(r) {
			continue
		}
		found := Found{}
		switch {
		case fits(r.Synced) && len(Lines(r.Synced)) > 0:
			found = Found{Kind: Timed, Text: r.Synced}
		case fits(r.Plain):
			found = Found{Kind: Plain, Text: r.Plain}
		case r.Instrumental:
			found = Found{Kind: Instrumental}
		}
		if found.Kind > best.Kind || found.Kind == best.Kind && found.Kind != None && d < off {
			best, off = found, d
		}
	}
	return best
}

func fits(text string) bool {
	return strings.TrimSpace(text) != "" && len(text) <= mostText && !strings.ContainsRune(text, 0)
}

func (c *Client) search(ctx context.Context, q reading) ([]record, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if time.Now().Before(c.until) {
		return nil, ErrBusy
	}
	if wait := apart - time.Since(c.last); wait > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(wait):
		}
	}
	u := c.API + "/api/search?" + url.Values{"track_name": {q.title}, "artist_name": {q.artist}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, errors.New("lyrics: bad address")
	}
	req.Header.Set("User-Agent", agent)
	if ctx.Err() != nil { // nothing is said of the song any more
		return nil, ctx.Err()
	}
	defer func() { c.last = time.Now() }()
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("lyrics: the service was not reached") // the cause would name the song
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, nil
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable:
		c.until = time.Now().Add(pause(resp.Header.Get("Retry-After"), time.Now()))
		return nil, ErrBusy
	case resp.StatusCode != http.StatusOK:
		return nil, errors.New("lyrics: the service answered " + strconv.Itoa(resp.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, mostBytes+1))
	if err != nil || len(body) > mostBytes {
		return nil, errors.New("lyrics: the answer broke off or is too long")
	}
	var records []record
	if json.Unmarshal(body, &records) != nil {
		return nil, errors.New("lyrics: the answer is not understood")
	}
	return records, nil
}

// pause is how long to stay away, a little longer than asked so that not all
// who were turned away come back at once.
func pause(after string, now time.Time) time.Duration {
	wait := 30 * time.Second
	if n, err := strconv.Atoi(strings.TrimSpace(after)); err == nil && n >= 0 {
		wait = time.Duration(min(n, 24*3600)) * time.Second
	} else if at, err := http.ParseTime(after); err == nil {
		wait = min(max(at.Sub(now), 0), 24*time.Hour)
	}
	wait = max(wait, time.Second)
	return wait + time.Duration(rand.Float64()*.3*float64(wait))
}
