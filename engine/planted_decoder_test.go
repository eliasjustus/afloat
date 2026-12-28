package engine

import (
	"context"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"afloat/internal/patient"
)

type testAudioStream func([][2]float64) (int, bool)

func (s testAudioStream) Stream(samples [][2]float64) (int, bool) { return s(samples) }

func TestGaplessKeepsTailAndStopsOnUncleanEnd(t *testing.T) {
	g := &gapless{end: func() (bool, time.Duration, time.Duration) { return false, 0, 0 }}
	tail := [2]float64{0.25, 0.25}
	haveTail := true
	g.Replace(testAudioStream(func(samples [][2]float64) (int, bool) {
		if !haveTail {
			return 0, false
		}
		haveTail = false
		samples[0] = tail
		return 1, true
	}))
	g.Arm(testAudioStream(func(samples [][2]float64) (int, bool) {
		for i := range samples {
			samples[i] = [2]float64{0.5, 0.5}
		}
		return len(samples), true
	}), 1)
	var heard [3][2]float64
	g.Stream(heard[:])
	if want := [3][2]float64{tail}; heard != want {
		t.Fatalf("audio after unclean end = %v, want tail followed by silence %v", heard, want)
	}
	if tr, ok := g.Record(); ok {
		t.Fatalf("advanced after an unclean end: %+v", tr)
	}
}

func TestOwnLookAheadReusesMinuteOldAddress(t *testing.T) {
	r := newRig(t, nil)
	src := r.source("short.wav", 3*time.Second)
	r.b.LookAhead(src.Location)
	r.b.lookMu.Lock()
	done := r.b.look.done
	r.b.lookMu.Unlock()
	select {
	case <-done:
	case <-patient.Context(t, 2*time.Second).Done():
		t.Fatal("look-ahead did not finish")
	}
	r.b.lookMu.Lock()
	r.b.look.at = time.Now().Add(-time.Minute)
	r.b.lookMu.Unlock()
	r.p.Load(src, 0, false)
	r.want(t, Started)
	if got := r.lookupCount(); got != 1 {
		t.Fatalf("opening a track looked up one minute ago made %d lookups in total, want 1", got)
	}
}

func TestOwnOpenJoinsInFlightLookAhead(t *testing.T) {
	stand := newStand(t, fixtures(t))
	synctest.Test(t, func(t *testing.T) {
		page := pagePrefix + "short.wav"
		release := make(chan struct{})
		var lookups atomic.Int32
		b := newBackend()
		transport := b.client.Transport.(*http.Transport)
		transport.TLSClientConfig = stand.Client().Transport.(*http.Transport).TLSClientConfig
		transport.DisableKeepAlives = true // let the transport goroutines finish with the open
		b.cmds = &Commands{
			Lookup: lookedUp(func(context.Context, string) (string, bool, time.Duration, error) {
				if lookups.Add(1) != 1 {
					return "", false, 0, io.ErrUnexpectedEOF
				}
				<-release
				return stand.URL + "/short.wav", false, 3 * time.Second, nil
			}),
		}
		defer b.Close()
		b.LookAhead(page)
		synctest.Wait() // The provider is holding the look-ahead response.
		opened := make(chan error, 1)
		go func() {
			tr, err := b.openTrack(b.with(context.Background()), page, 0, 0)
			if tr != nil {
				tr.close()
			}
			opened <- err
		}()
		synctest.Wait() // The open must now be waiting for that same response.
		close(release)
		err := <-opened
		if got := lookups.Load(); got != 1 {
			t.Fatalf("opening during the look-ahead made %d lookups, want 1", got)
		}
		if err != nil {
			t.Fatalf("opening from the in-flight look-ahead: %v", err)
		}
	})
}

func TestOwnCleanEndTwoSecondsShortDoesNotRecover(t *testing.T) {
	r := newRig(t, nil)
	r.length = 5 * time.Second
	r.p.Load(r.source("short.wav", r.length), 0, false)
	r.want(t, Started)
	if e := r.want(t, Ended); e.Err != nil || e.Final != 3*time.Second {
		t.Fatalf("ended at %v with %v, want a clean end at 3s", e.Final, e.Err)
	}
	if got := r.lookupCount(); got != 1 {
		t.Fatalf("clean end two seconds short triggered recovery: %d lookups, want 1", got)
	}
}

func TestOwnPlaylistDurationIncludesLastSegment(t *testing.T) {
	r := newRig(t, nil)
	r.s.setHook(func(w http.ResponseWriter, req *http.Request) bool {
		if req.URL.Path != "/two.m3u8" {
			return false
		}
		io.WriteString(w, `#EXTM3U
#EXT-X-VERSION:7
#EXT-X-TARGETDURATION:4
#EXT-X-MAP:URI="fm-init.mp4"
#EXTINF:4,
fm0.m4s
#EXTINF:4,
fm1.m4s
#EXT-X-ENDLIST
`)
		return true
	})
	r.p.Load(r.source("two.m3u8", 0), 0, true)
	r.want(t, Started)
	if _, got := r.b.PositionAndDuration(); got != 8*time.Second {
		t.Fatalf("reported duration of two four-second segments = %v, want 8s", got)
	}
}
