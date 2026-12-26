package source

import (
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"afloat/library"
)

// The end of one that is traced isn't told. Nobody waits for it twice.
func TestProgramWhoseEndIsNotTold(t *testing.T) {
	t.Parallel()
	p, s, err := load(t, "traced")
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	first := p.run
	p.mu.Unlock()
	first.kill()
	s.Search(t.Context(), "song")
	s.Search(t.Context(), "song") // up to the program's deadline
	soon(t, "that it is known", func() bool { p.mu.Lock(); defer p.mu.Unlock(); return first.stuck })
	at := time.Now()
	for range 5 {
		if _, err := s.Search(t.Context(), "song"); err == nil {
			t.Fatal("two ran beside each other")
		}
	}
	if took := time.Since(at); took > 500*time.Millisecond {
		t.Error(took)
	}
	select {
	case <-first.over:
		t.Skip("its end was told") // where nobody may trace
	default:
	}
}

// Afloat may take its time to take in that songs are private. That isn't the
// add-on's, which answers all the same; one that says nothing is still late.
func TestTimeToTakeInDoesNotCount(t *testing.T) {
	var took atomic.Int64
	p, s, _ := served(t, func(p *Program) {
		p.Wait = 600 * time.Millisecond
		p.Known.Private = func(library.Key) { time.Sleep(100 * time.Millisecond); took.Add(1) }
	})
	other := make(chan error)
	go func() { _, err := s.Search(t.Context(), "beside it"); other <- err }()
	if _, err := s.Search(t.Context(), "hides 15"); err != nil || took.Load() != 15 {
		t.Error(err, took.Load())
	}
	if err := <-other; err != nil {
		t.Error("beside it:", err)
	}
	if t.Failed() {
		return
	}
	p.mu.Lock()
	r := p.run
	p.mu.Unlock()
	syscall.Kill(-r.cmd.Process.Pid, syscall.SIGSTOP)
	time.Sleep(200 * time.Millisecond)
	if a := time.Now(); true {
		if _, err := s.Search(t.Context(), "nothing"); err == nil || time.Since(a) > 2*time.Second {
			t.Error("not late:", err, time.Since(a))
		}
	}
}
