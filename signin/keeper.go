// Package signin keeps the listener's sign-in at SoundCloud: it takes it from
// a browser, renews it, and lets it go. The values are in one file and in the
// two requests they are for, and nowhere else.
package signin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"afloat/state"
)

// Pair is what SoundCloud gives a browser that signed in: the value that is
// shown with each request, and the one that gets the next pair, once.
type Pair struct {
	Access  string    `json:"access"`
	Refresh string    `json:"refresh"`
	Client  string    `json:"client"` // whom it was given to
	Ends    time.Time `json:"ends"`
}

// record is the file.
type record struct {
	Version int    `json:"version"`
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Pair

	Failed   int       `json:"failed,omitempty"` // renewals in a row
	Refused  int       `json:"refused,omitempty"`
	FailedAt time.Time `json:"failed_at,omitzero"`
	Ended    bool      `json:"ended,omitempty"` // the values are gone
}

var (
	// ErrPair is for values that can't be a sign-in.
	ErrPair = errors.New("these are not the values of a sign-in at SoundCloud")
	// ErrEnded says that SoundCloud doesn't know the sign-in any more.
	ErrEnded = errors.New("the sign-in at SoundCloud has ended")
	// ErrRenewal says that there is no value to use now, but may be later.
	ErrRenewal = errors.New("the sign-in at SoundCloud could not be renewed")
	errOff     = errors.New("signed out")
)

const (
	early   = 5 * time.Minute // before the end it is renewed
	usual   = time.Hour       // it lasts, where SoundCloud doesn't say
	longest = 6 * time.Hour   // between two tries
	limit   = 15 * time.Second
)

// Keeper holds the sign-in. Its methods can be called from anywhere.
type Keeper struct {
	HTTP    *http.Client
	Changed func() // what State says is another now; called on any goroutine, which waits for it
	log     *slog.Logger
	file    string
	write   func(file string, data []byte) error
	token   string // the address that renews

	mu       sync.Mutex
	now      *record // nil: signed out. Never changed, only replaced
	kept     []byte  // the file, where a newer Afloat wrote it
	unsaved  bool    // now, or else kept
	renewing *renewal
}

type renewal struct {
	over chan struct{}
	err  error
}

// Open reads the sign-in. One that can't be read is taken away, not kept
// aside: it would hold the values, and a new one is made in a minute. One of a
// newer Afloat stays as it is, for when that one runs again, until the
// listener signs in or out here.
func Open(file string, log *slog.Logger) (*Keeper, error) {
	k := &Keeper{log: log, file: file, write: state.WriteAtomic, token: "https://secure.soundcloud.com/oauth/token",
		HTTP: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	raw, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		if err := k.clear(); err != nil { // of one that never was
			k.log.Error("what is left of a sign-in can't be erased", "err", err)
		}
		return k, nil
	}
	if err != nil {
		return k, fmt.Errorf("the sign-in can't be read: %w", reason(err))
	}
	if state.Newer(raw, 1) {
		k.kept = raw
		return k, errors.New("the sign-in was made by a newer Afloat and is kept for it")
	}
	var r record
	if json.Unmarshal(raw, &r) != nil || !r.readable() {
		os.Remove(file)
		k.clear()
		return k, errors.New("the sign-in was damaged and is gone: sign in again")
	}
	os.Chmod(file, 0o600)
	k.now = &r
	k.resume()
	return k, nil
}

// readable says that what was read is a sign-in.
func (r *record) readable() bool {
	return r.Version == 1 && r.ID > 0 && (r.Ended || plain(r.Access) && plain(r.Refresh) && r.Client != "")
}

