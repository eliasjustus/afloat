package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Why a lent song can't be had is known only once the decoder has ended, and
// is told however late it comes.
func TestRelaySaysWhyLate(t *testing.T) {
	files := httptest.NewServer(http.NotFoundHandler())
	defer files.Close()
	broken := errors.New("the server can't be reached")
	r := newRig(t, func(r *rig, c *Commands) {
		c.Lookup = func(ctx context.Context, w Want) (Found, error) {
			return Found{Length: 24 * time.Second, Relay: func(context.Context) (string, func() error, error) {
				return files.URL + "/" + strings.TrimPrefix(w.Page, pagePrefix), func() error { time.Sleep(50 * time.Millisecond); return broken }, nil
			}}, nil
		}
	})
	r.p.Load(Source{Location: pagePrefix + "gone.mp3", Duration: 24 * time.Second}, 0, false)
	if ev := r.want(t, Failed); !errors.Is(ev.Err, broken) {
		t.Errorf("%v", ev.Err)
	}
}
