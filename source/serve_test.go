package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"afloat/library"
)

const pages = "https://known.example/"

func known(id string) library.Place {
	return library.Place{Key: library.KeyOf(library.YouTube, id), Address: pages + id, Title: "Song " + id, Artist: "Nobody", Recorded: "Somebody", Length: 100 * time.Second,
		Cover: "https://pictures.example/" + id, Waveform: "https://waves.example/" + id, Public: true, Preview: true}
}

// invented is what the tests' own program answers for as an add-on of one that
// Afloat knows. dir is where it notes what happens to it.
func invented(dir string) Source {
	note := func(what string) {
		f, _ := os.OpenFile(filepath.Join(dir, "notes"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		f.WriteString(what + "\n")
		f.Close()
	}
	return Source{ID: library.YouTube, Name: "Known", Pictures: []string{"pictures.example"}, Needs: []string{"tool"},
		Search: func(ctx context.Context, words string) ([]library.Place, error) {
			switch words {
			case "waits":
				note("waits")
				<-ctx.Done()
				note("called off")
				return nil, ctx.Err()
			case "takes long":
				time.Sleep(3 * time.Second)
			case "huge":
				p := known("a")
				p.Title = strings.Repeat("x", most+10)
				return []library.Place{p}, nil
			case "many":
				return slices.Repeat([]library.Place{known("a")}, SongsMax+1), nil
			case "long names":
				p := known("a")
				p.Title = strings.Repeat("誰", 200)
				return slices.Repeat([]library.Place{p}, SongsMax), nil
			case "half":
				return slices.Repeat([]library.Place{known("a")}, piece+1), errors.New("it broke off")
			case "limited":
				return nil, Fail(Limited, "HTTP error 429")
			case "lacks":
				return nil, fmt.Errorf("it needs one: %w", Lacks{"tool"})
			case "another's":
				p := known("a")
				p.Key = "soundcloud:1"
				return []library.Place{p, known("b")}, nil
			}
			note("asked " + words)
			return []library.Place{known("a")}, nil
		},
		Open: func(ctx context.Context, address string) (library.List, []library.Place, error) {
			if address == pages+"nowhere" {
				return library.List{ID: "youtube:PL2", Title: "All", Kind: "playlist"}, []library.Place{known("a")}, nil
			}
			return library.List{ID: "youtube:PL1", Title: "All", Kind: "playlist", Address: pages + "list"}, []library.Place{known("a"), known("b")}, nil
		},
		Stream: func(ctx context.Context, w Want) (Stream, error) {
			if w.Way == "second" {
				return Stream{URL: "http://media.example/b", Plain: true, By: "two"}, nil
			}
			return Stream{URL: "https://media.example/a?x=1&y=<2>", HLS: true, Length: 90 * time.Second, Headers: map[string]string{"X-A": "1"}, Cookies: "a=1; Domain=media.example", By: "one", Excerpt: true}, nil
		},
		Again: func(ctx context.Context, by, way string, failed error) (string, error) {
			if by != "one" || KindOf(failed) != Passing || !strings.Contains(failed.Error(), "refused") {
				return "", ErrNoUse
			}
			return "second", nil
		},
		Played: func(_ context.Context, by, way string) error { // what can't be repeated
			note("began")
			time.Sleep(700 * time.Millisecond)
			note("finished " + by + " " + way)
			return nil
		}}
}

func serveInvented(dir string) {
	beat = 200 * time.Millisecond
	var mu sync.Mutex
	kept := false
	s := &Server{Source: invented(dir), Version: "9", Sites: []string{"known.example"},
		Tool: func() Tool {
			mu.Lock()
			defer mu.Unlock()
			if kept {
				return Tool{Program: "tool", Version: "2", Kept: true}
			}
			return Tool{Program: "tool", Version: "1"}
		},
		Keep: func(on bool) { mu.Lock(); kept = on; mu.Unlock() }}
	search := s.Source.Search
	s.Source.Search = func(ctx context.Context, words string) ([]library.Place, error) {
		if n, err := strconv.Atoi(strings.TrimPrefix(words, "hides ")); err == nil {
			for i := range n {
				s.Private(library.KeyOf(library.YouTube, fmt.Sprint(i)))
			}
		}
		return search(ctx, words)
	}
	fmt.Fprintln(os.Stderr, "said for the log")
	s.Run(context.Background(), os.Stdin, os.Stdout)
}

// served is that program, started as Afloat starts an add-on it knows.
func served(t *testing.T, with ...func(*Program)) (p *Program, s Source, notes func() []string) {
	dir := t.TempDir()
	p = &Program{Wait: 5 * time.Second, Grace: 5 * time.Second, Known: &Known{ID: library.YouTube, Takes: func(text string) bool { return strings.HasPrefix(text, pages) }}, Command: func() *exec.Cmd {
		c := exec.Command(os.Args[0])
		c.Env = []string{"AFLOAT_SERVES=" + dir}
		return c
	}}
	for _, set := range with {
		set(p)
	}
	t.Cleanup(p.Close)
	s, err := p.Load(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return p, s, func() []string {
		b, _ := os.ReadFile(filepath.Join(dir, "notes"))
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

func soon(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("not in time: " + what)
		}
	}
}

// Everything comes over the line as it is said at the other end.
func TestLineCarriesAll(t *testing.T) {
	_, s, _ := served(t)
	was := invented(t.TempDir())
	ctx := t.Context()
	if s.ID != was.ID || s.Name != was.Name || !slices.Equal(s.Pictures, was.Pictures) || !slices.Equal(s.Needs, was.Needs) {
		t.Errorf("%+v", s)
	}
	for _, words := range []string{"blue", "a \"b\"\n<c> \u2028 ü"} {
		if got, err := s.Search(ctx, words); err != nil || !reflect.DeepEqual(got, []library.Place{known("a")}) {
			t.Error(got, err)
		}
	}
	l, places, err := s.Open(ctx, pages+"other")
	if err != nil || l.ID != "youtube:PL1" || l.Kind != "playlist" || l.Address != pages+"list" || l.Title != "All" || l.Fetched.IsZero() || len(places) != 2 {
		t.Error(l, places, err)
	}
	for _, w := range []Want{{Address: pages + "a"}, {Address: pages + "a", CutOff: true, Way: "second"}} {
		got, err := s.Stream(ctx, w)
		if want, _ := was.Stream(ctx, w); err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%+v %v", got, err)
		}
	}
	if way, err := s.Again(ctx, "one", "", Fail(Passing, "connection refused")); err != nil || way != "second" {
		t.Error(way, err)
	}
	if _, err := s.Again(ctx, "two", "second", errors.New("no")); err == nil {
		t.Error("asked for a third")
	}
	if s.After != nil || s.Ask != nil || s.Account != nil {
		t.Error("it can what it can't")
	}
	if got, err := s.Search(ctx, "another's"); err != nil || len(got) != 1 || got[0].Key != "youtube:b" {
		t.Error("spoke for another", got, err)
	}
	if _, err := s.Search(ctx, "lacks"); !errors.As(err, &Lacks{}) || err.Error() != (Lacks{"tool"}).Error() {
		t.Error(err)
	}
}

// Whoever asks no more has the add-on stop, too.
func TestLineCallsOff(t *testing.T) {
	p, s, notes := served(t)
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan error, 1)
	go func() { _, err := s.Search(ctx, "waits"); over <- err }()
	soon(t, "the question", func() bool { return slices.Contains(notes(), "waits") })
	stop()
	if err := <-over; !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	soon(t, "its end", func() bool { return slices.Contains(notes(), "called off") })
	if _, err := s.Search(t.Context(), "blue"); err != nil {
		t.Error(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.run.waiting) != 0 || len(p.ends) != 0 {
		t.Error("something is left of it")
	}
}

// An answer that takes long is waited for as long as it is said to come. One
// that can't be taken fails alone: the add-on may be at something else.
func TestLineLongAnswers(t *testing.T) {
	t.Parallel()
	p, s, _ := served(t)
	p.Wait = 2 * time.Second
	if got, err := s.Search(t.Context(), "takes long"); err != nil || len(got) != 1 {
		t.Error(got, err)
	}
	beside := make(chan error, 1)
	go func() { _, err := s.Search(t.Context(), "takes long"); beside <- err }()
	for _, words := range []string{"huge", "many"} {
		if got, err := s.Search(t.Context(), words); err == nil || got != nil {
			t.Error(words, "was taken")
		}
	}
	if got, err := s.Search(t.Context(), "long names"); err != nil || len(got) != SongsMax || got[SongsMax-1].Title != got[0].Title {
		t.Error(len(got), err)
	}
	if got, err := s.Search(t.Context(), "half"); err == nil || got != nil {
		t.Error("half of it was taken")
	}
	if err := <-beside; err != nil {
		t.Error(err)
	}
	// One that Afloat knows keeps its own quiet: a search that is refused
	// doesn't stop the music.
	if _, err := s.Search(t.Context(), "limited"); KindOf(err) != Limited || !strings.Contains(err.Error(), "429") {
		t.Error(err)
	}
	if _, err := s.Stream(t.Context(), Want{Address: pages + "a"}); err != nil {
		t.Error(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.ends) != 0 {
		t.Error("it was ended")
	}
}

// What it is at when it is to end is finished, and one more never runs beside it.
func TestLineEnds(t *testing.T) {
	t.Parallel()
	p, s, notes := served(t)
	s.Played(t.Context(), "one", "w")
	soon(t, "its start", func() bool { return slices.Contains(notes(), "began") })
	p.mu.Lock()
	first := p.run
	p.let(first)
	p.mu.Unlock()
	if _, err := s.Search(t.Context(), "blue"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-first.over:
	default:
		t.Error("two ran beside each other")
	}
	if got := notes(); !slices.Equal(got, []string{"began", "finished one w", "asked blue"}) {
		t.Errorf("%q", got)
	}
	s.Played(t.Context(), "two", "w")
	soon(t, "its start", func() bool { return len(notes()) == 4 })
	p.Close()
	if got := notes(); got[len(got)-1] != "finished two w" {
		t.Errorf("%q", got)
	}
	if _, err := s.Search(t.Context(), "blue"); err == nil {
		t.Error("it was started again")
	}
}

// One that nobody asks anything is ended, and is there again when it is asked,
// however often.
func TestLineRests(t *testing.T) {
	t.Parallel()
	p, s, _ := served(t, func(p *Program) { p.Idle = 60 * time.Millisecond })
	for range again + 3 {
		if _, err := s.Search(t.Context(), "blue"); err != nil {
			t.Fatal(err)
		}
		soon(t, "its rest", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.run == nil })
	}
	if _, err := s.Search(t.Context(), "takes long"); err != nil {
		t.Error("it was ended at work:", err)
	}
}

// How the program is that it needs is told, and the listener's choice goes there.
func TestLineTellsOfItsTool(t *testing.T) {
	told, logged := make(chan struct{}, 9), make(chan string, 9)
	p, s, _ := served(t, func(p *Program) {
		p.Changed = func() { told <- struct{}{} }
		p.Log = func(_ library.Source, line string) { logged <- line }
	})
	hears := func() {
		t.Helper()
		select {
		case <-told:
		case <-time.After(5 * time.Second):
			t.Fatal("not told")
		}
	}
	hears()
	if p.State() != (Tool{Program: "tool", Version: "1"}) {
		t.Error(p.State())
	}
	if p.Let(true); !p.State().Kept {
		t.Error("not kept")
	}
	hears()
	if p.State() != (Tool{Program: "tool", Version: "2", Kept: true}) {
		t.Error(p.State())
	}
	p.mu.Lock()
	first := p.run
	p.let(first)
	p.mu.Unlock()
	<-first.over
	p.mu.Lock()
	p.tool = Tool{}
	p.mu.Unlock()
	if _, err := s.Search(t.Context(), "blue"); err != nil {
		t.Fatal(err)
	}
	soon(t, "what the listener chose", func() bool { return p.State().Kept })
	if line := <-logged; line != "said for the log" {
		t.Error(line)
	}
}

// Somebody else's words for what went wrong aren't taken for another's trouble,
// and one who claims to be known isn't.
func TestLineTrustsOthersLess(t *testing.T) {
	_, s, err := load(t, "busy")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Search(t.Context(), "song"); KindOf(err) != Limited || strings.Contains(err.Error(), "429") {
		t.Error(err)
	}
	p := &Program{Wait: time.Second, Command: func() *exec.Cmd {
		c := exec.Command(os.Args[0])
		c.Env = []string{"AFLOAT_SERVES=" + t.TempDir()}
		return c
	}}
	t.Cleanup(p.Close)
	if _, err := p.Load(t.Context()); err == nil {
		t.Error("anybody can be YouTube")
	}
	q, _, _ := load(t, "well")
	q.Close()
	q = &Program{Wait: time.Second, Known: &Known{ID: library.YouTube, Takes: func(string) bool { return true }}, Command: q.Command}
	t.Cleanup(q.Close)
	if _, err := q.Load(t.Context()); err == nil {
		t.Error("another was taken for YouTube")
	}
}

// Whatever it writes that nobody asked for costs little, and one that only
// makes noise is ended.
func TestProgramThatIsNoisy(t *testing.T) {
	t.Parallel()
	p, s, err := load(t, "noisy")
	if err != nil {
		t.Fatal(err)
	}
	soon(t, "its end", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return len(p.ends) == 1 })
	for range 9 {
		s.Search(t.Context(), "song")
	}
	p.mu.Lock()
	if len(p.ends) > again {
		t.Error("it was started", len(p.ends), "times")
	}
	p.mu.Unlock()

	p, s, err = load(t, "mumbles")
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	first := p.run
	p.mu.Unlock()
	if _, err := s.Search(t.Context(), "song"); KindOf(err) != Passing {
		t.Error(err)
	}
	select {
	case <-first.over:
	case <-time.After(5 * time.Second):
		t.Error("it hears nothing, and is kept")
	}
}

func TestProgramThatSaysMuch(t *testing.T) {
	_, s, err := load(t, "large")
	if err != nil {
		t.Fatal(err)
	}
	for _, words := range []string{"large", "song", "large", "song"} {
		if _, err := s.Search(t.Context(), words); (err != nil) != (words == "large") || err != nil && !strings.Contains(err.Error(), "too large") && !strings.Contains(err.Error(), "it says that it failed") {
			t.Error(words, err)
		}
	}
	if _, s, err = load(t, "crowded"); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := s.Search(t.Context(), "song"); err == nil {
		t.Error("taken")
	}
	runtime.ReadMemStats(&after)
	if took := (after.TotalAlloc - before.TotalAlloc) >> 20; took > 100 {
		t.Error("it took", took, "MB")
	}
}

// A start that hangs, as on a drive that is gone, holds up neither the
// question nor the end.
func TestProgramThatCannotBeStarted(t *testing.T) {
	t.Parallel()
	hangs := make(chan struct{})
	ran := false
	p := &Program{Wait: 100 * time.Millisecond, Grace: time.Minute, Command: func() *exec.Cmd {
		<-hangs
		ran = true
		c := exec.Command(os.Args[0])
		c.Env = []string{"AFLOAT_STANDIN=well"}
		return c
	}}
	if _, err := p.Load(t.Context()); KindOf(err) != Passing {
		t.Error(err)
	}
	p.mu.Lock()
	s := p.starting
	p.mu.Unlock()
	at := time.Now()
	p.Close()
	if took := time.Since(at); took > 3*time.Second {
		t.Error("the end took", took)
	}
	close(hangs)
	<-s.over
	if s.run != nil {
		<-s.run.over
	}
	if p.run != nil || !ran {
		t.Error("it runs after the end")
	}
}

// An answer in pieces is whole, or none.
func TestProgramThatSaysItInPieces(t *testing.T) {
	t.Parallel()
	p, s, err := load(t, "pieces")
	if err != nil {
		t.Fatal(err)
	}
	for _, words := range []string{"a hole", "no count", "ends", "for ever"} {
		if got, err := s.Search(t.Context(), words); err == nil || got != nil {
			t.Errorf("%s: %d songs were taken", words, len(got))
		}
	}
	soon(t, "the end of the endless one", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return len(p.ends) == 2 })
	p.mu.Lock()
	p.ends = nil
	p.mu.Unlock()
	if got, err := s.Search(t.Context(), "whole"); err != nil || len(got) != 2 {
		t.Error(len(got), err)
	}
	if got, err := s.Search(t.Context(), "other things"); err != nil || len(got) != 2 || s.Account != nil {
		t.Error(len(got), err)
	}
}

