package source

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"afloat/library"
)

// Server answers for a source as a program of its own does: the other end of
// the line.
type Server struct {
	Source  Source
	Version string
	Sites   []string
	Tool    func() Tool   // the program that it needs, or nil
	Keep    func(on bool) // whether that may be kept up to date
	// Begin readies the source once it has said who it is, as long as that may
	// take: the run before may still be leaving. Until then every question waits.
	Begin func(ctx context.Context) error

	telling sync.Mutex
	mu      sync.Mutex
	out     io.Writer
	told    Tool

	signing sync.Mutex
	signed  *Signed // as it was said last
}

// beat is how often it says that it is still at a question. Tests shorten it.
var beat = 3 * time.Second

// readying is how long one that is to end is still given to begin, if it was
// told something before that.
const readying = 5 * time.Second

// Run answers what comes from in until that ends, or ctx does. Then what is
// under way is called off, and it returns once all of it has ended.
func (s *Server) Run(ctx context.Context, in io.Reader, out io.Writer) error {
	ctx, stop := context.WithCancel(ctx)
	var under sync.WaitGroup
	defer under.Wait()
	defer stop()
	who := s.Source.Account
	if who == nil {
		who = &Account{}
	}
	h := hello{Afloat: contract, ID: string(s.Source.ID), Name: s.Source.Name, Version: s.Version, Sites: s.Sites, Pictures: s.Source.Pictures, Needs: s.Source.Needs}
	for _, can := range []struct {
		what string
		does bool
	}{{"search", s.Source.Search != nil}, {"open", s.Source.Open != nil}, {"after", s.Source.After != nil}, {"further", s.Source.Further != nil}, {"ask", s.Source.Ask != nil},
		{"stream", s.Source.Stream != nil}, {"again", s.Source.Again != nil}, {"played", s.Source.Played != nil},
		{"songs", s.Source.Songs != nil}, {"drawn", s.Source.Drawn != nil}, {"lists", s.Source.Lists != nil},
		{"people", who.People != nil}, {"profile", who.Profile != nil}, {"library", who.Library != nil}} {
		if can.does {
			h.Can = append(h.Can, can.what)
		}
	}
	if who.SignIn != nil {
		h.SignIn = &who.SignIn.Page
	}
	line, _ := json.Marshal(h)
	s.mu.Lock() // whatever is told meanwhile comes after who it is
	out.Write(append(line, '\n'))
	s.out = out
	s.mu.Unlock()
	begun, failed := make(chan struct{}), make(chan error, 1)
	under.Go(func() {
		if s.Begin != nil {
			if err := s.Begin(ctx); err != nil {
				failed <- err
				return
			}
		}
		close(begun)
		s.Signed()
		s.Tell()
	})
	// What wants no answer is taken in, in order, before what is asked after it.
	ready := (<-chan struct{})(begun)
	before := ready
	questions, over := make(chan question), make(chan error, 1)
	go func() {
		from := lines{bufio.NewReaderSize(in, 64<<10)}
		for {
			line, long, err := from.next(1 << 20)
			if err != nil {
				over <- err
				return
			}
			var q question
			if long || json.Unmarshal(line, &q) != nil {
				continue
			}
			select {
			case questions <- q:
			case <-ctx.Done():
				return
			}
		}
	}()
	var mu sync.Mutex
	stops := map[int64]func(){}
	for {
		var q question
		select {
		case q = <-questions:
		case err := <-failed:
			return err
		case <-ctx.Done():
			return ctx.Err()
		case err := <-over:
			if errors.Is(err, io.EOF) {
				err = nil
			}
			if before != ready { // something was said that wants no answer
				select {
				case <-ready:
					<-before
				case <-failed:
				case <-time.After(readying): // it waits for another one, say
				}
			}
			return err
		}
		if q.Off != 0 {
			mu.Lock()
			if off := stops[q.Off]; off != nil {
				off()
			}
			mu.Unlock()
			continue
		}
		if q.N == 0 {
			last, done := before, make(chan struct{})
			before = done
			under.Go(func() {
				defer close(done)
				select {
				case <-last:
					if ctx.Err() == nil {
						s.hear(ctx, q, &under)
					}
				case <-ctx.Done():
				}
			})
			continue
		}
		its, off := context.WithCancel(ctx)
		mu.Lock()
		stops[q.N] = off
		mu.Unlock()
		last, done := before, make(chan struct{})
		if q.Ask == "signout" { // else it could undo a sign-in that comes after it
			before = done
		}
		under.Go(func() {
			defer func() {
				select {
				case <-last: // called off, it still doesn't let anything pass
				case <-ctx.Done():
				}
				close(done)
			}()
			over := make(chan struct{})
			under.Go(func() {
				every := time.NewTicker(beat)
				defer every.Stop()
				for {
					select {
					case <-over:
						return
					case <-its.Done():
						return
					case <-every.C:
						s.write(answer{N: q.N, Still: true})
					}
				}
			})
			var a answer
			select {
			case <-last:
				a = s.answer(its, q)
			case <-its.Done():
			}
			close(over)
			mu.Lock()
			delete(stops, q.N)
			mu.Unlock()
			if its.Err() == nil {
				a.N = q.N
				if all := len(a.Songs) + len(a.Parts); len(a.Songs) > piece || len(a.Parts) > 0 {
					a.Count = all
					for ; len(a.Parts) > 0; a.Parts = a.Parts[1:] {
						s.write(answer{N: q.N, Parts: a.Parts[:1], More: true})
					}
					a.Songs = s.pieces(q.N, a.Songs)
				}
				s.write(a)
			}
			off()
		})
	}
}

