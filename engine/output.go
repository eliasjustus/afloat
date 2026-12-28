package engine

// The audio output: one goroutine takes samples from the chain and gives
// them to the sound device. Its rules:
//
//   - It plays only for the generation Resume made. retire ends that at
//     once, without waiting: a pass under way (a stream stalled with the
//     speaker lock held) then gives nothing to the device.
//   - Suspend retires it and drops what the device still holds: once it
//     returns, nothing more is heard.
//   - Drain is Suspend after a natural end: the pass under way, which may
//     carry the track's last samples, completes, and the device plays out
//     what it holds.
//   - A device that fails, or takes nothing for a while, is opened again,
//     for up to lostFor: playback goes on where it was. After that the
//     output stops and Err says why, until the next Resume.
//
// Lock order: pass, then the speaker lock (mu), then devMu. A stalled read
// holds pass and mu, so Suspend, Resume and retire take neither.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

// streamer gives samples: n of them, and false once it has no more.
type streamer interface {
	Stream(samples [][2]float64) (n int, ok bool)
}

const (
	sampleRate = 44100
	// outputChunk is how much the output asks of the chain per call: the
	// gapless streamer reads a next track once per call, so larger calls
	// could pad a switch with silence.
	outputChunk = 512
	// passFrames is how much one pass brings to the device (23 ms), and
	// deviceFrames how much the device holds: sound for 93 ms, should this
	// process not get to run.
	passFrames   = 2 * outputChunk
	deviceFrames = 4 * passFrames
	// usuallyBehind is for a device that can't say how far behind it is.
	usuallyBehind = deviceFrames + 2*passFrames
)

// device is an open sound device (alsa.go; a seam for tests).
type device interface {
	// Room waits until there is room for a pass, and reports false when
	// there is none after wait.
	Room(wait time.Duration) (bool, error)
	// Write gives the device frames, as many as it has room for, and never
	// waits.
	Write(frames [][2]float32) (int, error)
	// Behind is how many frames are to be heard before what it is given
	// next, those on their way to the loudspeaker too: with headphones over
	// the air that is a quarter of a second. Less than 0 where it can't say.
	Behind() int
	// Drop silences what the device holds.
	Drop()
	Close()
}

const (
	// stallWait is how long a device may take nothing before it is lost.
	// PipeWire's says nothing when the service goes away: it only stops
	// taking sound.
	stallWait  = time.Second
	regainWait = 250 * time.Millisecond // between two tries
)

// ErrOutputLost is why playback stopped when the sound device went away and
// did not come back.
var ErrOutputLost = errors.New("the sound output is gone")

var (
	errStalled  = errors.New("it takes no sound")
	errNoAnswer = errors.New("it does not answer")
)

type audioOutput struct {
	open    func() (device, error)
	lostFor time.Duration // how long a lost device is looked for (tests change it)
	hold    *atomic.Bool  // while set, passes give silence

	pass sync.Mutex // held for each pass: a read of the chain and its write

	mu  sync.Mutex
	src streamer // what plays; guarded by mu

	gen   atomic.Uint64
	heard atomic.Int64 // when the last frame that was read is heard; 0: not known

	devMu   sync.Mutex
	wake    *sync.Cond // on devMu
	dev     device     // nil: not opened yet, or lost
	opening *opening   // under way, or nil
	ready   bool       // a device was opened: Resume plays
	running bool       // the goroutine runs
	closed  bool
	playing bool   // from Resume to Suspend
	live    uint64 // the generation it plays for
	err     error  // see Err

	// The goroutine's alone.
	samples [][2]float64
	frames  [][2]float32
	left    [][2]float32 // of frames, not given to the device yet
	leftGen uint64
	lostAt  time.Time // when the device was lost; zero once one plays again
	since   int       // frames written since it was opened again
}

func newOutput(open func() (device, error)) *audioOutput {
	o := &audioOutput{open: open, lostFor: 5 * time.Second, samples: make([][2]float64, passFrames), frames: make([][2]float32, passFrames)}
	o.wake = sync.NewCond(&o.devMu)
	return o
}

