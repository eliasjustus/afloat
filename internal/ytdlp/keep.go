package ytdlp

import (
	"cmp"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"afloat/internal/fetch"
	"afloat/source"
	"afloat/state"
)

const (
	releases = "https://github.com/yt-dlp/yt-dlp/releases"
	lowest   = "2026.12.12" // no older one is ever fetched, whoever signed it

	eachDay  = 24 * time.Hour
	eachHour = time.Hour
	soon     = time.Minute    // where there is none at all and nobody answered
	settled  = 72 * time.Hour // the age of a release that nobody needs at once

	sumsLimit = 64 << 10
	fileLimit = 40 << 20
	longest   = 10 * time.Minute
)

// patience is how long a song waits for it. What is fetched goes on.
var patience = 2 * time.Minute

// idle is how long nothing may come. Tests shorten it.
var idle = 20 * time.Second

// ErrNone says that there is no yt-dlp that could run.
var ErrNone = errors.New("no yt-dlp is here")

// errNothing: there is nothing newer to be had, which is no failure.
var (
	errNothing = errors.New("nothing newer")
	errYoung   = fmt.Errorf("%w for long enough", errNothing)
)

// Keeper says which yt-dlp runs, and keeps one of Afloat's own up to date in
// the cache. The computer's own is never changed; the newer of the two runs.
type Keeper struct {
	Changed func()        // what State says is another now; on any goroutine
	Lent    func() string // the cache of another Keeper, whose own may run here too, "" while it may not; never changed here

	cache  string
	log    *slog.Logger
	kept   atomic.Bool // the listener lets Afloat keep one of its own
	needed func() bool // a source that needs it is on
	key    *rsa.PublicKey
	from   string
	direct *http.Client
	now    func() time.Time
	life   context.Context // ends with the player

	mu       sync.Mutex
	note     note
	copies   map[string]Copy // unpacked, by the path of the file
	asked    fileID          // the computer's own whose version was asked for
	its      string          // that version, "" if it doesn't say
	fetching *fetching
}

type fetching struct {
	done chan struct{}
	now  bool // a song waits for it
	got  bool // another one runs now
}

// note is what is remembered from one run to the next.
type note struct {
	Looked time.Time `json:"looked"`           // when it was last looked for a newer one
	Heard  time.Time `json:"heard"`            // and there was an answer that could be trusted
	Now    *own      `json:"now,omitempty"`    // the one of Afloat's own that runs
	Before *own      `json:"before,omitempty"` // and the one before it
	Trial  bool      `json:"trial,omitempty"`  // Now hasn't played anything yet
	Passed []string  `json:"passed,omitempty"` // sums of releases that didn't work here, with the Python that couldn't run them
	Young  bool      `json:"young,omitempty"`  // there is one that was left alone because it is so new

	Trouble string `json:"trouble,omitempty"` // why there is no newer one, though a song needs it: for the listener
}

type own struct {
	Version string `json:"version"`
	Sum     string `json:"sum"`
}

// Keep readies it in cache, which is this run's alone. ctx ends all it does.
func Keep(ctx context.Context, cache string, kept bool, needed func() bool, log *slog.Logger) *Keeper {
	k := &Keeper{cache: cache, log: log, needed: needed, key: theKey(), from: releases, now: time.Now, life: ctx, copies: map[string]Copy{}}
	k.direct = fetch.Client()
	k.kept.Store(kept)
	raw, err := os.ReadFile(k.noteFile())
	if err == nil {
		err = json.Unmarshal(raw, &k.note)
	}
	if err != nil {
		k.note = note{}
	}
	if k.note.Now != nil && !k.whole(k.note.Now) {
		k.note.Now, k.note.Trial = k.note.Before, false
		k.note.Before = nil
		k.note.Looked, k.note.Heard = time.Time{}, time.Time{}
	}
	if k.note.Now != nil && !k.whole(k.note.Now) {
		k.note.Now = nil
	}
	if k.note.Before != nil && !k.whole(k.note.Before) {
		k.note.Before = nil
	}
	k.tidy()
	go func() { k.computers(ctx); k.changed() }()
	return k
}

// ownFolder is where a Keeper has its own, in its cache.
const ownFolder = "yt-dlp-own"

