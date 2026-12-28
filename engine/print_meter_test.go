package engine

import (
	"bufio"
	"encoding/binary"
	"math"
	"os"
	"slices"
	"testing"
	"time"
)

func toneShape(freq float64, opposite bool, n int) [][2]float64 {
	p := make([][2]float64, n)
	for i := range p {
		v := .30 * math.Sin(2*math.Pi*freq*float64(i)/sampleRate)
		p[i] = [2]float64{v, v}
		if opposite {
			p[i][1] = -v
		}
	}
	return p
}
func TestPrintMeterAlreadyHandedAudio(t *testing.T) {
	for _, anti := range []bool{false, true} {
		var m printMeter
		n := printHop * 16
		a := toneShape(75, anti, n)
		b := toneShape(3900, anti, n)
		untouched := slices.Clone(a)
		m.add(a, 0)
		if m.bins[4].Load() != 0 {
			t.Fatal("idle picture woke meter")
		}
		if m.past(0, usuallyBehind) != 0 {
			t.Fatal("empty stream has sound")
		}
		m.add(a, 0)
		bass := m.past(int64(n), usuallyBehind)
		if uint32(bass)>>24 != 1 || bass>>32 == 0 || byte(bass>>16) < 3*byte(bass) {
			t.Fatalf("low voice %08x", bass)
		}
		m.past(int64(n), usuallyBehind)
		m.add(b, int64(n))
		still := m.past(int64(n), usuallyBehind)
		if still != bass {
			t.Fatalf("future samples changed the hearing of an old moment")
		}
		br := m.past(int64(2*n), usuallyBehind)
		if byte(br) < 2*byte(br>>16) || br == bass {
			t.Fatalf("bright voice %08x, low %08x", br, bass)
		}
		if !slices.Equal(a, untouched) {
			t.Fatal("space modified audio samples")
		}
		if m.past(int64(8*sampleRate), usuallyBehind) != 0 {
			t.Fatal("stale slot claimed a new seek")
		}
	}
}

func TestPrintLevelsOnlyHandsOverRealContiguousPast(t *testing.T) {
	var m printMeter
	const newest = 19
	const guard = int64(usuallyBehind)
	handed := int64(newest*printHop) + guard
	for j := uint64(1); j < 33; j++ {
		m.bins[j%uint64(len(m.bins))].Store(j<<32 | 0x01000000 | j)
	}
	expect := func(after uint32, want ...uint32) {
		t.Helper()
		s := m.delivered(handed, usuallyBehind, after)
		if s.Count != len(want) {
			t.Fatalf("after %d got %d expected %d", after, s.Count, len(want))
		}
		for i, id := range want {
			p := s.Frames[i]
			if uint32(p>>32) != id || p&255 != uint64(id) {
				t.Fatalf("after %d bad band %+v", after, p)
			}
		}
	}
	expect(0, 19)
	expect(16, 17, 18, 19)
	expect(3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19)
	expect(2, 19)
	expect(19)
	expect(20) // the output is a little further behind than it was: no jump back
	expect(23)
	expect(40, 19)
	m.bins[18].Store(50<<32 | 7)
	expect(16, 19)
	m.bins[19].Store(51<<32 | 7)
	expect(15)
}
func TestPrintLevelsRejectsOtherSongPauseAndFuture(t *testing.T) {
	b := &backend{out: newOutput(nil)}
	b.cur = &track{page: "invented-local-score"}
	b.playing.Store(true)
	b.playGen.Store(42)
	b.cur.meter.want.Store(sampleRate * 4)
	b.cur.meter.add(toneShape(440, false, 2*sampleRate), 0)
	b.cur.pos.Store(2 * sampleRate)
	before := b.printLevels(42, b.cur.page, 0)
	if before.Count != 1 {
		t.Fatal("no real observation")
	}
	end := uint32(before.Frames[0] >> 32)
	for _, z := range []PrintLevels{b.printLevels(41, b.cur.page, 0), b.printLevels(42, "wrong", 0)} {
		if z.Count != 0 {
			t.Fatal("wrong session returned music")
		}
	}
	b.cur.meter.add(toneShape(3100, false, sampleRate), 2*sampleRate)
	now := b.printLevels(42, b.cur.page, end-2)
	if now.Count != 2 || now.Frames[1] != before.Frames[0] {
		t.Fatal("decoded future altered already handed hearing")
	}
	b.pauseWanted.Store(true)
	if b.printLevels(42, b.cur.page, end-2).Count != 0 {
		t.Fatal("paused song advanced")
	}
}
func TestPrintLevelsReadDoesNotAllocate(t *testing.T) {
	var m printMeter
	for j := uint64(1); j < 32; j++ {
		m.bins[j%uint64(len(m.bins))].Store(j<<32 | 0x01305522)
	}
	handed := int64(16*printHop) + usuallyBehind
	if n := testing.AllocsPerRun(1000, func() {
		if m.delivered(handed, usuallyBehind, 13).Count != 3 {
			panic("missing")
		}
	}); n != 0 {
		t.Fatalf("read allocations: %v", n)
	}
}

