package soundcloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"afloat/signin"
	"afloat/source"
)

const streamID = "STREAMIDstream0123456789abcdefgh"

type streamService struct {
	mu       sync.Mutex
	resolve  func(r *http.Request) (*http.Response, error)
	media    func(r *http.Request) (*http.Response, error)
	requests []*http.Request
}

func offer(preset, protocol, quality string, snipped bool) map[string]any {
	kind := "progressive"
	if strings.Contains(protocol, "hls") {
		kind = "hls"
	}
	return map[string]any{"url": "https://api-v2.soundcloud.com/media/soundcloud:tracks:1/" + preset + "/stream/" + kind,
		"preset": preset, "duration": 30000, "snipped": snipped, "quality": quality,
		"format": map[string]any{"protocol": protocol}}
}

func trackJSON(extra map[string]any, offers ...map[string]any) string {
	t := map[string]any{"kind": "track", "id": 1, "duration": 216000, "full_duration": 216000,
		"policy": "ALLOW", "streamable": true, "media": map[string]any{"transcodings": offers}}
	for k, v := range extra {
		t[k] = v
	}
	b, _ := json.Marshal(t)
	return string(b)
}

func streamClient(t *testing.T, s *streamService) *Client {
	t.Helper()
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		s.mu.Lock()
		s.requests = append(s.requests, r)
		s.mu.Unlock()
		switch {
		case r.URL.Host == "soundcloud.com":
			return idResponse(200, `<script src="https://a-v2.sndcdn.com/x.js"></script>`)
		case r.URL.Host == "a-v2.sndcdn.com":
			return idResponse(200, `client_id:"`+streamID+`"`)
		case r.URL.Path == "/resolve":
			return s.resolve(r)
		case strings.HasPrefix(r.URL.Path, "/media/"):
			if s.media == nil {
				return idResponse(200, `{"url":"https://cdn.example/`+strings.TrimPrefix(r.URL.Path, "/media/")+`?sig=1"}`)
			}
			return s.media(r)
		}
		return idResponse(404, "{}")
	})
	if err := os.WriteFile(filepath.Join(c.Cache, "client-id"), []byte(streamID+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c.clientID = streamID
	return c
}

func answer(body string) func(*http.Request) (*http.Response, error) {
	return func(*http.Request) (*http.Response, error) { return idResponse(200, body) }
}

func TestStreamChoosesKind(t *testing.T) {
	cases := []struct {
		name   string
		offers []map[string]any
		want   string
		hls    bool
	}{
		{"guest offers", []map[string]any{offer("aac_96k", "hls", "lq", false), offer("abr_sq", "hls", "sq", false)}, "aac_96k", true},
		{"progressive before hls", []map[string]any{offer("opus_hq", "hls", "hq", false), offer("mp3_0_1", "progressive", "sq", false)}, "mp3_0_1", false},
		{"better quality", []map[string]any{offer("mp3_sq", "progressive", "sq", false), offer("mp3_hq", "progressive", "hq", false)}, "mp3_hq", false},
		{"full before preview", []map[string]any{offer("mp3_prev", "progressive", "sq", true), offer("aac_full", "hls", "lq", false)}, "aac_full", true},
		{"encrypted left out", []map[string]any{offer("ctr-aac_160k", "ctr-encrypted-hls", "hq", false),
			offer("cbc-aac_160k", "cbc-encrypted-hls", "hq", false), offer("opus_0_0", "hls", "lq", false)}, "opus_0_0", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &streamService{resolve: answer(trackJSON(nil, tc.offers...))}
			c := streamClient(t, s)
			got, err := c.Stream(context.Background(), "https://soundcloud.com/u/t", "", nil)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got.URL, "/"+tc.want+"/") || got.HLS != tc.hls || got.Length != 30*time.Second {
				t.Fatalf("got %+v, want %s hls=%v", got, tc.want, tc.hls)
			}
			if len(s.requests) != 2 {
				t.Fatalf("%d requests, want 2", len(s.requests))
			}
			for _, r := range s.requests {
				if r.URL.Query().Get("client_id") != streamID || r.Header.Get("Authorization") != "" {
					t.Fatalf("request %s: client id %q, auth %q", r.URL.Path, r.URL.Query().Get("client_id"), r.Header.Get("Authorization"))
				}
			}
		})
	}
}

