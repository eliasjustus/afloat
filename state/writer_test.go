package state

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestWriterKeepsTheNewest(t *testing.T) {
	w := NewWriter(slog.New(slog.DiscardHandler))
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "in", "the", "way", "b")
	os.WriteFile(filepath.Join(dir, "in"), nil, 0o600) // a file where a folder should be
	w.Save(b, []byte("kept"))
	for i := range 200 {
		w.Save(a, []byte{byte(i)})
	}
	for w.Err() == nil {
	}
	os.Remove(filepath.Join(dir, "in"))
	if err := w.Close(); err != nil { // tried again
		t.Fatal(err)
	}
	w.Save(a, []byte("late"))
	if w.Close() != nil {
		t.Fatal("closed twice")
	}
	if raw, _ := os.ReadFile(a); string(raw) != string([]byte{199}) {
		t.Errorf("a holds %q", raw)
	}
	if raw, _ := os.ReadFile(b); string(raw) != "kept" {
		t.Errorf("b holds %q", raw)
	}
}

func TestBrokenSettingsAreNotHalfTaken(t *testing.T) {
	type settings struct {
		Volume int
		Even   bool
	}
	d := Dirs{State: t.TempDir()}
	usual := settings{70, true}
	if got, err := LoadSettings(d, usual); err != nil || got != usual {
		t.Errorf("none: %+v, %v", got, err)
	}
	for text, want := range map[string]settings{`{"volume":30}`: {30, true}, `{"volume":100000,"even":"x"}`: usual} {
		os.WriteFile(d.SettingsFile(), []byte(text), 0o600)
		if got, err := LoadSettings(d, usual); got != want || (err == nil) != (want != usual) {
			t.Errorf("%s: %+v, %v", text, got, err)
		}
	}
}

// Who waits knows that it is on disk, or why not, and nothing older comes after.
func TestWriterCanBeWaitedFor(t *testing.T) {
	w := NewWriter(slog.New(slog.DiscardHandler))
	defer w.Close()
	file := filepath.Join(t.TempDir(), "a")
	for n := range 200 {
		w.Save(file, []byte(fmt.Sprint(n)))
		if err := w.Wait(); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(file); string(b) != fmt.Sprint(n) {
			t.Fatalf("%d: %s", n, b)
		}
	}
	w.Save(filepath.Join(file, "nowhere"), nil)
	if w.Wait() == nil {
		t.Error("no error")
	}
}

// It says when writing begins to fail and when it works again, once each.
func TestWriterTellsWhenItFails(t *testing.T) {
	w := NewWriter(slog.New(slog.DiscardHandler))
	defer w.Close()
	told := make(chan bool, 9)
	w.Changed = func() { told <- w.Err() != nil }
	dir := filepath.Join(t.TempDir(), "in")
	os.WriteFile(dir, nil, 0o600) // a file where a folder should be
	for range 3 {
		w.Save(filepath.Join(dir, "a"), []byte("x"))
		w.Wait()
	}
	os.Remove(dir)
	for range 3 {
		w.Save(filepath.Join(dir, "a"), []byte("x"))
		w.Wait()
	}
	if len(told) != 2 || !<-told || <-told {
		t.Errorf("told %d more times, or in another order", len(told))
	}
}