// Several things that went wrong stay several.
func TestLineCarriesEveryKind(t *testing.T) {
	p := &Program{Known: &Known{}}
	word, why, _ := wrong(errors.Join(Fail(Missing, "m"), fmt.Errorf("x: %w", Fail(SignIn, "s"))))
	a := answer{Error: word, Why: why, Errors: []string{"missing", "signin"}}
	if _, err := p.meant(a); !Has(err, Missing) || !Has(err, SignIn) || Has(err, Passing) || KindOf(err) != Missing || err.Error() != "m x: s" {
		t.Error(err, KindOf(err))
	}
}

// Its first line is who it is, whatever is told of its tool meanwhile.
func TestLineFirstSaysWhoItIs(t *testing.T) {
	for range 300 {
		var mu sync.Mutex
		n := 0
		s := &Server{Source: Source{ID: library.YouTube, Name: "Known"}, Tool: func() Tool { mu.Lock(); defer mu.Unlock(); n++; return Tool{Version: fmt.Sprint(n)} }}
		told := make(chan struct{})
		go func() { s.Tell(); close(told) }()
		var said strings.Builder
		if err := s.Run(t.Context(), strings.NewReader(""), &said); err != nil {
			t.Fatal(err)
		}
		<-told
		if !strings.HasPrefix(said.String(), `{"afloat":`) {
			t.Fatal(said.String())
		}
	}
}

