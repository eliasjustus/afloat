package engine

// The output's rules: nothing is heard after a pause, a cut on a manual
// change, a played-out tail on a natural end, no dropout at a start, and a
// lost device is found again.

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// chainBackend is a backend whose device is f.
func chainBackend(t *testing.T) (*backend, *fakeDevice) {
	b, f := newBackend(), newFakeDevice()
	attach(b, f)
	if err := b.out.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	return b, f
}

// playing starts coded track 8 and waits until a few buffers were heard.
func playingCoded(t *testing.T) (*backend, *fakeDevice, *coded) {
	b, f := chainBackend(t)
	a := &coded{track: 8}
	if err := b.commit(codedTrack(b, a), 0); err != nil {
		t.Fatal(err)
	}
	await(t, "A to play", func() bool { return len(framesOf(f.heard(), 8)) >= 3*speakerBuf })
	return b, f, a
}

// stalled stalls a's next read on the last chunk of a pass, and gives the
// frames of that pass and the release.
func stalled(a *coded) (from, to int64, release func()) {
	waiting, release := a.stall(passFrames - outputChunk)
	<-waiting
	k := a.k.Load()
	return k - (passFrames - outputChunk), k + outputChunk, release
}

func noneOf(t *testing.T, what string, heard [][2]float64, track int, from, to int64) {
	t.Helper()
	for _, k := range framesOf(heard, track) {
		if k >= from && k < to {
			t.Fatalf("%s: frame %d of the read in flight [%d, %d) reached the device", what, k, from, to)
		}
	}
}

func settle() { time.Sleep(30 * time.Millisecond) }

// TestStalledReadNotHeardAfterPause. A pause asked for while a read
// waits on a stalled stream: nothing of that read is heard, nothing at all
// once the pause applies, also with the EQ boosting; the resume plays on
// from the stream's next frame through a fresh buffer.
func TestStalledReadNotHeardAfterPause(t *testing.T) {
	t.Parallel() // touches nothing shared: it may run beside the others
	for _, eq := range []bool{false, true} {
		t.Run(fmt.Sprint("eq=", eq), func(t *testing.T) {
			b, f, a := playingCoded(t)
			if eq {
				b.SetEQBand(0, 12)
				b.SetEQBand(1, 9)
				settle()
			}
			from, to, release := stalled(a)
			b.SetPauseWanted(true)
			toggled := make(chan struct{})
			go func() { b.TogglePause(); close(toggled) }()
			release()
			<-toggled
			applied := f.count()
			settle()
			heard := f.heard()
			if !eq {
				noneOf(t, "paused", heard, 8, from, to)
			}
			if n := audible(heard[applied:]); n != 0 {
				t.Fatalf("%d frames heard after the pause was applied", n)
			}
			b.SetPauseWanted(false)
			b.TogglePause()
			await(t, "A to play on", func() bool { return audible(f.heard()[applied:]) >= speakerBuf })
			if after := f.heard()[applied:]; !eq {
				noneOf(t, "resumed", after, 8, from, to)
				ks := framesOf(after, 8)
				if ks[0] < to {
					t.Fatalf("resumed at frame %d, before the stream's next frame %d", ks[0], to)
				}
				for i := 1; i < len(ks); i++ {
					if ks[i] != ks[i-1]+1 {
						t.Fatalf("frame %d follows frame %d after resuming", ks[i], ks[i-1])
					}
				}
			}
		})
	}
}

// TestSleepExpiryDuringStallSkipsNothingOfTheFade.
func TestSleepExpiryDuringStallSkipsNothingOfTheFade(t *testing.T) {
	t.Parallel() // touches nothing shared: it may run beside the others
	b, f, a := playingCoded(t)
	from, to, release := stalled(a)
	b.SetVolume(-50)
	b.SetPauseWanted(true)
	stopped := make(chan struct{})
	go func() { b.Stop(); close(stopped) }()
	release()
	<-stopped
	applied := f.count()
	settle()
	heard := f.heard()
	noneOf(t, "stopped", heard, 8, from, to)
	if n := audible(heard[applied:]); n != 0 {
		t.Fatalf("%d frames heard after the stop", n)
	}
}

