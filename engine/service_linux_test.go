package engine

import (
	"encoding/binary"
	"errors"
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

// The real sound service, PipeWire, in a box of its own: no sound card, no
// session bus, no other service is there, so nothing is heard and nothing
// of the desktop is touched. It is killed while a track plays. Back after a
// second, it gets the track from where it was, every frame in order; gone
// for good, the output says so. On a busy computer a dropout is no failure,
// as long as a second without one follows.
func TestSoundServiceGoes(t *testing.T) {
	if os.Getenv("AFLOAT_SOUNDBOX") == "" {
		for _, tool := range []string{"bwrap", "dbus-run-session", "pipewire", "wireplumber", "pw-record"} {
			if _, err := exec.LookPath(tool); err != nil {
				t.Skipf("no %s here", tool)
			}
		}
		t.Parallel()
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("bwrap", "--ro-bind", "/", "/", "--dev", "/dev", "--proc", "/proc", "--tmpfs", "/run", "--tmpfs", "/tmp",
			"--dir", "/tmp/home", "--perms", "0700", "--dir", "/tmp/run", "--ro-bind", self, "/tmp/engine.test",
			"--unshare-net", "--unshare-pid", "--die-with-parent", "--clearenv",
			"--setenv", "PATH", "/usr/bin:/bin", "--setenv", "HOME", "/tmp/home", "--setenv", "XDG_RUNTIME_DIR", "/tmp/run",
			"--setenv", "AFLOAT_SOUNDBOX", "1", "--chdir", "/tmp",
			"dbus-run-session", "--", "/tmp/engine.test", "-test.run=^TestSoundServiceGoes$", "-test.v")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		t.Logf("%s", out)
		return
	}
	if cards, _ := filepath.Glob("/dev/snd/*"); len(cards) != 0 {
		t.Fatalf("sound cards in the box: %v", cards)
	}
	conf := "/tmp/home/.config/pipewire/pipewire.conf.d"
	if err := os.MkdirAll(conf, 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(conf+"/sink.conf", []byte(`context.properties = { default.clock.rate = 44100 }
context.objects = [ { factory = adapter args = { factory.name = support.null-audio-sink node.name = box
 media.class = Audio/Sink object.linger = true audio.position = [ FL FR ] } } ]
`), 0o600)

	var mu sync.Mutex
	var heard [][2]float64
	got := func() [][2]float64 { mu.Lock(); defer mu.Unlock(); return append([][2]float64(nil), heard...) }
	// up starts the service and records what its output gets; the function it
	// gives kills it.
	var service *exec.Cmd
	up := func() (down func()) {
		start := func(name string, args ...string) (*exec.Cmd, io.Reader) {
			c := exec.Command(name, args...)
			out, err := c.StdoutPipe()
			if err == nil {
				err = c.Start()
			}
			if err != nil {
				t.Fatal(err)
			}
			return c, out
		}
		service, _ = start("pipewire")
		await(t, "the service", func() bool { _, err := os.Stat("/tmp/run/pipewire-0"); return err == nil })
		manager, _ := start("wireplumber")
		await(t, "its output", func() bool { return exec.Command("pw-cli", "info", "box").Run() == nil })
		record, out := start("pw-record", "--raw", "--target", "box", "-P", "{ stream.capture.sink=true }",
			"--rate", "44100", "--channels", "2", "--format", "f32", "-")
		go func() {
			buf := make([]byte, 8)
			for {
				if _, err := io.ReadFull(out, buf); err != nil {
					return
				}
				mu.Lock()
				heard = append(heard, [2]float64{float64(math.Float32frombits(binary.LittleEndian.Uint32(buf))),
					float64(math.Float32frombits(binary.LittleEndian.Uint32(buf[4:])))})
				mu.Unlock()
			}
		}()
		await(t, "the recording", func() bool { return len(got()) > 0 })
		return func() {
			for _, c := range []*exec.Cmd{service, manager, record} {
				c.Process.Kill()
				c.Wait()
			}
			os.Remove("/tmp/run/pipewire-0")
		}
	}

	// plays waits for a second of the track without a gap, and checks that
	// all of it came in order, once.
	plays := func(what string) {
		t.Helper()
		await(t, what, func() bool {
			run, last := 0, int64(-1)
			for _, s := range got() {
				tr, k, ok := decodeFrame(s)
				if !ok || tr != 8 {
					run = 0
					continue
				}
				if k <= last {
					t.Fatalf("%s: frame %d after frame %d", what, k, last)
				}
				run, last = run+1, k
				if run >= sampleRate {
					return true
				}
			}
			return false
		})
	}

	down := up()
	b := newBackend()
	b.out.lostFor = time.Minute // the service takes its time on a busy computer
	if err := b.out.Open(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	a := &coded{track: 8}
	b.commit(codedTrack(b, a), 0)
	plays("the start")
	down()
	was := framesOf(got(), 8)
	mu.Lock()
	heard = nil
	mu.Unlock()
	time.Sleep(time.Second)
	down = up()
	plays("after the service came back")
	t.Logf("%d frames between the last one before and the first one after", framesOf(got(), 8)[0]-was[len(was)-1]-1)

	b.out.devMu.Lock()
	b.out.lostFor = 3 * time.Second
	b.out.devMu.Unlock()

	service.Process.Signal(syscall.SIGSTOP)
	await(t, "a frozen service to be told", func() bool { return b.OutputErr() != nil })
	service.Process.Signal(syscall.SIGCONT)
	mu.Lock()
	heard = nil
	mu.Unlock()
	b.out.Resume(func() bool { return true })
	plays("after the service thawed")

	down()
	gone := time.Now()
	await(t, "the loss to be told", func() bool { return b.OutputErr() != nil })
	if err := b.OutputErr(); !errors.Is(err, ErrOutputLost) {
		t.Fatal(err)
	} else {
		t.Logf("told after %v: %v", time.Since(gone).Round(100*time.Millisecond), err)
	}
	k := a.k.Load()
	time.Sleep(200 * time.Millisecond)
	if a.k.Load() != k {
		t.Fatal("the track runs on without an output")
	}
}
