package source

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"afloat/internal/childproc"
	"afloat/library"
)

// Program is a source outside. It is started when it is asked something, and
// again after it ended.
type Program struct {
	Command func() *exec.Cmd
	Wait    time.Duration // for a sign of life: an answer, or that it is still at it
	Grace   time.Duration // to finish and leave once its input has ended; 0: usualGrace
	Idle    time.Duration // after which one that is asked nothing is ended; 0: never
	// Known is for the two that Afloat knows: who it must be. nil: anybody,
	// who can be neither, and is believed less.
	Known   *Known
	Changed func()                               // what Tool says is another now; on any goroutine
	Log     func(id library.Source, line string) // what it writes for its log, or nil

	// Was is what was remembered of the run before, and Remember is given what
	// is to be. Only for one that signs in.
	Was      Remembered
	Remember func(Remembered) error

	known chan struct{} // closed once it said who is signed in

	said hello // in its first run; what it takes and can do doesn't change after that

	mu       sync.Mutex
	run      *run      // that answers
	starting *starting // the one under way
	last     *run      // the newest process, also while it starts or leaves
	closed   bool
	n        int64
	ends     []time.Time // of its last runs
	rest     time.Time   // it asked for quiet until then
	used     time.Time   // when it was asked last
	tool     Tool
	keeps    *bool // whether that may be kept up to date, as far as it was said

	remembering sync.Mutex // so that what is remembered last is what holds
}

// Remembered is what Afloat knows of a sign-in while its source doesn't run.
// Silence never counts as signed out.
type Remembered struct {
	Signed
	Out bool `json:"out,omitempty"` // it is to be erased, and wasn't yet
}

// Known is a source that Afloat knows, though it doesn't bring it along.
type Known struct {
	ID    library.Source
	Takes func(text string) bool // an address of its own

	Artist     func(address string) (library.List, bool) // as Source has them
	ArtistList func(id string) (library.List, bool)
	Page       func(text string) (string, bool) // as Account has it

	// Private is told of a song that turned out to be private. Nothing that is
	// said after that is taken in before it returns.
	Private func(library.Key)
}

type starting struct {
	over chan struct{}
	run  *run
	err  error
}

// waiting is a question that is under way.
type waiting struct {
	songs songs // that came before the rest of the answer
	parts []saidPart
	more  bool     // so there is a rest, with a count
	news  []answer // of an account that is still read, not taken in yet
	much  int      // bytes of all that came
	got   chan answer
	still chan struct{}
}

type run struct {
	cmd     *exec.Cmd
	group   *childproc.Group
	in      io.WriteCloser
	out     io.Closer
	mute    chan struct{} // closed once it says nothing any more
	over    chan struct{} // and once it has ended
	leaving chan struct{} // and once it is to leave

	// under the program's lock
	say     chan []byte // to its input, in order
	waiting map[int64]*waiting
	heard   int           // answers that somebody waited for
	greeted bool          // it said who it is
	left    bool          // it is to leave, or has
	rested  bool          // because nobody asked it anything
	stuck   bool          // it was to end, and didn't
	held    time.Duration // that nothing was read, because what it said was still taken in
	holds   time.Time     // since when that is so now

	ending sync.Mutex
	gone   bool // its number may be another's by now
}

// take has f take in something that must be before all that is said after it.
func (p *Program) take(r *run, f func()) {
	p.mu.Lock()
	r.holds = time.Now()
	p.mu.Unlock()
	f()
	p.mu.Lock()
	r.held, r.holds = r.held+time.Since(r.holds), time.Time{}
	p.mu.Unlock()
}

// holding is how long that took until now, in all. It isn't the program's
// fault, so the time that an answer may take doesn't run meanwhile.
func (p *Program) holding(r *run) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if r.holds.IsZero() {
		return r.held
	}
	return r.held + time.Since(r.holds)
}

// kill ends it with all in its group. It may have left that itself, so it is
// ended by its own number, too. What else left may still hold the pipe, so
// that is closed.
func (r *run) kill() {
	r.ending.Lock()
	defer r.ending.Unlock()
	if !r.gone {
		r.group.Kill()
		r.out.Close()
	}
}

func (r *run) reap() {
	r.kill()
	r.group.Over()
	r.ending.Lock()
	r.gone = true
	r.ending.Unlock()
	r.cmd.Wait()
}

