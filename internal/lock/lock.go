// Package lock has a process hold a file, so that others see that it does.
// Whatever ends the process lets the file go.
package lock

import (
	"errors"
	"os"
)

// ErrHeld says that another one holds it.
var ErrHeld = errors.New("another one holds it")

// Take holds the file for this process alone, and makes it if it isn't there.
// It doesn't wait. A link isn't followed.
func Take(path string) (*Held, error) { return hold(path, true, true) }

// Share holds a file that is there together with others.
func Share(path string) (*Held, error) { return hold(path, false, false) }

// Busy says that somebody holds the file.
func Busy(path string) bool {
	h, err := hold(path, true, false)
	if err == nil {
		h.Free()
	}
	return errors.Is(err, ErrHeld)
}

// There says that the file held is still the one of its name: it may have been
// removed, and made again, while it was waited for.
func (h *Held) There() bool {
	its, err := h.f.Stat()
	is, failed := os.Lstat(h.path)
	return err == nil && failed == nil && os.SameFile(its, is)
}

// Held is a file that is held.
type Held struct {
	f    *os.File
	path string
}

// Free lets it go.
func (h *Held) Free() { h.f.Close() }