// Open opens the device, if none is, and forgets an earlier loss. It gives up
// with ctx, or when the device does not answer.
func (o *audioOutput) Open(ctx context.Context) error {
	o.devMu.Lock()
	wait := o.lostFor
	o.devMu.Unlock()
	if err := o.connect(ctx, wait); err != nil {
		return err
	}
	o.devMu.Lock()
	o.err = nil
	o.devMu.Unlock()
	return nil
}

// opening is a device being opened. A sound service that is there but
// frozen never answers: so it runs beside, one at a time, and whoever needs
// the device waits as long as it likes. The device stays for the next one.
type opening struct {
	done chan struct{}
	err  error // once done
}

// connect returns once there is a device, or why there is none within wait.
func (o *audioOutput) connect(ctx context.Context, wait time.Duration) error {
	o.devMu.Lock()
	if o.dev != nil {
		o.devMu.Unlock()
		return nil
	}
	p := o.opening
	if p == nil {
		p = &opening{done: make(chan struct{})}
		o.opening = p
		go o.openTo(p, o.open)
	}
	o.devMu.Unlock()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-p.done:
		return p.err
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errNoAnswer
	}
}

func (o *audioOutput) openTo(p *opening, open func() (device, error)) {
	d, err := open()
	o.devMu.Lock()
	defer o.devMu.Unlock()
	switch {
	case err != nil:
		p.err = err
	case o.closed:
		d.Close()
	default:
		o.dev, o.ready, o.since = d, true, 0
	}
	o.opening = nil
	close(p.done)
}

// Close lets the device go. Nothing plays any more.
func (o *audioOutput) Close() {
	o.Suspend()
	o.devMu.Lock()
	defer o.devMu.Unlock()
	o.closed = true
	if o.running {
		o.wake.Signal() // the goroutine closes it
	} else if o.dev != nil {
		o.dev.Close()
		o.dev = nil
	}
}

// retire ends the current generation, without any lock.
func (o *audioOutput) retire() { o.gen.Add(1) }

// Suspend stops the output and silences the device.
func (o *audioOutput) Suspend() { o.suspend(true) }

// Drain stops the output after a natural end: the device plays out.
func (o *audioOutput) Drain() {
	o.pass.Lock()
	defer o.pass.Unlock()
	o.suspend(false)
}

func (o *audioOutput) suspend(drop bool) {
	o.retire()
	o.devMu.Lock()
	defer o.devMu.Unlock()
	if o.playing && drop && o.dev != nil {
		o.dev.Drop()
	}
	o.playing, o.err = false, nil // a loss was the last play's
}

// Resume plays the output, for a generation of its own if the last one has
// ended, and only if ok still holds once that is current. A lost device is
// looked for afresh.
func (o *audioOutput) Resume(ok func() bool) {
	o.devMu.Lock()
	defer o.devMu.Unlock()
	if !o.ready || o.closed {
		return
	}
	if !o.playing || o.live != o.gen.Load() {
		g := o.gen.Add(1)
		if !ok() {
			return
		}
		o.live = g
	}
	if !o.playing {
		o.lostAt = time.Time{} // looked for afresh
	}
	o.playing, o.err = true, nil
	if !o.running {
		o.running = true
		go o.run()
	}
	o.wake.Signal()
}

// Err is why the output stopped by itself (it wraps ErrOutputLost), nil
// otherwise.
func (o *audioOutput) Err() error {
	o.devMu.Lock()
	defer o.devMu.Unlock()
	return o.err
}

// current reports whether the output plays for g; called with devMu held.
func (o *audioOutput) current(g uint64) bool { return o.playing && !o.closed && o.gen.Load() == g }

func (o *audioOutput) run() {
	defer ahead()()
	for {
		o.devMu.Lock()
		for !o.closed && !o.current(o.live) {
			o.lostAt = time.Time{}
			o.wake.Wait()
		}
		g, dev := o.live, o.dev
		if o.closed {
			if dev != nil {
				dev.Close()
				o.dev = nil
			}
			o.running = false
			o.devMu.Unlock()
			return
		}
		o.devMu.Unlock()
		if dev == nil {
			o.regain(g)
			continue
		}
		room, err := dev.Room(stallWait)
		switch {
		case err == nil && !room:
			err = errStalled
		case err == nil:
			err = o.passTo(dev, g)
		}
		if err != nil {
			o.lose(dev, g, err)
		}
	}
}