// TestTrackChangeDuringStall. Nothing of the read in flight, nothing
// of the old track after the stop; the new track from its first frame.
func TestTrackChangeDuringStall(t *testing.T) {
	t.Parallel() // touches nothing shared: it may run beside the others
	b, f, a := playingCoded(t)
	from, to, release := stalled(a)
	b.SetGeneration(2) // Load, on the caller
	release()
	b.SetGeneration(2) // the worker
	b.Stop()
	stopped := f.count()
	if err := b.commit(codedTrack(b, &coded{track: 16}), 2); err != nil {
		t.Fatal(err)
	}
	await(t, "B to play", func() bool { return len(framesOf(f.heard(), 16)) >= speakerBuf })
	heard := f.heard()
	noneOf(t, "changed", heard, 8, from, to)
	if ks := framesOf(heard[stopped:], 8); len(ks) != 0 {
		t.Fatalf("%d frames of the old track heard after the stop", len(ks))
	}
	if ks := framesOf(heard, 16); ks[0] != 0 {
		t.Fatalf("the new track starts at frame %d", ks[0])
	}
}

// waveform is a decoder's output: a 70 Hz tone of amp (full scale: 32768),
// or silence.
type waveform struct{ k, amp float64 }

func (w *waveform) Read(p []byte) (int, error) {
	for i := 0; i+bytesPerFrame <= len(p); i += bytesPerFrame {
		v := w.amp / 32768 * math.Sin(2*math.Pi*70*w.k/44100)
		putFrame(p[i:], v, v)
		w.k++
	}
	return len(p) / bytesPerFrame * bytesPerFrame, nil
}

// TestNoChainTailAfterReplacement. With the EQ boosting 70 Hz, a
// track replaced by a silent one leaves nothing in the chain.
func TestNoChainTailAfterReplacement(t *testing.T) {
	t.Parallel() // touches nothing shared: it may run beside the others
	b := newBackend()
	b.SetEQBand(0, 12)
	pull := func(n int) [][2]float64 {
		buf := make([][2]float64, n)
		for i := 0; i < n; i += 512 {
			b.out.mu.Lock()
			b.chain.Stream(buf[i:min(i+512, n)])
			b.out.mu.Unlock()
		}
		return buf
	}
	tone := codedTrack(b, &coded{})
	tone.r.rd.Reset(&waveform{amp: 16000})
	if b.commit(tone, 0); audible(pull(8*speakerBuf)) == 0 {
		t.Fatal("the chain under test plays nothing")
	}
	quiet := codedTrack(b, &coded{})
	quiet.r.rd.Reset(&waveform{})
	b.commit(quiet, 0)
	if n := audible(pull(speakerBuf)); n != 0 {
		t.Fatalf("%d frames of the old track's tail after the replacement", n)
	}
}

