// Package soundcloud reads SoundCloud's public api-v2: search, stations, the
// likes and playlists of a profile, links, and where a song's sound is.
package soundcloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"afloat/library"
	"afloat/signin"
	"afloat/source"
	"afloat/state"
)

const (
	apiSite     = "https://api-v2.soundcloud.com"
	webSite     = "https://soundcloud.com"
	answerLimit = 32 << 20
	// idRest is how long no client id is looked for after SoundCloud
	// answered that with an error.
	idRest = 3 * time.Minute
)

// HTTPError is an answer other than 2xx.
type HTTPError struct {
	Status     int
	Path       string
	RetryAfter string
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("soundcloud: HTTP %d for %s", e.Status, e.Path)
}

// Kind is what follows from the answer.
func (e *HTTPError) Kind() source.Kind {
	switch {
	case e.Status == 429:
		return source.Limited
	case e.Status >= 500:
		return source.Passing
	}
	return source.Unclear
}

var (
	errBadData = errors.New("soundcloud: unexpected answer")
	errNetwork = source.Fail(source.Passing, "soundcloud: the request failed")
	errTooMany = errors.New("soundcloud: more songs or lists than are read")
	// ErrNotFound is the answer for a page or a profile that isn't there.
	ErrNotFound = source.Fail(source.Missing, "soundcloud: not there")
)

// answered reports that SoundCloud gave an answer, if a useless one.
func answered(err error) bool {
	var h *HTTPError
	return errors.As(err, &h) || errors.Is(err, errBadData)
}

// Passing reports a failure that may be over soon: no network, too many
// requests, or trouble at SoundCloud.
func Passing(err error) bool { return source.Soon(err) }

// Limited says that SoundCloud asks for quiet.
func Limited(err error) bool { return source.KindOf(err) == source.Limited }

// Client asks SoundCloud. The zero value is not usable; use New.
type Client struct {
	Cache string // the folder that keeps the client id
	Pace  string // the file that keeps how much it may ask, "" for none: see ReadPace
	HTTP  *http.Client
	Log   *slog.Logger
	Most  int // songs that are read of one profile, 0 for as many as this Afloat takes
	// Private, if there is one, is told of every song that any answer calls
	// private, at once and whatever becomes of that answer.
	Private func(library.Key)
	// Access, if there is one, gives the sign-in's value to show with what is
	// the account's: "" for a guest. refused is one that wasn't taken.
	Access func(ctx context.Context, refused string) (string, error)

	mu          sync.Mutex
	clientID    string
	rejectedIDs map[string]bool
	doubted     string // one of them that may be good all the same
	idLookup    *clientIDLookup
	idErr       error
	idRetry     time.Time
	idKept      time.Time // the client id was found just now: until then a refusal isn't its fault
	notBefore   time.Time // SoundCloud asked for quiet until then (Retry-After)
	left        float64   // requests of whole profiles that may go without a pause
	leftAt      time.Time // when that was counted
}

type clientIDLookup struct {
	done      chan struct{}
	id        string
	err       error
	cancelled bool // the discovery starter lost its context
}

// New returns a client that keeps its client id in dir.
func New(dir string, log *slog.Logger) *Client {
	return &Client{Cache: dir, HTTP: &http.Client{Timeout: 20 * time.Second}, Log: log,
		clientID: readClientID(filepath.Join(dir, "client-id"))}
}