// ended says that it has, or does within d.
func (r *run) ended(d time.Duration) bool {
	select {
	case <-r.over:
		return true
	default:
	}
	select {
	case <-r.over:
		return true
	case <-time.After(d):
		return false
	}
}

const (
	usualGrace = 2 * time.Second
	again      = 3               // runs that may end within a minute
	quiet      = time.Minute     // that it is left in peace when it asks for it
	queued     = 256             // questions that it may not have read yet
	margin     = time.Second     // more than its grace, for the end of what is killed
	outIn      = 8 * time.Second // that signing out waits for a source that doesn't answer
)

func (p *Program) grace() time.Duration {
	if p.Grace > 0 {
		return p.Grace
	}
	return usualGrace
}

// let has r leave: it is asked nothing any more, its input ends, and it is
// killed if it takes too long. p.mu is held.
func (p *Program) let(r *run) {
	if p.run == r {
		p.run = nil
	}
	if r.left {
		return
	}
	r.left = true
	close(r.leaving)
	if !r.greeted { // it has nothing to finish
		r.kill()
		return
	}
	go func() {
		select {
		case <-r.over:
		case <-time.After(p.grace()):
			r.kill()
		}
	}()
}

// Load starts it and gives it as a source.
func (p *Program) Load(ctx context.Context) (Source, error) {
	p.known = make(chan struct{})
	nobody := p.Was == Remembered{} // is remembered
	if _, err := p.running(ctx, time.After(p.Wait+margin)); err != nil {
		return Source{}, err
	}
	if p.Known != nil && p.said.SignIn != nil && nobody { // so it isn't known yet
		select {
		case <-p.known:
		case <-time.After(p.Wait):
		case <-ctx.Done():
		}
	}
	return p.source(), nil
}

// Said is who it said it is, to be remembered; see As.
func (p *Program) Said() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	raw, _ := json.Marshal(p.said)
	return raw
}

// As gives it as a source though it doesn't run, as it said it is another
// time. It is started when it is asked.
func (p *Program) As(said []byte) (Source, error) {
	var h hello
	p.mu.Lock()
	ok := json.Unmarshal(said, &h) == nil && p.fits(h)
	if ok && p.said.ID == "" {
		p.said = h
	}
	if p.known == nil {
		p.known = make(chan struct{})
	}
	p.mu.Unlock()
	if !ok {
		return Source{}, Fail(Unclear, "not a source")
	}
	return p.source(), nil
}

