package engine

// A sound device for tests, and coded tracks whose every frame says which
// track and which frame it is.

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"math"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"afloat/internal/patient"
)

// fakeDevice is a sound device as ALSA's are: it holds deviceFrames, plays
// them in real time and starts once half full. played is every frame it was
// given, less those dropped before they sounded: what a listener hears, in
// order, with silence where it ran dry. Its clock stands while the machine
// keeps the test's process from running longer than it asked to sleep: that
// is no lateness of the output's.
type fakeDevice struct {
	speed float64 // how many times faster than real time it plays
	after int     // frames from it to the ear, as headphones over the air have

	mu     sync.Mutex
	played [][2]float64
	queued float64 // frames of played that have not sounded yet
	runs   bool
	last   time.Time
	err    error // every call fails with it: the device is gone
	stuck  bool  // it takes nothing more
	closed bool
	stands int // once so many frames sounded its clock stands; 0: never
}

func newFakeDevice() *fakeDevice { return &fakeDevice{speed: 1} }

// tick moves the device to now. A fast one waits for its next frames when it
// runs dry: a scheduling hiccup of the test's process is no dropout. Called
// with mu held.
func (f *fakeDevice) tick() {
	now := time.Now()
	past := now.Sub(f.last).Seconds() * sampleRate * f.speed
	f.last = now
	if f.stands > 0 {
		past = min(past, max(0, float64(f.stands-len(f.played))+f.queued))
	}
	if !f.runs {
		return
	}
	if f.queued -= past; f.queued < 0 {
		if f.speed == 1 {
			f.played = append(f.played, make([][2]float64, min(int(-f.queued)+1, deviceFrames))...)
		}
		f.queued, f.runs = 0, false
	}
}

func (f *fakeDevice) Room(wait time.Duration) (bool, error) {
	for deadline := time.Now().Add(wait); ; {
		f.mu.Lock()
		f.tick()
		need, err, stuck := f.queued+passFrames-deviceFrames, f.err, f.stuck
		f.mu.Unlock()
		switch {
		case err != nil:
			return false, err
		case need <= 0 && !stuck:
			return true, nil
		case time.Now().After(deadline):
			return false, nil
		}
		nap, from := max(time.Millisecond, time.Duration(need/sampleRate/f.speed*float64(time.Second))), time.Now()
		time.Sleep(nap)
		f.mu.Lock()
		f.last = f.last.Add(max(0, time.Since(from)-nap))
		f.mu.Unlock()
	}
}

func (f *fakeDevice) Write(frames [][2]float32) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, f.err
	}
	f.tick()
	n := max(0, min(len(frames), deviceFrames-int(f.queued)))
	for _, s := range frames[:n] {
		f.played = append(f.played, [2]float64{float64(s[0]), float64(s[1])})
	}
	f.queued += float64(n)
	f.runs = f.runs || f.queued >= deviceFrames/2
	return n, nil
}

func (f *fakeDevice) Drop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tick()
	f.played = f.played[:len(f.played)-int(f.queued)]
	f.queued, f.runs = 0, false
}

func (f *fakeDevice) Behind() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tick()
	return int(f.queued) + f.after
}

// standsAt has the device's clock stand once n frames sounded, until goesOn:
// what a test prepares meanwhile is in time however slow the computer is.
func (f *fakeDevice) standsAt(n int) { f.mu.Lock(); f.stands = n; f.mu.Unlock() }

func (f *fakeDevice) goesOn() { f.mu.Lock(); f.tick(); f.stands = 0; f.mu.Unlock() }

func (f *fakeDevice) Close() { f.mu.Lock(); f.closed = true; f.mu.Unlock() }

// fail makes every call from now on fail with err, what the device still
// holds unheard (nil: it is back).
func (f *fakeDevice) fail(err error) {
	if err != nil {
		f.Drop()
	}
	f.mu.Lock()
	f.err = err
	f.mu.Unlock()
}

// readOnce is one read of the chain by the output, whose pass the caller
// holds; the next pass gives it to the device.
func readOnce(o *audioOutput) {
	if g := o.gen.Load(); o.read(g) {
		o.left, o.leftGen = o.frames, g
	}
}

// pulled is what n passes of the output give the device.
func pulled(o *audioOutput, n int) [][2]float32 {
	var out [][2]float32
	for range n {
		o.read(o.gen.Load())
		out = append(out, o.frames...)
	}
	return out
}

// heardFrom is what the device played from frame n on.
func (f *fakeDevice) heardFrom(n int) [][2]float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][2]float64(nil), f.played[min(n, len(f.played)):]...)
}

