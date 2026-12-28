package engine

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"afloat/internal/patient"
)

// Every lookup supplies a different address. An expired address keeps failing
// even after a new one is issued, including the relative URLs in its playlist.
func plantedRefusalRig(t *testing.T, path string, stale, status int) *rig {
	t.Helper()
	r := makeRig(t, false, func(r *rig, c *Commands) {
		lookup := inParts(c.Lookup)
		c.Lookup = lookedUp(func(ctx context.Context, page string) (string, bool, time.Duration, error) {
			address, hls, length, err := lookup(ctx, page)
			prefix := r.s.URL + "/"
			return strings.Replace(address, prefix, fmt.Sprintf("%s%d/", prefix, r.lookupCount()), 1), hls, length, err
		})
	})
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		version, name, _ := strings.Cut(strings.TrimPrefix(req.URL.Path, "/"), "/")
		v, err := strconv.Atoi(version)
		if err != nil {
			return false
		}
		if v <= stale && name == path {
			http.Error(w, http.StatusText(status), status)
			return true
		}
		req.URL.Path = "/" + name
		return false
	})
	return r
}

func plantedEvent(t *testing.T, r *rig, kind Kind) Event {
	t.Helper()
	select {
	case e := <-r.ev:
		if e.Kind != kind {
			t.Fatalf("playback event %v (%v), want %v", e.Kind, e.Err, kind)
		}
		return e
	case <-patient.Context(t, 2500*time.Millisecond).Done():
		t.Fatalf("playback did not report event %v", kind)
		return Event{}
	}
}

func plantedHear(t *testing.T, r *rig, ref [][2]float64, frames int) {
	t.Helper()
	deadline := patient.Context(t, 2500*time.Millisecond)
	poll := time.NewTicker(5 * time.Millisecond)
	defer poll.Stop()
	heard, count := 0, 0
	for {
		more := r.f.heardFrom(heard)
		heard += len(more)
		count += audible(more)
		if count >= frames {
			continuous(t, r.f.heard()[:heard], 0, ref, 0, frames)
			return
		}
		select {
		case e := <-r.ev:
			t.Fatalf("playback stopped at %v (%v) before %d frames were audible", e.Final, e.Err, frames)
		case <-deadline.Done():
			t.Fatalf("heard %d frames, want %d", count, frames)
		case <-poll.C:
		}
	}
}

func TestPlantedRecoveryStarts(t *testing.T) {
	for _, c := range []struct {
		name, list, refused string
		stale, status       int
	}{
		{"playlist-404", "fm.m3u8", "fm.m3u8", 1, http.StatusNotFound},
		{"playlist-refused-twice", "fm.m3u8", "fm.m3u8", 2, http.StatusForbidden},
		{"initialization-404", "fm.m3u8", "fm-init.mp4", 1, http.StatusNotFound},
		{"key-refused-twice", "enc.m3u8", "key.bin", 2, http.StatusForbidden},
		{"piece-503", "fm.m3u8", "fm0.m4s", 1, http.StatusServiceUnavailable},
		{"playlist-503", "fm.m3u8", "fm.m3u8", 1, http.StatusServiceUnavailable},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := plantedRefusalRig(t, c.refused, c.stale, c.status)
			ref := refOf(t, "fm.m3u8")
			r.load(c.list, 0, false)
			plantedEvent(t, r, Started)
			plantedHear(t, r, ref, 4096)
		})
	}
}

func TestPlantedRecoveryReportsInitializationRefusal(t *testing.T) {
	// Each new playlist still points to an unavailable initialization piece.
	r := plantedRefusalRig(t, "fm-init.mp4", 100, http.StatusForbidden)
	r.load("fm.m3u8", 0, false)
	e := plantedEvent(t, r, Failed)
	if e.Err == nil || !strings.Contains(e.Err.Error(), "HTTP error 403") {
		t.Fatalf("playback reported %v, want the initialization piece's HTTP 403", e.Err)
	}
}

func TestPlantedRecoveryWaitsForSlowBody(t *testing.T) {
	r := makeRig(t, false, func(_ *rig, c *Commands) { c.readWait = 2 * time.Second })
	wav, err := os.ReadFile(filepath.Join(fix.dir, "short.wav"))
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != "/short.wav" {
			return false
		}
		if requests.Add(1) != 1 {
			http.Error(w, "the interrupted response is no longer available", http.StatusGone)
			return true
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(wav)))
		w.Write(wav[:512])
		w.(http.Flusher).Flush()
		// The fixture's body-read allowance is two seconds. The response
		// resumes on its own before that allowance expires.
		select {
		case <-time.After(1500 * time.Millisecond):
			w.Write(wav[512:])
		case <-req.Context().Done():
		}
		return true
	})
	r.p.Load(r.source("short.wav", 3*time.Second), 0, false)
	plantedEvent(t, r, Started)
	plantedHear(t, r, fix.short, 4096)
}

func TestPlantedRecoveryLooksUpAgainAfterConnectionCut(t *testing.T) {
	r := makeRig(t, false, func(r *rig, c *Commands) {
		lookup := inParts(c.Lookup)
		r.length = 24 * time.Second
		c.Lookup = lookedUp(func(ctx context.Context, page string) (string, bool, time.Duration, error) {
			address, hls, length, err := lookup(ctx, page)
			switch r.lookupCount() {
			case 1:
				return r.s.URL + "/short.wav", false, length, err
			case 2:
				return r.s.URL + "/offline.m3u8", true, length, err
			}
			return address, hls, length, err
		})
	})
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path == "/offline.m3u8" {
			// Close the connection without an HTTP response.
			panic(http.ErrAbortHandler)
		}
		return false
	})
	r.load("src.wav", 0, false)
	plantedEvent(t, r, Started)
	// The old address contains only three seconds. Hear the restored
	// stream past that point, with no samples skipped or replayed.
	plantedHear(t, r, fix.ref, 4*sampleRate)
}