// hear takes in what wants no answer.
func (s *Server) hear(ctx context.Context, q question, under *sync.WaitGroup) {
	switch {
	case q.Ask == "keep" && s.Keep != nil:
		s.Keep(q.On)
		s.Tell()
	case q.Ask == "signout" && s.Source.Account != nil && s.Source.Account.SignIn != nil:
		s.Source.Account.SignIn.Out(ctx)
		s.signing.Lock()
		s.signed = nil // it is waited for, also where nothing has changed
		s.signing.Unlock()
		s.Signed()
	case q.Ask == "played" && s.Source.Played != nil:
		under.Go(func() { s.Source.Played(ctx, q.By, q.Way) })
	}
}

// Signed says who is signed in, where that has changed.
func (s *Server) Signed() {
	if s.Source.Account == nil || s.Source.Account.SignIn == nil {
		return
	}
	s.signing.Lock() // so that what is said last is what holds
	defer s.signing.Unlock()
	now := s.Source.Account.SignIn.State()
	if s.signed == nil || *s.signed != now {
		s.signed = &now
		s.write(answer{Account: &now})
	}
}

// Tell says how the program is that it needs, where that has changed.
func (s *Server) Tell() {
	if s.Tool == nil {
		return
	}
	s.telling.Lock() // or an older state could be told after a newer one
	defer s.telling.Unlock()
	now := s.Tool()
	s.mu.Lock()
	same := now == s.told || s.out == nil
	if !same {
		s.told = now
	}
	s.mu.Unlock()
	if !same {
		s.write(answer{Tool: &now})
	}
}

// Private says that k, a song of its own, turned out to be private. It is on
// the line before the answer that said so.
func (s *Server) Private(k library.Key) {
	if k.Source() == s.Source.ID {
		s.write(answer{Private: []string{k.ID()}})
	}
}

// pieces says all of songs but the last ones, which it gives back.
func (s *Server) pieces(n int64, all songs) songs {
	for ; len(all) > piece; all = all[piece:] {
		s.write(answer{N: n, Songs: all[:piece], More: true})
	}
	return all
}

// soFar tells question n what is there of an account that is still read. Its
// source gives each part as a whole every time, and only what is new is said.
func (s *Server) soFar(n int64) func(library.Part, []library.Place) {
	told := map[string]saidPart{}
	return func(p library.Part, places []library.Place) {
		now := partOf(p, s.Source.ID)
		was, known := told[p.Name]
		told[p.Name] = now
		news := now
		added := known && len(was.Likes) <= len(now.Likes) && slices.Equal(was.Likes, now.Likes[:len(was.Likes)]) &&
			len(was.Lists) <= len(now.Lists) && reflect.DeepEqual(was.Lists, now.Lists[:len(was.Lists)])
		if added {
			news.Likes, news.Lists = now.Likes[len(was.Likes):], now.Lists[len(was.Lists):]
		}
		var all songs
		for _, o := range places {
			if o.Key.Source() == s.Source.ID {
				all = append(all, songOf(o))
			}
		}
		s.write(answer{N: n, SoFar: &news, Anew: !added, Songs: s.pieces(n, all)})
	}
}