// fetch gets u from one of SoundCloud's own hosts, with the token, when
// given, as a header to the API alone. It follows no redirect: that is an
// *HTTPError with its 3xx status. After "too many requests" with a time to
// wait, the API isn't asked again before that. Requests are logged by host
// and path only.
func (c *Client) fetch(ctx context.Context, u, token string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, errBadData
	}
	api := apiOrigin(req.URL)
	if !api && (token != "" || !ownHost(req.URL)) {
		return nil, errBadData
	}
	path := secretSegment.ReplaceAllString(req.URL.Path, "/s-…")
	c.mu.Lock()
	quiet := api && time.Now().Before(c.notBefore)
	c.mu.Unlock()
	if quiet {
		return nil, &HTTPError{Status: 429, Path: path}
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	if token != "" {
		req.Header.Set("Authorization", "OAuth "+token)
	}
	direct := *c.HTTP
	direct.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := direct.Do(req)
	if err != nil {
		c.Log.Info("request", "url", req.URL.Host+path, "err", "transport")
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errNetwork
	}
	defer resp.Body.Close()
	c.Log.Info("request", "url", req.URL.Host+path, "status", resp.StatusCode)
	if resp.StatusCode/100 != 2 {
		h := &HTTPError{Status: resp.StatusCode, Path: path, RetryAfter: resp.Header.Get("Retry-After")}
		if wait, ok := retryAfterAny(h.RetryAfter, time.Now()); ok && api && h.Status == 429 {
			c.mu.Lock()
			if until := time.Now().Add(wait); until.After(c.notBefore) {
				c.notBefore = until
				c.keepPace()
			}
			c.mu.Unlock()
		}
		return nil, h
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, answerLimit+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errNetwork
	}
	if len(body) > answerLimit {
		return nil, errBadData
	}
	return body, nil
}

// apiOrigin reports exactly https://api-v2.soundcloud.com: that scheme and
// host, the default port unnamed, no user part.
func apiOrigin(u *url.URL) bool {
	return u.Scheme == "https" && u.Host == "api-v2.soundcloud.com" && u.User == nil && u.Opaque == ""
}

// ownHost reports an address of SoundCloud's pages or of their scripts.
func ownHost(u *url.URL) bool {
	host := u.Hostname()
	return u.Scheme == "https" && u.User == nil && u.Port() == "" && u.Opaque == "" &&
		(host == "soundcloud.com" || strings.HasSuffix(host, ".soundcloud.com") ||
			host == "sndcdn.com" || strings.HasSuffix(host, ".sndcdn.com"))
}

// ErrSignIn says that the account can't be read: its sign-in isn't taken.
var ErrSignIn = source.Fail(source.SignIn, "soundcloud: the sign-in isn't taken")

// signed is ask for the account that is signed in.
func (c *Client) signed(ctx context.Context, path string, query url.Values, out any) error {
	if c.Access == nil {
		return ErrSignIn
	}
	for refused := ""; ; {
		access, err := c.Access(ctx, refused)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, signin.ErrRenewal) {
			return source.Fail(source.Passing, "soundcloud: the sign-in can't be renewed just now")
		}
		if err != nil || access == "" || access == refused {
			return ErrSignIn
		}
		err = c.askAs(ctx, access, path, query, out)
		var h *HTTPError
		if !errors.As(err, &h) || h.Status != 401 {
			return err
		}
		if refused != "" {
			return ErrSignIn // the new one neither
		}
		refused = access
	}
}

// ask reads an api-v2 path into out, once more with another client id when
// SoundCloud refuses the one it has.
func (c *Client) ask(ctx context.Context, path string, query url.Values, out any) error {
	return c.askAs(ctx, "", path, query, out)
}

func (c *Client) askAs(ctx context.Context, access, path string, query url.Values, out any) error {
	for again := false; ; again = true {
		id, err := c.id(ctx)
		if err != nil {
			return fmt.Errorf("no client id: %w", err)
		}
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		q.Set("client_id", id)
		body, err := c.fetch(ctx, apiSite+path+"?"+q.Encode(), access)
		var h *HTTPError
		if errors.As(err, &h) {
			switch {
			case h.Status == 401 && access != "": // the sign-in's fault, not the client id's
			case h.Status == 401, h.Status == 403:
				if c.reject(id, h.Status) && !again {
					continue
				}
			case h.Status == 404, h.Status == 410:
				return ErrNotFound
			}
		}
		if err != nil {
			return err
		}
		if json.Unmarshal(body, out) != nil {
			return errBadData
		}
		return nil
	}
}

// reject lets a client id go that SoundCloud refused, and reports whether to
// look for another. One found in SoundCloud's scripts just now is kept: then
// what was asked for is refused, not the id. After a 403 that isn't sure
// either way: the id is used again if there is no other.
func (c *Client) reject(id string, status int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.clientID == id && time.Now().Before(c.idKept) {
		return false
	}
	if c.rejectedIDs == nil {
		c.rejectedIDs = make(map[string]bool)
	}
	c.rejectedIDs[id] = true
	if c.clientID == id {
		c.clientID = ""
	}
	if status == 403 {
		c.doubted = id
	}
	return true
}

