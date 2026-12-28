package engine

// A track of the own backend: the runs (a decoder and the fetch feeding its
// standard input, fetch.go) that play it one after another. The decoder is
// given no address, header, cookie or token: compressed bytes in, 32-bit
// float 44.1 kHz stereo out. A seek or a recovery starts a fresh run at a place,
// dropping the samples before it within the first piece.

import (
	"bufio"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"afloat/internal/childproc"
)

// bytesPerFrame is a frame as the decoder gives it: two channels of float32.
const bytesPerFrame = 8

// loudest is the largest sample taken from a decoder. Songs mastered to full
// scale go over it by up to 4 dB once decoded, and keep that until the
// volume is applied; a broken stream can give any number.
const loudest = 2.0

// decoderMemory is what a decoder may take. A song takes a tenth of it, but
// the pictures in its file are unpacked, too, though nobody sees them: a few
// kilobytes can hold gigabytes. Those there is no room for are left out. (A
// limit on their size wouldn't reach a file read through a list, and without a
// film's pictures its sound begins elsewhere.)
const decoderMemory = 512 << 20

// memoryPerHour comes on top of it: where the pieces of an audiobook in one
// file lie takes 10 MB for each hour, and all of that is there once it goes
// on from the middle. A file can say any length: no more than for 100 hours.
const memoryPerHour = 16 << 20

type memoryKey struct{} // holds what the decoder may take, bytes

var decoderArgs = []string{"-nostdin", "-hide_banner", "-nostats", "-loglevel", "error", "-threads", "1",
	"-i", "pipe:0", "-vn", "-sn", "-dn", "-threads", "1",
	"-f", "f32le", "-acodec", "pcm_f32le", "-ar", strconv.Itoa(sampleRate), "-ac", "2", "pipe:1"}

// fileArgs are decoderArgs for a file, from at on. What the file holds may
// name no other place to read.
func fileArgs(file string, at time.Duration) []string {
	args := slices.Clone(decoderArgs)
	i := slices.Index(args, "-i")
	args[i+1] = "file:" + file
	return slices.Insert(args, i, "-protocol_whitelist", "file", "-ss", strconv.FormatFloat(at.Seconds(), 'f', 6, 64))
}

const soundFiles = "concat,aac,ac3,aiff,amr,ape,asf,au,caf,dsf,dts,eac3,flac,iff,matroska,mov,mp3,mpc,mpc8,ogg,shn,tak,tta,w64,wav,wv"

// relayArgs are decoderArgs for a file that is read by an address on this
// computer. The address isn't in them: everybody here can read a program's
// arguments. It comes by the standard input, as a list of one file. The file
// can be anything its server likes: only what holds sound itself is read, no
// playlist, which could name other places.
func relayArgs(at time.Duration) []string {
	args := slices.Clone(decoderArgs)
	return slices.Insert(args, slices.Index(args, "-i"), "-f", "concat", "-safe", "0", "-protocol_whitelist", "pipe,http,tcp", "-format_whitelist", soundFiles, "-ss", strconv.FormatFloat(at.Seconds(), 'f', 6, 64))
}

// direct is for a program that only asks this computer: whatever proxy is set
// isn't told of it.
func direct(ctx context.Context) context.Context {
	cfg := commands(ctx)
	made := cfg.Env
	cfg.Env = func() (env []string, release func(), err error) {
		if made != nil {
			env, release, err = made()
		}
		if env == nil {
			env = os.Environ()
		}
		return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
			name, _, _ := strings.Cut(strings.ToLower(kv), "=")
			return strings.HasSuffix(name, "_proxy")
		}), release, err
	}
	return context.WithValue(ctx, commandsKey{}, &cfg)
}

// audioWait is how long an opening waits for its first samples.
const audioWait = 30 * time.Second

// missingMarks are what a decoder writes when it lacks a part an opening
// needs (the output's conversion is a filter: "No such filter" too), or the
// loader when a library is missing.
var missingMarks = []string{"Unknown decoder", "Decoder not found", "Failed to find any codec",
	"Unknown input format", "Protocol not found", "protocol not found", "No such filter",
	"error while loading shared libraries"}

// unusable says that a decoder ended before any audio because it lacks a part
// or can't run here at all: on positive evidence only.
func unusable(h *helper) bool {
	var exit *exec.ExitError
	if !errors.As(h.err, &exit) {
		return false
	}
	if childproc.Illegal(exit.ProcessState) { // it was built for another processor
		return true
	}
	if childproc.Cut(exit.ProcessState) {
		return false // stopped
	}
	code := exit.ExitCode()
	return code == 126 || code == 127 || slices.ContainsFunc(missingMarks, func(m string) bool { return strings.Contains(h.stderr.String(), m) })
}

