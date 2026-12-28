// Package addon is SoundCloud for Afloat as a program of its own: it answers
// on its standard input and output (see afloat/source). It keeps the
// sign-in.
package addon

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"afloat/internal/childproc"
	"afloat/internal/ytdlp"
	"afloat/signin"
	"afloat/soundcloud"
	"afloat/source"
)

const version = "0.1"

// takes is how many songs at once the Afloat that said so can take. The first
// one doesn't say, and refuses more than 10,000.
func takes(said string) int {
	if n, err := strconv.Atoi(said); err == nil && n > 0 {
		return n
	}
	return 10_000
}

// Run answers until its input ends.
func Run() error { return run(nil) }

// run is for tests, too, which ready the client.
func run(ready func(*http.Client)) error {
	account := os.Getenv("AFLOAT_ACCOUNT")                             // the file with the sign-in; "": nobody signs in
	cache, kept := os.Getenv("AFLOAT_CACHE"), os.Getenv("AFLOAT_KEPT") // its own; what is in the first can be fetched again
	if !filepath.IsAbs(cache) || !filepath.IsAbs(kept) || account != "" && !filepath.IsAbs(account) {
		return errors.New("Afloat starts this program")
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	groups, temp := filepath.Join(cache, "groups"), filepath.Join(cache, "tmp")
	ctx, stop := source.Told()
	defer stop()
	c := soundcloud.New(cache, log)
	c.Most = takes(os.Getenv("AFLOAT_SONGS"))
	if ready != nil {
		ready(c.HTTP)
	}
	sc := soundcloud.Source(c)
	// The computer's own yt-dlp, or the one that YouTube has in its cache, the
	// newer one, is asked for a song whose answer isn't understood here. None is
	// fetched for that.
	lent, may := os.Getenv("AFLOAT_LENT"), atomic.Bool{}
	look := &ytdlp.Looker{Groups: groups, Temp: temp}
	own := sc.Stream
	sc.Stream = func(ctx context.Context, w source.Want) (source.Stream, error) {
		s, odd := own(ctx, w)
		if source.KindOf(odd) != source.Odd {
			return s, odd
		}
		log.Info("a lookup was left to yt-dlp", "reason", odd)
		s, err := look.Stream(ctx, w)
		if lacks := (source.Lacks{}); errors.As(err, &lacks) {
			err = source.Fail(source.Unclear, odd.Error())
		}
		return s, err
	}
	s := &source.Server{Source: sc, Version: version, Sites: []string{"soundcloud.com", "www.soundcloud.com", "m.soundcloud.com", "on.soundcloud.com"},
		Keep: may.Store} // not while the listener wants none but the computer's
	c.Private = s.Private
	var keeper *signin.Keeper
	if account != "" {
		sc.Account.SignIn = soundcloud.SignIn(c, func() *signin.Keeper { return keeper })
	}
	var why atomic.Value // the file couldn't be used, until somebody signs in
	why.Store("")
	if in := sc.Account.SignIn; in != nil {
		is := in.State
		in.State = func() source.Signed {
			s := is()
			if s.ID != 0 {
				why.Store("")
			} else if !s.Held {
				s.Why = why.Load().(string)
			}
			return s
		}
	}
	begun := false
	s.Begin = func(ctx context.Context) error {
		for _, folder := range []string{kept, cache} {
			if err := source.Alone(ctx, filepath.Join(folder, "lock"), source.Leaving); err != nil {
				return err
			}
		}
		if err := errors.Join(childproc.SetupGroups(groups), childproc.Temp(temp)); err != nil {
			return err
		}
		begun = true
		c.ReadPace(filepath.Join(kept, "pace.json"))
		look.Keeper = ytdlp.Keep(ctx, cache, false, func() bool { return false }, log)
		look.Keeper.Lent = func() string {
			if !may.Load() || !filepath.IsAbs(lent) {
				return ""
			}
			return lent
		}
		if account == "" {
			return nil
		}
		// Whoever had this folder has left, so another one is another Afloat.
		var err error
		if keeper, err = c.KeepSignIn(ctx, account, 3*time.Second); err != nil {
			log.Error("no sign-in", "err", err)
			if keeper != nil {
				why.Store(err.Error())
			}
		}
		if keeper != nil {
			keeper.Changed = s.Signed
			if ready != nil {
				ready(keeper.HTTP)
			}
		}
		return nil
	}
	err := s.Run(ctx, os.Stdin, os.Stdout)
	if keeper != nil {
		keeper.Settle()
	}
	if begun {
		childproc.StopLeftGroups(groups)
		childproc.CleanDir(temp)
	}
	return err
}