func (p *Program) source() Source {
	id := library.Source(p.said.ID)
	s := Source{ID: id, Name: library.Short(p.said.Name), Takes: p.takes, Needs: p.said.Needs, Pictures: p.said.Pictures}
	one := func(a answer, err error) ([]library.Place, error) {
		if err != nil {
			return nil, err
		}
		return p.places(a)
	}
	for _, can := range p.said.Can {
		switch can {
		case "search":
			s.Search = func(ctx context.Context, words string) ([]library.Place, error) {
				return one(p.ask(ctx, question{Ask: can, Words: words}))
			}
		case "open":
			s.Open = func(ctx context.Context, address string) (l library.List, _ []library.Place, _ error) {
				a, err := p.ask(ctx, question{Ask: can, Address: address})
				if a.List != nil {
					if l = p.list(*a.List); l.Address == "" && p.Known == nil {
						l.Address = address
					}
					l.Fetched = time.Now()
				}
				places, err := one(a, err)
				for _, o := range places {
					if a.List != nil {
						l.Songs = append(l.Songs, o.Key)
					}
				}
				return l, places, err
			}
		case "after":
			s.After = func(ctx context.Context, of library.Place) ([]library.Place, error) {
				return one(p.ask(ctx, question{Ask: can, ID: of.Key.ID()}))
			}
		case "further":
			s.Further = func(ctx context.Context, of library.Place) ([]library.Place, error) {
				return one(p.ask(ctx, question{Ask: can, ID: of.Key.ID()}))
			}
		case "ask":
			s.Ask = func(ctx context.Context, of library.Place) ([]library.Place, error) {
				got, err := one(p.ask(ctx, question{Ask: can, ID: of.Key.ID(), Address: of.Address}))
				if err != nil {
					return nil, err
				}
				for _, o := range got {
					if o.Key == of.Key {
						return []library.Place{o}, nil
					}
				}
				return nil, Fail(Missing, p.said.ID+": not there")
			}
		case "stream":
			s.Stream = func(ctx context.Context, w Want) (Stream, error) {
				a, err := p.ask(ctx, question{Ask: can, Address: w.Address, CutOff: w.CutOff, Way: w.Way, Early: w.Early})
				if err != nil {
					return Stream{By: a.By}, err
				}
				return p.stream(a)
			}
		case "again":
			s.Again = func(ctx context.Context, by, way string, failed error) (string, error) {
				kind, why, _ := wrong(failed)
				a, err := p.ask(ctx, question{Ask: can, By: by, Way: way, Kind: kind, Why: why})
				if err == nil && !a.Again {
					err = ErrNoUse
				}
				return a.Way, err
			}
		case "played":
			s.Played = func(ctx context.Context, by, way string) error {
				p.tell(question{Ask: can, By: by, Way: way})
				return nil
			}
		case "songs":
			s.Songs = func(ctx context.Context, numbers []string) ([]library.Place, error) {
				return one(p.ask(ctx, question{Ask: can, Numbers: numbers}))
			}
		case "drawn":
			s.Drawn = func(ctx context.Context, of library.Place) ([]float64, error) {
				a, err := p.ask(ctx, question{Ask: can, ID: of.Key.ID(), Address: of.Address, Waveform: of.Waveform})
				if err == nil && (len(a.Drawn) == 0 || len(a.Drawn) > 100_000) {
					err = Fail(Unclear, p.said.ID+": no picture of the sound")
				}
				if err != nil {
					return nil, err
				}
				return a.Drawn, nil
			}
		case "lists":
			s.Lists = func(ctx context.Context, words string) ([]FoundList, error) {
				a, err := p.ask(ctx, question{Ask: can, Words: words})
				if err != nil {
					return nil, err
				}
				out := []FoundList{}
				for _, l := range a.Found {
					if p.takes(l.Address) {
						out = append(out, FoundList{List: p.list(l), By: p.text(l.By), Songs: max(0, l.Holds), Cover: l.Cover})
					}
				}
				return out, nil
			}
		}
	}
	if p.Known != nil {
		s.Artist, s.ArtistList = p.Known.Artist, p.Known.ArtistList
		if slices.Contains(p.said.Can, "library") {
			s.Account = p.account()
		}
	}
	return s
}

// account is what one that Afloat knows tells of people. Somebody else's is
// asked nothing of the kind.
func (p *Program) account() *Account {
	return &Account{Page: p.Known.Page,
		People: func(ctx context.Context, text string) ([]Person, error) {
			a, err := p.ask(ctx, question{Ask: "people", Words: text})
			if err != nil {
				return nil, err
			}
			out := []Person{}
			for _, one := range a.People {
				out = append(out, Person(one))
			}
			return out, nil
		},
		Profile: func(ctx context.Context, page string) (int64, string, error) {
			a, err := p.ask(ctx, question{Ask: "profile", Address: page})
			if err == nil && (len(a.People) != 1 || a.People[0].ID <= 0) {
				err = Fail(Unclear, p.said.ID+": it doesn't say whose profile that is")
			}
			if err != nil {
				return 0, "", err
			}
			return a.People[0].ID, a.People[0].Name, nil
		},
		SignIn: p.signingIn(), Library: p.library}
}

// signingIn is that of a source that says where one signs in, on a site of its
// own.
func (p *Program) signingIn() *SigningIn {
	at := p.said.SignIn
	if at == nil || !p.Known.Takes(at.Page) || !strings.HasPrefix(at.Page, "https://"+at.Site+"/") || len(at.Cookies) == 0 || len(at.Cookies) > 5 {
		return nil
	}
	return &SigningIn{Page: *at,
		State: func() Signed {
			p.mu.Lock()
			defer p.mu.Unlock()
			return p.signed()
		},
		Who: func(ctx context.Context, values []string) (int64, string, error) {
			a, err := p.ask(ctx, question{Ask: "who", Values: values})
			if err == nil && (len(a.People) != 1 || a.People[0].ID <= 0) {
				err = Fail(Unclear, p.said.ID+": it doesn't say who that is")
			}
			if err != nil {
				return 0, "", err
			}
			return a.People[0].ID, a.People[0].Name, nil
		},
		Take: func(ctx context.Context, id int64, pasted bool) error {
			_, err := p.ask(ctx, question{Ask: "take", Profile: id, Pasted: pasted})
			return err
		},
		Out: func(ctx context.Context) error {
			// Whoever runs is told so at once, in a way that is never called off, and
			// whoever starts from now on before it is asked anything.
			p.mu.Lock()
			p.Was = Remembered{Out: true}
			if r := p.run; r != nil && !r.put(question{Ask: "signout"}) {
				p.let(r) // it reads nothing: the next one is told
			}
			p.mu.Unlock()
			noted := p.remember()
			ctx, stop := context.WithTimeout(ctx, outIn)
			defer stop()
			a, err := p.ask(ctx, question{Ask: "signout"})               // to hear what came of it
			if err != nil && (a.Error == "" || KindOf(err) != Unclear) { // it doesn't say itself why not
				if noted != nil {
					return fmt.Errorf("the add-on doesn't answer, and that couldn't be noted for later: %w", noted)
				}
				return ErrLater
			}
			return err
		},
		Settle: func() {}, // Close waits for that
	}
}

