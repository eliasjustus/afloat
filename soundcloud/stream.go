package soundcloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"afloat/source"
)

// The own stream lookup: a track page's stream address from two api-v2
// requests (/resolve, then the chosen kind's address), without yt-dlp.

// Stream is the address a lookup found, with what playback needs.
type Stream struct {
	URL    string        // https, no user part
	HLS    bool          // an HLS playlist; else a progressive file
	Length time.Duration // as offered; 0 when SoundCloud names none

	Song Song // with a refusal of a public song: which one it is
}

// Song is what a public song is known by elsewhere.
type Song struct {
	Title            string
	Artist, Uploader string // as named with the recording ("" where none is), and whose page it is on
	Length           time.Duration
}

// publicSong reads the song out of a track's answer; nothing for a private one.
func publicSong(body []byte) Song {
	var t struct {
		Title    string `json:"title"`
		Sharing  string `json:"sharing"`
		Full     int64  `json:"full_duration"`
		Duration int64  `json:"duration"`
		User     struct {
			Name string `json:"username"`
		} `json:"user"`
		Publisher *struct {
			Artist string `json:"artist"`
		} `json:"publisher_metadata"`
	}
	if json.Unmarshal(body, &t) != nil || t.Sharing != "public" {
		return Song{}
	}
	s := Song{Title: t.Title, Length: time.Duration(max(t.Full, t.Duration)) * time.Millisecond}
	s.Uploader = strings.TrimSpace(t.User.Name)
	if t.Publisher != nil {
		s.Artist = strings.TrimSpace(t.Publisher.Artist)
	}
	return s
}

func isTrack(body []byte) bool {
	var what struct {
		Kind string `json:"kind"`
	}
	json.Unmarshal(body, &what)
	return what.Kind == "track"
}

// ErrNotUnderstood marks a lookup whose answer Afloat does not read: that
// lookup is left to yt-dlp. Every other failure is either final for the
// track or a failed connection.
var ErrNotUnderstood = source.Fail(source.Odd, "SoundCloud's answer was not understood")

// ErrLocked marks a song that SoundCloud offers only encrypted here.
var ErrLocked = source.Fail(source.Locked, "SoundCloud offers the song only encrypted")

type lookupError struct {
	msg  string
	kind error // ErrNotUnderstood, ErrLocked or nil
}

func (e *lookupError) Error() string { return e.msg }
func (e *lookupError) Unwrap() error { return e.kind }

// The messages carry the markers failures are sorted by: a track SoundCloud
// refuses, or a failed connection. None names the page, the address or a credential.
func notUnderstood(why string) error {
	return &lookupError{msg: "SoundCloud lookup not understood: " + why, kind: ErrNotUnderstood}
}

func finalError(why string) error { return &lookupError{msg: "SoundCloud lookup: " + why} }

var (
	errLookupNetwork = &lookupError{msg: "SoundCloud lookup: the connection failed or timed out"}
	errLookupLimited = &lookupError{msg: "SoundCloud lookup: HTTP Error 429: rate limited, try later"}
)

// Stream finds page's stream address. access is the sign-in's token ("" for
// a guest): sent only as a header to https://api-v2.soundcloud.com, never
// along a redirect. containsToken (nil for a guest) reports text holding
// it; an answer carrying it, or the page's share secret in the address it
// gives, is refused. Requests: /resolve and the chosen kind's address, a
// client id discovery when none is at hand or it was refused, and then one
// repeat of the refused request.
func (c *Client) Stream(ctx context.Context, page, access string, containsToken func(string) bool) (Stream, error) {
	secret := shareSecret(page)
	if access == "" && c.Access != nil {
		soon, stop := context.WithTimeout(ctx, signInWait)
		access, _ = c.Access(soon, "") // without it one is a guest
		stop()
	}
	l := &streamLookup{c: c, access: access}
	carries := func(text string, withSecret bool) bool {
		for _, t := range unescapings(text) {
			if containsToken != nil && containsToken(t) || l.shown(t) ||
				withSecret && secret != "" && strings.Contains(t, secret) {
				return true
			}
		}
		return false
	}
	body, err := l.get(ctx, apiSite+"/resolve", url.Values{"url": {page}}, true)
	if err != nil {
		return Stream{}, err
	}
	if carries(string(body), false) || jsonCarries(body, func(s string) bool { return carries(s, false) }) {
		return Stream{}, notUnderstood("the track's answer carries the sign-in")
	}
	kind, err := chooseKind(body)
	if s, _ := read(body); s.hidden && c.Private != nil && isTrack(body) {
		c.Private(key(s.ID))
	}
	if err != nil {
		if secret != "" {
			return Stream{}, err
		}
		return Stream{Song: publicSong(body)}, err
	}
	u, err := url.Parse(kind.URL)
	if err != nil || !apiOrigin(u) || u.Fragment != "" {
		return Stream{}, notUnderstood("the stream kind's address is not on api-v2")
	}
	query := u.Query()
	if secret != "" {
		query.Set("secret_token", secret)
	}
	u.RawQuery = ""
	body, err = l.get(ctx, u.String(), query, false)
	if err != nil {
		return Stream{}, err
	}
	var answer struct {
		URL string `json:"url"`
	}
	if json.Unmarshal(body, &answer) != nil || answer.URL == "" {
		return Stream{}, notUnderstood("the stream kind's answer has no address")
	}
	if carries(string(body), true) || carries(answer.URL, true) {
		return Stream{}, notUnderstood("the stream kind's answer carries the sign-in or the share secret")
	}
	stream, err := url.Parse(answer.URL)
	if err != nil || stream.Scheme != "https" || stream.Host == "" || stream.User != nil || stream.Opaque != "" ||
		strings.IndexFunc(answer.URL, func(r rune) bool { return r <= ' ' || r == 0x7f }) >= 0 {
		return Stream{}, notUnderstood("the stream address is not https without a user part")
	}
	return Stream{URL: answer.URL, HLS: kind.hls, Length: kind.length}, nil
}