func TestStreamFailureClasses(t *testing.T) {
	status := func(n int) func(*http.Request) (*http.Response, error) {
		return func(*http.Request) (*http.Response, error) { return idResponse(n, "{}") }
	}
	ok := trackJSON(nil, offer("mp3_0_1", "progressive", "sq", false))
	cases := []struct {
		name           string
		resolve, media func(*http.Request) (*http.Response, error)
		class          string // final, transport, fallback
	}{
		{"404", status(404), nil, "final"},
		{"410", status(410), nil, "final"},
		{"blocked", answer(trackJSON(map[string]any{"policy": "BLOCK"}, offer("mp3_0_1", "progressive", "sq", false))), nil, "final"},
		{"not streamable", answer(trackJSON(map[string]any{"streamable": false}, offer("mp3_0_1", "progressive", "sq", false))), nil, "final"},
		{"only encrypted", answer(trackJSON(nil, offer("ctr-aac", "ctr-encrypted-hls", "hq", false), offer("abr_sq", "hls", "sq", false))), nil, "final"},
		{"503", status(503), nil, "transport"},
		{"429", status(429), nil, "transport"},
		{"network", func(*http.Request) (*http.Response, error) { return nil, errors.New("dial: no route") }, nil, "transport"},
		{"media 500", answer(ok), status(500), "transport"},
		{"shape", answer(`["x"]`), nil, "fallback"},
		{"not json", answer(`<html>`), nil, "fallback"},
		{"user", answer(`{"kind":"user","id":9}`), nil, "fallback"},
		{"no media", answer(`{"kind":"track","id":1}`), nil, "fallback"},
		{"kinds not a list", answer(`{"kind":"track","id":1,"media":{"transcodings":"x"}}`), nil, "fallback"},
		{"unknown beside encrypted", answer(trackJSON(nil, offer("ctr-aac", "ctr-encrypted-hls", "hq", false), offer("flac", "dash", "hq", false))), nil, "fallback"},
		{"redirect", status(302), nil, "fallback"},
		{"media 404", answer(ok), status(404), "fallback"},
		{"media 410", answer(ok), status(410), "fallback"},
		{"media redirect", answer(ok), status(302), "fallback"},
		{"media no url", answer(ok), answer(`{}`), "fallback"},
		{"media user part", answer(ok), answer(`{"url":"https://u:p@cdn.example/a"}`), "fallback"},
		{"media plain http", answer(ok), answer(`{"url":"http://cdn.example/a"}`), "fallback"},
		{"kind on another host", answer(trackJSON(nil, map[string]any{"url": "https://evil.example/media/x", "preset": "mp3",
			"format": map[string]any{"protocol": "progressive"}})), nil, "fallback"},
		{"kind on another port", answer(trackJSON(nil, map[string]any{"url": "https://api-v2.soundcloud.com:8443/media/x", "preset": "mp3",
			"format": map[string]any{"protocol": "progressive"}})), nil, "fallback"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &streamService{resolve: tc.resolve, media: tc.media}
			c := streamClient(t, s)
			_, err := c.Stream(context.Background(), "https://soundcloud.com/u/t", "", nil)
			if err == nil {
				t.Fatal("no error")
			}
			got := "final"
			switch {
			case errors.Is(err, ErrNotUnderstood):
				got = "fallback"
			case strings.Contains(err.Error(), "HTTP Error 429") || strings.Contains(err.Error(), "HTTP Error 5") ||
				strings.Contains(err.Error(), "timed out"):
				got = "transport"
			}
			if got != tc.class {
				t.Fatalf("%v: class %s, want %s", err, got, tc.class)
			}
			for _, r := range s.requests {
				if r.URL.Host == "evil.example" || r.URL.Port() != "" {
					t.Fatalf("asked %s", r.URL.Host)
				}
			}
		})
	}
}

func TestStreamNoAnswerTimesOutAsTransportFailure(t *testing.T) {
	const bound = 20 * time.Second
	for _, path := range []string{"resolve", "media"} {
		t.Run(path, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				hung := false
				noAnswer := func(r *http.Request) (*http.Response, error) {
					hung = true
					<-r.Context().Done()
					return nil, r.Context().Err()
				}
				ok := trackJSON(nil, offer("mp3_0_1", "progressive", "sq", false))
				s := &streamService{resolve: answer(ok), media: noAnswer}
				if path == "resolve" {
					s.resolve = noAnswer
				}
				c := streamClient(t, s)
				// The later deadline lets this test finish if the client loses its bound.
				ctx, cancel := context.WithTimeout(context.Background(), bound+time.Second)
				defer cancel()
				start := time.Now()
				got, err := c.Stream(ctx, "https://soundcloud.com/u/t", "", nil)
				if elapsed := time.Since(start); elapsed != bound || !hung || got != (Stream{}) || !errors.Is(err, errLookupNetwork) {
					t.Fatalf("after %v: hung=%t, stream=%+v, error=%v, want transport failure at %v", elapsed, hung, got, err, bound)
				}
			})
		})
	}
}