// TestGaplessSwitchAddsNoSilence. A prepared track follows a clean
// end within the same output read.
func TestGaplessSwitchAddsNoSilence(t *testing.T) {
	t.Parallel() // touches nothing shared: it may run beside the others
	b, f := chainBackend(t)
	const length = 3*speakerBuf + 1000
	b.SetPauseWanted(true) // A starts paused, so that B is armed before it plays
	b.commit(codedTrack(b, &coded{track: 8, length: length}), 0)
	next := codedTrack(b, &coded{track: 16})
	if err := next.prime(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := b.arm(t.Context(), next, b.BeginPreload()); err != nil {
		t.Fatal(err)
	}
	b.SetPauseWanted(false)
	b.TogglePause()
	await(t, "B to play", func() bool { return len(framesOf(f.heard(), 16)) >= 2*speakerBuf })
	heard := f.heard()
	first := 0
	for heard[first] == [2]float64{} {
		first++
	}
	for i, s := range heard[first : first+length+2*speakerBuf] {
		want, wk := 8, int64(i)
		if i >= length {
			want, wk = 16, int64(i-length)
		}
		if tr, k, ok := decodeFrame(s); !ok || tr != want || k != wk {
			t.Fatalf("frame %d of the switch is %v, want frame %d of track %d", i, s, wk, want)
		}
	}
	if tr, ok := b.LastTransition(); !ok || tr.Final != length*time.Second/sampleRate {
		t.Fatalf("the switch's record %+v %v", tr, ok)
	}
}

// unbroken fails unless, from the first frame of track in heard, the next n
// frames are that track's in order.
func unbroken(t *testing.T, what string, heard [][2]float64, track, n int) {
	t.Helper()
	start := 0
	for start < len(heard) {
		if tr, _, ok := decodeFrame(heard[start]); ok && tr == track {
			break
		}
		start++
	}
	if len(heard)-start < n {
		t.Fatalf("%s: too little of the track heard", what)
	}
	_, k0, _ := decodeFrame(heard[start])
	for i, s := range heard[start : start+n] {
		if tr, k, ok := decodeFrame(s); !ok || tr != track || k != k0+int64(i) {
			t.Fatalf("%s: frame %d after the start is %v, not the track's frame %d", what, i, s, k0+int64(i))
		}
	}
}

// TestFreshPlayerStartsWithoutDropout. A start, a resume and a skip,
// each with the device run dry meanwhile, play on without a gap.
func TestFreshPlayerStartsWithoutDropout(t *testing.T) {
	t.Parallel() // touches nothing shared: it may run beside the others
	dry := func() { time.Sleep(100 * time.Millisecond) }
	b, f, _ := playingCoded(t)
	unbroken(t, "start", f.heard(), 8, 2*speakerBuf)
	b.SetPauseWanted(true)
	b.TogglePause()
	dry()
	from := f.count()
	b.SetPauseWanted(false)
	b.TogglePause()
	await(t, "the resume", func() bool { return len(framesOf(f.heard()[from:], 8)) >= 2*speakerBuf })
	unbroken(t, "resume", f.heard()[from:], 8, 2*speakerBuf)
	b.Stop()
	dry()
	from = f.count()
	b.commit(codedTrack(b, &coded{track: 16}), 0)
	await(t, "the skip", func() bool { return len(framesOf(f.heard()[from:], 16)) >= 2*speakerBuf })
	unbroken(t, "skip", f.heard()[from:], 16, 2*speakerBuf)
}

// TestNaturalEndPlaysOutBeforeTheNextTrack. A load right after a
// natural end lets all of the ended track reach the device first.
func TestNaturalEndPlaysOutBeforeTheNextTrack(t *testing.T) {
	t.Parallel() // touches nothing shared: it may run beside the others
	b, f := chainBackend(t)
	const length = 3*speakerBuf + 777
	b.commit(codedTrack(b, &coded{track: 8, length: length}), 0)
	await(t, "A to run out", b.Drained)
	b.AdvanceGeneration(2)
	b.Stop()
	b.commit(codedTrack(b, &coded{track: 16}), 2)
	await(t, "B to play", func() bool { return len(framesOf(f.heard(), 16)) >= speakerBuf })
	lastA, firstB, seen := -1, -1, 0
	for i, s := range f.heard() {
		switch tr, k, ok := decodeFrame(s); {
		case ok && tr == 8:
			if k != int64(seen) {
				t.Fatalf("frame %d of the ended track where frame %d belongs", k, seen)
			}
			seen, lastA = seen+1, i
		case ok && tr == 16 && firstB < 0:
			firstB = i
		}
	}
	if seen != length || lastA > firstB {
		t.Fatalf("%d of the ended track's %d frames, its last at %d, the next track's first at %d", seen, length, lastA, firstB)
	}
}

// TestStoppedTrackIsNotHeardAfterTheNextOpens, playing and paused.
func TestStoppedTrackIsNotHeardAfterTheNextOpens(t *testing.T) {
	t.Parallel() // touches nothing shared: it may run beside the others
	for _, paused := range []bool{false, true} {
		t.Run(fmt.Sprint("paused=", paused), func(t *testing.T) {
			b, f, _ := playingCoded(t)
			if paused {
				b.TogglePause()
			}
			b.Stop()
			stopped := f.count()
			settle()
			b.commit(codedTrack(b, &coded{track: 16}), 0)
			await(t, "B to play", func() bool { return len(framesOf(f.heard(), 16)) >= 2*speakerBuf })
			if n := len(framesOf(f.heard()[stopped:], 8)); n != 0 {
				t.Fatalf("%d frames of the stopped track heard after the stop", n)
			}
		})
	}
}

// openings makes b's output open the devices of each in turn (nil: the
// opening fails), and the last one again and again; it gives how many were
// asked for.
func openings(b *backend, each ...*fakeDevice) func() int {
	var n atomic.Int64
	b.out.open = func() (device, error) {
		d := each[min(int(n.Add(1)), len(each))-1]
		if d == nil {
			return nil, errGone
		}
		return d, nil
	}
	return func() int { return int(n.Load()) }
}

var errGone = errors.New("No such device")

// A device that goes away while a track plays (headphones off, the sound
// service started anew) and comes back at the second try: the track plays on
// where it was, less only what the old device still held.
func TestLostDeviceIsFoundAgain(t *testing.T) {
	t.Parallel()
	for name, lose := range map[string]func(*fakeDevice){
		"failing": func(f *fakeDevice) { f.fail(errGone) },
		"stuck":   func(f *fakeDevice) { f.mu.Lock(); f.stuck = true; f.mu.Unlock() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, old, again := newBackend(), newFakeDevice(), newFakeDevice()
			openings(b, old, nil, again)
			if err := b.out.Open(t.Context()); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(b.Close)
			b.commit(codedTrack(b, &coded{track: 8}), 0)
			await(t, "the track to play", func() bool { return len(framesOf(old.heard(), 8)) >= 2*speakerBuf })
			lose(old)
			await(t, "the track to play on", func() bool { return len(framesOf(again.heard(), 8)) >= 2*speakerBuf })
			unbroken(t, "found again", again.heard(), 8, 2*speakerBuf)
			was, now := framesOf(old.heard(), 8), framesOf(again.heard(), 8)
			if lost := now[0] - was[len(was)-1] - 1; lost < 0 || lost > speakerBuf {
				t.Fatalf("%d frames lost, want at most the %d the old device held", lost, speakerBuf)
			}
			if err := b.OutputErr(); err != nil || !b.IsPlaying() {
				t.Fatalf("playing %v, error %v after it was found", b.IsPlaying(), err)
			}
			if old.mu.Lock(); !old.closed {
				t.Error("the lost device was not let go")
			}
			old.mu.Unlock()
		})
	}
}

