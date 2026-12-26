package programs

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"afloat/internal/lock"
)

const (
	uses   = "afloat-used" // is held by whoever uses the folder
	settle = 5 * time.Second
)

// Moment makes a folder for a moment, in that one or among the temporary ones.
// gone removes it. If this process is ended before, Tidy or Remove does later:
// Windows itself removes nothing there.
func Moment(in, name string) (dir string, gone func(), err error) {
	if dir, err = os.MkdirTemp(in, name+"-"); err != nil {
		return "", func() {}, err
	}
	var h *lock.Held
	for end := time.Now().Add(settle / 2); ; time.Sleep(5 * time.Millisecond) {
		if h, err = lock.Take(filepath.Join(dir, uses)); !errors.Is(err, lock.ErrHeld) || time.Now().After(end) {
			break
		}
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", func() {}, err
	}
	return dir, func() { h.Free(); os.RemoveAll(dir) }, nil
}

// sweep removes the folders of processes that were ended before they could.
func sweep() {
	for _, name := range []string{"afloat-new-*", "afloat-start-*", "afloat-try-*"} {
		all, _ := filepath.Glob(filepath.Join(os.TempDir(), name))
		for _, dir := range all {
			if info, err := os.Lstat(dir); err != nil || !info.IsDir() || time.Since(info.ModTime()) < settle && !there(filepath.Join(dir, uses)) || lock.Busy(filepath.Join(dir, uses)) {
				continue
			}
			os.RemoveAll(dir)
		}
	}
}