// decoderMarks are what a decoder says that an error keeps.
var decoderMarks = slices.Concat(missingMarks, []string{"Invalid data found when processing input"}, sortedMarks, childproc.Full)

func decoderFailure(h *helper) error { return failure("ffmpeg", h, decoderMarks) }

// run is one decoder and the fetch feeding it.
type run struct {
	dec     *helper
	pcm     *os.File
	rd      *bufio.Reader
	waits   func() bool        // whether more of the decoder's lies there than rd has
	stop    context.CancelFunc // ends the fetch and the decoder
	fed     atomic.Pointer[error]
	fedDone chan struct{}
	atEnd   atomic.Bool // the feed entered by bytes and reached the data's end
}

// interrupt ends the run without waiting; a read blocked on it returns.
func (r *run) interrupt() { r.stop(); r.pcm.Close() }

// reap waits until the decoder is reaped. The fetch ends by itself: a
// request under way is drained, to keep its connection.
func (r *run) reap() { r.dec.wait(); r.stop() }

// fedErr is the fetch's failure once it has ended (waiting at most wait).
func (r *run) fedErr(wait time.Duration) (error, bool) {
	select {
	case <-r.fedDone:
	case <-time.After(wait):
		return nil, false
	}
	if e := r.fed.Load(); e != nil {
		return *e, true
	}
	return nil, true
}

// end is why a run's output ended: the fetch's failure, else the decoder's,
// else nil for a clean end. A decoder that ended before its input failed.
func (r *run) end() error {
	r.dec.wait()
	err, fedEnded := r.fedErr(time.Second)
	switch {
	case err != nil:
		return err
	case r.dec.err != nil:
		return decoderFailure(r.dec)
	case !fedEnded:
		r.stop()
		return errors.New("ffmpeg: the decoder ended before its input")
	}
	return nil
}

// track is one opened stream.
type track struct {
	meter   printMeter             // causal, ephemeral picture meter; its bins belong to this track only
	drops   atomic.Pointer[[]Drop] // nil: not known
	b       *backend
	ctx     context.Context    // its runs belong to it; it ends when the track stops
	cancel  context.CancelFunc // ends ctx
	load    context.Context    // the load's: a seek's replacement belongs to it
	release context.CancelFunc // ends ctx when the track closes (nil: none)
	page    string
	known   time.Duration // the caller's length (0: none)

	mu        sync.Mutex
	src       *source
	refreshes int   // recoveries in a row
	switched  bool  // it went on in another form, which had them anew
	progress  int64 // pos at the last one
	closed    bool
	ready     *recovered
	wg        sync.WaitGroup // the recovery running

	// Stream's alone, on the audio goroutine.
	r          *run
	recovering bool
	forEnd     bool // the last recovery was for an end well before the length
	ended      bool
	buf        []byte
	held       [][2]float64 // read ahead by a preparation, played first
	ahead      [outputChunk][2]float64

	pos     atomic.Int64 // frames from the track's start, also those held
	heldN   atomic.Int64
	err     atomic.Pointer[error]
	natural atomic.Bool // ended at its natural end: its length is where
	token   uint64      // the gapless streamer's, while armed

	level     leveller
	measuring atomic.Bool
}

type recovered struct {
	r     *run
	err   error
	ended bool // a fresh address had nothing at the place: the natural end
}

func (b *backend) newTrack(ctx, load context.Context, page string, known time.Duration, src *source, at time.Duration) *track {
	t := &track{b: b, load: load, page: page, known: known, src: src}
	t.ctx, t.cancel = context.WithCancel(ctx)
	t.pos.Store(int64(math.Round(at.Seconds() * sampleRate)))
	t.aimLevel()
	return t
}

func (t *track) source() *source { t.mu.Lock(); defer t.mu.Unlock(); return t.src }

func (t *track) Err() error {
	if e := t.err.Load(); e != nil {
		return *e
	}
	return nil
}

func (t *track) fail(err error) {
	if err != nil {
		t.b.forget(t.page) // its address may be why
		t.err.CompareAndSwap(nil, &err)
	}
}

// position is what the track handed on, less what it holds.
func (t *track) position() time.Duration {
	return time.Duration(t.pos.Load()-t.heldN.Load()) * time.Second / sampleRate
}