func (k *Keeper) folder() string     { return filepath.Join(k.cache, ownFolder) }
func (k *Keeper) noteFile() string   { return filepath.Join(k.folder(), "note.json") }
func (k *Keeper) file(o *own) string { return filepath.Join(k.folder(), o.Version, release) }
func (k *Keeper) whole(o *own) bool {
	if numbers(o.Version) == nil || len(o.Sum) != 64 {
		return false
	}
	b, err := os.ReadFile(k.file(o))
	return err == nil && fetch.SumsTo(b, o.Sum)
}

// tidy removes what no longer runs: of the releases and of the unpacked
// copies. Only before anything runs.
func (k *Keeper) tidy() {
	keep := []string{"note.json"}
	var files []string
	for _, o := range []*own{k.note.Now, k.note.Before} {
		if o != nil {
			keep, files = append(keep, o.Version), append(files, k.file(o))
		}
	}
	removeOthers(k.folder(), keep...)
	if real, err := LookAbs("yt-dlp"); err == nil {
		files = append(files, real)
	}
	var names []string
	for _, f := range files {
		c, err := Prepare(k.cache, f)
		if err != nil {
			k.log.Info("yt-dlp runs from its archive, which is slower", "err", err)
		}
		if k.copies[f] = c; c.app != "" {
			names = append(names, filepath.Base(c.app))
		}
	}
	removeOthers(filepath.Join(k.cache, apps), names...)
}

// numbers are the parts of a version, nil if it is none.
func numbers(version string) (all []int) {
	if !regexp.MustCompile(`^20\d\d(\.\d{1,6}){2,3}$`).MatchString(version) {
		return nil
	}
	for _, s := range strings.Split(version, ".") {
		n, _ := strconv.Atoi(s)
		all = append(all, n)
	}
	return all
}

// newer: a version that nobody knows is older than any.
func newer(a, b string) bool { return slices.Compare(numbers(a), numbers(b)) > 0 }

// computers is the computer's own yt-dlp and its version. That is read from
// it, or, where it is only a script that leads elsewhere, asked for once.
func (k *Keeper) computers(ctx context.Context) (path, version string) {
	path, err := LookAbs("yt-dlp")
	if err != nil {
		return "", ""
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", ""
	}
	id := identity(info)
	k.mu.Lock()
	its, known := k.its, k.asked == id
	k.mu.Unlock()
	if known {
		return path, its
	}
	if info.Size() < fileLimit {
		b, _ := os.ReadFile(path)
		its = inside(b)
	}
	if its == "" {
		its, _ = k.says(ctx, path)
	}
	if ctx.Err() != nil {
		return path, ""
	}
	k.mu.Lock()
	k.its, k.asked = its, id
	k.mu.Unlock()
	return path, its
}

// says asks a yt-dlp for its version.
func (k *Keeper) says(ctx context.Context, path string, args ...string) (version string, late bool) {
	ctx, stop := context.WithTimeout(ctx, idle)
	defer stop()
	cmd := exec.CommandContext(ctx, path, append(args, "--ignore-config", "--no-plugin-dirs", "--version")...)
	cmd.WaitDelay = time.Second
	cmd.Env = append(os.Environ(), "PYTHONDONTWRITEBYTECODE=1")
	out, err := cmd.Output()
	if v := strings.TrimSpace(string(out)); err == nil && numbers(v) != nil {
		return v, false
	}
	return "", ctx.Err() != nil
}

type beforeKey struct{}

// Command is what runs now, with its first arguments, and a name for it. Where
// there is none, one is fetched first, as long as ctx lasts, but no song waits
// for ever.
func (k *Keeper) Command(ctx context.Context) (path string, args []string, by string, err error) {
	for try := 0; ; try++ {
		path, version, err := k.choose(ctx)
		if err == nil {
			k.log.Debug("yt-dlp", "version", version)
			k.mu.Lock()
			c := k.copies[path]
			k.mu.Unlock()
			real, args := Command(k.cache, path, c)
			by := path + " " + version
			if real == path && filepath.Base(filepath.Dir(filepath.Dir(path))) == ownFolder { // ours needn't be executable
				real, first, err := unpacked(path)
				if err != nil {
					return "", nil, "", ErrNone
				}
				return real, append(first, args...), by, nil
			}
			return real, args, by, nil
		}
		if ctx.Err() != nil {
			return "", nil, "", ctx.Err()
		}
		if try > 0 || !k.fetch(ctx, true) {
			return "", nil, "", cmp.Or(ctx.Err(), ErrNone)
		}
	}
}

