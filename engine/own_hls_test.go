package engine

import (
	"bufio"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Since SoundCloud's API change of 2026 a full track is offered only as HLS
// of fragmented MP4 (AAC). TestOwnSeeks and TestOwnGapless check their
// rules on a progressive WAV; these check the same rules on that form, every
// frame heard against ffmpeg's decoding of the whole stream, nothing passed
// over. A landing is found by 2048 frames of the stream from the place
// asked, never by the first sound: an AAC stream fades in from frames within
// same's tolerance of silence, which the output may round to zeros.

// pieceStarts is where each piece of the fixture playlist name starts, by
// its EXTINF lengths.
func pieceStarts(t *testing.T, name string) []time.Duration {
	t.Helper()
	f, err := os.Open(filepath.Join(fixtures(t), name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var starts []time.Duration
	at := 0.0
	for sc := bufio.NewScanner(f); sc.Scan(); {
		if v, ok := strings.CutPrefix(sc.Text(), "#EXTINF:"); ok {
			v, _, _ = strings.Cut(v, ",")
			n, err := strconv.ParseFloat(v, 64)
			if err != nil {
				t.Fatal(err)
			}
			starts = append(starts, time.Duration(math.Round(at*1e9)))
			at += n
		}
	}
	if len(starts) < 3 {
		t.Fatalf("%s has %d pieces", name, len(starts))
	}
	return starts
}

// heardExactly checks that heard[from:from+n] is ref[at:at+n], frame for frame:
// nothing skipped, repeated, inserted or changed.
func heardExactly(t *testing.T, heard [][2]float64, from int, ref [][2]float64, at, n int) {
	t.Helper()
	if from+n > len(heard) || at+n > len(ref) {
		t.Fatalf("%d frames heard from %d, %d of the stream from %d, want %d", len(heard)-from, from, len(ref)-at, at, n)
	}
	for i := range n {
		if !same(heard[from+i], ref[at+i]) {
			t.Fatalf("frame %d heard is not frame %d of the stream: %v, want %v", from+i, at+i, heard[from+i], ref[at+i])
		}
	}
}

// lastSound is the last frame of ref not within same's tolerance of silence.
func lastSound(ref [][2]float64) int {
	k := len(ref) - 1
	for k > 0 && same([2]float64{}, ref[k]) {
		k--
	}
	return k
}

// M7, M1 on HLS: seeks land exactly where asked, backward, to zero, to a
// piece's first frame and fractional places; the newest wins and the one it
// superseded never sounds; a paused seek stays silent until the resume;
// past the end is the natural end, heard to the stream's last sound.
func TestOwnSeeksHLS(t *testing.T) {
	r := newRig(t, nil)
	ref, starts := refOf(t, "fm.m3u8"), pieceStarts(t, "fm.m3u8")
	gen := r.load("fm.m3u8", 0, false)
	r.want(t, Started)
	r.sound(t, 0, 4096)
	// landed checks what was heard from n0 on: the old track's tail (lands)
	// or silence, then the stream from at, frame for frame, for n frames.
	landed := func(n0 int, at time.Duration, n int) {
		t.Helper()
		k := framesAt(at)
		playing := audible(r.f.heard()[n0-1024:n0]) > 0
		if playing { // the old track's tail and silence, nothing else, come first
			z := 0
			for k+z < len(ref) && same([2]float64{}, ref[k+z]) {
				z++
			}
			r.lands(t, n0, ref, k, 0, z)
		}
		p := n0 + r.f.awaitFind(t, "the stream from "+at.String(), n0, ref, k, 2048)
		if !playing {
			if m := audible(r.f.heard()[n0:p]); m != 0 {
				t.Fatalf("%d frames sounded before the stream from %v", m, at)
			}
		}
		await(t, "the sound after the landing", func() bool { return r.f.count() >= p+n })
		heardExactly(t, r.f.heard(), p, ref, k, n)
		// The position, read after those n frames, is past them by less than a second.
		if pos, _ := r.b.PositionAndDuration(); pos < at || pos > at+time.Duration(n)*time.Second/sampleRate+time.Second {
			t.Fatalf("position %v after landing at %v", pos, at)
		}
	}
	for _, at := range []time.Duration{10 * time.Second, 2500 * time.Millisecond, 0, 12345 * time.Millisecond,
		starts[2], starts[3] - time.Millisecond} {
		n0 := r.f.count()
		r.seek(t, gen, at)
		landed(n0, at, sampleRate)
	}
	n0 := r.f.count()
	r.seek(t, gen, 15*time.Second, 5*time.Second)
	landed(n0, 5*time.Second, sampleRate)
	if find(r.f.heard(), n0, ref, framesAt(15*time.Second), 256) >= 0 {
		t.Fatal("the superseded seek sounded")
	}

	r.p.SetPaused(true)
	time.Sleep(100 * time.Millisecond)
	n0 = r.f.count()
	r.p.SeekTo(gen, 17500*time.Millisecond)
	time.Sleep(300 * time.Millisecond)
	if n := audible(r.f.heard()[n0:]); n != 0 {
		t.Fatalf("%d frames heard while paused", n)
	}
	r.p.SetPaused(false)
	landed(n0, 17500*time.Millisecond, sampleRate)

	n0 = r.f.count()
	r.p.SeekTo(gen, 30*time.Second)
	end := framesAt(23 * time.Second)
	landed(n0, 23*time.Second, lastSound(ref)+1-end)
	if e := r.want(t, Ended); e.Err != nil {
		t.Fatalf("seek past the end: %v, want the natural end", e.Err)
	}
}

// M3 on HLS: a prepared HLS track follows an HLS track's last frame with
// no gap, every frame of both heard as decoded, nothing lost, repeated or
// inserted across the old track's pieces; its playlist fetched once.
func TestOwnGaplessHLS(t *testing.T) {
	r := newRig(t, nil)
	short, ref := refOf(t, "sfm.m3u8"), refOf(t, "fm.m3u8")
	if len(pieceStarts(t, "sfm.m3u8")) < 3 {
		t.Fatal("the first track is not in pieces")
	}
	// The first track starts half a second in, where no frame is within
	// same's tolerance of silence: a start heard there is the start played.
	k0 := framesAt(500 * time.Millisecond)
	if same([2]float64{}, short[k0]) {
		t.Fatal("the first track is quiet where it starts")
	}
	gen := r.p.Load(r.source("sfm.m3u8", 3*time.Second), 500*time.Millisecond, false)
	r.want(t, Started)
	r.p.Prepare(&Plan{Gen: gen, Entry: 2, Src: r.source("fm.m3u8", 24*time.Second)})
	e := r.want(t, Advanced)
	if e.From != gen || e.Final < 2900*time.Millisecond || e.Final > 3100*time.Millisecond {
		t.Fatalf("switch %+v", e)
	}
	p := r.f.awaitFind(t, "the first track", 0, short, k0, 2048)
	if m := audible(r.f.heard()[:p]); m != 0 {
		t.Fatalf("%d frames sounded before the first track", m)
	}
	await(t, "both tracks", func() bool { return r.f.count() >= p+len(short)-k0+2*sampleRate })
	heard := r.f.heard()
	heardExactly(t, heard, p, short, k0, len(short)-k0)
	heardExactly(t, heard, p+len(short)-k0, ref, 0, 2*sampleRate)
	lists := 0
	for _, req := range r.s.requests() {
		if req.URL.Path == "/fm.m3u8" {
			lists++
		}
	}
	if lists != 1 {
		t.Fatalf("the prepared track's playlist was fetched %d times", lists)
	}
}

// A playlist may name its header again before every piece (rmap.m3u8): a
// start at a piece's first frame, or within 100 ms of it, is still the
// stream frame for frame, and playing on across pieces too.
func TestOwnHLSRepeatedHeader(t *testing.T) {
	r := newRig(t, nil)
	ref, starts := refOf(t, "fm.m3u8"), pieceStarts(t, "fm.m3u8")
	if b, err := os.ReadFile(filepath.Join(fixtures(t), "rmap.m3u8")); err != nil || strings.Count(string(b), "#EXT-X-MAP") != len(starts)+1 {
		t.Fatalf("rmap.m3u8: %v", err)
	}
	gen := r.load("rmap.m3u8", starts[2], false)
	r.want(t, Started)
	p := r.f.awaitFind(t, "the start at a piece's first frame", 0, ref, framesAt(starts[2]), 2048)
	if m := audible(r.f.heard()[:p]); m != 0 {
		t.Fatalf("%d frames sounded before the start", m)
	}
	// On across the next piece's start: 4 s and a half.
	n := framesAt(starts[3]-starts[2]) + sampleRate/2
	await(t, "the next piece", func() bool { return r.f.count() >= p+n })
	heardExactly(t, r.f.heard(), p, ref, framesAt(starts[2]), n)
	for _, at := range []time.Duration{starts[4], starts[1] + 30*time.Millisecond} {
		n0 := r.f.count()
		r.seek(t, gen, at)
		r.lands(t, n0, ref, framesAt(at), 0, 0)
		p := n0 + r.f.awaitFind(t, "the stream from "+at.String(), n0, ref, framesAt(at), 2048)
		await(t, "the sound after the landing", func() bool { return r.f.count() >= p+sampleRate })
		heardExactly(t, r.f.heard(), p, ref, framesAt(at), sampleRate)
	}
}