// signed is who is signed in. p.mu is held.
func (p *Program) signed() Signed {
	if p.Was.Out {
		return Signed{}
	}
	return p.Was.Signed
}

// hears takes in who the program says is signed in.
func (p *Program) hears(now Signed) {
	now.Name, now.Why = p.text(now.Name), p.text(now.Why)
	p.mu.Lock()
	before := p.Was
	switch {
	case p.Was.Out && now.ID != 0: // it wasn't told yet
	case now.Held: // by another Afloat: nothing is known of it but that
		p.Was.Held = true
	default:
		if now.ID == 0 && now.Why == "" && !p.Was.Out { // only its first run saw what was wrong; that holds until somebody signs in
			now.Why = p.Was.Why
		}
		p.Was = Remembered{Signed: now}
	}
	news := p.Was != before
	select {
	case <-p.known:
	default:
		close(p.known)
	}
	p.mu.Unlock()
	if news {
		p.remember()
		if p.Changed != nil {
			p.Changed()
		}
	}
}

func (p *Program) remember() error {
	if p.Remember == nil {
		return nil
	}
	p.remembering.Lock()
	defer p.remembering.Unlock()
	p.mu.Lock()
	now := p.Was
	p.mu.Unlock()
	now.Held = false
	return p.Remember(now)
}

// library reads an account. What the program says while it reads is taken in by
// whoever asked, so that nothing else on the line waits for it.
func (p *Program) library(ctx context.Context, profile int64, signed bool, first func(library.Part, []library.Place), step func(string, int, int)) ([]library.Part, []library.Place, error) {
	id := library.Source(p.said.ID)
	sofar := map[string]library.Part{}
	var bad error
	a, err := p.ask(ctx, question{Ask: "library", Profile: profile, Signed: signed}, func(a answer) {
		if a.Step != nil && step != nil {
			step(a.Step.What, a.Step.At, a.Step.Of)
		}
		if a.SoFar == nil || first == nil {
			return
		}
		places, err := p.places(a)
		if err != nil {
			bad = err
			return
		}
		part := a.SoFar.part(p.list, id)
		if was := sofar[part.Name]; !a.Anew {
			part.Likes, part.Lists = append(was.Likes, part.Likes...), append(was.Lists, part.Lists...)
		}
		sofar[part.Name] = part
		part.Likes, part.Lists = slices.Clone(part.Likes), slices.Clone(part.Lists)
		for i := range part.Lists {
			part.Lists[i].Songs = slices.Clone(part.Lists[i].Songs)
		}
		first(part, places)
	})
	if bad != nil {
		return nil, nil, bad
	}
	var parts []library.Part
	for _, one := range a.Parts {
		parts = append(parts, one.part(p.list, id))
	}
	places, far := p.places(a)
	if far != nil {
		return nil, nil, far
	}
	return parts, places, err
}

// list is l as the library has it.
func (p *Program) list(l saidList) library.List {
	out := library.List{ID: p.said.ID + ":" + l.ID, Title: p.text(l.Title), Kind: p.text(l.Kind), Private: l.Private, Fetched: l.Fetched}
	if p.takes(l.Address) {
		out.Address = l.Address
	}
	for _, s := range l.Songs {
		out.Songs = append(out.Songs, library.KeyOf(library.Source(p.said.ID), s))
	}
	return out
}

// text is a name that it gives. Somebody else's is cut here already.
func (p *Program) text(s string) string {
	if p.Known != nil {
		return s
	}
	return library.Short(s)
}