// lent is the one that another Keeper runs, unpacked for this one.
func (k *Keeper) lent() (path, version string) {
	if k.Lent == nil {
		return "", ""
	}
	cache := k.Lent()
	if cache == "" {
		return "", ""
	}
	its := &Keeper{cache: cache}
	raw, err := os.ReadFile(its.noteFile())
	if err != nil || json.Unmarshal(raw, &its.note) != nil || its.note.Now == nil || !its.whole(its.note.Now) {
		return "", ""
	}
	path = its.file(its.note.Now)
	k.mu.Lock()
	_, known := k.copies[path]
	k.mu.Unlock()
	if !known {
		c, err := Prepare(k.cache, path)
		if err != nil {
			k.log.Info("yt-dlp runs from its archive, which is slower", "err", err)
		}
		if c.app == "" {
			if _, _, err := unpacked(path); err != nil { // the computer's may run all the same
				return "", ""
			}
		}
		k.mu.Lock()
		k.copies[path] = c
		k.mu.Unlock()
	}
	return path, its.note.Now.Version
}

// choose is the newest one of the computer's, Afloat's own and the lent one.
func (k *Keeper) choose(ctx context.Context) (path, version string, err error) {
	path, version = k.computers(ctx)
	if its, v := k.lent(); its != "" && (path == "" || newer(v, version) && !plugged(path)) {
		path, version = its, v
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.missing()
	o := k.note.Now
	if before, _ := ctx.Value(beforeKey{}).(string); before != "" && o != nil && o.Version == before { // that one didn't play it
		o = k.note.Before
	}
	if o != nil && k.kept.Load() && (path == "" || newer(o.Version, version) && !plugged(path)) {
		return k.file(o), o.Version, nil
	}
	if path == "" {
		return "", "", ErrNone
	}
	return path, version, nil
}

// missing notes what a cleaning program took from the cache meanwhile. Then it
// is time to look for one again.
func (k *Keeper) missing() {
	gone := func(o *own) bool {
		if o == nil {
			return true
		}
		_, err := os.Stat(k.file(o))
		return err != nil
	}
	if k.note.Now == nil || !gone(k.note.Now) {
		return
	}
	k.log.Info("a yt-dlp is gone from the cache", "version", k.note.Now.Version)
	k.note.Now, k.note.Before, k.note.Trial = k.note.Before, nil, false
	if gone(k.note.Now) {
		k.note.Now = nil
	}
	k.note.Looked, k.note.Heard = time.Time{}, time.Time{}
}

// State is what is known of it now. It asks no program anything.
func (k *Keeper) State() source.Tool {
	path, _ := LookAbs("yt-dlp")
	k.mu.Lock()
	defer k.mu.Unlock()
	k.missing()
	t := source.Tool{Program: "yt-dlp", Here: path != "", Kept: k.kept.Load(), Trouble: k.note.Trouble, Fetched: k.fetching != nil && k.fetching.now}
	if path != "" {
		t.Version = k.its
	}
	if o := k.note.Now; o != nil && t.Kept && (path == "" || newer(o.Version, t.Version) && !plugged(path)) {
		t.Version, t.Here, t.Ours = o.Version, true, true
	}
	return t
}

// Let says whether Afloat may keep it up to date.
func (k *Keeper) Let(on bool) { k.kept.Store(on) }

// Again is told why a page that yt-dlp was asked for didn't play, and by which
// that was. If another yt-dlp may do better, it gives a context for one more
// try, of which it may be told in turn.
func (k *Keeper) Again(ctx context.Context, by string, failed error) (context.Context, bool) {
	if ctx.Err() != nil || !maybeOurs(failed) {
		return ctx, false
	}
	path, version, err := k.choose(ctx)
	if err == nil && by != path+" "+version {
		return ctx, true // another runs by now
	}
	k.mu.Lock()
	trial := err == nil && k.note.Trial && k.note.Now != nil && path == k.file(k.note.Now)
	k.mu.Unlock()
	if trial {
		back := context.WithValue(ctx, beforeKey{}, version)
		if _, _, err := k.choose(back); err == nil {
			return back, true
		}
	}
	ctx = context.WithValue(ctx, beforeKey{}, "")
	return ctx, k.fetch(ctx, true)
}

// Played is told that a page plays, and by which yt-dlp it was found, with the
// context it was opened under.
func (k *Keeper) Played(ctx context.Context, by string) {
	path, version, err := k.choose(ctx)
	if err == nil {
		k.played(ctx, path, version, by == path+" "+version)
	}
	go k.fetch(k.life, false)
}

func (k *Keeper) played(ctx context.Context, path, version string, byIt bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.note.Trouble != "" {
		k.note.Trouble = ""
		k.save()
		go k.changed()
	}
	o := k.note.Now
	switch before, _ := ctx.Value(beforeKey{}).(string); {
	case o == nil || !k.note.Trial || !byIt: // one that found it before says nothing of the new one
	case before == o.Version: // the one before played what it didn't
		k.log.Warn("a new yt-dlp plays less than the one before, which stays", "new", o.Version, "before", version)
		k.note.Passed = append(k.note.Passed, o.Sum)
		k.note.Now, k.note.Before, k.note.Trial = k.note.Before, nil, false
		k.save()
	case path == k.file(o):
		k.note.Trial = false
		k.save()
	}
}

// maybeOurs says that a failure can be the tool's, and not the network's or a
// source's that asks for quiet.
func maybeOurs(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrNone) {
		return false
	}
	text := strings.ToLower(err.Error())
	return !slices.ContainsFunc([]string{"http error 429", "network is unreachable", "name resolution", "name or service not known", "no route to host", "connection re", "connection aborted", "timed out", "timeout",
		"temporary failure", "urlopen error", "can't be reached"}, func(s string) bool { return strings.Contains(text, s) })
}

