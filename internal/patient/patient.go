// Package patient lets tests wait on a busy computer.
package patient

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// Waited is how long some program of this computer was ready and got no
// processor, since it started. 0 where the system doesn't say (Linux does).
func Waited() time.Duration {
	raw, _ := os.ReadFile("/proc/pressure/cpu")
	var a, b, c float64
	var us int64
	fmt.Sscanf(string(raw), "some avg10=%f avg60=%f avg300=%f total=%d", &a, &b, &c, &us)
	return time.Duration(us) * time.Microsecond
}

// For ends after d, for a test that waits for something to happen. On a calm
// computer that is d. While others keep it busy, what they made somebody wait
// doesn't count, up to six times d in all: then something that doesn't come is
// told apart from something that didn't get its turn.
func For(d time.Duration) (over func() bool) {
	began, before := time.Now(), Waited()
	return func() bool {
		all := time.Since(began)
		return all > d && (all > 6*d || all-(Waited()-before) > d)
	}
}

// Context lasts for that.
func Context(t *testing.T, d time.Duration) context.Context {
	ctx, stop := context.WithCancelCause(t.Context())
	over := For(d)
	go func() {
		defer stop(context.DeadlineExceeded)
		for !over() && ctx.Err() == nil {
			time.Sleep(5 * time.Millisecond)
		}
	}()
	return ctx
}