// parts are what state.WriteAtomic left when the player was killed in it.
// Each may hold the values.
func (k *Keeper) parts() []string {
	dir, name := filepath.Split(k.file)
	all, _ := os.ReadDir(filepath.Clean(dir))
	var out []string
	for _, e := range all {
		if strings.HasPrefix(e.Name(), "."+name+".") && strings.HasSuffix(e.Name(), ".tmp") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

// resume takes over the newest of the parts if it is whole, of the same
// account and newer than the file: the value in the file may be spent then.
// None stays.
func (k *Keeper) resume() {
	all := k.parts()
	if len(all) == 0 {
		return
	}
	last, err := os.Stat(k.file)
	if err != nil {
		return
	}
	at, found := last.ModTime(), (*record)(nil)
	for _, part := range all {
		var r record
		is, err := os.Lstat(part)
		if err != nil || !is.Mode().IsRegular() || is.ModTime().Before(at) {
			continue
		}
		if raw, err := os.ReadFile(part); err == nil && json.Unmarshal(raw, &r) == nil && r.readable() && r.ID == k.now.ID {
			at, found = is.ModTime(), &r
		}
	}
	if found != nil {
		k.now = found
		if k.unsaved = k.save(found) != nil; k.unsaved {
			return // the part has it until it can be saved
		}
	}
	if err := k.clear(); err != nil {
		k.log.Error("what is left of a sign-in can't be erased", "err", err)
	}
}

func (k *Keeper) clear() (err error) {
	for _, part := range k.parts() {
		if e := os.Remove(part); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = reason(e)
		}
	}
	return err
}

// reason is why a file can't be used, without its name.
func reason(err error) error {
	var p *os.PathError
	if errors.As(err, &p) {
		return p.Err
	}
	return err
}

// State is what may be told of the sign-in.
type State struct {
	ID    int64 // 0: signed out
	Name  string
	Ended bool // or refused again and again: signing in again helps
	Kept  bool // signed out, and the sign-in of a newer Afloat is kept
}

func (k *Keeper) State() State {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.now == nil {
		return State{Kept: k.kept != nil}
	}
	return State{ID: k.now.ID, Name: k.now.Name, Ended: k.now.Ended || k.now.Refused >= 3}
}

func (k *Keeper) changed() {
	if k.Changed != nil {
		k.Changed()
	}
}

// plain says that a value can stand in a header.
func plain(v string) bool {
	return v != "" && len(v) < 8192 && strings.IndexFunc(v, func(r rune) bool { return r > unicode.MaxASCII || r <= ' ' || r == 0x7f }) < 0
}

// NewPair reads what a browser held, or what was pasted. client is whom it
// was given to where the value itself doesn't say so.
func NewPair(access, refresh, client string) (Pair, error) {
	p := Pair{Access: value(access, "oauth_token"), Refresh: value(refresh, "oauth_refresh_token"), Client: client, Ends: time.Now().Add(usual).UTC()}
	if !plain(p.Access) || !plain(p.Refresh) || p.Access == p.Refresh {
		return Pair{}, ErrPair
	}
	if parts := strings.Split(p.Access, "."); len(parts) == 3 {
		var says struct {
			Client string `json:"client_id"`
			Ends   int64  `json:"exp"`
		}
		if raw, err := base64.RawURLEncoding.DecodeString(parts[1]); err == nil && json.Unmarshal(raw, &says) == nil {
			if says.Client != "" {
				p.Client = says.Client
			}
			if says.Ends > 0 && says.Ends < 253402300799 {
				p.Ends = time.Unix(says.Ends, 0).UTC()
			}
		}
	}
	if p.Client == "" {
		return Pair{}, ErrPair
	}
	return p, nil
}

// value is a pasted value without what is often copied with it.
func value(text, name string) string {
	text = strings.TrimSpace(text)
	if rest, ok := strings.CutPrefix(text, name); ok {
		text = strings.TrimLeft(rest, " \t:=")
	}
	return strings.Trim(text, `"' `)
}

// Take makes a pair the sign-in, in place of any other. It is one only once it
// is saved.
func (k *Keeper) Take(id int64, name string, p Pair) error {
	r := &record{Version: 1, ID: id, Name: name, Pair: p}
	defer k.changed()
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.save(r); err != nil {
		if is, bad := os.ReadFile(k.file); bad == nil && holds(is, r) { // it was written all the same
			k.back(k.now, k.kept)
		}
		return fmt.Errorf("the sign-in could not be saved: %w", err)
	}
	k.now, k.kept, k.unsaved, k.renewing = r, nil, false, nil
	return nil
}

// holds says that the file holds r.
func holds(raw []byte, r *record) bool {
	is, err := json.Marshal(r)
	return err == nil && bytes.Equal(raw, is)
}

// back puts in place what was there before a pair that is none: a sign-in,
// what a newer Afloat wrote, or nothing. k.mu is held.
func (k *Keeper) back(now *record, kept []byte) {
	if k.now, k.kept, k.unsaved = now, kept, false; now == nil && kept == nil {
		os.Remove(k.file)
	} else {
		k.unsaved = k.again() != nil
	}
}

// again saves what there is. k.mu is held.
func (k *Keeper) again() error {
	if k.now != nil {
		return k.save(k.now)
	}
	return reason(k.write(k.file, k.kept))
}

// Prove renews a pair that was pasted: whoever else has it can't use it any
// more then. Where SoundCloud refuses it the sign-in from before is back.
func (k *Keeper) Prove(ctx context.Context, id int64, name string, p Pair) error {
	k.mu.Lock()
	before, kept := k.now, k.kept
	k.mu.Unlock()
	if err := k.Take(id, name, p); err != nil {
		return err
	}
	_, err := k.Access(ctx, p.Access)
	if !errors.Is(err, ErrEnded) {
		return nil // it is tried again when it is needed
	}
	defer k.changed()
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.now == nil || k.now.ID != id || !k.now.Ended {
		return err
	}
	k.back(before, kept)
	return err
}

// SignOut erases the values here.
func (k *Keeper) SignOut() error {
	defer k.changed()
	k.mu.Lock()
	defer k.mu.Unlock()
	k.now, k.kept, k.unsaved, k.renewing = nil, nil, false, nil
	left := k.clear()
	if err := os.Remove(k.file); err != nil && !errors.Is(err, os.ErrNotExist) {
		left = reason(err)
	}
	if left != nil {
		return fmt.Errorf("the sign-in could not be erased: %w", left)
	}
	return nil
}

func (k *Keeper) save(r *record) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return reason(k.write(k.file, raw))
}