func (k *Keeper) save() {
	raw, _ := json.Marshal(k.note)
	if err := os.MkdirAll(k.folder(), 0o700); err == nil {
		err = state.WriteAtomic(k.noteFile(), raw)
		if err != nil {
			k.log.Warn("what is known of yt-dlp wasn't kept", "err", err)
		}
	}
}

// fetch looks for a newer one, and says whether another runs now. now: a song
// waits for it. Whoever stops waiting doesn't stop it.
func (k *Keeper) fetch(ctx context.Context, now bool) bool {
	if !k.kept.Load() || !k.needed() {
		return false
	}
	path, version := k.computers(ctx)
	k.mu.Lock()
	k.missing()
	f := k.fetching
	if f == nil {
		wait := eachDay
		if now {
			if wait = eachHour; k.note.Young {
				wait = 0
			}
			if path == "" && k.note.Now == nil && !k.note.Heard.Equal(k.note.Looked) {
				wait = soon
			}
		}
		if since := k.now().Sub(k.note.Looked); since >= 0 && since < wait || path != "" && plugged(path) {
			k.mu.Unlock()
			return false
		}
		f = &fetching{done: make(chan struct{}), now: now}
		k.fetching = f
		have := version
		if o := k.note.Now; o != nil && newer(o.Version, have) {
			have = o.Version
		}
		go k.run(f, have)
	}
	f.now = f.now || now
	k.mu.Unlock()
	if !now {
		return false
	}
	k.changed()
	late := time.NewTimer(patience)
	defer late.Stop()
	select {
	case <-late.C:
		return false
	case <-f.done:
		k.mu.Lock()
		young := k.note.Young
		k.mu.Unlock()
		return f.got || young && k.fetch(ctx, true)
	case <-ctx.Done():
		return false
	}
}

func (k *Keeper) changed() {
	if k.Changed != nil {
		k.Changed()
	}
}

func (k *Keeper) run(f *fetching, have string) {
	ctx, stop := context.WithTimeout(k.life, longest)
	defer stop()
	go func() { // it ends as soon as nobody wants it any more
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
				if !k.kept.Load() || !k.needed() {
					stop()
				}
			}
		}
	}()
	o, c, err := k.newest(ctx, have, f)
	k.mu.Lock()
	k.note.Young = errors.Is(err, errYoung)
	k.note.Looked = k.now()
	if err == nil || errors.Is(err, errNothing) || errors.Is(err, errUnfit) {
		k.note.Heard, k.note.Trouble = k.note.Looked, ""
	}
	switch {
	case err == nil:
		if !k.note.Trial { // else that one never played anything
			k.note.Before = k.note.Now
		}
		k.note.Now, k.note.Trial, f.got = o, true, true
		k.copies[k.file(o)] = c
		k.log.Info("another yt-dlp", "version", o.Version, "before", have)
	case errors.Is(err, errUnfit):
		if by := o.Sum + " " + python(); !slices.Contains(k.note.Passed, by) {
			k.note.Passed = append(k.note.Passed, by)
		}
		if f.now {
			k.note.Trouble = unfit
		}
	case !errors.Is(err, errNothing) && ctx.Err() == nil && f.now:
		k.note.Trouble = "Afloat can't fetch a newer yt-dlp. Install one yourself and it is used."
	}
	if err != nil && !errors.Is(err, errNothing) {
		k.log.Info("no newer yt-dlp", "why", err)
	}
	if k.life.Err() == nil || err == nil {
		k.save()
	}
	k.fetching = nil
	k.mu.Unlock()
	close(f.done)
	k.changed()
}