// One that stays away: the player says so, at the place heard, and shows
// nothing as playing; nothing more is read of the track. The next load finds
// the device once it is back.
func TestDeviceThatStaysAwayIsReported(t *testing.T) {
	r := newRig(t, nil)
	r.load("src.wav", 0, false)
	r.want(t, Started)
	r.sound(t, 0, sampleRate)
	r.b.out.open = func() (device, error) { return nil, errGone }
	r.f.fail(errGone)
	e := r.want(t, Failed)
	if !errors.Is(e.Err, ErrOutputLost) || !strings.Contains(e.Err.Error(), errGone.Error()) {
		t.Fatalf("error %v", e.Err)
	}
	heard := time.Duration(audible(r.f.heard())) * time.Second / sampleRate
	if ahead := e.Final - heard; ahead < 0 || ahead > 2*speakerBuffer || r.p.Heard().Pos != e.Final {
		t.Fatalf("lost at %v, position %v, after %v heard", e.Final, r.p.Heard().Pos, heard)
	}
	r.load("src.wav", e.Final, false)
	if e := r.want(t, Failed); !strings.Contains(e.Err.Error(), "audio output unavailable") {
		t.Fatalf("error %v with no device", e.Err)
	}
	r.f.fail(nil)
	attach(r.b, r.f)
	from := r.f.count()
	r.load("src.wav", 10300*time.Millisecond, false) // not where the old sound ended: it could be taken for its tail
	r.want(t, Started)
	r.sound(t, from, sampleRate)
	r.lands(t, from, fix.ref, framesAt(10300*time.Millisecond), 0, 0)
}