// Access gives the value to show with a request, "" when signed out. refused
// is one that SoundCloud didn't take. Without a sign-in that can be used there
// is an error: then one asks as a guest.
func (k *Keeper) Access(ctx context.Context, refused string) (string, error) {
	for renewed := false; ; renewed = true {
		k.mu.Lock()
		r := k.now
		if r == nil {
			k.mu.Unlock()
			return "", nil
		}
		if r.Ended {
			k.mu.Unlock()
			return "", ErrEnded
		}
		if k.unsaved && k.save(r) == nil {
			k.unsaved = false
		}
		left := time.Until(r.Ends)
		if refused != r.Access && (left > early || renewed) {
			k.mu.Unlock()
			return r.Access, nil
		}
		good := refused != r.Access && left > 10*time.Second
		now := k.renewing
		if now == nil {
			if wait := next(r); time.Now().Before(wait) {
				k.mu.Unlock()
				if good {
					return r.Access, nil
				}
				return "", ErrRenewal
			}
			// What is spent must find room to be saved.
			if err := k.save(r); err != nil {
				k.mu.Unlock()
				k.log.Error("the sign-in is not renewed: it could not be saved", "err", err)
				if good {
					return r.Access, nil
				}
				return "", ErrRenewal
			}
			now = &renewal{over: make(chan struct{})}
			k.renewing = now
			// Once it is sent it is spent: nobody who leaves ends it.
			go k.renew(context.WithoutCancel(ctx), r, now)
		}
		k.mu.Unlock()
		if good { // it does until then
			return r.Access, nil
		}
		select {
		case <-now.over:
		case <-ctx.Done():
			return "", ctx.Err()
		}
		if now.err != nil {
			return "", now.err
		}
		refused = "" // of the one before
	}
}

// next is when a renewal may be tried again. A clock that was set back
// doesn't put it off for longer than the wait itself.
func next(r *record) time.Time {
	if r.Failed == 0 {
		return time.Time{}
	}
	wait := longest
	if r.Failed < 10 {
		wait = min(wait, time.Minute<<(r.Failed-1))
	}
	if now := time.Now(); r.FailedAt.After(now) {
		return time.Time{}
	}
	return r.FailedAt.Add(wait)
}