// awaitFind waits until ref[at:at+n] was heard from frame from on, and
// gives where (counted from from). Each poll copies and looks at only what
// was heard since the last one.
func (f *fakeDevice) awaitFind(t *testing.T, what string, from int, ref [][2]float64, at, n int) int {
	t.Helper()
	var got [][2]float64
	next, i := 0, -1
	await(t, what, func() bool {
		got = append(got, f.heardFrom(from+len(got))...)
		if i = find(got, next, ref, at, n); i < 0 {
			next = max(next, len(got)-n+1)
		}
		return i >= 0
	})
	return i
}

func (f *fakeDevice) heard() [][2]float64 { return f.heardFrom(0) }

func (f *fakeDevice) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.played) }

// attach makes f b's device.
func attach(b *backend, f device) { b.out.open = func() (device, error) { return f, nil } }

// coded is a decoder's output whose every frame is codeFrame(track, k). It
// gives length frames (0: no end). Armed (stall), its first read stallAt
// frames into a pass waits until released, as a read of a stalled stream
// does.
type coded struct {
	track  int
	length int64
	k      atomic.Int64

	mu      sync.Mutex
	stallAt int64
	release chan struct{}
	waiting chan struct{}
}

func (d *coded) Read(p []byte) (int, error) {
	d.mu.Lock()
	release, waiting := d.release, d.waiting
	if release != nil && d.k.Load()%passFrames == d.stallAt {
		d.release = nil
	} else {
		release = nil
	}
	d.mu.Unlock()
	if release != nil {
		close(waiting)
		<-release
	}
	k := d.k.Load()
	n := int64(len(p) / bytesPerFrame)
	if d.length > 0 {
		n = min(n, d.length-k)
	}
	if n <= 0 {
		return 0, io.EOF
	}
	for i := range n {
		l, r := int16(d.track*1000)+int16((k+i)>>12), int16(8192+(k+i)&4095)
		putFrame(p[i*bytesPerFrame:], float64(l)/(1<<15), float64(r)/(1<<15))
	}
	d.k.Store(k + n)
	return int(n) * bytesPerFrame, nil
}

func (d *coded) stall(at int64) (waiting <-chan struct{}, release func()) {
	r, w := make(chan struct{}), make(chan struct{})
	d.mu.Lock()
	d.stallAt, d.release, d.waiting = at, r, w
	d.mu.Unlock()
	return w, func() { close(r) }
}

// putFrame writes a frame as a decoder does.
func putFrame(p []byte, l, r float64) {
	binary.LittleEndian.PutUint32(p, math.Float32bits(float32(l)))
	binary.LittleEndian.PutUint32(p[4:], math.Float32bits(float32(r)))
}

// codedTrack is a track of b playing d: a run whose decoder has ended
// cleanly and whose output is d.
func codedTrack(b *backend, d *coded) *track {
	dec := &helper{done: make(chan struct{}), stderr: &tailBuffer{}}
	close(dec.done)
	fed := make(chan struct{})
	close(fed)
	null, _ := os.Open(os.DevNull)
	t := b.newTrack(context.Background(), context.Background(), "coded", 0, &source{}, 0)
	t.r = &run{dec: dec, pcm: null, rd: bufio.NewReaderSize(d, 16), waits: func() bool { return false }, stop: func() {}, fedDone: fed}
	return t
}

// decodeFrame gives the track and frame number of a frame as the device
// got it.
func decodeFrame(s [2]float64) (track int, k int64, ok bool) {
	l, r := math.Round(s[0]*(1<<15)), math.Round(s[1]*(1<<15))
	if l < 1000 || r < 8192 || r >= 8192+4096 {
		return 0, 0, false
	}
	return int(l) / 1000, int64(int(l)%1000)<<12 | int64(r-8192), true
}

// framesOf gives, for each frame of heard that is a coded frame of track,
// its number, in order.
func framesOf(heard [][2]float64, track int) []int64 {
	var ks []int64
	for _, s := range heard {
		if tr, k, ok := decodeFrame(s); ok && tr == track {
			ks = append(ks, k)
		}
	}
	return ks
}

// audible counts the frames of heard that are not silent.
func audible(heard [][2]float64) int {
	n := 0
	for _, s := range heard {
		if s != [2]float64{} {
			n++
		}
	}
	return n
}

func await(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for over := patient.For(10 * time.Second); !cond(); time.Sleep(time.Millisecond) {
		if over() {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}
