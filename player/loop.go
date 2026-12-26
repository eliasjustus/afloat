package player

import (
	"sync"
	"time"
)

// Loop runs functions one after another, on one goroutine. The player and
// all it knows belong to it.
type Loop struct {
	mu   sync.Mutex
	jobs []func()
	wake chan struct{}
	done chan struct{}
}

// NewLoop returns a loop that Run starts.
func NewLoop() *Loop { return &Loop{wake: make(chan struct{}, 1), done: make(chan struct{})} }

// Post has f run soon. It never waits, and does nothing once the loop ended.
func (l *Loop) Post(f func()) {
	l.mu.Lock()
	l.jobs = append(l.jobs, f)
	l.mu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// Do runs f on the loop and waits for it. It is false if the loop ended.
func (l *Loop) Do(f func()) bool {
	ran := make(chan struct{})
	l.Post(func() { f(); close(ran) })
	select {
	case <-ran:
		return true
	case <-l.done:
		select {
		case <-ran:
			return true
		default:
			return false
		}
	}
}

// Run runs what is posted until stop closes, and tick once a second for as
// long as busy says so. after runs when something was run. Standing still it
// doesn't wake.
func (l *Loop) Run(stop <-chan struct{}, busy func() bool, tick, after func()) {
	defer close(l.done)
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	ticking := false
	run := func() {
		l.mu.Lock()
		jobs := l.jobs
		l.jobs = nil
		l.mu.Unlock()
		for _, f := range jobs {
			f()
		}
	}
	for {
		run()
		after()
		if want := busy(); want != ticking {
			if ticking = want; want {
				timer.Reset(time.Second)
			} else {
				timer.Stop()
			}
		}
		select {
		case <-stop:
			run() // what was posted before the end is done
			return
		case <-l.wake:
		case <-timer.C:
			tick()
			ticking = false
		}
	}
}