// passTo is one pass for g: all of it is given to the device, unless g ends
// meanwhile. What a failed device did not take, the next pass gives.
func (o *audioOutput) passTo(dev device, g uint64) error {
	o.pass.Lock()
	defer o.pass.Unlock()
	if o.leftGen != g {
		o.left = nil
	}
	if len(o.left) == 0 {
		if !o.read(g) {
			return nil
		}
		o.left, o.leftGen = o.frames, g
	}
	for {
		if done, err := o.give(dev, g); done || err != nil {
			return err
		}
		if room, err := dev.Room(stallWait); err != nil || !room {
			return cmp.Or(err, errStalled)
		}
	}
}

// give writes what is left of the pass, as far as the device has room, and
// reports whether the pass is done.
func (o *audioOutput) give(dev device, g uint64) (done bool, _ error) {
	o.devMu.Lock()
	defer o.devMu.Unlock()
	if !o.current(g) {
		return true, nil
	}
	n, err := dev.Write(o.left)
	o.left = o.left[n:]
	if behind := dev.Behind(); behind < 0 {
		o.heard.Store(0)
	} else if err == nil {
		o.heard.Store(time.Now().UnixNano() + int64(behind+len(o.left))*int64(time.Second)/sampleRate)
	}
	if o.since += n; o.since >= sampleRate {
		o.lostAt = time.Time{}
	}
	return len(o.left) == 0, err
}

// read fills frames from the chain, under the speaker lock, and reports
// false when g ended meanwhile. While a pause is wanted it gives silence.
func (o *audioOutput) read(g uint64) bool {
	o.mu.Lock()
	live := o.gen.Load() == g
	sound := live && o.src != nil && !o.held()
	if sound {
		for i := 0; i < len(o.samples) && live; i += outputChunk {
			chunk := o.samples[i:min(i+outputChunk, len(o.samples))]
			n, _ := o.src.Stream(chunk)
			clear(chunk[n:])
			live = o.gen.Load() == g
		}
		sound = !o.held()
	}
	o.mu.Unlock()
	if !live {
		return false
	}
	if !sound {
		clear(o.samples)
	}
	for i, s := range o.samples {
		o.frames[i] = [2]float32{float32(max(-1, min(s[0], 1))), float32(max(-1, min(s[1], 1)))}
	}
	return true
}

// behind is how many frames were read and are not heard yet.
func (o *audioOutput) behind() int64 {
	at := o.heard.Load()
	if at == 0 {
		return usuallyBehind
	}
	return max(0, min(at-time.Now().UnixNano(), int64(time.Second))) * sampleRate / int64(time.Second)
}

func (o *audioOutput) held() bool { return o.hold != nil && o.hold.Load() }

// lose closes a failed device. One that failed again right after it was
// opened is left alone for a little.
func (o *audioOutput) lose(dev device, g uint64, err error) {
	o.devMu.Lock()
	o.dev = nil    // first: a pause may be silencing it until here
	go dev.Close() // beside: a frozen service may keep it
	again := !o.lostAt.IsZero()
	if !again {
		o.lostAt = time.Now()
		if err == errStalled {
			o.lostAt = o.lostAt.Add(-stallWait)
		}
	}
	o.giveUp(g, err)
	o.devMu.Unlock()
	if again {
		time.Sleep(regainWait)
	}
}

// giveUp stops the output once a device was looked for long enough; called
// with devMu held.
func (o *audioOutput) giveUp(g uint64, err error) {
	if time.Since(o.lostAt) >= o.lostFor && o.current(g) {
		o.playing, o.err = false, fmt.Errorf("%w: %w", ErrOutputLost, err)
	}
}

// regain opens the device again, or waits a little when it can't be.
func (o *audioOutput) regain(g uint64) {
	err := o.connect(context.Background(), stallWait)
	o.devMu.Lock()
	if o.lostAt.IsZero() {
		o.lostAt = time.Now()
	}
	if err != nil {
		o.giveUp(g, err)
	}
	o.devMu.Unlock()
	if err != nil && err != errNoAnswer {
		time.Sleep(regainWait)
	}
}
