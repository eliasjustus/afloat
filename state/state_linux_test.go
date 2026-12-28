package state

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Without room nothing gives way, and the next start with room has it all.
func TestGoingBackWithoutRoom(t *testing.T) {
	const newer = `{"version":2,"private":[]}`
	d := Dirs{State: t.TempDir()}
	enter(t, d, "1.0")
	saved(t, d)
	enter(t, d, "1.1")
	os.WriteFile(d.LibraryFile(), []byte(newer), 0o600)
	l, q, said, _ := begin(t, d, "1.0", false)
	os.Chmod(d.State, 0o500)
	t.Cleanup(func() { os.Chmod(d.State, 0o700) })
	if d.Settle("1.0", l, q, 0, said) == nil {
		t.Error("it says that it is saved")
	}
	os.Chmod(d.State, 0o700)
	if read(d.LibraryFile()) != newer || strings.TrimSpace(read(d.writer())) != "1.1" {
		t.Errorf("library %s, written by %s", read(d.LibraryFile()), read(d.writer()))
	}
	if l, q, said, _ = begin(t, d, "1.0", true); said == nil || q.Len() != 1 || l.Place("soundcloud:2").Title != "Two" {
		t.Errorf("%v, queue of %d", said, q.Len())
	}
}

func TestDefaultDirsFollowXDG(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/x/state")
	t.Setenv("XDG_CACHE_HOME", "relative") // not absolute: ignored, as the spec says
	if d := DefaultDirs("/home/u"); d.State != "/x/state/afloat" || d.Cache != "/home/u/.cache/afloat" {
		t.Fatalf("%+v", d)
	}
	t.Setenv("XDG_STATE_HOME", "")
	if d := DefaultDirs("/home/u"); d.State != "/home/u/.local/state/afloat" {
		t.Fatalf("%+v", d)
	}
}

func TestFileThatCanNotBeSetAsideIsTold(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	os.WriteFile(d.LibraryFile(), []byte("junk"), 0o600)
	os.Chmod(d.State, 0o500)
	t.Cleanup(func() { os.Chmod(d.State, 0o700) })
	var u *Unpreserved
	if _, err := d.LoadLibrary(); !errors.As(err, &u) || u.File != d.LibraryFile() {
		t.Fatalf("%v", err)
	}
}

func TestWriteAtomicLeavesOldFileOnFailure(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "queue.json")
	write := func(text string, fails bool) {
		t.Helper()
		if err := WriteAtomic(file, []byte(text)); (err != nil) != fails {
			t.Fatalf("writing %q: %v", text, err)
		}
	}
	holds := func(want string) {
		t.Helper()
		if raw, _ := os.ReadFile(file); string(raw) != want {
			t.Fatalf("holds %q, want %q", raw, want)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 1 {
			t.Fatalf("left behind: %v", entries)
		}
	}
	write("old", false)
	os.Chmod(dir, 0o500)
	write("new", true)
	os.Chmod(dir, 0o700)
	holds("old")
	write("new", false)
	holds("new")
}

// A whole library that can't be opened just now is not a damaged one: starting
// empty in its place loses likes and lists for the listener.
func TestWholeLibraryThatCannotBeOpenedNow(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	save(t, d)
	os.Chmod(d.LibraryFile(), 0)
	l, err := d.LoadLibrary()
	if _, gone := os.Stat(d.LibraryFile()); gone != nil {
		t.Errorf("the whole file was taken away, %d likes are left: %v", len(l.Likes()), err)
	}
}

func TestOnlyCopyOfPrivateNotice(t *testing.T) {
	d := Dirs{State: t.TempDir()}
	saved(t, d)
	before := read(d.LibraryFile())
	queue := strings.Replace(read(d.QueueFile()), `"public":true`, `"public":false`, 1)
	if err := WriteAtomic(d.QueueFile(), []byte(queue)); err != nil {
		t.Fatal(err)
	}
	l, q, err, _ := begin(t, d, "", false)
	if err != nil || q.Len() != 1 {
		t.Fatalf("load: %v, %d songs", err, q.Len())
	}
	if err := os.Chmod(d.State, 0500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(d.State, 0700) })
	if d.Settle("", l, q, 0) == nil || read(d.QueueFile()) != queue || read(d.LibraryFile()) != before {
		t.Fatal("cannot replace the queue before the library has the private notice")
	}
}
