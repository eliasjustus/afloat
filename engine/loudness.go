package engine

import (
	"context"
	"errors"
	"math"
	"sync/atomic"
	"time"
)

// Even loudness: a song's own loudness (ITU-R BS.1770-4, integrated, LUFS) is
// measured once, on a pass of its own through the whole song, and kept by the
// embedding program (Commands.Loudness, Commands.Measured). Every song is
// then turned to the same loudness before the equaliser and the volume.

const (
	// evenTarget is what songs are turned to, evenUsual what a song not
	// measured yet is taken for: how loud most of the listener's are.
	evenTarget = -9.0
	evenUsual  = -5.0
	// A quiet song is raised by at most evenRaise, a loud one lowered by
	// evenLower. Raised, it is still no louder than any other.
	evenRaise = 6.0
	evenLower = 12.0
	// evenGlide is how fast the level moves, in dB a second, where it
	// changes under a playing song.
	evenGlide = 3.0
	// evenWait is how long a song plays before it is measured: skipping
	// through songs measures none.
	evenWait = 1500 * time.Millisecond
)

// evenGain is the gain, in dB, for a song of loudness lufs.
func evenGain(lufs float64) float64 {
	return max(-evenLower, min(evenRaise, evenTarget-lufs))
}

// leveller is one track's gain. want is set by any goroutine; the rest is
// the audio goroutine's.
type leveller struct {
	want atomic.Uint64 // dB, Float64bits
	now  float64       // dB
	set  bool
}

func (l *leveller) aim(db float64) { l.want.Store(math.Float64bits(db)) }

func (l *leveller) apply(p [][2]float64) {
	want := math.Float64frombits(l.want.Load())
	if !l.set {
		l.now, l.set = want, true // a song begins as it goes on
	}
	const step = 64
	for len(p) > 0 {
		n := min(step, len(p))
		if d := want - l.now; d != 0 {
			most := evenGlide * float64(n) / sampleRate
			l.now += max(-most, min(most, d))
		}
		if l.now != 0 {
			g := math.Pow(10, l.now/20)
			for i := range p[:n] {
				p[i][0] *= g
				p[i][1] *= g
			}
		}
		p = p[n:]
	}
}

// SetEven turns songs to one loudness, or leaves them as they are.
func (p *Player) SetEven(on bool) { p.b.SetEven(on) }

func (b *backend) SetEven(on bool) {
	b.even.Store(on)
	b.mu.Lock()
	cur, next := b.cur, b.next
	b.mu.Unlock()
	for _, t := range []*track{cur, next} {
		if t != nil {
			t.measure(0)
		}
	}
}

// aimLevel gives the track the level for what is known of it now.
func (t *track) aimLevel() (known bool) {
	loudness := commands(t.ctx).Loudness
	if loudness == nil || !t.b.even.Load() {
		t.level.aim(0)
		return true
	}
	lufs, ok := loudness(t.page)
	if !ok {
		lufs = evenUsual
	}
	t.level.aim(evenGain(lufs))
	return ok
}

// given is how long the sound is that its source gives. An excerpt and its song
// have one page, and the caller may know the length of the other.
func (t *track) given() time.Duration {
	if long := t.source().length; long > 0 {
		return long
	}
	return t.known
}

// findDrops gives the track its drops, where they are known.
func (t *track) findDrops() (known bool) {
	drops := commands(t.ctx).Drops
	if drops == nil {
		return true
	}
	found, ok := drops(t.page, t.given())
	if ok {
		t.drops.Store(&found)
	}
	return ok
}

// measure finds a track's loudness and its drops, once, after wait: the whole
// song read by a decoder of its own, as fast as it comes.
func (t *track) measure(wait time.Duration) {
	c := commands(t.ctx)
	learnt := func() bool {
		level, drops := t.aimLevel() || c.Measured == nil, t.findDrops() || c.Dropped == nil
		return level && drops
	}
	if learnt() || !t.measuring.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer t.measuring.Store(false)
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-t.ctx.Done():
			return
		case <-timer.C:
		}
		if learnt() {
			return
		}
		long := t.given()
		loud, drops, ok := t.b.listen(t.ctx, t)
		if !ok {
			return
		}
		if lufs, ok := loud.integrated(); ok && c.Measured != nil {
			c.Measured(t.page, lufs)
		}
		if c.Dropped != nil {
			c.Dropped(t.page, long, drops.drops())
		}
		learnt()
	}()
}

// listen reads all of t's song. ok is false when it could not be read to its
// end.
func (b *backend) listen(ctx context.Context, t *track) (loud loudnessMeter, drops dropMeter, ok bool) {
	m := b.newTrack(ctx, t.load, t.page, t.known, t.source(), 0)
	defer m.close()
	r, err := m.start(m.ctx, 0)
	if err != nil {
		return
	}
	m.r = r
	ok = m.whole(func(p [][2]float64) { loud.add(p); drops.add(p) }) == nil
	return
}