func (k *Keeper) renew(ctx context.Context, from *record, now *renewal) {
	pair, err := k.exchange(ctx, from.Pair)
	after := *from
	switch {
	case err == nil:
		after.Pair, after.Failed, after.Refused, after.FailedAt = pair, 0, 0, time.Time{}
	case errors.Is(err, ErrEnded):
		after.Pair, after.Ended, after.Failed, after.Refused, after.FailedAt = Pair{}, true, 0, 0, time.Time{}
	default:
		after.Failed, after.FailedAt = min(from.Failed, 1000)+1, time.Now().UTC()
		if after.Refused = 0; errors.Is(err, errRefused) {
			after.Refused = min(from.Refused, 1000) + 1
		}
		k.log.Info("the sign-in was not renewed", "why", err)
		err = ErrRenewal
	}
	k.mu.Lock()
	if k.now != from { // signed out meanwhile, or in anew
		err = errOff
		if k.now != nil {
			err = nil
		}
	} else {
		k.now = &after
		if failed := k.save(&after); failed != nil {
			k.unsaved = true
			k.log.Error("the renewed sign-in could not be saved", "err", failed)
		}
	}
	if k.renewing == now {
		k.renewing = nil
	}
	k.mu.Unlock()
	k.changed() // before whoever waits goes on
	now.err = err
	close(now.over)
}

// Settle waits until no value is under way and what there is is saved, at the
// end of the player.
func (k *Keeper) Settle() {
	k.mu.Lock()
	now := k.renewing
	k.mu.Unlock()
	if now != nil {
		<-now.over // at most limit
	}
	for range 5 {
		k.mu.Lock()
		if k.unsaved && k.again() == nil {
			k.unsaved = false
		}
		left := k.unsaved
		k.mu.Unlock()
		if !left {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	k.log.Error("the sign-in was not saved and is lost")
}

var errRefused = errors.New("refused")

// exchange spends a pair for the next one.
func (k *Keeper) exchange(ctx context.Context, p Pair) (Pair, error) {
	ctx, stop := context.WithTimeout(ctx, limit)
	defer stop()
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {p.Client}, "refresh_token": {p.Refresh}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, k.token, strings.NewReader(form.Encode()))
	if err != nil {
		return Pair{}, errors.New("no request")
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := k.HTTP.Do(req)
	if err != nil {
		return Pair{}, errors.New("no connection") // its own words name the address
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var answer struct {
		Error   string  `json:"error"`
		Access  string  `json:"access_token"`
		Refresh string  `json:"refresh_token"`
		Lasts   float64 `json:"expires_in"`
	}
	bad := json.Unmarshal(raw, &answer)
	switch code := res.StatusCode; {
	case code == 400 && err == nil && bad == nil && answer.Error == "invalid_grant":
		return Pair{}, ErrEnded
	case code == 400 || code == 401 || code == 403:
		return Pair{}, fmt.Errorf("%w (%d)", errRefused, code)
	case code/100 != 2:
		return Pair{}, fmt.Errorf("answered %d", code)
	case err != nil || bad != nil:
		return Pair{}, errors.New("no usable answer")
	}
	if answer.Refresh == "" {
		answer.Refresh = p.Refresh
	}
	got, err := NewPair(answer.Access, answer.Refresh, p.Client)
	if err != nil {
		return Pair{}, errors.New("no usable answer")
	}
	now := time.Now().UTC()
	if answer.Lasts > 0 && answer.Lasts < 1e9 {
		got.Ends = now.Add(time.Duration(answer.Lasts) * time.Second)
	}
	if soon := now.Add(2 * early); got.Ends.Before(soon) { // a clock that is wrong here: not again and again
		got.Ends = soon
	}
	return got, nil
}

// Holds says that text has one of the values in it, or half of one.
func (k *Keeper) Holds(text string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.now == nil {
		return false
	}
	for _, v := range []string{k.now.Access, k.now.Refresh} {
		if v != "" && (strings.Contains(text, v) || strings.Contains(text, url.QueryEscape(v))) {
			return true
		}
	}
	return false
}
