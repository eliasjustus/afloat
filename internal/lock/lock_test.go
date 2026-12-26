package lock

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOneHoldsItAloneOrSeveralTogether(t *testing.T) {
	at := filepath.Join(t.TempDir(), "lock")
	if Busy(at) {
		t.Fatal("a file that isn't there is held")
	}
	if _, err := Share(at); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("sharing made it:", err)
	}
	h, err := Take(at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Take(at); !errors.Is(err, ErrHeld) {
		t.Fatal("taken twice:", err)
	}
	if _, err := Share(at); !errors.Is(err, ErrHeld) || !Busy(at) {
		t.Fatal("shared while it is taken:", err)
	}
	if !h.There() {
		t.Fatal("it isn't there")
	}
	h.Free()
	os.WriteFile(at, []byte("what is in it"), 0o600)
	a, err := Share(at)
	b, failed := Share(at)
	if err != nil || failed != nil || !Busy(at) {
		t.Fatal("not shared:", err, failed)
	}
	if raw, err := os.ReadFile(at); err != nil || string(raw) != "what is in it" {
		t.Fatal("it can't be read while it is held:", err)
	}
	if err := os.Rename(at, at+".moved"); err != nil {
		t.Fatal("it can't be renamed while it is held:", err)
	}
	os.WriteFile(at, nil, 0o600)
	if a.There() {
		t.Fatal("another file has its name")
	}
	a.Free()
	if !Busy(at + ".moved") {
		t.Fatal("let go with the first")
	}
	b.Free()
	if Busy(at + ".moved") {
		t.Fatal("still held")
	}
	if err := os.Symlink(at, at+".link"); err == nil {
		if _, err := Take(at + ".link"); err == nil {
			t.Fatal("a link was followed")
		}
	}
}