// What was said just before the end arrives, all of it.
func TestLineLosesNothingAtItsEnd(t *testing.T) {
	for range 20 {
		p, s, notes := served(t)
		s.Played(t.Context(), "one", "a")
		s.Played(t.Context(), "one", "b")
		begun := time.Now()
		p.Close()
		if got := notes(); len(got) != 4 {
			t.Fatal(got, "after", time.Since(begun))
		}
	}
}

// One that says without an end that there is more is stopped by how much that is.
func TestProgramWithoutAnEnd(t *testing.T) {
	t.Parallel()
	_, s, err := load(t, "more")
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	at := time.Now()
	_, err = s.Search(t.Context(), "a")
	runtime.ReadMemStats(&after)
	if took, much := time.Since(at), int64(after.HeapInuse)-int64(before.HeapInuse); KindOf(err) != Unclear || err == nil || took > 20*time.Second || much > 200<<20 {
		t.Errorf("%v after %v with %d MB", err, took, much>>20)
	}
}

// What was said before it was ready isn't lost when nothing more comes. Where
// nothing was said, it doesn't wait.
func TestLineEndsBeforeItIsReady(t *testing.T) {
	for _, said := range []string{"", `{"ask":"played","by":"one"}` + "\n"} {
		began, played := make(chan struct{}), false
		s := &Server{Source: Source{ID: library.YouTube, Name: "Known", Played: func(context.Context, string, string) error { played = true; return nil }},
			Begin: func(ctx context.Context) error {
				close(began)
				select {
				case <-time.After(time.Second):
				case <-ctx.Done():
				}
				return nil
			}}
		at := time.Now()
		if err := s.Run(t.Context(), strings.NewReader(said), io.Discard); err != nil {
			t.Fatal(err)
		}
		<-began
		if took := time.Since(at); played != (said != "") || said == "" && took > 900*time.Millisecond {
			t.Errorf("said %q: played %v after %v", said, played, took)
		}
	}
}

