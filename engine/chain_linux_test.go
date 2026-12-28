package engine

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The real ALSA, into
// ALSA's file plugin (ALSA_CONFIG_PATH) writing to a FIFO this test reads,
// in a process of its own (ALSA reads its configuration once): a natural end then a load hands every frame of the
// ended track to ALSA in order, before the next track's first; and a pause
// during a stall hands nothing of the read in flight.
func TestRealChain(t *testing.T) {
	t.Parallel() // touches nothing shared: it may run beside the others
	if os.Getenv("AFLOAT_REALCHAIN") == "" {
		dir := t.TempDir()
		fifo, conf := filepath.Join(dir, "handed.raw"), filepath.Join(dir, "asound.conf")
		if err := syscall.Mkfifo(fifo, 0o600); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(conf, []byte(fmt.Sprintf("pcm.!default {\n type file\n slave.pcm { type null }\n file %q\n format \"raw\"\n}\n", fifo)), 0o600)
		cmd := exec.Command(os.Args[0], "-test.run=^TestRealChain$", "-test.v")
		cmd.Env = append(os.Environ(), "AFLOAT_REALCHAIN="+fifo, "ALSA_CONFIG_PATH="+conf)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	var mu sync.Mutex
	var heard [][2]float64
	go func() {
		f, err := os.Open(os.Getenv("AFLOAT_REALCHAIN"))
		if err != nil {
			return
		}
		buf := make([]byte, 8*441)
		for {
			if _, err := io.ReadFull(f, buf); err != nil {
				return
			}
			mu.Lock()
			for i := 0; i < len(buf); i += 8 {
				heard = append(heard, [2]float64{float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[i:]))),
					float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[i+4:])))})
			}
			mu.Unlock()
			time.Sleep(2 * time.Millisecond)
		}
	}()
	got := func() [][2]float64 { mu.Lock(); defer mu.Unlock(); return append([][2]float64(nil), heard...) }
	b := newBackend()
	if err := b.out.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	const length = 3*deviceFrames + 777
	b.SetGeneration(200)
	b.commit(codedTrack(b, &coded{track: 11, length: length}), 200)
	await(t, "the track to run out", b.Drained)
	b.AdvanceGeneration(201)
	b.Stop()
	// Track numbers encode amplitude. Keep the sustained code below
	// the limiter so the device should reproduce each frame exactly.
	const nextTrack = 14
	a := &coded{track: nextTrack}
	b.commit(codedTrack(b, a), 201)
	await(t, "the next track", func() bool { return len(framesOf(got(), nextTrack)) >= 3*deviceFrames })
	h := got()
	ks := framesOf(h, 11)
	for i, k := range ks {
		if k != int64(i) {
			t.Fatalf("frame %d of the ended track where frame %d belongs", k, i)
		}
	}
	if len(ks) != length {
		t.Fatalf("%d of the ended track's %d frames handed to ALSA", len(ks), length)
	}
	firstB := 0
	for tr, _, _ := decodeFrame(h[0]); tr != nextTrack; tr, _, _ = decodeFrame(h[firstB]) {
		firstB++
	}
	if len(framesOf(h[firstB:], 11)) != 0 {
		t.Fatal("the ended track was handed after the next track's first frame")
	}

	from, to, release := stalled(a)
	b.SetPauseWanted(true)
	toggled := make(chan struct{})
	go func() { b.TogglePause(); close(toggled) }()
	release()
	<-toggled
	time.Sleep(300 * time.Millisecond)
	b.SetPauseWanted(false)
	b.TogglePause()
	n := len(framesOf(got(), nextTrack))
	await(t, "the track to play on", func() bool { return len(framesOf(got(), nextTrack)) >= n+deviceFrames })
	noneOf(t, "paused", got(), nextTrack, from, to)
}