var errUnfit = errors.New("it doesn't run here")

// newest fetches the newest release if it is newer than have, and makes sure
// that it is yt-dlp's and runs. What isn't leaves nothing here.
func (k *Keeper) newest(ctx context.Context, have string, f *fetching) (*own, Copy, error) {
	tag, err := k.tag(ctx)
	if err != nil {
		return nil, Copy{}, err
	}
	if !newer(tag, have) || newer(lowest, tag) {
		return nil, Copy{}, errNothing
	}
	get := func(name string, limit int64) ([]byte, error) {
		return fetch.Get(ctx, k.direct, k.from+"/download/"+tag+"/"+name, limit, idle)
	}
	sums, err := get("SHA2-256SUMS", sumsLimit)
	if err != nil {
		return nil, Copy{}, err
	}
	sig, err := get("SHA2-256SUMS.sig", sumsLimit)
	if err != nil {
		return nil, Copy{}, err
	}
	at, err := signed(k.key, sums, sig)
	if err != nil {
		return nil, Copy{}, err
	}
	sum, ok := sumOf(sums, release)
	if !ok {
		return nil, Copy{}, errors.New("the release has no yt-dlp")
	}
	o := &own{Version: tag, Sum: sum}
	k.mu.Lock()
	passed, unfits, now := slices.Contains(k.note.Passed, sum), slices.Contains(k.note.Passed, sum+" "+python()), f.now
	k.mu.Unlock()
	if unfits {
		return o, Copy{}, errUnfit
	}
	if passed {
		return nil, Copy{}, errNothing
	}
	if !now && k.now().Sub(at) < settled {
		return nil, Copy{}, errYoung
	}
	b, err := get(release, fileLimit)
	if err != nil {
		return nil, Copy{}, err
	}
	if !fetch.SumsTo(b, sum) {
		return nil, Copy{}, errors.New("the file isn't the one that was signed")
	}
	if v := inside(b); v != tag { // an old release under a new name
		return nil, Copy{}, fmt.Errorf("the release %s is %q", tag, v)
	}
	dir := filepath.Dir(k.file(o))
	if err := os.RemoveAll(dir); err != nil {
		return nil, Copy{}, err
	}
	good := false
	defer func() {
		if !good {
			os.RemoveAll(dir)
		}
	}()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, Copy{}, err
	}
	if err := state.WriteAtomic(k.file(o), b); err != nil {
		return nil, Copy{}, err
	}
	c, err := Prepare(k.cache, k.file(o))
	if err != nil {
		if ctx.Err() == nil {
			k.log.Info("yt-dlp runs from its archive, which is slower", "err", err)
		}
	}
	path, first, err := unpacked(k.file(o))
	if c.app != "" {
		path, first = c.program()
	} else if err != nil {
		return o, Copy{}, err
	}
	if says, late := k.says(ctx, path, first...); says != tag {
		if late { // that is no fault of it
			return nil, Copy{}, cmp.Or(ctx.Err(), errors.New("it doesn't answer in time"))
		}
		if c.app != "" {
			os.RemoveAll(c.app)
		}
		return o, Copy{}, errUnfit
	}
	good = true
	return o, c, nil
}

// tag is the name of the newest release: where "latest" leads.
func (k *Keeper) tag(ctx context.Context) (string, error) {
	ctx, stop := context.WithTimeout(ctx, idle)
	defer stop()
	req, err := fetch.Request(ctx, k.from+"/latest")
	if err != nil {
		return "", err
	}
	once := *k.direct
	once.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := once.Do(req)
	if err != nil {
		return "", fetch.ErrAnswer
	}
	resp.Body.Close()
	to, err := url.Parse(resp.Header.Get("Location"))
	if err != nil || resp.StatusCode/100 != 3 {
		return "", fetch.ErrAnswer
	}
	if tag := to.Path[strings.LastIndex(to.Path, "/")+1:]; numbers(tag) != nil {
		return tag, nil
	}
	return "", fetch.ErrAnswer
}