// streamLookup is one lookup's client id and its one renewal.
type streamLookup struct {
	c       *Client
	access  string
	before  string // one that was refused
	apart   string // the same, when it may have been the client id's fault
	id      string
	renewed bool
}

// signInWait is how long a song waits for a sign-in to be renewed.
const signInWait = 5 * time.Second

// shown says that a value that was sent stands in text.
func (l *streamLookup) shown(text string) bool {
	return l.access != "" && strings.Contains(text, l.access) || l.before != "" && strings.Contains(text, l.before)
}

// get asks an api-v2 address with the client id; a 401 or 403 renews the
// id once per lookup and repeats the request. A sign-in that isn't taken is
// renewed, and else left out: what is public plays for a guest too. track: the track's own
// request (/resolve), whose 404 and 410 are final.
func (l *streamLookup) get(ctx context.Context, base string, query url.Values, track bool) ([]byte, error) {
	c := l.c
	for {
		if l.id == "" {
			id, err := c.id(ctx, "")
			if err != nil {
				return nil, lookupFailure(ctx, err, l.renewed, false)
			}
			l.id = id
		}
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		q.Set("client_id", l.id)
		body, err := c.fetch(ctx, base+"?"+q.Encode(), l.access)
		var h *HTTPError
		if errors.As(err, &h) && h.Status == 403 && l.access != "" { // not for this account: perhaps for anybody
			l.apart, l.before, l.access = l.access, l.access, ""
			continue
		}
		if errors.As(err, &h) && h.Status == 401 && l.access != "" {
			refused, again := l.access, l.before != ""
			l.before, l.access = refused, ""
			if c.Access != nil && !again {
				soon, stop := context.WithTimeout(ctx, signInWait)
				l.access, _ = c.Access(soon, refused)
				stop()
			}
			continue
		}
		if errors.As(err, &h) && (h.Status == 401 || h.Status == 403) && !l.renewed {
			l.renewed = true
			if c.reject(l.id) {
				l.id = ""
				if l.apart != "" { // it wasn't the account
					l.access, l.apart, l.before = l.apart, "", ""
				}
				continue
			}
		}
		if err != nil {
			return nil, lookupFailure(ctx, err, l.renewed, track)
		}
		return body, nil
	}
}

// lookupFailure sorts a request's or a discovery's failure into the
// lookup's classes. refused: the client id was renewed already.
func lookupFailure(ctx context.Context, err error, refused, track bool) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var h *HTTPError
	switch {
	case errors.As(err, &h) && h.Status == 429:
		return errLookupLimited
	case errors.As(err, &h) && h.Status >= 500:
		return &lookupError{msg: fmt.Sprintf("SoundCloud lookup: HTTP Error %d", h.Status)}
	case errors.As(err, &h) && track && (h.Status == 404 || h.Status == 410):
		return finalError(fmt.Sprintf("HTTP Error %d: the track is not available", h.Status))
	case errors.As(err, &h) && (h.Status == 401 || h.Status == 403) && refused:
		return notUnderstood("refused (" + strconv.Itoa(h.Status) + ") after the client id was renewed")
	case errors.As(err, &h) && h.Status/100 == 3:
		return notUnderstood("a redirect (" + strconv.Itoa(h.Status) + ")")
	case errors.As(err, &h):
		return notUnderstood("answered " + strconv.Itoa(h.Status))
	case errors.Is(err, errBadData):
		return notUnderstood("unexpected answer")
	}
	return errLookupNetwork
}

// retryAfterAny is a Retry-After value as a wait, at most a day.
func retryAfterAny(value string, now time.Time) (time.Duration, bool) {
	value = strings.TrimSpace(value)
	if value != "" && strings.Trim(value, "0123456789") == "" {
		n, err := strconv.ParseUint(value, 10, 64)
		if err != nil || n > 86400 {
			n = 86400
		}
		return time.Duration(n) * time.Second, true
	}
	when, err := http.ParseTime(value)
	if err != nil {
		return 0, false
	}
	return min(max(0, when.Sub(now)), 24*time.Hour), true
}

