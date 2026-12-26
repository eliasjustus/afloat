package engine

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type probeTransport func(*http.Request) (*http.Response, error)

func (f probeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A check resolves the same track as playback, without a decoder or an
// output, and needs media even when the API works.
func TestProbeStream(t *testing.T) {
	const page = "https://soundcloud.com/fixture/track"
	for _, tc := range []struct {
		name, body, kind string
		status           int
		hls, reachable   bool
	}{
		{"progressive", "a", "audio/mpeg", 206, false, true},
		{"empty", "", "audio/mpeg", 200, false, false},
		{"gateway", "<html>", "text/html", 200, false, false},
		{"server", "error", "application/json", 503, false, false},
		{"limited", "", "", 429, false, false},
		{"hls", "b", "application/octet-stream", 206, true, true},
		{"hls-segment-down", "", "", 503, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var lookups, media, playlists int
			b := &backend{cmds: &Commands{
				Lookup: lookedUp(func(_ context.Context, got string) (string, bool, time.Duration, error) {
					lookups++
					if got != page {
						t.Fatal("wrong lookup")
					}
					return "https://media.invalid/source", tc.hls, 10 * time.Second, nil
				}),
			}}
			b.client = &http.Client{Transport: probeTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" || r.URL.Host != "media.invalid" || r.Header.Get("Authorization") != "" {
					t.Fatal("unexpected media request")
				}
				resp := &http.Response{Request: r, Header: http.Header{}}
				if tc.hls && r.URL.Path == "/source" {
					playlists++
					resp.StatusCode = 200
					resp.Body = io.NopCloser(strings.NewReader("#EXTM3U\n#EXTINF:5,\none\n#EXTINF:5,\n#EXT-X-BYTERANGE:4@24\ntwo\n#EXT-X-ENDLIST\n"))
					return resp, nil
				}
				media++
				path, span := "/source", "0-0"
				if tc.hls {
					path, span = "/two", "24-24"
				}
				if r.URL.Path != path || r.Header.Get("Range") != "bytes="+span {
					t.Fatalf("probe requested %q %q", r.URL.Path, r.Header.Get("Range"))
				}
				resp.StatusCode = tc.status
				resp.Header.Set("Content-Type", tc.kind)
				if tc.status == 206 {
					resp.Header.Set("Content-Range", "bytes "+span+"/40")
				}
				resp.Body = io.NopCloser(strings.NewReader(tc.body))
				return resp, nil
			})}
			err := b.probeStream(t.Context(), page, 6*time.Second)
			if (err == nil) != tc.reachable || lookups != 1 || media != 1 || (playlists == 1) != tc.hls {
				t.Fatalf("probe: %v, %d lookups, %d media, %d lists", err, lookups, media, playlists)
			}
			if tc.status == 429 && !strings.Contains(err.Error(), "429") {
				t.Errorf("rate limit lost: %v", err)
			}
		})
	}
}

func TestProbeStreamStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var lookups int
		b := &backend{cmds: &Commands{Lookup: lookedUp(func(ctx context.Context, _ string) (string, bool, time.Duration, error) {
			lookups++
			<-ctx.Done()
			return "", false, 0, ctx.Err()
		})}}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := b.probeStream(ctx, "fixture", 0); !errors.Is(err, context.Canceled) || lookups != 0 {
			t.Fatal("a cancelled check ran")
		}
		now := time.Now()
		if err := b.probeStream(t.Context(), "fixture", 0); !errors.Is(err, context.DeadlineExceeded) || lookups != 1 || time.Since(now) != 8*time.Second {
			t.Fatalf("probe %v after %v, lookups %d", err, time.Since(now), lookups)
		}
	})
}