// Once the device is back after a loss was reported, a load made paused, or
// paused while it opens, starts paused and plays when resumed: the old loss
// is not its own.
func TestPausedLoadAfterALoss(t *testing.T) {
	for _, late := range []bool{false, true} {
		t.Run(fmt.Sprint("paused while opening=", late), func(t *testing.T) {
			r := newRig(t, nil)
			r.b.out.lostFor = time.Second
			r.load("src.wav", 0, false)
			r.want(t, Started)
			r.sound(t, 0, sampleRate)
			r.b.out.open = func() (device, error) { return nil, errGone }
			r.f.fail(errGone)
			r.want(t, Failed)
			r.f.fail(nil)
			attach(r.b, r.f)
			r.load("src.wav", 10*time.Second, !late)
			r.p.SetPaused(true)
			r.want(t, Started)
			from := r.f.count()
			select {
			case e := <-r.ev:
				t.Fatalf("event %+v (%v) of a paused load with the device back", e, e.Err)
			case <-time.After(300 * time.Millisecond):
			}
			r.p.SetPaused(false)
			r.sound(t, from, sampleRate)
		})
	}
}

// A lost device is let go only once nothing else can reach it: a pause in
// that moment would otherwise silence a device being closed, and hang.
func TestLostDeviceIsClosedAlone(t *testing.T) {
	t.Parallel()
	b, old := newBackend(), newFakeDevice()
	openings(b, old, nil)
	if err := b.out.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.Close)
	closed := func() bool { old.mu.Lock(); defer old.mu.Unlock(); return old.closed }
	lost := make(chan struct{})
	b.out.devMu.Lock() // as a pause holds it
	go func() { b.out.lose(old, 0, errGone); close(lost) }()
	time.Sleep(50 * time.Millisecond)
	if early := closed(); b.out.dev != old || early {
		b.out.devMu.Unlock()
		t.Fatalf("closed %v while a pause may use it", early)
	}
	b.out.devMu.Unlock()
	<-lost
	await(t, "the device to be let go", closed)
}

// A device whose opening hangs (the sound service is there but frozen) is
// reported as one that is gone; a load meanwhile fails plainly, and one
// given up returns at once. Once the opening answers, the device it gives
// is used.
func TestDeviceOpeningHangs(t *testing.T) {
	r := newRig(t, nil)
	r.b.out.lostFor = time.Second
	r.load("src.wav", 0, false)
	r.want(t, Started)
	r.sound(t, 0, sampleRate)
	answer := make(chan struct{})
	var openings atomic.Int64
	again := &fakeDevice{speed: rigSpeed}
	r.b.out.devMu.Lock()
	r.b.out.open = func() (device, error) { openings.Add(1); <-answer; return again, nil }
	r.b.out.devMu.Unlock()
	r.f.fail(errGone)
	if e := r.want(t, Failed); !errors.Is(e.Err, ErrOutputLost) {
		t.Fatalf("error %v", e.Err)
	}
	r.load("src.wav", 0, false)
	if e := r.want(t, Failed); !strings.Contains(e.Err.Error(), "audio output unavailable") || !errors.Is(e.Err, ErrOutputLost) {
		t.Fatalf("error %v", e.Err)
	}
	r.b.out.devMu.Lock()
	r.b.out.lostFor = time.Minute
	r.b.out.devMu.Unlock()
	r.load("src.wav", 0, false)
	time.Sleep(50 * time.Millisecond)
	was := time.Now()
	r.load("src.wav", 0, false) // the one before is given up
	close(answer)
	r.want(t, Started)
	if d := time.Since(was); d > 5*time.Second {
		t.Fatalf("started after %v", d)
	}
	await(t, "sound on the device that answered", func() bool { return audible(again.heard()) >= sampleRate })
	if n := openings.Load(); n != 1 {
		t.Fatalf("%d openings were left hanging at once", n)
	}
}