// kind is a stream kind offered in "media" "transcodings".
type kind struct {
	URL      string `json:"url"`
	Preset   string `json:"preset"`
	Duration int64  `json:"duration"`
	Snipped  bool   `json:"snipped"`
	Quality  string `json:"quality"`
	Format   struct {
		Protocol string `json:"protocol"`
	} `json:"format"`

	hls    bool
	length time.Duration
}

var qualityRank = map[string]int{"hq": 3, "sq": 2, "lq": 1}

// chooseKind reads the track's answer and picks its stream kind: kinds
// Afloat refuses (encrypted, adaptive abr…) left out and counted, a full
// stream before a preview, progressive before HLS, then the better quality.
func chooseKind(body []byte) (kind, error) {
	var t struct {
		Kind         string `json:"kind"`
		Duration     int64  `json:"duration"`
		FullDuration int64  `json:"full_duration"`
		Policy       string `json:"policy"`
		Streamable   *bool  `json:"streamable"`
		Media        *struct {
			Transcodings json.RawMessage `json:"transcodings"`
		} `json:"media"`
	}
	if json.Unmarshal(body, &t) != nil {
		return kind{}, notUnderstood("the answer is not a track object")
	}
	if t.Kind != "track" {
		return kind{}, notUnderstood("the page is not one track")
	}
	if strings.EqualFold(t.Policy, "BLOCK") {
		return kind{}, finalError("requested format is not available: the track is blocked")
	}
	if t.Streamable != nil && !*t.Streamable {
		return kind{}, finalError("requested format is not available: the track is not streamable")
	}
	var raw []json.RawMessage
	if t.Media == nil || json.Unmarshal(t.Media.Transcodings, &raw) != nil || len(raw) == 0 {
		return kind{}, notUnderstood("the track has no list of stream kinds")
	}
	var usable []kind
	unknown := false
	encrypted, adaptive := 0, 0 // the kinds refused, counted
	for _, r := range raw {
		var k kind
		if json.Unmarshal(r, &k) != nil {
			unknown = true
			continue
		}
		protocol, preset := strings.ToLower(k.Format.Protocol), strings.ToLower(k.Preset)
		switch {
		case strings.Contains(protocol, "encrypted") || strings.HasPrefix(preset, "ctr-") ||
			strings.HasPrefix(preset, "cbc-"):
			encrypted++ // refused: protected (DRM)
		case strings.HasPrefix(preset, "abr"):
			adaptive++ // refused
		case protocol == "progressive" || protocol == "hls":
			k.hls = protocol == "hls"
			usable = append(usable, k)
		default:
			unknown = true
		}
	}
	if len(usable) == 0 {
		if unknown {
			return kind{}, notUnderstood("a stream kind Afloat does not know")
		}
		// The counts are told, never SoundCloud's own words.
		if encrypted > 0 {
			return kind{}, &lookupError{kind: ErrLocked, msg: fmt.Sprintf("SoundCloud lookup: requested format is not available: only encrypted or adaptive kinds (%d encrypted, %d adaptive)", encrypted, adaptive)}
		}
		return kind{}, finalError(fmt.Sprintf("requested format is not available: only adaptive kinds (%d)", adaptive))
	}
	sort.SliceStable(usable, func(i, j int) bool {
		a, b := usable[i], usable[j]
		if a.Snipped != b.Snipped {
			return !a.Snipped
		}
		if a.hls != b.hls {
			return !a.hls
		}
		return qualityRank[strings.ToLower(a.Quality)] > qualityRank[strings.ToLower(b.Quality)]
	})
	k := usable[0]
	ms := k.Duration
	if ms <= 0 && !k.Snipped {
		ms = t.FullDuration
	}
	if ms <= 0 {
		ms = t.Duration
	}
	if ms > 0 && ms < 1e9 {
		k.length = time.Duration(ms) * time.Millisecond
	}
	return k, nil
}

// shareSecret is the secret of a share link (…/<user>/<track>/s-…), or "".
func shareSecret(page string) string {
	u, err := url.Parse(page)
	if err != nil {
		return ""
	}
	last := path.Base(strings.TrimSuffix(u.Path, "/"))
	if secretSegment.FindString("/"+last) == "/"+last {
		return last
	}
	return ""
}

// unescapings is text as it is and percent-decoded once and twice.
func unescapings(text string) []string {
	out := []string{text}
	for range 2 {
		next, err := url.QueryUnescape(out[len(out)-1])
		if err != nil || next == out[len(out)-1] {
			break
		}
		out = append(out, next)
	}
	return out
}

// jsonCarries reports a string anywhere in a JSON document (keys too) for
// which carries holds: escapes are read as JSON reads them.
func jsonCarries(body []byte, carries func(string) bool) bool {
	var v any
	if json.Unmarshal(body, &v) != nil {
		return false
	}
	var walk func(any) bool
	walk = func(v any) bool {
		switch v := v.(type) {
		case string:
			return carries(v)
		case []any:
			for _, e := range v {
				if walk(e) {
					return true
				}
			}
		case map[string]any:
			for k, e := range v {
				if carries(k) || walk(e) {
					return true
				}
			}
		}
		return false
	}
	return walk(v)
}
