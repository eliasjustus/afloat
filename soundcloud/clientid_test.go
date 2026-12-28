package soundcloud

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const oldID, newID = "0123456789abcdef0123456789abcdef", "INVENTEDinvented0123456789abcdef"

// An in-memory HTTP transport lets discovery checks run without local sockets.
type idTransport func(*http.Request) (*http.Response, error)

func (f idTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func idResponse(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
}

func idClient(t *testing.T, transport idTransport) *Client {
	t.Helper()
	c := New(t.TempDir(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.HTTP.Transport = transport
	return c
}

// idWaitContext reports when a caller starts waiting on another lookup.
type idWaitContext struct {
	context.Context
	waiting chan struct{}
	once    sync.Once
}

func (c *idWaitContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.waiting) })
	return c.Context.Done()
}

func TestClientIDLiveWaiterRetriesCancelledStarter(t *testing.T) {
	started := make(chan struct{})
	var hits atomic.Int32
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/" {
			if hits.Add(1) == 1 {
				close(started)
				<-r.Context().Done()
				return nil, r.Context().Err()
			}
			return idResponse(200, `<script src="https://soundcloud.com/id.js"></script>`)
		}
		return idResponse(200, `client_id:"`+newID+`"`)
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	starter := make(chan error, 1)
	go func() { _, err := c.id(ctx); starter <- err }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("starter did not begin discovery")
	}
	waitCtx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	waiterCtx := &idWaitContext{Context: waitCtx, waiting: make(chan struct{})}
	type result struct {
		id  string
		err error
	}
	waiter := make(chan result, 1)
	go func() { id, err := c.id(waiterCtx); waiter <- result{id, err} }()
	select {
	case <-waiterCtx.waiting:
	case <-waitCtx.Done():
		t.Fatal("second request did not wait on the starter")
	}
	cancel()
	if err := <-starter; !errors.Is(err, context.Canceled) {
		t.Fatalf("starter: %v", err)
	}
	got := <-waiter
	if got.err != nil || got.id != newID {
		t.Fatalf("live waiter inherited starter cancellation: id %q, error %v", got.id, got.err)
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("discovery made %d attempts, want 2", got)
	}
}

// Hold the live waiter between its first cancelled lookup and its retry,
// so another starter can begin discovery before the waiter tries again.
type idRetryContext struct {
	context.Context
	waiting  chan struct{}
	retrying chan struct{}
	resume   chan struct{}
	checks   atomic.Int32
}

func (c *idRetryContext) Done() <-chan struct{} {
	select {
	case c.waiting <- struct{}{}:
	default:
	}
	return c.Context.Done()
}

func (c *idRetryContext) Err() error {
	// id's first Err call checks entry; the second checks the waiter's
	// context just after the first starter's lookup.done is closed.
	if c.checks.Add(1) == 2 {
		close(c.retrying)
		<-c.resume
	}
	return c.Context.Err()
}