// State is what it says of the program that it needs.
func (p *Program) State() Tool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tool
}

// Let says whether that program may be kept up to date. A later run is told so
// before it is asked anything.
func (p *Program) Let(on bool) {
	p.mu.Lock()
	p.tool.Kept, p.keeps = on, &on
	p.mu.Unlock()
	p.tell(question{Ask: "keep", On: on})
}

func (p *Program) stream(a answer) (Stream, error) {
	s := Stream{By: a.By}
	if a.Stream == nil {
		return s, Fail(Unclear, p.said.ID+": no stream")
	}
	plain := a.Stream.Plain && p.Known != nil
	u, err := url.Parse(a.Stream.URL)
	if err != nil || u.Scheme != "https" && !(plain && u.Scheme == "http") || u.Hostname() == "" || u.User != nil {
		return s, Fail(Unclear, p.said.ID+": not an address of a stream")
	}
	s.URL, s.Plain, s.HLS, s.Length = a.Stream.URL, plain, a.Stream.HLS, seconds(a.Stream.Length)
	s.Headers, s.Cookies, s.Excerpt, s.Quiet = a.Stream.Headers, a.Stream.Cookies, a.Stream.Excerpt, a.Stream.Quiet
	return s, nil
}

func (p *Program) places(a answer) (out []library.Place, err error) {
	most := SongsMax
	if a.Parts != nil {
		most = accountMax
	}
	if len(a.Songs) > most { // cut, it would look like the whole
		return nil, Fail(Unclear, p.said.ID+": too many songs at once")
	}
	for _, s := range a.Songs {
		if p.takes(s.Address) { // it speaks for its own pages only
			out = append(out, s.place(library.Source(p.said.ID)))
		}
	}
	return out, nil
}

func (p *Program) takes(text string) bool {
	if p.Known != nil {
		return p.Known.Takes(text)
	}
	u, err := url.Parse(strings.TrimSpace(text))
	return err == nil && u.Scheme == "https" && u.User == nil && slices.Contains(p.said.Sites, strings.ToLower(u.Hostname()))
}

// taken are the sites of the sources that Afloat knows, with all below them,
// and what names no site in the internet.
var taken = []string{"soundcloud.com", "snd.sc", "sndcdn.com", "soundcloud.app.goo.gl",
	"youtube.com", "youtu.be", "youtube-nocookie.com", "googlevideo.com", "ytimg.com", "youtubei.googleapis.com", "youtube.googleapis.com",
	"localhost", "local", "localdomain", "internal", "intranet", "lan", "home", "arpa", "invalid"}

