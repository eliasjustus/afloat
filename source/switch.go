package source

import (
	"context"
	"errors"
	"sync"

	"afloat/library"
)

// Switch turns a source off and on. One that is off is asked nothing: what is
// under way ends, and what comes late is no answer any more.
type Switch struct {
	mu   sync.Mutex
	ctx  context.Context // of what is asked while it is on; nil: it is off
	stop func()
	last error // of the last question that said something of how it is

	there func() bool // that there is anybody to ask; nil: always
}

// Switched is o with a switch, which is on. One that has a switch keeps it.
func Switched(o Source) Source {
	if o.Switch != nil {
		return o
	}
	s := &Switch{}
	s.Set(true)
	o.Switch = s
	if f := o.Search; f != nil {
		o.Search = func(ctx context.Context, words string) ([]library.Place, error) {
			return ask(s, ctx, func(ctx context.Context) ([]library.Place, error) { return f(ctx, words) })
		}
	}
	if f := o.Open; f != nil {
		o.Open = func(ctx context.Context, address string) (library.List, []library.Place, error) {
			return ask2(s, ctx, func(ctx context.Context) (library.List, []library.Place, error) { return f(ctx, address) })
		}
	}
	if f := o.After; f != nil {
		o.After = func(ctx context.Context, p library.Place) ([]library.Place, error) {
			return ask(s, ctx, func(ctx context.Context) ([]library.Place, error) { return f(ctx, p) })
		}
	}
	if f := o.Further; f != nil {
		o.Further = func(ctx context.Context, p library.Place) ([]library.Place, error) {
			return ask(s, ctx, func(ctx context.Context) ([]library.Place, error) { return f(ctx, p) })
		}
	}
	if f := o.Ask; f != nil {
		o.Ask = func(ctx context.Context, p library.Place) ([]library.Place, error) {
			return ask(s, ctx, func(ctx context.Context) ([]library.Place, error) { return f(ctx, p) })
		}
	}
	if f := o.Stream; f != nil {
		o.Stream = func(ctx context.Context, w Want) (Stream, error) {
			return ask(s, ctx, func(ctx context.Context) (Stream, error) { return f(ctx, w) })
		}
	}
	if f := o.Again; f != nil {
		o.Again = func(ctx context.Context, by, way string, failed error) (string, error) {
			return ask(s, ctx, func(ctx context.Context) (string, error) { return f(ctx, by, way, failed) })
		}
	}
	if f := o.Played; f != nil {
		o.Played = func(ctx context.Context, by, way string) error {
			_, err := ask(s, ctx, func(ctx context.Context) (struct{}, error) { return struct{}{}, f(ctx, by, way) })
			return err
		}
	}
	if f := o.Drawn; f != nil {
		o.Drawn = func(ctx context.Context, p library.Place) ([]float64, error) {
			return ask(s, ctx, func(ctx context.Context) ([]float64, error) { return f(ctx, p) })
		}
	}
	if f := o.Songs; f != nil {
		o.Songs = func(ctx context.Context, numbers []string) ([]library.Place, error) {
			return ask(s, ctx, func(ctx context.Context) ([]library.Place, error) { return f(ctx, numbers) })
		}
	}
	if f := o.Lists; f != nil {
		o.Lists = func(ctx context.Context, words string) ([]FoundList, error) {
			return ask(s, ctx, func(ctx context.Context) ([]FoundList, error) { return f(ctx, words) })
		}
	}
	if o.Account != nil {
		o.Account = o.Account.switched(s)
	}
	return o
}

func (a Account) switched(s *Switch) *Account {
	was := a
	if was.People != nil {
		a.People = func(ctx context.Context, text string) ([]Person, error) {
			return ask(s, ctx, func(ctx context.Context) ([]Person, error) { return was.People(ctx, text) })
		}
	}
	if was.Profile != nil {
		a.Profile = func(ctx context.Context, page string) (int64, string, error) {
			return ask2(s, ctx, func(ctx context.Context) (int64, string, error) { return was.Profile(ctx, page) })
		}
	}
	if was.SignIn != nil {
		in := *was.SignIn
		in.Who = func(ctx context.Context, values []string) (int64, string, error) {
			return ask2(s, ctx, func(ctx context.Context) (int64, string, error) { return was.SignIn.Who(ctx, values) })
		}
		a.SignIn = &in
	}
	if was.Library != nil {
		a.Library = func(ctx context.Context, profile int64, signed bool, first func(library.Part, []library.Place), step func(string, int, int)) ([]library.Part, []library.Place, error) {
			return ask2(s, ctx, func(ctx context.Context) ([]library.Part, []library.Place, error) {
				return was.Library(ctx, profile, signed, first, step)
			})
		}
	}
	return &a
}

func ask[T any](s *Switch, ctx context.Context, f func(context.Context) (T, error)) (T, error) {
	_, got, err := ask2(s, ctx, func(ctx context.Context) (struct{}, T, error) {
		got, err := f(ctx)
		return struct{}{}, got, err
	})
	return got, err
}

func ask2[A, B any](s *Switch, ctx context.Context, f func(context.Context) (A, B, error)) (a A, b B, err error) {
	s.mu.Lock()
	on := s.ctx
	s.mu.Unlock()
	if on == nil {
		return a, b, Fail(Off, "it is turned off")
	}
	its, stop := context.WithCancel(ctx)
	defer stop()
	defer context.AfterFunc(on, stop)()
	x, y, err := f(its)
	if on.Err() != nil {
		return a, b, Fail(Off, "it was turned off")
	}
	if ctx.Err() == nil && !errors.Is(err, ErrNoUse) {
		s.mu.Lock()
		s.last = err
		s.mu.Unlock()
	}
	return x, y, err
}

// Within is ctx for what is fetched from it outside its own functions: it ends
// with ctx, or once it is turned off.
func (s *Switch) Within(ctx context.Context) context.Context {
	if s == nil {
		return ctx
	}
	s.mu.Lock()
	on := s.ctx
	s.mu.Unlock()
	its, stop := context.WithCancel(ctx)
	if on == nil || s.there != nil && !s.there() {
		stop()
		return its
	}
	forget := context.AfterFunc(on, stop)
	context.AfterFunc(its, func() { forget() })
	return its
}

// On says that it is on. A source without a switch always is.
func (s *Switch) On() bool {
	if s == nil {
		return true
	}
	s.mu.Lock()
	on := s.ctx != nil
	s.mu.Unlock()
	return on && (s.there == nil || s.there())
}

// anew ends what is under way: somebody else answers now, or nobody.
func (s *Switch) anew() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last = nil; s.ctx != nil {
		s.stop()
		s.ctx, s.stop = context.WithCancel(context.Background())
	}
}

// Set turns it on or off, and reports whether that changed anything.
func (s *Switch) Set(on bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if on == (s.ctx != nil) {
		return false
	}
	if s.last = nil; on {
		s.ctx, s.stop = context.WithCancel(context.Background())
		return true
	}
	s.stop()
	s.ctx = nil
	return true
}

// Anew forgets what the last question ran into: it was put right.
func (s *Switch) Anew() {
	if s != nil {
		s.mu.Lock()
		s.last = nil
		s.mu.Unlock()
	}
}

// Trouble is what the last question to it ran into, nil if it answered.
func (s *Switch) Trouble() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}