func (s *Server) write(what any) {
	line, err := json.Marshal(what)
	if err == nil && len(line) >= most {
		a, _ := what.(answer)
		line, _ = json.Marshal(answer{N: a.N, Error: wordOf(Unclear), Why: "its answer is too large"})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.out.Write(append(line, '\n')) // where nobody listens any more, its input ends, too
}

func (s *Server) answer(ctx context.Context, q question) (a answer) {
	of, o := s.Source.ID, s.Source
	songs := func(places []library.Place, err error) {
		for _, p := range places {
			if p.Key.Source() == of {
				a.Songs = append(a.Songs, songOf(p))
			}
		}
		if err != nil {
			a.Error, a.Why, a.Lacks = wrong(err)
			if all := allKinds(err); len(all) > 1 {
				for _, k := range all {
					a.Errors = append(a.Errors, wordOf(k))
				}
			}
		}
	}
	at := library.Place{Key: library.KeyOf(of, q.ID), Address: q.Address, Waveform: q.Waveform}
	who := o.Account
	if who == nil {
		who = &Account{}
	}
	switch {
	case q.Ask == "search" && o.Search != nil:
		songs(o.Search(ctx, q.Words))
	case q.Ask == "open" && o.Open != nil:
		l, places, err := o.Open(ctx, q.Address)
		if l.ID != "" {
			a.List = &saidList{ID: own(l.ID, of), Title: l.Title, Address: l.Address, Kind: l.Kind, Private: l.Private}
		}
		songs(places, err)
	case q.Ask == "after" && o.After != nil:
		songs(o.After(ctx, at))
	case q.Ask == "further" && o.Further != nil:
		songs(o.Further(ctx, at))
	case q.Ask == "ask" && o.Ask != nil:
		songs(o.Ask(ctx, at))
	case q.Ask == "songs" && o.Songs != nil:
		songs(o.Songs(ctx, q.Numbers))
	case q.Ask == "drawn" && o.Drawn != nil:
		columns, err := o.Drawn(ctx, at)
		a.Drawn = columns
		songs(nil, err)
	case q.Ask == "lists" && o.Lists != nil:
		found, err := o.Lists(ctx, q.Words)
		for _, l := range found {
			said := listOf(l.List, of)
			said.By, said.Holds, said.Cover = l.By, l.Songs, l.Cover
			a.Found = append(a.Found, said)
		}
		songs(nil, err)
	case q.Ask == "people" && who.People != nil:
		people, err := who.People(ctx, q.Words)
		for _, p := range people {
			a.People = append(a.People, saidPerson(p))
		}
		songs(nil, err)
	case q.Ask == "profile" && who.Profile != nil:
		id, name, err := who.Profile(ctx, q.Address)
		a.People = []saidPerson{{ID: id, Name: name}}
		songs(nil, err)
	case q.Ask == "who" && who.SignIn != nil:
		id, name, err := who.SignIn.Who(ctx, q.Values)
		a.People = []saidPerson{{ID: id, Name: name}}
		songs(nil, err)
	case q.Ask == "take" && who.SignIn != nil:
		songs(nil, who.SignIn.Take(context.WithoutCancel(ctx), q.Profile, q.Pasted))
		s.Signed() // before the answer
	case q.Ask == "signout" && who.SignIn != nil:
		songs(nil, who.SignIn.Out(ctx))
		s.Signed()
	case q.Ask == "library" && who.Library != nil:
		parts, places, err := who.Library(ctx, q.Profile, q.Signed, s.soFar(q.N), func(what string, at, of int) {
			s.write(answer{N: q.N, Step: &saidStep{what, at, of}})
		})
		for _, p := range parts {
			a.Parts = append(a.Parts, partOf(p, of))
		}
		songs(places, err)
	case q.Ask == "stream" && o.Stream != nil:
		found, err := o.Stream(ctx, Want{Address: q.Address, CutOff: q.CutOff, Way: q.Way})
		if a.By = found.By; err != nil {
			songs(nil, err)
			return a
		}
		a.Stream = &saidStream{URL: found.URL, Plain: found.Plain, HLS: found.HLS, Length: found.Length.Seconds(), Headers: found.Headers, Cookies: found.Cookies}
	case q.Ask == "again" && o.Again != nil:
		way, err := o.Again(ctx, q.By, q.Way, Fail(kinds[q.Kind], q.Why))
		a.Way, a.Again = way, err == nil
	default:
		a.Error, a.Why = wordOf(Unclear), "it can't "+strings.ToValidUTF8(q.Ask[:min(len(q.Ask), 20)], "")
	}
	return a
}