// id returns the client id in memory or on disk unless rejected, then
// discovers one. Concurrent callers share discovery.
// After one that SoundCloud answered with an error none is tried for three
// minutes, unless another id appears in the file; without an answer the next
// call may retry. A live waiter retries cancelled starters through
// the same lookup path, becoming the starter when no discovery is in progress.
func (c *Client) id(ctx context.Context) (string, error) {
	for {
		c.mu.Lock()
		if err := ctx.Err(); err != nil {
			c.mu.Unlock()
			return "", err
		}
		if c.clientID != "" {
			id := c.clientID
			c.mu.Unlock()
			return id, nil
		}
		if lookup := c.idLookup; lookup != nil {
			c.mu.Unlock()
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-lookup.done:
				if err := ctx.Err(); err != nil {
					return "", err
				}
				if lookup.cancelled {
					continue
				}
				return lookup.id, lookup.err
			}
		}
		file := filepath.Join(c.Cache, "client-id")
		if id := readClientID(file); id != "" && !c.rejectedIDs[id] {
			c.clientID = id
			c.idErr = nil
			c.mu.Unlock()
			return id, nil
		}
		if c.idErr != nil && time.Now().Before(c.idRetry) {
			err := c.idErr
			c.mu.Unlock()
			return "", err
		}
		lookup := &clientIDLookup{done: make(chan struct{})}
		c.idLookup = lookup
		c.mu.Unlock()

		id, err := c.discover(ctx)
		c.mu.Lock()
		if err == nil {
			delete(c.rejectedIDs, id) // the same as before: it is good
			c.idKept = time.Now().Add(idRest)
			if writeErr := state.WriteAtomic(file, []byte(id+"\n")); writeErr != nil {
				c.Log.Warn("client id cache write failed")
			}
		}
		if err != nil && ctx.Err() == nil && c.doubted != "" {
			c.Log.Info("no other client id was found: the one before stays", "err", err)
			id, err, c.idKept = c.doubted, nil, time.Now().Add(idRest)
			delete(c.rejectedIDs, id)
		}
		if err == nil {
			c.doubted = ""
		}
		c.clientID = id
		c.idErr = nil
		if err != nil && ctx.Err() == nil && answered(err) {
			c.idErr, c.idRetry = err, time.Now().Add(idRest)
			c.keepPace()
		}
		lookup.id, lookup.err, lookup.cancelled = id, err, err != nil && ctx.Err() != nil
		c.idLookup = nil
		close(lookup.done)
		c.mu.Unlock()
		return id, err
	}
}

func readClientID(path string) string {
	raw, err := os.ReadFile(path)
	id := strings.TrimSpace(string(raw))
	if err != nil || !clientIDPattern.MatchString(id) {
		return ""
	}
	return id
}

var (
	clientIDPattern = regexp.MustCompile(`^[0-9a-zA-Z]{32}$`)
	scriptPattern   = regexp.MustCompile(`<script[^>]*\ssrc="(https://[^"]+\.js)"`)
	idInScript      = regexp.MustCompile(`client_id\s*:\s*"([0-9a-zA-Z]{32})"`)
	secretSegment   = regexp.MustCompile(`/s-[0-9A-Za-z]+`)
)

// discover finds the public web client id in soundcloud.com's scripts, the
// last one first.
func (c *Client) discover(ctx context.Context) (string, error) {
	page, err := c.fetch(ctx, webSite+"/", "")
	if err != nil {
		return "", err
	}
	scripts := scriptPattern.FindAllSubmatch(page, -1)
	var failed error // the last script SoundCloud did not serve: why no id was found
	for i := len(scripts) - 1; i >= 0; i-- {
		js, err := c.fetch(ctx, string(scripts[i][1]), "")
		if err != nil {
			if Passing(err) || ctx.Err() != nil {
				return "", err
			}
			failed = err
			continue
		}
		if m := idInScript.FindSubmatch(js); m != nil {
			c.Log.Info("discovered client id")
			return string(m[1]), nil
		}
	}
	if failed != nil {
		return "", failed
	}
	return "", fmt.Errorf("%w: no client id in soundcloud.com's scripts", errBadData)
}