// whole reads a track that nobody hears to its end, as fast as it comes.
func (t *track) whole(add func([][2]float64)) error {
	block := make([][2]float64, 4096)
	for n := t.read(block); n > 0; n = t.read(block) {
		add(block[:n])
	}
	if err := t.ctx.Err(); err != nil {
		return err
	}
	if err := t.r.end(); err != nil {
		return err
	}
	if length := t.length(); length > 0 && t.position() < length*9/10 {
		return errors.New("stream: the song ended early")
	}
	return nil
}

// Peaks reads a whole song without playing it and gives its loudest moments,
// rate of them a second, of both ears together and without the highest
// sounds, which another encoder changes: enough to compare it with a picture
// of its sound.
func (p *Player) Peaks(ctx context.Context, src Source, rate int) ([]float32, error) {
	return p.b.Peaks(ctx, src.Location, src.Duration, rate)
}

// smooth is how many frames Peaks takes the mean of: what is above about
// 2 kHz fades.
const smooth = 21

func (b *backend) Peaks(ctx context.Context, page string, known time.Duration, rate int) ([]float32, error) {
	select { // one at a time, however many are asked for
	case b.reading <- struct{}{}:
		defer func() { <-b.reading }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, stop := context.WithTimeout(ctx, b.readFor)
	defer stop()
	t, err := b.openTrack(b.with(ctx), page, known, 0)
	if err != nil {
		return nil, err
	}
	defer t.close()
	var peaks []float32
	n, sum, high := 0, 0.0, 0.0
	err = t.whole(func(p [][2]float64) {
		for _, s := range p {
			sum += s[0] + s[1]
			if n++; n%smooth == 0 {
				high, sum = max(high, math.Abs(sum)/(2*smooth)), 0
			}
			if n == sampleRate/rate {
				peaks = append(peaks, float32(high))
				n, sum, high = 0, 0, 0
			}
		}
	})
	if err != nil {
		return nil, err
	}
	return peaks, nil
}

// loudnessMeter is BS.1770-4's integrated loudness of a stereo signal.
type loudnessMeter struct {
	ears   [2]kFilter
	sum    float64   // of the squares in the running tenth of a second
	n      int       // its frames
	tenths []float64 // mean squares, both ears together
}

// kFilter is the K weighting: a shelf for the head, then a high pass.
type kFilter struct{ x1, x2, y1, y2, z1, z2 float64 }

type kStage struct{ b0, b1, b2, a1, a2 float64 }

// The two filters for the output's sample rate, from their analogue form (as
// ffmpeg's and libebur128's, which the standard's 48 kHz figures come out of).
var kShelf, kPass = func() (kStage, kStage) {
	f0, g, q := 1681.974450955533, 3.999843853973347, 0.7071752369554196
	k := math.Tan(math.Pi * f0 / sampleRate)
	vh := math.Pow(10, g/20)
	vb := math.Pow(vh, 0.4996667741545416)
	a0 := 1 + k/q + k*k
	shelf := kStage{(vh + vb*k/q + k*k) / a0, 2 * (k*k - vh) / a0, (vh - vb*k/q + k*k) / a0, 2 * (k*k - 1) / a0, (1 - k/q + k*k) / a0}
	f0, q = 38.13547087602444, 0.5003270373238773
	k = math.Tan(math.Pi * f0 / sampleRate)
	a0 = 1 + k/q + k*k
	return shelf, kStage{1, -2, 1, 2 * (k*k - 1) / a0, (1 - k/q + k*k) / a0}
}()

func (f *kFilter) weigh(x float64) float64 {
	y := kShelf.b0*x + kShelf.b1*f.x1 + kShelf.b2*f.x2 - kShelf.a1*f.y1 - kShelf.a2*f.y2
	z := y - 2*f.y1 + f.y2 - kPass.a1*f.z1 - kPass.a2*f.z2
	f.x2, f.x1 = f.x1, x
	f.y2, f.y1 = f.y1, y
	f.z2, f.z1 = f.z1, z
	return z
}

func (m *loudnessMeter) add(p [][2]float64) {
	for _, s := range p {
		l, r := m.ears[0].weigh(s[0]), m.ears[1].weigh(s[1])
		m.sum += l*l + r*r
		if m.n++; m.n == sampleRate/10 {
			m.tenths = append(m.tenths, m.sum/float64(m.n))
			m.sum, m.n = 0, 0
		}
	}
}

// integrated is the loudness of all blocks of 0.4 s, each beginning a tenth
// after the one before, that are no pause: above -70 LUFS and no more than
// 10 below the mean of those.
func (m *loudnessMeter) integrated() (lufs float64, ok bool) {
	loud := func(power float64) float64 { return -0.691 + 10*math.Log10(power) }
	mean := func(above float64) (float64, bool) {
		sum, n := 0.0, 0
		for i := 3; i < len(m.tenths); i++ {
			power := (m.tenths[i] + m.tenths[i-1] + m.tenths[i-2] + m.tenths[i-3]) / 4
			if power > 0 && loud(power) > above {
				sum += power
				n++
			}
		}
		if n == 0 {
			return 0, false
		}
		return loud(sum / float64(n)), true
	}
	if lufs, ok = mean(-70); !ok {
		return 0, false
	}
	return mean(lufs - 10)
}
