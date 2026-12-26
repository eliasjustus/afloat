package soundcloud

import (
	"context"
	"errors"
	"sync"
	"time"

	"afloat/signin"
	"afloat/source"
)

const (
	meAgain = 5                // times it is asked whose sign-in it is
	stands  = 15 * time.Minute // that values wait to be taken: longer than a question to the listener
)

// SignInPage is where one signs in there.
var SignInPage = source.SignInPage{Page: "https://soundcloud.com/signin", Site: "soundcloud.com", Cookies: []string{"oauth_token", "oauth_refresh_token"}}

var errHeld = source.Fail(source.Passing, "another Afloat has the sign-in just now")

// KeepSignIn has c ask with the sign-in in file. Nobody else may hold that:
// where somebody does for longer than wait, or it can't be read, there is an
// error, and c asks as a guest. Without a keeper it is held.
func (c *Client) KeepSignIn(ctx context.Context, file string, wait time.Duration) (*signin.Keeper, error) {
	c.Access = func(context.Context, string) (string, error) { return "", signin.ErrRenewal }
	if err := source.Alone(ctx, file+".lock", wait); err != nil {
		return nil, err
	}
	k, err := signin.Open(file, c.Log)
	c.Access = k.Access
	return k, err
}

// SignIn is signing in there, with what k keeps. c is asked whose values are.
// k is called for what is there when it is needed, and gives nil while another
// Afloat has it.
func SignIn(c Answers, k func() *signin.Keeper) *source.SigningIn {
	var mu sync.Mutex
	var given signin.Pair // of the last Who, until it is taken
	var who int64
	var name string
	var forget *time.Timer
	return &source.SigningIn{
		Page: SignInPage,
		State: func() source.Signed {
			held := k()
			if held == nil {
				return source.Signed{Held: true}
			}
			s := held.State()
			return source.Signed{ID: s.ID, Name: s.Name, Ended: s.Ended, Kept: s.Kept}
		},
		Who: func(ctx context.Context, values []string) (int64, string, error) {
			if k() == nil {
				return 0, "", errHeld
			}
			if len(values) != 2 {
				return 0, "", kindly(signin.ErrPair)
			}
			pair, err := signin.NewPair(values[0], values[1], "")
			if err != nil { // it doesn't say itself whom it was given to
				id, failed := c.ClientID(ctx)
				if failed != nil {
					return 0, "", failed
				}
				if pair, err = signin.NewPair(values[0], values[1], id); err != nil {
					return 0, "", kindly(err)
				}
			}
			for wait, n := 2*time.Second, 1; ; wait, n = 2*wait, n+1 {
				id, called, err := c.Me(ctx, pair.Access)
				if err == nil {
					mu.Lock()
					defer mu.Unlock()
					given, who, name = pair, id, called
					if forget != nil {
						forget.Stop()
					}
					forget = time.AfterFunc(stands, func() {
						mu.Lock()
						defer mu.Unlock()
						if given == pair {
							given, who = signin.Pair{}, 0
						}
					})
					return id, called, nil
				}
				if n == meAgain || !source.Soon(err) {
					return 0, "", err
				}
				select {
				case <-ctx.Done():
					return 0, "", ctx.Err()
				case <-time.After(wait):
				}
			}
		},
		Take: func(ctx context.Context, id int64, pasted bool) error {
			if k() == nil {
				return errHeld
			}
			mu.Lock()
			pair, its, called := given, who, name
			given, who = signin.Pair{}, 0
			if forget != nil {
				forget.Stop()
			}
			mu.Unlock()
			if id == 0 || id != its {
				return source.Fail(source.Passing, "what was signed in with isn't there any more")
			}
			if pasted {
				return kindly(k().Prove(ctx, id, called, pair))
			}
			return kindly(k().Take(id, called, pair))
		},
		Out: func(context.Context) error {
			if k() == nil {
				return errHeld
			}
			return k().SignOut()
		},
		Settle: func() {
			if k() != nil {
				k().Settle()
			}
		},
	}
}

// kindly gives the keeper's errors the kind that the player goes by.
func kindly(err error) error {
	switch {
	case errors.Is(err, signin.ErrPair):
		return source.Fail(source.Unfit, err.Error())
	case errors.Is(err, signin.ErrEnded):
		return source.Fail(source.SignIn, err.Error())
	}
	return err
}