func TestClientIDLiveWaiterSurvivesTwoCancelledStarters(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusForbidden, http.StatusServiceUnavailable} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
			defer stop()
			started := make(chan struct{}, 2)
			var hits atomic.Int32
			c := idClient(t, func(r *http.Request) (*http.Response, error) {
				if r.URL.Path == "/" {
					if hits.Add(1) <= 2 {
						started <- struct{}{}
						<-r.Context().Done()
						return nil, r.Context().Err()
					}
					if status != http.StatusOK {
						return idResponse(status, "")
					}
					return idResponse(200, `<script src="https://soundcloud.com/id.js"></script>`)
				}
				return idResponse(200, `client_id:"`+newID+`"`)
			})
			if err := os.WriteFile(filepath.Join(c.Cache, "client-id"), []byte(oldID), 0o600); err != nil {
				t.Fatal(err)
			}
			wait := func(ch <-chan struct{}, what string) {
				t.Helper()
				select {
				case <-ch:
				case <-ctx.Done():
					t.Fatalf("timed out waiting for %s", what)
				}
			}
			start := func() (context.CancelFunc, <-chan error) {
				starterCtx, cancel := context.WithCancel(ctx)
				t.Cleanup(cancel)
				done := make(chan error, 1)
				c.reject(oldID, http.StatusUnauthorized)
				go func() { _, err := c.id(starterCtx); done <- err }()
				wait(started, "starter discovery")
				return cancel, done
			}
			cancelFirst, first := start()
			waitCtx := &idRetryContext{Context: ctx, waiting: make(chan struct{}, 8),
				retrying: make(chan struct{}), resume: make(chan struct{})}
			var resume sync.Once
			t.Cleanup(func() { resume.Do(func() { close(waitCtx.resume) }) })
			type result struct {
				id  string
				err error
			}
			resultCh := make(chan result, 1)
			c.reject(oldID, http.StatusUnauthorized)
			go func() { id, err := c.id(waitCtx); resultCh <- result{id, err} }()
			wait(waitCtx.waiting, "waiter joining first discovery")
			cancelFirst()
			if err := <-first; !errors.Is(err, context.Canceled) {
				t.Fatalf("first starter: %v", err)
			}
			wait(waitCtx.retrying, "waiter retry")
			cancelSecond, second := start()
			resume.Do(func() { close(waitCtx.resume) })
			wait(waitCtx.waiting, "waiter joining second discovery")
			cancelSecond()
			if err := <-second; !errors.Is(err, context.Canceled) {
				t.Fatalf("second starter: %v", err)
			}
			got := <-resultCh
			if status == http.StatusOK && (got.err != nil || got.id != newID) {
				t.Fatalf("live waiter inherited another starter's cancellation: id %q, error %v", got.id, got.err)
			}
			if status != http.StatusOK {
				var h *HTTPError
				if !errors.As(got.err, &h) || h.Status != status || got.id != "" {
					t.Fatalf("waiter discovery: id %q, error %v, want HTTP %d", got.id, got.err, status)
				}
			}
			if got := hits.Load(); got != 3 {
				t.Fatalf("discovery made %d attempts, want 3", got)
			}
			c.mu.Lock()
			cached := c.clientID
			c.mu.Unlock()
			if status == http.StatusOK && cached != newID {
				t.Errorf("waiter's discovered id was not cached: %q", cached)
			}
			nextID, nextErr := c.id(ctx)
			if nextID != got.id || (nextErr == nil) != (got.err == nil) {
				t.Errorf("next lookup: id %q, error %v; previous id %q, error %v", nextID, nextErr, got.id, got.err)
			}
			if got := hits.Load(); got != 3 { // an error SoundCloud answered rests first
				t.Errorf("discovery made %d attempts after next lookup, want %d", got, 3)
			}
			wantFile := oldID
			if status == http.StatusOK {
				wantFile = newID + "\n"
			}
			if b, err := os.ReadFile(filepath.Join(c.Cache, "client-id")); err != nil || string(b) != wantFile {
				t.Errorf("client-id = %q, %v, want %q", b, err, wantFile)
			}
		})
	}
}

func TestClientIDSuccessfulLookupIsNotCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/" {
			close(started)
			<-release
			return idResponse(200, `<script src="https://soundcloud.com/id.js"></script>`)
		}
		// The transport has completed successfully as the starter loses its
		// context; its result still belongs to the live waiters.
		cancel()
		return idResponse(200, `client_id:"`+newID+`"`)
	})
	done := make(chan error, 1)
	go func() {
		id, err := c.id(ctx)
		if id != newID && err == nil {
			err = errors.New("successful lookup returned the wrong id")
		}
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("starter did not begin discovery")
	}
	c.mu.Lock()
	lookup := c.idLookup
	c.mu.Unlock()
	once.Do(func() { close(release) })
	if err := <-done; err != nil {
		t.Fatalf("starter: %v", err)
	}
	<-lookup.done
	if lookup.id != newID || lookup.err != nil || lookup.cancelled {
		t.Fatalf("successful shared result: id %q, error %v, cancelled %v", lookup.id, lookup.err, lookup.cancelled)
	}
}

func TestClientIDFailureCooldown(t *testing.T) {
	for _, status := range []int{200, 403, 429, 503} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var hits atomic.Int32
			c := idClient(t, func(*http.Request) (*http.Response, error) {
				hits.Add(1)
				return idResponse(status, "")
			})
			for range 3 {
				if _, err := c.id(context.Background()); err == nil || Passing(err) != (status > 403) {
					t.Fatalf("lookup error: %v", err)
				}
			}
			if got := hits.Load(); got != 1 {
				t.Errorf("failed discovery made %d requests, want 1", got)
			}
			if err := os.WriteFile(filepath.Join(c.Cache, "client-id"), []byte(newID), 0o600); err != nil {
				t.Fatal(err)
			}
			if got, err := c.id(context.Background()); err != nil || got != newID {
				t.Fatalf("helper recovery: %q, %v", got, err)
			}
		})
	}
}