// length: where it ended naturally, else the caller's, else the looked-up
// one (0: unknown).
func (t *track) length() time.Duration {
	if t.natural.Load() {
		return t.position()
	}
	if t.known > 0 {
		return t.known
	}
	return t.source().length
}

// retry counts a recovery against the budget, three in a row; ten seconds
// played since the last one start the count again. For a track that nobody
// asked for yet, it counts as a lookup of those, too.
func (t *track) retry() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if played := t.pos.Load(); played-t.progress >= 10*sampleRate {
		t.refreshes = 0
	}
	if t.closed || t.refreshes >= 3 || early(t.ctx) && !t.b.spend(poiseLookups) {
		return false
	}
	t.refreshes++
	t.progress = t.pos.Load()
	return true
}

// refresh looks the page up afresh, for the track's source: another way when
// that was in vain just before.
func (t *track) refresh(ctx context.Context) error {
	t.mu.Lock()
	again := t.refreshes > 1
	t.mu.Unlock()
	src, err := t.b.resolve(context.WithValue(ctx, cutOffKey{}, again), t.page)
	if err != nil {
		return err
	}
	t.mu.Lock()
	if old := t.src; old != nil { // nil: the opening's list was refused
		src.size.Store(old.size.Load())
		src.tag.Store(old.tag.Load())
		src.mp3.Store(old.mp3.Load())
		src.probed.Store(old.probed.Load())
		if src.hls != old.hls && !t.switched {
			t.switched, t.refreshes = true, 0
		}
	}
	t.src = src
	t.mu.Unlock()
	return nil
}

// start begins a run at at, under ctx, and waits for its first samples. A
// fresh lookup before them that changed the source's form opens it again, at
// at, on the new source (each such lookup spent the track's budget).
func (t *track) start(ctx context.Context, at time.Duration) (*run, error) {
	for {
		if r, err := t.startOnce(ctx, at); err != errChanged {
			return r, err
		}
	}
}

func (t *track) startOnce(ctx context.Context, at time.Duration) (*run, error) {
	path, pre, err := program(ctx, "ffmpeg")
	if err != nil {
		return nil, Missing{"ffmpeg"}
	}
	rctx, cancel := context.WithCancel(context.WithValue(ctx, memoryKey{}, int64(decoderMemory+min(max(t.length(), at).Hours(), 100)*memoryPerHour)))
	inR, inW, err := os.Pipe()
	if err != nil {
		cancel()
		return nil, err
	}
	widen(inW)
	pcmR, pcmW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		cancel()
		return nil, err
	}
	args := decoderArgs
	file, relay := t.source().file, t.source().relay
	var lent string
	var failed func() error
	switch {
	case file != "":
		args = fileArgs(file, at)
	case relay != nil:
		args = relayArgs(at)
		rctx = direct(rctx)
		if lent, failed, err = relay(rctx); err != nil {
			inR.Close()
			inW.Close()
			pcmR.Close()
			pcmW.Close()
			cancel()
			return nil, err
		}
	}
	h, err := startHelper(rctx, path, pre, args, inR, pcmW, "")
	inR.Close()
	pcmW.Close()
	if err != nil {
		inW.Close()
		pcmR.Close()
		cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("ffmpeg: %w", err)
	}
	r := &run{dec: h, pcm: pcmR, rd: bufio.NewReaderSize(pcmR, aheadFrames*bytesPerFrame), waits: waiting(pcmR), stop: cancel, fedDone: make(chan struct{})}
	skip := make(chan time.Duration, 2)
	ownFetching.Add(1) // Close's WaitCommands waits for it too
	go func() {
		defer ownFetching.Add(-1)
		var err error
		switch {
		case relay != nil:
			io.WriteString(inW, "ffconcat version 1.0\nfile '"+lent+"'\n")
			inW.Close()
			skip <- 0
			<-h.done // what went wrong is known then
			err = failed()
		case file == "":
			err = t.feed(rctx, inW, at, skip)
		}
		if err == errAtEnd {
			r.atEnd.Store(true)
			err = nil
		}
		off := rctx
		if relay != nil { // what is wrong there is so, though this run is let go by now
			off = ctx
		}
		if err != nil && err != errDecoderGone && off.Err() == nil {
			r.fed.Store(&err)
		}
		inW.Close() // after the failure is known: the decoder's end follows it
		close(r.fedDone)
		skip <- 0
	}()
	got, moves := make(chan error, 1), make(nudges, 1)
	go func() {
		// Samples before at within the first piece are dropped; then the
		// first ones are waited for, so nothing is swapped in before sound.
		if n := int64(math.Round((<-skip).Seconds()*sampleRate)) * bytesPerFrame; n > 0 {
			if _, err := io.CopyN(moves, r.rd, n); err != nil {
				got <- err
				return
			}
		}
		_, err := r.rd.Peek(bytesPerFrame)
		got <- err
	}()
	wait := cmp.Or(commands(ctx).audioWait, audioWait)
	timer := time.NewTimer(wait)
	defer timer.Stop()
	timedOut := false
	for waits := true; waits; {
		select {
		case <-moves: // far into a long song that is a long way, and it comes nearer
			timer.Reset(wait)
			continue
		case err = <-got:
		case <-ctx.Done():
		case <-timer.C:
			err, timedOut = Fail(Passing, "timed out waiting for audio data"), true
		}
		waits = false
	}
	if err == nil && ctx.Err() == nil {
		return r, nil
	}
	if errors.Is(err, io.EOF) { // its output ended: it ends by itself
		select {
		case <-r.dec.done:
		case <-time.After(time.Second):
		}
	}
	r.interrupt()
	r.reap()
	fed, _ := r.fedErr(time.Second)
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case timedOut: // the cause, not the end that followed
		return nil, err
	case fed != nil:
		return nil, fed
	case r.atEnd.Load() && !unusable(h): // opened at or past the end: what the decoder says of no input is not its failure
		return nil, fmt.Errorf("waiting for audio data: %w", io.EOF)
	case h.err != nil:
		return nil, decoderFailure(h)
	case errors.Is(err, io.EOF):
		return nil, fmt.Errorf("waiting for audio data: %w", io.EOF)
	}
	return nil, err
}

