package state

import (
	"log/slog"
	"sync"
)

// Writer writes files beside the player, each time only the newest of what
// waits. What could not be written is tried again with the next write.
type Writer struct {
	Changed func() // called when writing begins to fail, and when it no longer does; set before the first Save

	log    *slog.Logger
	one    sync.Mutex // one write at a time, so that nothing older comes last
	mu     sync.Mutex
	next   map[string][]byte // by file
	failed error
	closed bool
	wake   chan struct{}
	done   chan struct{}
}

// NewWriter returns a running writer. Close ends it.
func NewWriter(log *slog.Logger) *Writer {
	w := &Writer{log: log, next: map[string][]byte{}, wake: make(chan struct{}, 1), done: make(chan struct{})}
	go func() {
		defer close(w.done)
		for range w.wake {
			w.write()
		}
		w.write()
	}()
	return w
}

// Save has data written to file soon.
func (w *Writer) Save(file string, data []byte) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	w.next[file] = data
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Wait returns once all that was given to Save is on disk, or why it isn't.
func (w *Writer) Wait() error {
	w.write()
	return w.Err()
}

func (w *Writer) write() {
	w.one.Lock()
	defer w.one.Unlock()
	w.mu.Lock()
	todo := w.next
	w.next = map[string][]byte{}
	w.mu.Unlock()
	var failed error
	for file, data := range todo {
		err := WriteAtomic(file, data)
		if err == nil {
			continue
		}
		w.log.Error("could not save", "file", file, "err", err)
		failed = err
		w.mu.Lock()
		if _, newer := w.next[file]; !newer {
			w.next[file] = data
		}
		w.mu.Unlock()
	}
	w.mu.Lock()
	changed := (failed == nil) != (w.failed == nil)
	w.failed = failed
	w.mu.Unlock()
	if changed && w.Changed != nil {
		w.Changed()
	}
}

// Err is why the last write failed, nil if it didn't.
func (w *Writer) Err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.failed
}

// Close writes what waits and ends the writer. Saving after it does nothing.
func (w *Writer) Close() error {
	w.mu.Lock()
	if !w.closed {
		w.closed = true
		close(w.wake)
	}
	w.mu.Unlock()
	<-w.done
	return w.Err()
}