func TestClientIDNoAnswerCanRetryAtOnce(t *testing.T) {
	t.Run("network", func(t *testing.T) {
		var hits int
		c := idClient(t, func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/" {
				hits++
				if hits == 1 {
					return nil, errors.New("connection refused")
				}
				return idResponse(200, `<script src="https://soundcloud.com/id.js"></script>`)
			}
			return idResponse(200, `client_id:"`+newID+`"`)
		})
		if _, err := c.id(context.Background()); !Passing(err) {
			t.Fatalf("initial discovery: %v", err)
		}
		if got, err := c.id(context.Background()); err != nil || got != newID {
			t.Fatalf("retry after no answer: %q, %v", got, err)
		}
		if hits != 2 {
			t.Fatalf("discovery made %d attempts, want 2", hits)
		}
	})
}

func TestClientIDWaiterCanLeave(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	c := idClient(t, func(*http.Request) (*http.Response, error) {
		close(started)
		<-release
		return idResponse(200, "")
	})
	found := make(chan struct{})
	go func() { defer close(found); c.id(context.Background()) }()
	<-started
	defer func() { close(release); <-found }()
	gone, stop := context.WithCancel(t.Context())
	stop()
	if _, err := c.id(gone); !errors.Is(err, context.Canceled) {
		t.Fatalf("already cancelled: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	waiter := &idWaitContext{Context: ctx, waiting: make(chan struct{})}
	left := make(chan error, 1)
	go func() { _, err := c.id(waiter); left <- err }()
	select {
	case <-waiter.waiting:
		cancel()
	case <-time.After(2 * time.Second):
		t.Fatal("second request did not join the lookup")
	}
	select {
	case err := <-left:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("left with %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiter did not leave")
	}
}

func TestClientIDConcurrentRefresh(t *testing.T) {
	var hits atomic.Int32
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/" {
			hits.Add(1)
			return idResponse(200, `<script src="https://soundcloud.com/id.js"></script>`)
		}
		return idResponse(200, `client_id:"`+newID+`"`)
	})
	if err := os.WriteFile(filepath.Join(c.Cache, "client-id"), []byte(oldID), 0o600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			c.reject(oldID, http.StatusUnauthorized)
			if got, err := c.id(context.Background()); err != nil || got != newID {
				t.Errorf("refresh: %q, %v", got, err)
			}
		})
	}
	wg.Wait()
	if got := hits.Load(); got != 1 {
		t.Fatalf("concurrent refresh discovered %d times, want 1", got)
	}
}

func TestClientIDRejectedFileDoesNotBypassCooldown(t *testing.T) {
	var hits atomic.Int32
	c := idClient(t, func(*http.Request) (*http.Response, error) {
		hits.Add(1)
		return idResponse(403, "")
	})
	if err := os.WriteFile(filepath.Join(c.Cache, "client-id"), []byte(oldID), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, rejected := range []string{oldID, "", oldID} {
		if rejected != "" {
			c.reject(rejected, http.StatusUnauthorized)
		}
		if _, err := c.id(context.Background()); err == nil || Passing(err) {
			t.Fatalf("rejected id reused during cooldown: %v", err)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("failed refresh discovered %d times, want 1", got)
	}
}

func TestClientIDCancelledDiscoveryCanRetry(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := true
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		if first {
			first = false
			cancel()
			return nil, r.Context().Err()
		}
		if r.URL.Path == "/" {
			return idResponse(200, `<script src="https://soundcloud.com/id.js"></script>`)
		}
		return idResponse(200, `client_id:"`+newID+`"`)
	})
	if _, err := c.id(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled discovery: %v", err)
	}
	if got, err := c.id(context.Background()); err != nil || got != newID {
		t.Fatalf("retry after cancellation: %q, %v", got, err)
	}
}

// One song that is refused, while soundcloud.com gives no client id, doesn't
// take the good one from all the others.
func TestClientIDStaysAfterOneRefusal(t *testing.T) {
	for name, page := range map[string]func() (*http.Response, error){
		"refused": func() (*http.Response, error) { return idResponse(403, "") }, "no answer": func() (*http.Response, error) { return nil, errors.New("no network") }} {
		pages, refused := 0, 0
		c := idClient(t, func(r *http.Request) (*http.Response, error) {
			switch {
			case r.URL.Host == "soundcloud.com":
				pages++
				return page()
			case r.URL.Path == "/playlists/10":
				refused++
				return idResponse(403, "")
			}
			return idResponse(200, `{"collection":[`+track(1, public)+`]}`)
		})
		c.clientID = newID
		for range 3 {
			var h *HTTPError
			if err := c.ask(t.Context(), "/playlists/10", nil, new(any)); !errors.As(err, &h) || h.Status != 403 {
				t.Errorf("%s: %v", name, err)
			}
			got, err := c.Search(t.Context(), "x")
			want(t, got, err, "1")
		}
		if pages != 1 || refused != 4 {
			t.Errorf("%s: soundcloud.com asked %d times, the list %d times", name, pages, refused)
		}
	}
}
