package source

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"afloat/internal/lock"
)

// Leaving is how long whoever holds something may take to let it go: a sign-in
// that is being renewed is waited for, and then saved.
const Leaving = 25 * time.Second

// Alone holds file for this process until that ends, so that no two share what
// it stands for. The one before may still be leaving: it is waited for that
// long.
func Alone(ctx context.Context, file string, wait time.Duration) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	for until := time.Now().Add(wait); ; {
		held, err := lock.Take(file)
		if err == nil {
			alone = append(alone, held)
			return nil
		}
		if !errors.Is(err, lock.ErrHeld) {
			return err
		}
		if time.Now().After(until) {
			return fmt.Errorf("another one is running: %w", err)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

var alone []*lock.Held // until this process ends: nothing else may let them go

// Told is the context of an add-on: it ends when the computer asks it to
// leave. That nobody hears it any more doesn't end it at once, as it would
// otherwise: it may have something to save.
func Told() (context.Context, context.CancelFunc) {
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE)
	return signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
}