// nudges takes what is written to it for a sign that something comes.
type nudges chan struct{}

func (n nudges) Write(b []byte) (int, error) {
	select {
	case n <- struct{}{}:
	default:
	}
	return len(b), nil
}

// Stream gives the track's samples: those a preparation held, then the
// decoder's. When the decoder's output ends it decides: the natural end; or
// a recovery from the place played, in the background, with silence
// meanwhile that does not count as played; or, the budget spent, the end
// with the cause as Err.
func (t *track) Stream(samples [][2]float64) (int, bool) {
	if t.Err() != nil || t.ended {
		return 0, false
	}
	if len(t.held) > 0 {
		t.listen()
		n := copy(samples, t.held)
		t.held = t.held[n:]
		t.heldN.Store(int64(len(t.held)))
		t.level.apply(samples[:n])
		return n, true
	}
	if t.recovering && !t.resume() {
		if t.Err() != nil || t.ended {
			return 0, false
		}
		clear(samples)
		return len(samples), true
	}
	t.listen()
	if n := t.read(samples); n > 0 {
		if at := t.pos.Load() - int64(n); t.meter.next < at+int64(n) { // it came only just now
			heard := max(0, t.meter.next-at)
			t.meter.add(samples[heard:n], at+heard)
		}
		t.level.apply(samples[:n])
		return n, true
	}
	cause := t.r.end()
	length := t.source().length
	early := length > 0 && t.position() < length-3*time.Second
	t.mu.Lock()
	again := t.forEnd && t.pos.Load()-t.progress < sampleRate
	t.mu.Unlock()
	switch {
	case cause == nil && !early:
		t.natural.Store(length > 0) // an excerpt ends at its looked-up length
		return 0, false
	case cause == nil && again: // it ended again at the same place: its natural end
		t.b.forget(t.page) // or not
		t.natural.Store(true)
		return 0, false
	case t.recover(cause):
		clear(samples)
		return len(samples), true
	}
	return 0, false
}

// aheadFrames is how far the picture hears ahead of what is played: a third
// of a second.
const aheadFrames = 16384

// listen lets the picture's meter hear what comes next, so that a stroke is
// known well before it is heard. It takes only what lies there already: what
// is played never waits for it, and it stays for read.
func (t *track) listen() {
	pos := t.pos.Load()
	at := pos - int64(len(t.held))
	if !t.meter.wanted(at) {
		return
	}
	if t.meter.next > at {
		at = t.meter.next // it has heard so far
	}
	if at < pos {
		t.meter.add(t.held[int64(len(t.held))-(pos-at):], at)
		at = pos
	}
	if t.recovering {
		return
	}
	if t.r.rd.Buffered() < t.r.rd.Size() && t.r.waits() {
		t.r.rd.Peek(t.r.rd.Buffered() + 1) // takes all that lies there
	}
	b, _ := t.r.rd.Peek(t.r.rd.Buffered())
	for b = b[min(len(b), int(at-pos)*bytesPerFrame):]; len(b) >= bytesPerFrame; {
		n := min(len(t.ahead), len(b)/bytesPerFrame)
		frames(t.ahead[:n], b)
		t.meter.add(t.ahead[:n], at)
		at, b = at+int64(n), b[n*bytesPerFrame:]
	}
}