var site = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]*[a-z0-9])?\.)+([a-z]{2,}|xn--[a-z0-9-]+)$`)

// free says that a source from outside may take the addresses of host.
func free(host string) bool {
	return site.MatchString(host) && !slices.ContainsFunc(taken, func(t string) bool { return host == t || strings.HasSuffix(host, "."+t) })
}

// fits says that h is who may answer here.
func (p *Program) fits(h hello) bool {
	if h.Afloat != Line || p.said.ID != "" && h.ID != p.said.ID {
		return false
	}
	if p.Known != nil {
		return h.ID == string(p.Known.ID)
	}
	return library.Outside(library.Source(h.ID)) && h.ID != string(library.Server) && !slices.ContainsFunc(slices.Concat(h.Sites, h.Pictures), func(s string) bool { return !free(s) })
}

// longest is how long a question may take, however often it says that it is
// still at it. A song may wait two minutes for yt-dlp, and then be asked for
// in three ways.
func (p *Program) longest(ask string) time.Duration {
	switch ask {
	case "open": // a long list, each piece of which may take its time
		if p.Known != nil {
			return 15 * time.Minute
		}
	case "stream", "again":
		return 5 * time.Minute
	case "library": // a large one, read gently
		return 2 * time.Hour
	case "who": // which is asked again where there is no network just then
		return 3 * time.Minute
	}
	return time.Minute
}

// tell says something that wants no answer, if it runs.
func (p *Program) tell(q question) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.run != nil {
		p.used = time.Now()
		p.run.put(q)
	}
}

// put hands q to whoever writes, and says whether there was room. The
// program's lock is held, so that questions go out in order.
func (r *run) put(q question) bool {
	line, _ := json.Marshal(q)
	select {
	case r.say <- append(line, '\n'):
		return true
	default: // it doesn't read
		return false
	}
}

// ask puts a question and waits for its answer. news is told what comes on the
// way to it.
func (p *Program) ask(ctx context.Context, q question, news ...func(answer)) (answer, error) {
	ctx, stop := context.WithTimeout(ctx, p.longest(q.Ask))
	defer stop()
	late := time.NewTimer(p.Wait)
	defer late.Stop()
	p.mu.Lock()
	resting := time.Now().Before(p.rest)
	p.mu.Unlock()
	if resting {
		return answer{}, Fail(Limited, p.said.ID+": it asked for quiet")
	}
	var r *run
	w := &waiting{got: make(chan answer, 1), still: make(chan struct{}, 1)}
	for heard := 0; ; {
		var err error
		if r, err = p.running(ctx, late.C); err != nil {
			return answer{}, err
		}
		p.mu.Lock()
		if r.left { // meanwhile
			p.mu.Unlock()
			continue
		}
		p.n++
		q.N, p.used, heard = p.n, time.Now(), r.heard
		if !r.put(q) {
			p.mu.Unlock()
			return answer{}, Fail(Passing, p.said.ID+": it reads no questions")
		}
		r.waiting[q.N] = w
		p.mu.Unlock()
		defer func() {
			p.mu.Lock()
			if _, open := r.waiting[q.N]; open { // nobody wants it any more
				delete(r.waiting, q.N)
				r.put(question{Off: q.N})
			}
			p.used = time.Now()
			p.mu.Unlock()
		}()
		return p.hear(ctx, r, w, late, heard, news)
	}
}

// hear waits for the answer.
func (p *Program) hear(ctx context.Context, r *run, w *waiting, late *time.Timer, heard int, news []func(answer)) (answer, error) {
	tell := func() {
		p.mu.Lock()
		all := w.news
		w.news = nil
		p.mu.Unlock()
		for _, a := range all {
			for _, f := range news {
				f(a)
			}
		}
	}
	held := p.holding(r)
	for {
		select {
		case a := <-w.got:
			tell()
			return p.meant(a)
		case <-w.still:
			tell()
			late.Reset(p.Wait)
			held = p.holding(r)
		case <-r.mute:
			select {
			case a := <-w.got: // it was its last word
				tell()
				return p.meant(a)
			default:
			}
			return answer{}, Fail(Passing, p.said.ID+": it ended")
		case <-late.C:
			if now := p.holding(r); now > held {
				late.Reset(now - held)
				held = now
				continue
			}
			p.mu.Lock()
			if r.heard == heard { // it hangs: a new run may do better, and a few are enough
				p.let(r)
			}
			p.mu.Unlock()
			return answer{}, p.late()
		case <-ctx.Done():
			return answer{}, p.off(ctx)
		}
	}
}

// meant is a as an answer or an error. What somebody else's add-on says went
// wrong is only its kind: its words could be taken for another's trouble.
func (p *Program) meant(a answer) (answer, error) {
	if a.Error == "" {
		return a, nil
	}
	kind := kinds[a.Error]
	if p.Known == nil {
		if kind == Limited {
			p.mu.Lock()
			p.rest = time.Now().Add(quiet)
			p.mu.Unlock()
		}
		return answer{By: a.By}, Fail(kind, p.said.ID+": it says that it failed")
	}
	if a.Lacks != "" {
		return answer{By: a.By}, Lacks{library.Short(a.Lacks)}
	}
	if len(a.Errors) > 1 {
		all := &several{text: library.Short(a.Why)}
		for _, word := range a.Errors[:min(len(a.Errors), 20)] {
			all.all = append(all.all, Fail(kinds[word], word))
		}
		return a, all
	}
	return a, Fail(kind, library.Short(a.Why))
}

func (p *Program) late() error { return Fail(Passing, p.said.ID+": no answer in time") }

func (p *Program) off(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return p.late()
	}
	return ctx.Err()
}

// running gives the run that answers. Where there is none it is started for
// all who ask, so that one who is called off neither waits nor ends it.
func (p *Program) running(ctx context.Context, late <-chan time.Time) (*run, error) {
	p.mu.Lock()
	if r := p.run; r != nil {
		p.mu.Unlock()
		return r, nil
	}
	s := p.starting
	if s == nil {
		s = &starting{over: make(chan struct{})}
		p.starting = s
		go func() {
			r, err := p.start()
			p.mu.Lock()
			s.run, s.err, p.starting = r, err, nil
			p.mu.Unlock()
			close(s.over)
		}()
	}
	p.mu.Unlock()
	select {
	case <-s.over:
		return s.run, s.err
	case <-late:
		return nil, p.late()
	case <-ctx.Done():
		return nil, p.off(ctx)
	}
}

// start runs the program and hears who it is. Two never run beside each other:
// they would share its folder.
func (p *Program) start() (*run, error) {
	p.mu.Lock()
	before, limit := p.last, p.grace()+margin
	if before != nil && before.stuck { // that was waited for once
		limit = 0
	}
	p.mu.Unlock()
	ended := before == nil || before.ended(limit)
	p.mu.Lock()
	if !ended {
		before.stuck = true
		p.mu.Unlock()
		return nil, Fail(Passing, p.said.ID+": it doesn't end")
	}
	p.ends = slices.DeleteFunc(p.ends, func(t time.Time) bool { return time.Since(t) > time.Minute })
	often, closed := len(p.ends) >= again, p.closed
	p.mu.Unlock()
	if closed || often {
		return nil, Fail(Passing, p.said.ID+": it keeps ending")
	}
	cmd := p.Command()
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if p.Log != nil {
		cmd.Stderr = &logged{say: func(line string) {
			p.mu.Lock()
			id := library.Source(p.said.ID)
			p.mu.Unlock()
			p.Log(id, line)
		}}
	}
	cmd.WaitDelay = margin
	group := childproc.Of(cmd)
	if err := group.Start(p.Known == nil); err != nil { // others may not heed that their input ended when Afloat is gone
		return nil, Fail(Unclear, "a source can't be started")
	}
	r := &run{cmd: cmd, group: group, in: in, out: out, say: make(chan []byte, queued), waiting: map[int64]*waiting{}, mute: make(chan struct{}), over: make(chan struct{}), leaving: make(chan struct{})}
	first := make(chan hello, 1)
	p.mu.Lock()
	p.last = r
	if p.closed {
		p.let(r)
	}
	p.mu.Unlock()
	go r.write()
	go p.read(r, first)
	var h hello
	wait := time.NewTimer(p.Wait)
	defer wait.Stop()
	select {
	case h = <-first:
	case <-wait.C:
		r.kill()
		return nil, p.late()
	}
	for i := range h.Sites {
		h.Sites[i] = strings.ToLower(h.Sites[i])
	}
	if !p.fits(h) {
		r.kill()
		return nil, Fail(Unclear, "not a source")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.said.ID == "" {
		p.said = h
	}
	if r.greeted = true; !r.left {
		p.run, p.used = r, time.Now()
		if p.keeps != nil {
			r.put(question{Ask: "keep", On: *p.keeps})
		}
		if p.Was.Out { // before anything is asked with it
			r.put(question{Ask: "signout"})
		}
		if p.Idle > 0 {
			go p.idle(r)
		}
	}
	return r, nil
}

// write hands it the questions, and then its input's end.
func (r *run) write() {
	defer r.in.Close()
	for {
		select {
		case line := <-r.say:
			if _, err := r.in.Write(line); err != nil {
				return
			}
		case <-r.leaving:
			for { // what was said before that
				select {
				case line := <-r.say:
					if _, err := r.in.Write(line); err != nil {
						return
					}
				default:
					return
				}
			}
		case <-r.over:
			return
		}
	}
}

// limit is how many bytes one answer may have in all its lines.
func (p *Program) limit() int {
	if p.Known != nil {
		return 64 * most
	}
	return 8 * most
}

// read hears what it says until it ends, and reaps it.
func (p *Program) read(r *run, first chan<- hello) {
	from := lines{bufio.NewReaderSize(r.out.(io.Reader), 64<<10)}
	var h hello
	if line, long, err := from.next(most); err == nil && !long {
		_ = json.Unmarshal(line, &h)
	}
	first <- h
	var idle talk
	for {
		line, long, err := from.next(most)
		if err != nil {
			break
		}
		var a answer
		if long {
			a = answer{N: number(line), Error: "unclear", Why: "its answer is too large"}
		} else if json.Unmarshal(line, &a) != nil {
			continue
		}
		private := p.Known != nil && p.Known.Private != nil && len(a.Private) > 0
		if private { // there may be thousands at once, and none may be missed
			p.take(r, func() {
				for _, id := range a.Private {
					p.Known.Private(library.KeyOf(p.Known.ID, id))
				}
			})
		}
		if a.Account != nil && p.Known != nil {
			p.take(r, func() { p.hears(*a.Account) }) // it is written down
		}
		p.mu.Lock()
		w, empty := r.waiting[a.N], a.Still || a.Step != nil || a.SoFar != nil || a.More && len(a.Songs) == 0
		if w != nil {
			r.heard++
			goesOn := a.Still
			if w.much += len(line); w.much > p.limit() {
				a, w.songs, w.parts, w.news, w.more = answer{N: a.N, Error: "unclear", Why: "its answer is too large"}, nil, nil, nil, false
			}
			switch {
			case a.Still:
			case a.Step != nil || a.SoFar != nil:
				if a.SoFar != nil {
					a.Songs, w.songs = append(w.songs, a.Songs...), nil
				}
				w.news, goesOn = append(w.news, a), true
			default:
				w.songs, w.parts = append(w.songs, a.Songs...), append(w.parts, a.Parts...)
				a.Songs, a.Parts, goesOn = w.songs, w.parts, a.More && len(w.songs) <= accountMax
				if w.more = w.more || a.More; !goesOn && w.more && a.Count != len(a.Songs)+len(a.Parts) {
					a = answer{N: a.N, Error: "passing", Why: "a piece of its answer is missing"}
				}
			}
			if goesOn {
				select {
				case w.still <- struct{}{}:
				default:
				}
			} else {
				w.got <- a
				delete(r.waiting, a.N)
			}
		}
		news := false
		if a.N == 0 && a.Tool != nil {
			now := Tool{Program: library.Short(a.Tool.Program), Version: library.Short(a.Tool.Version), Here: a.Tool.Here, Ours: a.Tool.Ours, Kept: a.Tool.Kept, Fetched: a.Tool.Fetched, Trouble: library.Short(a.Tool.Trouble)}
			news, p.tool = now != p.tool, now
		}
		p.mu.Unlock()
		if news && p.Changed != nil {
			p.Changed()
		}
		if (w == nil && !private || empty) && idle.tooMuch(len(line)) {
			break
		}
	}
	p.mu.Lock()
	p.let(r)
	if !r.rested {
		p.ends = append(p.ends, time.Now())
	}
	p.mu.Unlock()
	close(r.mute)
	r.reap()
	close(r.over)
}

// talk measures what is said that nobody waits for: a hundred short lines a
// second, and forty seconds' worth at once.
type talk struct {
	since time.Time
	much  float64
}

func (t *talk) tooMuch(bytes int) bool {
	now := time.Now()
	t.much = max(0, t.much-100*now.Sub(t.since).Seconds()) + 1 + float64(bytes)/4096
	t.since = now
	return t.much > 4000
}

// idle ends r once it was asked nothing for a while.
func (p *Program) idle(r *run) {
	every := time.NewTicker(p.Idle / 4)
	defer every.Stop()
	for {
		select {
		case <-r.over:
			return
		case <-every.C:
			p.mu.Lock()
			if len(r.waiting) == 0 && time.Since(p.used) > p.Idle && !r.left {
				r.rested = true
				p.let(r)
			}
			p.mu.Unlock()
		}
	}
}

// Close ends it for good, and waits until it has left, but not for ever: its
// end may not be told, and a start may hang on a drive that is gone.
func (p *Program) Close() {
	p.mu.Lock()
	p.closed = true
	s, r := p.starting, p.last
	if r != nil {
		p.let(r)
	}
	p.mu.Unlock()
	if r != nil {
		r.ended(p.grace() + margin)
	}
	if s == nil {
		return
	}
	select {
	case <-s.over: // what came of it is killed
	case <-time.After(margin):
		return
	}
	p.mu.Lock()
	last := p.last
	p.mu.Unlock()
	if last != nil && last != r {
		last.ended(margin)
	}
}

// logged hands over what is written to it line by line, cut.
type logged struct {
	say  func(line string)
	line []byte
	n    int
}

func (l *logged) Write(b []byte) (int, error) {
	for _, c := range b {
		if c != '\n' {
			if len(l.line) < 500 {
				l.line = append(l.line, c)
			}
			continue
		}
		if l.n++; l.n <= 10000 { // of one run
			l.say(library.Short(string(l.line)))
		}
		l.line = l.line[:0]
	}
	return len(b), nil
}