// TestBehind: what the window is told is heard now is what comes out just
// now, through headphones over the air as well as through a wire.
func TestBehind(t *testing.T) {
	t.Parallel()
	for _, after := range []int{0, sampleRate / 5} {
		b, f, _ := playingCoded(t)
		f.mu.Lock()
		f.after = after
		f.mu.Unlock()
		time.Sleep(200 * time.Millisecond)
		var off []int
		for range 20 {
			time.Sleep(7 * time.Millisecond)
			f.mu.Lock()
			f.tick()
			due := int(f.queued) + after
			off = append(off, int(b.out.behind())-due)
			f.mu.Unlock()
		}
		slices.Sort(off)
		if mid := off[len(off)/2]; mid < -sampleRate/100 || mid > sampleRate/100 {
			t.Errorf("%d frames after the device it is %d off (%v)", after, mid, off)
		}
	}
}

// TestListen: the meter hears what the decoder has given already, played not
// a sample less or later for it, and never waits for more.
func TestListen(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	b := &track{r: &run{rd: bufio.NewReaderSize(r, aheadFrames*bytesPerFrame), waits: waiting(r)}}
	give := func(from, n int) {
		var out []byte
		for i := from; i < from+n; i++ {
			out = binary.LittleEndian.AppendUint32(out, math.Float32bits(float32(i)/1e6))
			out = binary.LittleEndian.AppendUint32(out, math.Float32bits(float32(-i)/1e6))
		}
		if _, err := w.Write(out); err != nil {
			t.Fatal(err)
		}
	}
	take := func(from, n int) {
		t.Helper()
		got := make([][2]float64, n)
		if m := b.read(got); m != n {
			t.Fatalf("%d of %d frames", m, n)
		}
		for i, s := range got {
			if want := float64(float32(from+i) / 1e6); s != [2]float64{want, -want} {
				t.Fatalf("frame %d is %v", from+i, s)
			}
		}
	}
	give(0, 4000)
	b.listen()
	if b.meter.next != 0 {
		t.Fatal("it listens though no picture asks")
	}
	b.meter.want.Store(1 << 40)
	b.listen()
	take(0, 512)
	b.listen()
	give(4000, 3000)
	b.listen()
	if b.meter.next != 7000 {
		t.Fatalf("it has heard %d of 7000", b.meter.next)
	}
	take(512, 6488)
	b.listen() // nothing lies there: it must come back at once
	go func() {
		time.Sleep(20 * time.Millisecond)
		give(7000, 512)
	}()
	if n, _ := b.Stream(make([][2]float64, 512)); n != 512 || b.meter.next != 7512 {
		t.Errorf("of %d frames that came only when they were due it has heard %d", n, b.meter.next-7000)
	}
	if n := testing.AllocsPerRun(100, b.listen); n != 0 {
		t.Errorf("%v allocations", n)
	}
}