// read reads up to len(samples) frames from the decoder.
func (t *track) read(samples [][2]float64) int {
	need := len(samples) * bytesPerFrame
	if cap(t.buf) < need {
		t.buf = make([]byte, need)
	}
	got, _ := io.ReadFull(t.r.rd, t.buf[:need])
	n := got / bytesPerFrame
	frames(samples[:n], t.buf)
	t.pos.Add(int64(n))
	return n
}

// frames takes what the decoder gives for frames.
func frames(to [][2]float64, b []byte) {
	for i := range to {
		b := b[i*bytesPerFrame:]
		to[i] = [2]float64{sample(b), sample(b[4:])}
	}
}

// sample is one float32 of a decoder's: within ±loudest, 0 for no number.
func sample(b []byte) float64 {
	v := float64(math.Float32frombits(binary.LittleEndian.Uint32(b)))
	if v != v {
		return 0
	}
	return max(-loudest, min(v, loudest))
}

// recover starts a fresh run at the place played, in the background, within
// the budget; else it records cause (nil, an early end, the engine reports
// as a truncation). The run's address is tried again after a decoder that
// failed; a refusal or an early end is looked up afresh.
func (t *track) recover(cause error) bool {
	if !t.retry() {
		t.fail(cause)
		return false
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	t.recovering, t.forEnd = true, cause == nil
	old, at, forEnd, fresh := t.r, t.position(), cause == nil, cause == nil || isRefusal(cause)
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		old.reap() // never two decoders
		var r *run
		var err error
		for {
			if fresh {
				err = t.refresh(t.ctx)
			}
			if err == nil {
				r, err = t.start(t.ctx, at)
			}
			if err == nil || t.ctx.Err() != nil || forEnd && errors.Is(err, io.EOF) || !t.retry() {
				break
			}
			fresh = true
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		if t.closed && r != nil {
			r.interrupt()
			r.reap()
			return
		}
		t.ready = &recovered{r: r, err: err, ended: err != nil && forEnd && errors.Is(err, io.EOF)}
	}()
	return true
}

// resume takes a finished recovery: true once a new run plays.
func (t *track) resume() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	rec := t.ready
	if rec == nil || t.closed {
		return false
	}
	t.ready, t.recovering = nil, false
	switch {
	case rec.ended:
		t.b.forget(t.page) // much too early, unless its length was wrong
		t.ended = true
		t.natural.Store(true)
	case rec.err != nil:
		t.fail(rec.err)
	default:
		t.r = rec.r
		return true
	}
	return false
}

// interrupt stops the track for good without waiting: a read blocked on the
// decoder returns.
func (t *track) interrupt() {
	t.mu.Lock()
	t.closed = true
	r := t.r
	t.mu.Unlock()
	t.cancel() // a recovery under way ends now: nothing waits for it
	if r != nil {
		r.interrupt()
	}
}

// close stops the track and waits until its helpers are reaped.
func (t *track) close() {
	t.interrupt()
	t.wg.Wait()
	t.mu.Lock()
	rec, r := t.ready, t.r
	t.ready = nil
	t.mu.Unlock()
	if rec != nil && rec.r != nil {
		rec.r.interrupt()
		rec.r.reap()
	}
	if r != nil {
		r.reap()
	}
	if t.release != nil {
		t.release()
	}
}

// prime reads up to half a second of the track's samples from the decoder,
// so that a prepared track is ready with sound, never with silence.
func (t *track) prime(ctx context.Context) error {
	held := make([][2]float64, sampleRate/2)
	got := make(chan int, 1)
	go func() {
		n := 0
		for m := 1; n < len(held) && m > 0; n += m {
			m = t.read(held[n:])
		}
		got <- n
	}()
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	select {
	case n := <-got:
		if n == 0 {
			return errors.New("no audio data")
		}
		t.held = held[:n]
		t.heldN.Store(int64(n))
		return nil
	case <-ctx.Done():
	case <-timer.C:
	}
	t.r.interrupt()
	<-got
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return Fail(Passing, "timed out waiting for audio data (10s)")
}
