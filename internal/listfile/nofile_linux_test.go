package listfile

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestNoFile(t *testing.T) {
	pipe := filepath.Join(t.TempDir(), "x.csv")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skip(err)
	}
	over := make(chan error, 1)
	go func() { _, _, err := Read(pipe); over <- err }()
	select {
	case err := <-over:
		if !errors.Is(err, ErrNone) {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it waits for the pipe")
	}
}
