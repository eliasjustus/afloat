package feedback

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestNothingCanBeKept(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	b := newBench(t)
	os.Chmod(filepath.Dir(b.file), 0o500)
	defer os.Chmod(filepath.Dir(b.file), 0o700)
	b.Send(t.Context(), "two")
	b.settle()
	b.want("sent all the same", b.Told().Arrived)
	os.Chmod(filepath.Dir(b.file), 0o700)

	// It can't be read, and not set aside either: nothing goes over it.
	os.WriteFile(b.file, []byte("broken"), 0o600)
	os.Chmod(filepath.Dir(b.file), 0o500)
	if err := b.open(); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Error(err)
	}
	os.Chmod(filepath.Dir(b.file), 0o700)
	b.Send(t.Context(), "four")
	b.settle()
	if raw, _ := os.ReadFile(b.file); string(raw) != "broken" {
		t.Errorf("written over: %s", raw)
	}
}
