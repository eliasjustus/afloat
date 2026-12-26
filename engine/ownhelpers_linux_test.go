package engine

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// M8: each helper runs in its own process group, recorded before the
// program runs, with Commands' environment, folder and program; at most one
// decoder runs while seeks follow each other.
func TestOwnHelpers(t *testing.T) {
	var held atomic.Int32
	var envs atomic.Int32
	folder := t.TempDir()
	r := serialRig(t, func(r *rig, c *Commands) {
		started := c.Started
		c.Started = func(pid int) (func(), error) {
			// The shell holding it, not the program.
			if st, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); strings.Contains(string(st), " (sh) ") {
				held.Add(1)
			}
			return started(pid)
		}
		c.Env = func() ([]string, func(), error) {
			envs.Add(1)
			return []string{"PATH=/usr/bin:/bin", "TMPDIR=" + r.tmp, "AFLOAT_MARK=1"}, func() { envs.Add(-1) }, nil
		}
		c.Dir = folder
	})
	gen := r.load("src.wav", 0, false)
	r.want(t, Started)
	r.sound(t, 0, 4096)
	r.mu.Lock()
	pid := r.pids[0]
	r.mu.Unlock()
	environ, _ := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	cwd, _ := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid))
	pgid, _ := syscall.Getpgid(pid)
	if !strings.Contains(string(environ), "AFLOAT_MARK=1") || cwd != folder || pgid != pid {
		t.Fatalf("decoder: environment %q, folder %q, group %d of %d", environ, cwd, pgid, pid)
	}
	var most atomic.Int64
	stop := make(chan struct{})
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		for {
			select {
			case <-stop:
				return
			case <-time.After(200 * time.Microsecond):
				most.Store(max(most.Load(), ownRunning.Load()))
			}
		}
	}()
	for i := range 4 {
		r.p.SeekTo(gen, time.Duration(i+2)*time.Second)
		time.Sleep(time.Duration(i*30) * time.Millisecond)
	}
	n0 := r.f.count()
	r.seek(t, gen, 6*time.Second)
	r.f.awaitFind(t, "the last seek", n0, fix.ref, framesAt(6*time.Second), 1024)
	close(stop)
	<-watched
	if most.Load() > 1 {
		t.Fatalf("%d decoders at once", most.Load())
	}
	r.p.Stop()
	if WaitCommands(5*time.Second) != 0 || envs.Load() != 0 {
		t.Fatalf("environments not released: %d", envs.Load())
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if int(held.Load()) != len(r.pids) {
		t.Fatalf("%d of %d helpers held until recorded", held.Load(), len(r.pids))
	}
}