func TestStreamRetryAfterHoldsLookups(t *testing.T) {
	n := 0
	s := &streamService{resolve: func(*http.Request) (*http.Response, error) {
		n++
		r, _ := idResponse(429, "{}")
		r.Header.Set("Retry-After", "40")
		return r, nil
	}}
	c := streamClient(t, s)
	for range 2 {
		if _, err := c.Stream(context.Background(), "https://soundcloud.com/u/t", "", nil); err == nil ||
			!strings.Contains(err.Error(), "429") {
			t.Fatalf("err %v", err)
		}
	}
	if n != 1 {
		t.Fatalf("%d requests during Retry-After, want 1", n)
	}
}

func TestStreamRenewsClientIDOnce(t *testing.T) {
	for _, lasting := range []bool{false, true} {
		resolves := 0
		s := &streamService{resolve: func(r *http.Request) (*http.Response, error) {
			resolves++
			if r.URL.Query().Get("client_id") == "OLDIDold0123456789abcdefghijklmn" || lasting {
				return idResponse(401, "{}")
			}
			return idResponse(200, trackJSON(nil, offer("mp3_0_1", "progressive", "sq", false)))
		}}
		c := streamClient(t, s)
		c.clientID = "OLDIDold0123456789abcdefghijklmn"
		os.WriteFile(filepath.Join(c.Cache, "client-id"), []byte(c.clientID+"\n"), 0o600)
		_, err := c.Stream(context.Background(), "https://soundcloud.com/u/t", "", nil)
		if lasting != errors.Is(err, ErrNotUnderstood) || !lasting && err != nil {
			t.Fatalf("lasting %v: %v", lasting, err)
		}
		if resolves != 2 {
			t.Fatalf("lasting %v: %d resolves, want 2", lasting, resolves)
		}
	}
}

func TestStreamDiscoveryRest(t *testing.T) {
	homes := 0
	c := idClient(t, func(r *http.Request) (*http.Response, error) {
		if r.URL.Host == "soundcloud.com" {
			homes++
			return idResponse(500, "")
		}
		if strings.HasPrefix(r.URL.Path, "/media/") {
			return idResponse(200, `{"url":"https://cdn.example/recovered"}`)
		}
		return idResponse(200, trackJSON(nil, offer("mp3_0_1", "progressive", "sq", false)))
	})
	for range 2 {
		if _, err := c.Stream(context.Background(), "https://soundcloud.com/u/t", "", nil); err == nil {
			t.Fatal("no error")
		}
	}
	if homes != 1 {
		t.Fatalf("%d discoveries during the rest, want 1", homes)
	}
	os.WriteFile(filepath.Join(c.Cache, "client-id"), []byte(streamID+"\n"), 0o600)
	if got, err := c.Stream(context.Background(), "https://soundcloud.com/u/t", "", nil); err != nil || got.URL != "https://cdn.example/recovered" {
		t.Fatalf("stream after a valid id appeared: %q, %v", got.URL, err)
	}
	if homes != 1 {
		t.Fatalf("a valid id in the file was not used: %d discoveries", homes)
	}
}

