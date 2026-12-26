package engine

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"
)

// A whole song is read beside the one that plays, and nothing of it is heard.
func TestPeaksOfAWholeSong(t *testing.T) {
	r := makeRig(t, false, nil)
	r.load("src.wav", 0, false)
	r.want(t, Started)
	src := Source{Location: pagePrefix + "src.wav"}
	peaks, err := r.p.Peaks(t.Context(), src, 100)
	ref := refOf(t, "src.wav")
	if err != nil || len(peaks) != len(ref)/(sampleRate/100) {
		t.Fatalf("%d peaks of %d frames, %v", len(peaks), len(ref), err)
	}
	for i, p := range peaks {
		high, sum := 0.0, 0.0
		for j, s := range ref[i*sampleRate/100 : (i+1)*sampleRate/100] {
			if sum += s[0] + s[1]; j%smooth == smooth-1 {
				high, sum = max(high, math.Abs(sum)/(2*smooth)), 0
			}
		}
		if math.Abs(high-float64(p)) > .01 {
			t.Fatalf("at %v: %.3f, want %.3f", time.Duration(i)*10*time.Millisecond, p, high)
		}
	}
	src.Duration = time.Hour
	if _, err := r.p.Peaks(t.Context(), src, 100); err == nil {
		t.Error("a song that ended early counts as whole")
	}
	ended, end := context.WithCancel(t.Context())
	end()
	if _, err := r.p.Peaks(ended, src, 100); err == nil {
		t.Error("read although nobody wants it")
	}
	if !r.b.IsPlaying() {
		t.Error("the playing song stopped")
	}
}

func TestOneSongIsReadAtATime(t *testing.T) {
	r := makeRig(t, false, nil)
	r.pages[pagePrefix+"src.wav"] = "src.wav"
	r.b.reading <- struct{}{} // another one is
	ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stop()
	if _, err := r.p.Peaks(ctx, Source{Location: pagePrefix + "src.wav"}, 100); !errors.Is(err, context.DeadlineExceeded) || len(r.programs) != 0 {
		t.Fatalf("%v, started %v", err, r.programs)
	}
	r.b.readFor = 1500 * time.Millisecond
	time.AfterFunc(1600*time.Millisecond, func() { <-r.b.reading }) // the wait doesn't count
	for range 2 {
		if _, err := r.p.Peaks(t.Context(), Source{Location: pagePrefix + "src.wav"}, 100); err != nil {
			t.Fatal(err)
		}
	}
	r.b.readFor = time.Nanosecond
	if _, err := r.p.Peaks(t.Context(), Source{Location: pagePrefix + "src.wav"}, 100); !errors.Is(err, context.DeadlineExceeded) || len(r.b.reading) != 0 {
		t.Errorf("%v, %d still read", err, len(r.b.reading))
	}
}
