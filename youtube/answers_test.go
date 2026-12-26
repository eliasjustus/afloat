package youtube

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// What is asked goes to YouTube alone.
func TestNoRedirectIsFollowed(t *testing.T) {
	c := New()
	c.HTTP.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "music.youtube.com" && r.URL.Host != "www.youtube.com" {
			t.Errorf("asked %s", r.URL.Host)
		}
		return &http.Response{StatusCode: 307, Header: http.Header{"Location": {"https://example.invalid/take"}}, Request: r, Body: http.NoBody}, nil
	})
	if _, err := c.Search(t.Context(), "blue song"); err == nil {
		t.Error("no error")
	}
	if _, err := c.Search(t.Context(), "https://youtu.be/abcdefghij1"); err == nil {
		t.Error("no error")
	}
}

type cut struct{ stop func() }

func (c cut) Read([]byte) (int, error) { c.stop(); return 0, errors.New("closed") }

func TestStoppedOrCutWhileReading(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	c := &Client{HTTP: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Request: r, Body: io.NopCloser(cut{stop})}, nil
	})}}
	if _, err := c.Radio(t.Context(), "abcdefghij1"); !errors.Is(err, ErrNetwork) {
		t.Errorf("cut off: %v", err)
	}
	if ctx.Err() == nil {
		t.Fatal("not stopped")
	}
	if _, err := c.Radio(ctx, "abcdefghij1"); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
	ctx, stop = context.WithCancel(t.Context())
	c.HTTP.Transport = transport(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Request: r, Body: io.NopCloser(cut{stop})}, nil
	})
	if _, err := c.Radio(ctx, "abcdefghij1"); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped while reading: %v", err)
	}
}

// A playlist that breaks off is none: the rest would look taken out.
func TestHalfAPlaylistIsNone(t *testing.T) {
	first := `{"contents":[{"musicPlaylistShelfRenderer":{"contents":[` + row("abcdefghij1") + "," + next("two") + `]}}]}`
	for name, second := range map[string]string{
		"nothing": `{}`, "null": `null`, "again the same": `{"a":[{"appendContinuationItemsAction":{"continuationItems":[` + row("abcdefghij2") + "," + next("two") + `]}}]}`,
	} {
		c := &Client{HTTP: &http.Client{Transport: answers(func(_ *http.Request, body string) string {
			if strings.Contains(body, `"continuation"`) {
				return second
			}
			return first
		})}}
		if _, songs, err := c.Open(t.Context(), "PLabcdefghijklmnop"); err == nil || songs != nil {
			t.Errorf("%s: %d songs, %v", name, len(songs), err)
		}
	}
}