func TestStreamTokenAndSecret(t *testing.T) {
	const token = "2-123456-TOKENvalue-abc"
	contains := func(s string) bool { return strings.Contains(s, token) }
	const page = "https://soundcloud.com/u/t/s-SECRETabc123"
	ok := trackJSON(nil, offer("mp3_0_1", "progressive", "sq", false))
	cases := []struct {
		name           string
		resolve, media func(*http.Request) (*http.Response, error)
		plays          bool
	}{
		{"plain", answer(ok), nil, true},
		{"echo token", answer(strings.Replace(ok, `"policy"`, `"title":"`+token+`","policy"`, 1)), nil, false},
		{"media echo token", answer(ok), answer(`{"url":"https://cdn.example/a?e=` + token + `"}`), false},
		{"media echo token pct", answer(ok), answer(`{"url":"https://cdn.example/a?e=` + pct(token) + `"}`), false},
		{"media echo secret", answer(ok), answer(`{"url":"https://cdn.example/a?e=s-SECRETabc123"}`), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &streamService{resolve: tc.resolve, media: tc.media}
			c := streamClient(t, s)
			got, err := c.Stream(context.Background(), page, token, contains)
			if tc.plays != (err == nil) {
				t.Fatalf("plays %v: %v", tc.plays, err)
			}
			if err != nil && (!errors.Is(err, ErrNotUnderstood) || strings.Contains(err.Error(), token) ||
				strings.Contains(err.Error(), "SECRET")) {
				t.Fatalf("error %v", err)
			}
			if strings.Contains(got.URL, token) || strings.Contains(got.URL, "SECRET") {
				t.Fatalf("address %s", got.URL)
			}
			for _, r := range s.requests {
				if r.URL.Host != "api-v2.soundcloud.com" {
					continue
				}
				if r.Header.Get("Authorization") != "OAuth "+token || strings.Contains(r.URL.String(), token) {
					t.Fatalf("%s: auth %q", r.URL.Path, r.Header.Get("Authorization"))
				}
				if strings.HasPrefix(r.URL.Path, "/media/") && r.URL.Query().Get("secret_token") != "s-SECRETabc123" {
					t.Fatalf("stream-kind request without the share secret")
				}
			}
		})
	}
	// \u-escaped token in the track's answer
	s := &streamService{resolve: answer(strings.Replace(ok, `"policy"`, `"title":"`+strings.ReplaceAll(token, "T", `\u0054`)+`","policy"`, 1))}
	if _, err := streamClient(t, s).Stream(context.Background(), page, token, contains); !errors.Is(err, ErrNotUnderstood) {
		t.Fatalf("escaped token echo: %v", err)
	}
}

func pct(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		fmt.Fprintf(&b, "%%%02X", s[i])
	}
	return b.String()
}

// A track refused for its kinds says which: protected (an encrypted kind,
// the window's "only encrypted") or only adaptive, with the counts and
// none of SoundCloud's own words; both are final.
func TestStreamRefusalSaysWhich(t *testing.T) {
	cases := []struct {
		name   string
		offers []map[string]any
		want   string
	}{
		{"encrypted and adaptive", []map[string]any{offer("ctr-aac_160k", "ctr-encrypted-hls", "hq", false),
			offer("cbc-aac_160k", "cbc-encrypted-hls", "hq", false), offer("abr_sq", "hls", "sq", false)},
			"SoundCloud lookup: requested format is not available: only encrypted or adaptive kinds (2 encrypted, 1 adaptive)"},
		{"encrypted by protocol", []map[string]any{offer("aac_hq", "encrypted-hls", "hq", false)},
			"SoundCloud lookup: requested format is not available: only encrypted or adaptive kinds (1 encrypted, 0 adaptive)"},
		{"adaptive only", []map[string]any{offer("abr_sq", "hls", "sq", false), offer("abr_hq", "hls", "hq", false)},
			"SoundCloud lookup: requested format is not available: only adaptive kinds (2)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &streamService{resolve: answer(trackJSON(nil, tc.offers...))}
			_, err := streamClient(t, s).Stream(context.Background(), "https://soundcloud.com/u/t", "", nil)
			if err == nil || err.Error() != tc.want || errors.Is(err, ErrNotUnderstood) {
				t.Fatalf("got %v, want %q", err, tc.want)
			}
			if len(s.requests) != 1 {
				t.Fatalf("%d requests, want the track's answer alone", len(s.requests))
			}
		})
	}
}

// Of some songs only 30 seconds are offered. That is said, unless the listener's
// account, which may have the whole song, can't be used just then.
func TestStreamIsAnExcerpt(t *testing.T) {
	for _, c := range []struct {
		snipped, want bool
		access        func(context.Context, string) (string, error)
	}{
		{false, false, nil}, {true, true, nil},
		{true, true, func(context.Context, string) (string, error) { return "", errors.New("nobody is signed in") }},
		{true, false, func(context.Context, string) (string, error) { return "", signin.ErrRenewal }},
	} {
		s := streamClient(t, &streamService{resolve: answer(trackJSON(map[string]any{"policy": "SNIP", "sharing": "public"}, offer("mp3", "progressive", "sq", c.snipped)))})
		s.Access = c.access
		if got, err := Source(s).Stream(t.Context(), source.Want{Address: "https://soundcloud.com/someone/t1"}); err != nil || got.Excerpt != c.want {
			t.Errorf("%+v: %+v, %v", c, got, err)
		}
	}
}
