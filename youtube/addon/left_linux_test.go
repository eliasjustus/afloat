package addon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"afloat/internal/childproc"
	"afloat/source"
)

// ended says that nothing of the group of pid runs.
func ended(pid int) bool { return errors.Is(syscall.Kill(-pid, 0), syscall.ESRCH) }

// Called off, ended or killed: yt-dlp ends with it, and the next one is alone.
func TestNothingOfItIsLeft(t *testing.T) {
	h, runs := slow(t)
	p, s, err := h.starts(t)
	if err != nil {
		t.Fatal(err)
	}
	w := source.Want{Address: "https://www.youtube.com/watch?v=abcdefghij1"}
	ctx, stop := context.WithCancel(t.Context())
	over := make(chan error, 1)
	look := func(ctx context.Context) { _, err := s.Stream(ctx, w); over <- err }
	go look(ctx)
	first := runs()
	stop()
	if err := <-over; !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	soon(t, "the end of what was called off", func() bool { return ended(first) })

	// Another one waits for this one to leave, and does nothing before.
	other, waits, err := h.starts(t)
	if err != nil {
		t.Fatal(err)
	}
	soonOver, enough := context.WithTimeout(t.Context(), time.Second)
	if _, err := waits.Stream(soonOver, w); err == nil {
		t.Error("two share a folder")
	}
	enough()
	if _, err := os.Stat(h.bin + "/pid"); err == nil {
		t.Error("two share a folder")
	}
	other.Close()

	go look(t.Context())
	second := runs()
	at := time.Now()
	p.Close()
	if took := time.Since(at); took > 3*time.Second {
		t.Error("its end took", took)
	}
	if <-over == nil {
		t.Error("it answered")
	}
	soon(t, "yt-dlp's end with it", func() bool { return ended(second) }) // killed, it is gone a moment later; left, it would run on for minutes

	// Killed, it can end nothing itself.
	c := exec.Command(os.Args[0])
	c.Env = []string{"AFLOAT_CACHE=" + h.cache, "PATH=" + h.bin + ":/usr/bin:/bin", "HOME=" + h.bin, "HTTPS_PROXY=http://127.0.0.1:1"}
	in, _ := c.StdinPipe()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(in, `{"n":1,"ask":"stream","address":"`+w.Address+`"}`)
	third := runs()
	c.Process.Kill()
	c.Wait()
	soon(t, "yt-dlp's own end", func() bool { return childproc.Stat(third) == nil })
	if _, _, err := h.starts(t); err != nil {
		t.Error(err)
	}
	soon(t, "the end of what a killed one left", func() bool { return ended(third) })
}