// However many songs are called private at once, all of them are heard, and the
// answer that said so.
func TestLineHearsOfEveryPrivateSong(t *testing.T) {
	heard := map[library.Key]bool{}
	_, s, _ := served(t, func(p *Program) { p.Known.Private = func(k library.Key) { heard[k] = true } })
	for range 3 {
		clear(heard)
		if _, err := s.Search(t.Context(), "hides 10000"); err != nil || len(heard) != 10000 {
			t.Fatal(len(heard), err)
		}
	}
}

// A length is the same on both sides.
func TestLineKeepsLengths(t *testing.T) {
	for ms := range 1_000_000 {
		if d := time.Duration(ms) * time.Millisecond; seconds(d.Seconds()) != d {
			t.Fatal(d, seconds(d.Seconds()))
		}
	}
}

// A list without an address is said to have none by one that is known.
func TestLineListWithoutAnAddress(t *testing.T) {
	_, s, _ := served(t)
	if l, _, err := s.Open(t.Context(), pages+"nowhere"); err != nil || l.ID == "" || l.Address != "" {
		t.Error(l, err)
	}
}

// One that reads the state and is slow to tell it must not have the last word.
func TestLineTellsTheNewestLast(t *testing.T) {
	var state atomic.Int64
	var first atomic.Bool
	reading, on := make(chan struct{}), make(chan struct{})
	var out strings.Builder
	s := &Server{out: &out, Tool: func() Tool {
		now := Tool{Version: fmt.Sprint(state.Load())}
		if first.CompareAndSwap(false, true) {
			close(reading)
			<-on
		}
		return now
	}}
	var both sync.WaitGroup
	both.Go(s.Tell)
	<-reading
	state.Store(1)
	newer := make(chan struct{})
	both.Go(func() { s.Tell(); close(newer) })
	select {
	case <-newer:
	case <-time.After(100 * time.Millisecond): // it waits for the first
	}
	close(on)
	both.Wait()
	said := strings.Split(strings.TrimSpace(out.String()), "\n")
	if last := said[len(said)-1]; !strings.Contains(last, `"1"`) {
		t.Fatal("said last:", last)
	}
}