// Lost while paused, or paused while it is looked for: nothing is reported;
// the resume finds the device.
func TestDeviceLostWhilePaused(t *testing.T) {
	t.Parallel()
	for _, first := range []string{"pause", "loss"} {
		t.Run(first, func(t *testing.T) {
			t.Parallel()
			b, old, again := newBackend(), newFakeDevice(), newFakeDevice()
			opened := openings(b, old, nil, nil, again)
			if err := b.out.Open(t.Context()); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(b.Close)
			b.commit(codedTrack(b, &coded{track: 8}), 0)
			await(t, "the track to play", func() bool { return len(framesOf(old.heard(), 8)) >= 2*speakerBuf })
			if first == "pause" {
				b.TogglePause()
				old.fail(errGone)
			} else {
				old.fail(errGone)
				await(t, "a try", func() bool { return opened() >= 2 })
				b.TogglePause()
			}
			time.Sleep(2 * regainWait)
			tries := opened()
			time.Sleep(2 * regainWait)
			if n := opened(); n != tries || n > 3 {
				t.Fatalf("the device was looked for while paused (%d, then %d openings)", tries, n)
			}
			if err := b.OutputErr(); err != nil {
				t.Fatal(err)
			}
			b.TogglePause()
			await(t, "the track to play on", func() bool { return len(framesOf(again.heard(), 8)) >= 2*speakerBuf })
			unbroken(t, "resumed", again.heard(), 8, 2*speakerBuf)
		})
	}
}

// A song mastered louder than full scale, as most are once decoded, keeps
// its peaks when the volume leaves room for them.
func TestPeaksOverFullScaleAreKept(t *testing.T) {
	r := newRig(t, nil)
	r.p.SetVolume(-14) // below where the limiter begins
	r.p.Load(Source{Location: filepath.Join(fix.dir, "loud.m4a"), Duration: 3 * time.Second}, 0, false)
	r.want(t, Started)
	r.sound(t, 0, 2*sampleRate)
	peak, gain := 0.0, math.Pow(10, -14.0/20)
	for _, s := range r.f.heard()[sampleRate/2 : sampleRate*3/2] {
		peak = max(peak, math.Abs(s[0]), math.Abs(s[1]))
	}
	if peak < 1.4*gain || peak > 1.7*gain {
		t.Fatalf("peak %.3f of full scale before the volume, want 1.5", peak/gain)
	}
}

// What a broken stream decodes to is no louder than the loudest song, and
// leaves nothing behind in the chain.
func TestBrokenSamplesAreTamed(t *testing.T) {
	t.Parallel()
	b := newBackend()
	t.Cleanup(b.Close)
	b.SetVolume(-40)
	b.SetEQBand(0, 12)
	pcm := make([]byte, 20*passFrames*bytesPerFrame)
	for i := range 20 * passFrames {
		v := 0.1
		if i < passFrames {
			v = []float64{math.NaN(), math.Inf(1), math.Inf(-1), 3e38}[i%4]
		}
		putFrame(pcm[i*bytesPerFrame:], v, v)
	}
	track := codedTrack(b, &coded{})
	track.r.rd.Reset(bytes.NewReader(pcm))
	b.commit(track, 0)
	out := pulled(b.out, 20)
	for i, s := range out {
		if v := math.Abs(float64(s[0])); v != v || v > 0.2 {
			t.Fatalf("sample %d is %v at a volume of -40 dB", i, s[0])
		}
	}
	if s := out[len(out)-1][0]; s == 0 {
		t.Fatal("silent long after the broken samples")
	}
}