// A sign-out holds up what comes after it, so it can't undo a sign-in that was
// asked for later. Called off, it is done all the same.
func TestLineSignsOutInOrder(t *testing.T) {
	var mu sync.Mutex
	var did []string
	note := func(what string) { mu.Lock(); did = append(did, what); mu.Unlock() }
	in := &SigningIn{State: func() Signed { return Signed{} },
		Out:  func(context.Context) error { time.Sleep(50 * time.Millisecond); note("out"); return nil },
		Take: func(context.Context, int64, bool) error { note("take"); return nil }}
	s := &Server{Source: Source{ID: library.SoundCloud, Name: "Known", Account: &Account{SignIn: in}}}
	from, to := io.Pipe()
	over := make(chan struct{})
	go func() { s.Run(t.Context(), from, io.Discard); close(over) }()
	io.WriteString(to, `{"ask":"signout"}`+"\n"+`{"n":1,"ask":"signout"}`+"\n"+`{"off":1}`+"\n"+`{"n":2,"ask":"take","profile":7}`+"\n")
	soon(t, "the sign-in", func() bool { mu.Lock(); defer mu.Unlock(); return slices.Contains(did, "take") })
	to.Close()
	<-over
	if len(did) < 2 || did[0] != "out" || did[len(did)-1] != "take" {
		t.Error(did)
	}
}
